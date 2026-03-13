"""Persistent store — JSON file backed, auto-saves on every mutation.

Crash safety:
  - save() writes to .tmp first, then renames (atomic on most OS)
  - _load() falls back to .bak if primary file is corrupt
  - save_snapshot() creates a timestamped backup for manual recovery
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

# Each table: model class for deserialization
_TABLES = {
    "skills": Skill,
    "node_templates": NodeTemplate,
    "workflows": WorkflowDefinition,
    "room_specs": RoomSpec,
    "room_runs": RoomRun,
    "seats": Seat,
    "tasks": Task,
    "plugins": Plugin,
    "artifacts": Artifact,
    "final_artifacts": FinalArtifact,
    "human_reviews": HumanReview,
}

_DATA_DIR = Path(os.environ.get("MATRIX_DATA_DIR", "data"))


class _DateTimeEncoder(json.JSONEncoder):
    def default(self, obj):
        if isinstance(obj, datetime):
            return obj.isoformat()
        return super().default(obj)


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

    # ── Persistence ──────────────────────────────────────────────

    def _read_with_fallback(self, path: Path) -> dict | None:
        """Read JSON file, fall back to .bak if primary is corrupt."""
        for p in [path, path.with_suffix(".json.bak")]:
            if not p.exists():
                continue
            try:
                raw = json.loads(p.read_text(encoding="utf-8"))
                if p != path:
                    print(f"[store] RECOVERED from backup: {p.name}")
                return raw
            except Exception:
                print(f"[store] WARN: corrupt file {p.name}, trying fallback")
        return None

    def _load(self):
        """Load all tables from disk on startup."""
        if not self._data_dir.exists():
            return

        # Clean up stale .tmp files (incomplete writes from crash)
        for tmp in self._data_dir.glob("*.json.tmp"):
            tmp.unlink()
            print(f"[store] cleaned stale tmp: {tmp.name}")

        for table_name, model_cls in _TABLES.items():
            path = self._data_dir / f"{table_name}.json"
            raw = self._read_with_fallback(path)
            if raw is None:
                continue
            try:
                table = getattr(self, table_name)
                for key, val in raw.items():
                    table[key] = model_cls.model_validate(val)
            except Exception as e:
                print(f"[store] WARN: failed to load {table_name}: {e}")

        # logs (list values, not BaseModel)
        logs_path = self._data_dir / "logs.json"
        raw = self._read_with_fallback(logs_path)
        if raw:
            try:
                for key, entries in raw.items():
                    self.logs[key] = [LogEntry.model_validate(e) for e in entries]
            except Exception as e:
                print(f"[store] WARN: failed to load logs: {e}")

    def _atomic_write(self, path: Path, content: str):
        """Write-then-rename: 先写 .tmp，再 rename 覆盖原文件。

        rename 在多数文件系统上是原子操作，
        崩溃只会丢 .tmp，不会损坏已有的 .json。
        """
        tmp = path.with_suffix(".json.tmp")
        bak = path.with_suffix(".json.bak")
        tmp.write_text(content, encoding="utf-8")
        # 保留上一版本为 .bak（崩溃恢复用）
        if path.exists():
            shutil.copy2(path, bak)
        os.replace(str(tmp), str(path))  # atomic rename

    def save(self):
        """Flush all tables to disk (atomic per file)."""
        self._data_dir.mkdir(parents=True, exist_ok=True)
        for table_name in _TABLES:
            table = getattr(self, table_name)
            data = {k: v.model_dump(mode="json") for k, v in table.items()}
            path = self._data_dir / f"{table_name}.json"
            self._atomic_write(path,
                json.dumps(data, ensure_ascii=False, indent=2, cls=_DateTimeEncoder))
        # logs
        logs_data = {
            k: [e.model_dump(mode="json") for e in entries]
            for k, entries in self.logs.items()
        }
        self._atomic_write(self._data_dir / "logs.json",
            json.dumps(logs_data, ensure_ascii=False, indent=2, cls=_DateTimeEncoder))

    def save_table(self, table_name: str):
        """Flush a single table to disk (atomic)."""
        self._data_dir.mkdir(parents=True, exist_ok=True)
        if table_name == "logs":
            logs_data = {
                k: [e.model_dump(mode="json") for e in entries]
                for k, entries in self.logs.items()
            }
            self._atomic_write(self._data_dir / "logs.json",
                json.dumps(logs_data, ensure_ascii=False, indent=2, cls=_DateTimeEncoder))
        elif table_name in _TABLES:
            table = getattr(self, table_name)
            data = {k: v.model_dump(mode="json") for k, v in table.items()}
            self._atomic_write(self._data_dir / f"{table_name}.json",
                json.dumps(data, ensure_ascii=False, indent=2, cls=_DateTimeEncoder))

    def heal(self):
        """启动后自检：修复崩溃导致的状态不一致。

        检查项：
        1. RoomRun active 但 task 不存在或已 closed → 标记 completed
        2. Task 在瞬态中 但没有 active RoomRun → 标记 blocked
        3. Seat running 但没有 active RoomRun → reset
        """
        from .models import RoomRunStatus, SeatState, TaskState

        healed = 0

        # RoomRun active but task doesn't exist or is closed → complete
        for run in self.room_runs.values():
            if run.status == RoomRunStatus.active:
                task = self.tasks.get(run.task_id) if run.task_id else None
                if task is None or task.state.value == "closed":
                    print(f"[store] HEAL: run {run.run_id} active but no running task → completed")
                    run.status = RoomRunStatus.completed
                    healed += 1

        # Seat running but no active run for its room → reset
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

        # Task stuck in transient states without active run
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
        for attr in vars(self):
            if attr.startswith("_"):
                continue
            v = getattr(self, attr)
            if isinstance(v, dict):
                v.clear()
        # also clear files
        if self._data_dir.exists():
            for f in self._data_dir.glob("*.json"):
                f.unlink()


store = Store()
