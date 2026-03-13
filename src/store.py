"""Persistent store — room-directory backed, auto-saves on every mutation.

Directory structure:
  data/
    global/
      skills.json, node_templates.json, workflows.json
    rooms/
      {room_id}/
        spec.json              — RoomSpec
        plugin.json            — Plugin
        seat.json              — Seat
        runs/{run_id}/
          run.json             — RoomRun
          task.json            — Task
          artifacts/*.json     — Artifact per file
          review.json          — HumanReview
          final_artifact.json  — FinalArtifact
          logs.json            — [LogEntry, ...]

Crash safety:
  - _atomic_write: .tmp → .bak → os.replace (atomic rename)
  - _read_json: falls back to .bak if primary is corrupt
  - heal(): fixes state inconsistencies on startup
"""

from __future__ import annotations

import json
import os
import shutil
from pathlib import Path
from datetime import datetime
from typing import Any, Optional

from .models import (
    Skill, NodeTemplate, WorkflowDefinition,
    RoomSpec, RoomRun, Seat, Task, Plugin,
    Artifact, FinalArtifact, HumanReview, LogEntry,
)

_GLOBAL_TABLES = {
    "skills": Skill,
    "node_templates": NodeTemplate,
    "workflows": WorkflowDefinition,
}

_DATA_DIR = Path(os.environ.get("MATRIX_DATA_DIR", "data"))


class _DateTimeEncoder(json.JSONEncoder):
    def default(self, obj):
        if isinstance(obj, datetime):
            return obj.isoformat()
        return super().default(obj)


def _dumps(data) -> str:
    return json.dumps(data, ensure_ascii=False, indent=2, cls=_DateTimeEncoder)


class Store:
    def __init__(self, data_dir: Path = _DATA_DIR):
        self._data_dir = data_dir
        self.skills: dict[str, Skill] = {}
        self.node_templates: dict[str, NodeTemplate] = {}
        self.workflows: dict[str, WorkflowDefinition] = {}
        self.room_specs: dict[str, RoomSpec] = {}
        self.room_runs: dict[str, RoomRun] = {}
        self.seats: dict[str, Seat] = {}
        self.tasks: dict[str, Task] = {}
        self.plugins: dict[str, Plugin] = {}
        self.artifacts: dict[str, Artifact] = {}
        self.final_artifacts: dict[str, FinalArtifact] = {}
        self.human_reviews: dict[str, HumanReview] = {}
        self.logs: dict[str, list[LogEntry]] = {}
        self._load()

    # ── Low-level I/O ───────────────────────────────────────────

    def _read_json(self, path: Path):
        """Read JSON file, fall back to .bak if primary is corrupt."""
        for p in [path, path.with_suffix(".json.bak")]:
            if not p.exists():
                continue
            try:
                raw = json.loads(p.read_text(encoding="utf-8"))
                if p != path:
                    print(f"[store] RECOVERED from backup: {p}")
                return raw
            except Exception:
                print(f"[store] WARN: corrupt file {p}, trying fallback")
        return None

    def _atomic_write(self, path: Path, content: str):
        """Write .tmp → backup .bak → atomic rename."""
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_suffix(".json.tmp")
        bak = path.with_suffix(".json.bak")
        tmp.write_text(content, encoding="utf-8")
        if path.exists():
            shutil.copy2(path, bak)
        os.replace(str(tmp), str(path))

    # ── Load ────────────────────────────────────────────────────

    def _load(self):
        if not self._data_dir.exists():
            return

        # Clean stale .tmp files from any level
        for tmp in self._data_dir.rglob("*.json.tmp"):
            tmp.unlink()
            print(f"[store] cleaned stale tmp: {tmp}")

        self._load_global()
        self._load_rooms()

    def _load_global(self):
        global_dir = self._data_dir / "global"
        if not global_dir.exists():
            return
        for table_name, model_cls in _GLOBAL_TABLES.items():
            path = global_dir / f"{table_name}.json"
            raw = self._read_json(path)
            if raw is None:
                continue
            try:
                table = getattr(self, table_name)
                for key, val in raw.items():
                    table[key] = model_cls.model_validate(val)
            except Exception as e:
                print(f"[store] WARN: failed to load {table_name}: {e}")

    def _load_rooms(self):
        rooms_dir = self._data_dir / "rooms"
        if not rooms_dir.exists():
            return
        for room_dir in sorted(rooms_dir.iterdir()):
            if room_dir.is_dir():
                try:
                    self._load_room(room_dir)
                except Exception as e:
                    print(f"[store] WARN: failed to load room {room_dir.name}: {e}")

    def _load_room(self, room_dir: Path):
        # spec.json
        raw = self._read_json(room_dir / "spec.json")
        if raw:
            spec = RoomSpec.model_validate(raw)
            self.room_specs[spec.room_id] = spec

        # plugin.json
        raw = self._read_json(room_dir / "plugin.json")
        if raw:
            plugin = Plugin.model_validate(raw)
            self.plugins[plugin.plugin_id] = plugin

        # seat.json
        raw = self._read_json(room_dir / "seat.json")
        if raw:
            seat = Seat.model_validate(raw)
            self.seats[seat.seat_id] = seat

        # runs/
        runs_dir = room_dir / "runs"
        if runs_dir.exists():
            for run_dir in sorted(runs_dir.iterdir()):
                if run_dir.is_dir():
                    try:
                        self._load_run(run_dir)
                    except Exception as e:
                        print(f"[store] WARN: failed to load run {run_dir.name}: {e}")

    def _load_run(self, run_dir: Path):
        # run.json
        raw = self._read_json(run_dir / "run.json")
        if raw:
            run = RoomRun.model_validate(raw)
            self.room_runs[run.run_id] = run

        # task.json
        raw = self._read_json(run_dir / "task.json")
        if raw:
            task = Task.model_validate(raw)
            self.tasks[task.task_id] = task

        # artifacts/
        arts_dir = run_dir / "artifacts"
        if arts_dir.exists():
            for art_file in sorted(arts_dir.glob("*.json")):
                if art_file.name.endswith((".bak", ".tmp")):
                    continue
                raw = self._read_json(art_file)
                if raw:
                    art = Artifact.model_validate(raw)
                    self.artifacts[art.artifact_id] = art

        # review.json
        raw = self._read_json(run_dir / "review.json")
        if raw:
            review = HumanReview.model_validate(raw)
            self.human_reviews[review.task_id] = review

        # final_artifact.json
        raw = self._read_json(run_dir / "final_artifact.json")
        if raw:
            fa = FinalArtifact.model_validate(raw)
            self.final_artifacts[fa.task_id] = fa

        # logs.json
        raw = self._read_json(run_dir / "logs.json")
        if raw and isinstance(raw, list):
            # logs keyed by task_id
            task_id = None
            task_raw = self._read_json(run_dir / "task.json")
            if task_raw:
                task_id = task_raw.get("task_id")
            if task_id:
                self.logs[task_id] = [LogEntry.model_validate(e) for e in raw]

    # ── Save ────────────────────────────────────────────────────

    def save(self):
        """Flush all data to disk."""
        self._save_global()
        for spec in self.room_specs.values():
            self._save_room(spec)

    def _save_global(self):
        global_dir = self._data_dir / "global"
        global_dir.mkdir(parents=True, exist_ok=True)
        for table_name in _GLOBAL_TABLES:
            table = getattr(self, table_name)
            data = {k: v.model_dump(mode="json") for k, v in table.items()}
            self._atomic_write(global_dir / f"{table_name}.json", _dumps(data))

    def _save_room(self, spec: RoomSpec):
        room_dir = self._data_dir / "rooms" / spec.room_id
        room_dir.mkdir(parents=True, exist_ok=True)

        # spec.json
        self._atomic_write(
            room_dir / "spec.json",
            _dumps(spec.model_dump(mode="json")),
        )

        # plugin.json
        plugin = self.plugins.get(spec.plugin_id)
        if plugin:
            self._atomic_write(
                room_dir / "plugin.json",
                _dumps(plugin.model_dump(mode="json")),
            )

        # seat.json
        if spec.seat_id:
            seat = self.seats.get(spec.seat_id)
            if seat:
                self._atomic_write(
                    room_dir / "seat.json",
                    _dumps(seat.model_dump(mode="json")),
                )

        # runs/
        room_runs = [r for r in self.room_runs.values() if r.room_id == spec.room_id]
        for run in room_runs:
            self._save_run(room_dir, run)

    def _save_run(self, room_dir: Path, run: RoomRun):
        run_dir = room_dir / "runs" / run.run_id

        # run.json
        self._atomic_write(
            run_dir / "run.json",
            _dumps(run.model_dump(mode="json")),
        )

        # task.json
        task = self.tasks.get(run.task_id)
        if task:
            self._atomic_write(
                run_dir / "task.json",
                _dumps(task.model_dump(mode="json")),
            )

        # artifacts/
        task_artifacts = [a for a in self.artifacts.values() if a.task_id == run.task_id]
        if task_artifacts:
            for art in task_artifacts:
                self._atomic_write(
                    run_dir / "artifacts" / f"{art.artifact_id}.json",
                    _dumps(art.model_dump(mode="json")),
                )

        # review.json
        review = self.human_reviews.get(run.task_id)
        if review:
            self._atomic_write(
                run_dir / "review.json",
                _dumps(review.model_dump(mode="json")),
            )

        # final_artifact.json
        fa = self.final_artifacts.get(run.task_id)
        if fa:
            self._atomic_write(
                run_dir / "final_artifact.json",
                _dumps(fa.model_dump(mode="json")),
            )

        # logs.json
        task_logs = self.logs.get(run.task_id)
        if task_logs:
            self._atomic_write(
                run_dir / "logs.json",
                _dumps([e.model_dump(mode="json") for e in task_logs]),
            )

    def save_table(self, table_name: str):
        """Save a specific table."""
        if table_name in _GLOBAL_TABLES:
            global_dir = self._data_dir / "global"
            global_dir.mkdir(parents=True, exist_ok=True)
            table = getattr(self, table_name)
            data = {k: v.model_dump(mode="json") for k, v in table.items()}
            self._atomic_write(global_dir / f"{table_name}.json", _dumps(data))
        else:
            # Room-scoped data — save all rooms
            for spec in self.room_specs.values():
                self._save_room(spec)

    # ── Room directory helpers ──────────────────────────────────

    def room_dir(self, room_id: str) -> Path:
        """Get the directory path for a room."""
        return self._data_dir / "rooms" / room_id

    # ── Heal ────────────────────────────────────────────────────

    def heal(self):
        """启动后自检：修复崩溃导致的状态不一致。"""
        from .models import RoomRunStatus, SeatState, TaskState

        healed = 0

        for run in self.room_runs.values():
            if run.status == RoomRunStatus.active:
                task = self.tasks.get(run.task_id) if run.task_id else None
                if task is None or task.state.value == "closed":
                    print(f"[store] HEAL: run {run.run_id} active but no running task → completed")
                    run.status = RoomRunStatus.completed
                    healed += 1

        for spec in self.room_specs.values():
            if spec.seat_id:
                seat = self.seats.get(spec.seat_id)
                has_active = any(
                    r.room_id == spec.room_id and r.status == RoomRunStatus.active
                    for r in self.room_runs.values()
                )
                if seat and seat.state.value == "running" and not has_active:
                    print(f"[store] HEAL: seat {seat.seat_id} running but no active run → unregistered")
                    seat.state = SeatState.unregistered
                    seat.agent_id = None
                    healed += 1

        for task in self.tasks.values():
            if task.state.value in ("rule_checking",):
                has_active = any(
                    r.task_id == task.task_id and r.status == RoomRunStatus.active
                    for r in self.room_runs.values()
                )
                if not has_active:
                    print(f"[store] HEAL: task {task.task_id} stuck in {task.state.value} → blocked")
                    task.state = TaskState.blocked
                    healed += 1

        if healed:
            print(f"[store] healed {healed} inconsistencies")
            self.save()

    def clear(self):
        """Clear all in-memory data and remove data files."""
        for attr in vars(self):
            if attr.startswith("_"):
                continue
            v = getattr(self, attr)
            if isinstance(v, dict):
                v.clear()
        # Remove global/ and rooms/ but keep data/ itself (for room_dag.yaml etc.)
        for sub in ["global", "rooms"]:
            p = self._data_dir / sub
            if p.exists():
                shutil.rmtree(p)


store = Store()
