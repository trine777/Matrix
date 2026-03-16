"""Persistent store v2.1 — four-layer directory structure.

Directory structure:
  data/
    global/
      skills/{skill_id}/skill.json
      node_templates/{template_id}/template.json
      workflows/{workflow_id}/workflow.json
    rooms/
      {room_id}/
        spec.json
        skill_bindings.json
        node_bindings.json
        workflow_bindings.json
        room_manual/
        materials/
        artifact_schema/
    tasks/
      {task_id}/
        task.json        — TaskIdentity (immutable)
        state.json       — TaskLifecycle (real-time updates)
        input/           — task input
        artifacts/*.json — Artifact per file
        output/          — final deliverables
        logs/            — log files
        review.json      — HumanReview
    sessions/
      {session_id}/
        session.json
        shared_memory/
        context/
        cache/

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
    RoomSpec, SkillBinding, NodeBinding, WorkflowBinding,
    Task, TaskIdentity, TaskLifecycle, Seat,
    SessionState,
    Artifact, FinalArtifact, HumanReview, LogEntry,
)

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

        # Layer 0: Global
        self.skills: dict[str, Skill] = {}
        self.node_templates: dict[str, NodeTemplate] = {}
        self.workflows: dict[str, WorkflowDefinition] = {}

        # Layer 1: Room
        self.room_specs: dict[str, RoomSpec] = {}
        self.skill_bindings: dict[str, SkillBinding] = {}      # key = room_id
        self.node_bindings: dict[str, NodeBinding] = {}         # key = room_id
        self.workflow_bindings: dict[str, WorkflowBinding] = {} # key = room_id

        # Layer 2: Task
        self.tasks: dict[str, Task] = {}
        self.seats: dict[str, Seat] = {}
        self.artifacts: dict[str, Artifact] = {}
        self.final_artifacts: dict[str, FinalArtifact] = {}
        self.human_reviews: dict[str, HumanReview] = {}
        self.logs: dict[str, list[LogEntry]] = {}

        # Layer 3: Session
        self.sessions: dict[str, SessionState] = {}

        # Auth state: verified agent→room pairs (from request-plugin)
        self.verified_agents: set[tuple[str, str]] = set()  # (agent_id, room_id)

        self._load()

    # ── Low-level I/O ───────────────────────────────────────────

    def _read_json(self, path: Path):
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

        for tmp in self._data_dir.rglob("*.json.tmp"):
            tmp.unlink()
            print(f"[store] cleaned stale tmp: {tmp}")

        self._load_global()
        self._load_rooms()
        self._load_tasks()
        self._load_sessions()

    def _load_global(self):
        global_dir = self._data_dir / "global"
        if not global_dir.exists():
            return

        # Skills: global/skills/{skill_id}/skill.json
        skills_dir = global_dir / "skills"
        if skills_dir.exists():
            for skill_dir in sorted(skills_dir.iterdir()):
                if skill_dir.is_dir():
                    raw = self._read_json(skill_dir / "skill.json")
                    if raw:
                        try:
                            s = Skill.model_validate(raw)
                            self.skills[s.skill_id] = s
                        except Exception as e:
                            print(f"[store] WARN: failed to load skill {skill_dir.name}: {e}")

        # Node templates: global/node_templates/{id}/template.json
        nt_dir = global_dir / "node_templates"
        if nt_dir.exists():
            for tmpl_dir in sorted(nt_dir.iterdir()):
                if tmpl_dir.is_dir():
                    raw = self._read_json(tmpl_dir / "template.json")
                    if raw:
                        try:
                            nt = NodeTemplate.model_validate(raw)
                            self.node_templates[nt.node_template_id] = nt
                        except Exception as e:
                            print(f"[store] WARN: failed to load node template {tmpl_dir.name}: {e}")

        # Workflows: global/workflows/{id}/workflow.json
        wf_dir = global_dir / "workflows"
        if wf_dir.exists():
            for w_dir in sorted(wf_dir.iterdir()):
                if w_dir.is_dir():
                    raw = self._read_json(w_dir / "workflow.json")
                    if raw:
                        try:
                            wf = WorkflowDefinition.model_validate(raw)
                            self.workflows[wf.workflow_id] = wf
                        except Exception as e:
                            print(f"[store] WARN: failed to load workflow {w_dir.name}: {e}")

        # Backward compat: load old single-file format
        self._load_global_legacy(global_dir)

    def _load_global_legacy(self, global_dir: Path):
        """Load old single-file global format (skills.json, etc.) for migration."""
        legacy_map = {
            "skills": ("skills.json", Skill, "skill_id"),
            "node_templates": ("node_templates.json", NodeTemplate, "node_template_id"),
            "workflows": ("workflows.json", WorkflowDefinition, "workflow_id"),
        }
        for table_name, (filename, model_cls, id_field) in legacy_map.items():
            path = global_dir / filename
            raw = self._read_json(path)
            if raw is None:
                continue
            table = getattr(self, table_name)
            if table:  # already loaded from per-directory format
                continue
            try:
                for key, val in raw.items():
                    table[key] = model_cls.model_validate(val)
                print(f"[store] loaded legacy {filename}")
            except Exception as e:
                print(f"[store] WARN: failed to load legacy {table_name}: {e}")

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

            # Bindings
            room_id = spec.room_id

            raw_sb = self._read_json(room_dir / "skill_bindings.json")
            if raw_sb:
                self.skill_bindings[room_id] = SkillBinding.model_validate(raw_sb)

            raw_nb = self._read_json(room_dir / "node_bindings.json")
            if raw_nb:
                self.node_bindings[room_id] = NodeBinding.model_validate(raw_nb)

            raw_wb = self._read_json(room_dir / "workflow_bindings.json")
            if raw_wb:
                self.workflow_bindings[room_id] = WorkflowBinding.model_validate(raw_wb)

    def _load_tasks(self):
        tasks_dir = self._data_dir / "tasks"
        if not tasks_dir.exists():
            return
        for task_dir in sorted(tasks_dir.iterdir()):
            if task_dir.is_dir():
                try:
                    self._load_task(task_dir)
                except Exception as e:
                    print(f"[store] WARN: failed to load task {task_dir.name}: {e}")

    def _load_task(self, task_dir: Path):
        # task.json (identity) + state.json (lifecycle) → merged Task
        identity_raw = self._read_json(task_dir / "task.json")
        lifecycle_raw = self._read_json(task_dir / "state.json")

        if identity_raw:
            # Merge identity + lifecycle into Task
            merged = dict(identity_raw)
            if lifecycle_raw:
                merged.update(lifecycle_raw)
            task = Task.model_validate(merged)
            self.tasks[task.task_id] = task

            # Seat (if stored alongside task)
            seat_raw = self._read_json(task_dir / "seat.json")
            if seat_raw:
                seat = Seat.model_validate(seat_raw)
                self.seats[seat.seat_id] = seat

            # artifacts/
            arts_dir = task_dir / "artifacts"
            if arts_dir.exists():
                for art_file in sorted(arts_dir.glob("*.json")):
                    if art_file.name.endswith((".bak", ".tmp")):
                        continue
                    raw = self._read_json(art_file)
                    if raw:
                        art = Artifact.model_validate(raw)
                        self.artifacts[art.artifact_id] = art

            # review.json
            raw = self._read_json(task_dir / "review.json")
            if raw:
                review = HumanReview.model_validate(raw)
                self.human_reviews[review.task_id] = review

            # final_artifact.json (in output/)
            raw = self._read_json(task_dir / "output" / "final_artifact.json")
            if raw:
                fa = FinalArtifact.model_validate(raw)
                self.final_artifacts[fa.task_id] = fa

            # logs/ (events.jsonl as json array fallback)
            raw = self._read_json(task_dir / "logs" / "events.json")
            if raw and isinstance(raw, list):
                self.logs[task.task_id] = [LogEntry.model_validate(e) for e in raw]

    def _load_sessions(self):
        sessions_dir = self._data_dir / "sessions"
        if not sessions_dir.exists():
            return
        for sess_dir in sorted(sessions_dir.iterdir()):
            if sess_dir.is_dir():
                try:
                    raw = self._read_json(sess_dir / "session.json")
                    if raw:
                        sess = SessionState.model_validate(raw)
                        self.sessions[sess.session_id] = sess
                except Exception as e:
                    print(f"[store] WARN: failed to load session {sess_dir.name}: {e}")

    # ── Save ────────────────────────────────────────────────────

    def save(self):
        self._save_global()
        for spec in self.room_specs.values():
            self._save_room(spec)
        for task in self.tasks.values():
            self._save_task(task)
        for sess in self.sessions.values():
            self._save_session(sess)

    def _save_global(self):
        # Skills: global/skills/{skill_id}/skill.json
        for skill in self.skills.values():
            skill_dir = self._data_dir / "global" / "skills" / skill.skill_id
            self._atomic_write(
                skill_dir / "skill.json",
                _dumps(skill.model_dump(mode="json")),
            )

        # Node templates
        for nt in self.node_templates.values():
            nt_dir = self._data_dir / "global" / "node_templates" / nt.node_template_id
            self._atomic_write(
                nt_dir / "template.json",
                _dumps(nt.model_dump(mode="json")),
            )

        # Workflows
        for wf in self.workflows.values():
            wf_dir = self._data_dir / "global" / "workflows" / wf.workflow_id
            self._atomic_write(
                wf_dir / "workflow.json",
                _dumps(wf.model_dump(mode="json")),
            )

    def _save_room(self, spec: RoomSpec):
        room_dir = self._data_dir / "rooms" / spec.room_id
        room_dir.mkdir(parents=True, exist_ok=True)

        # spec.json
        self._atomic_write(
            room_dir / "spec.json",
            _dumps(spec.model_dump(mode="json")),
        )

        # Bindings
        sb = self.skill_bindings.get(spec.room_id)
        if sb:
            self._atomic_write(
                room_dir / "skill_bindings.json",
                _dumps(sb.model_dump(mode="json")),
            )

        nb = self.node_bindings.get(spec.room_id)
        if nb:
            self._atomic_write(
                room_dir / "node_bindings.json",
                _dumps(nb.model_dump(mode="json")),
            )

        wb = self.workflow_bindings.get(spec.room_id)
        if wb:
            self._atomic_write(
                room_dir / "workflow_bindings.json",
                _dumps(wb.model_dump(mode="json")),
            )

        # Ensure standard directories exist
        (room_dir / "room_manual").mkdir(exist_ok=True)
        (room_dir / "materials").mkdir(exist_ok=True)

    def _save_task(self, task: Task):
        task_dir = self._data_dir / "tasks" / task.task_id

        # task.json (identity — immutable fields)
        identity = TaskIdentity(
            task_id=task.task_id,
            room_id=task.room_id,
            workflow_id=task.workflow_id,
            seat_id=task.seat_id,
            assigned_agent_id=task.assigned_agent_id,
            assigned_reviewer_id=task.assigned_reviewer_id,
            session_id=task.session_id,
            created_at=task.created_at,
        )
        self._atomic_write(
            task_dir / "task.json",
            _dumps(identity.model_dump(mode="json")),
        )

        # state.json (lifecycle — real-time updates)
        lifecycle = TaskLifecycle(
            state=task.state,
            current_step_index=task.current_step_index,
            retry_count=task.retry_count,
            artifact_revision=task.artifact_revision,
            max_revision_rounds=task.max_revision_rounds,
            started_at=task.started_at,
            updated_at=datetime.utcnow(),
            completed_at=task.completed_at,
        )
        self._atomic_write(
            task_dir / "state.json",
            _dumps(lifecycle.model_dump(mode="json")),
        )

        # seat.json (if seat exists for this task)
        seat = self.seats.get(task.seat_id)
        if seat:
            self._atomic_write(
                task_dir / "seat.json",
                _dumps(seat.model_dump(mode="json")),
            )

        # artifacts/
        task_artifacts = [a for a in self.artifacts.values() if a.task_id == task.task_id]
        for art in task_artifacts:
            self._atomic_write(
                task_dir / "artifacts" / f"{art.artifact_id}.json",
                _dumps(art.model_dump(mode="json")),
            )

        # review.json
        review = self.human_reviews.get(task.task_id)
        if review:
            self._atomic_write(
                task_dir / "review.json",
                _dumps(review.model_dump(mode="json")),
            )

        # output/final_artifact.json
        fa = self.final_artifacts.get(task.task_id)
        if fa:
            self._atomic_write(
                task_dir / "output" / "final_artifact.json",
                _dumps(fa.model_dump(mode="json")),
            )

        # logs/events.json
        task_logs = self.logs.get(task.task_id)
        if task_logs:
            self._atomic_write(
                task_dir / "logs" / "events.json",
                _dumps([e.model_dump(mode="json") for e in task_logs]),
            )

        # Ensure standard directories exist
        (task_dir / "input").mkdir(parents=True, exist_ok=True)
        (task_dir / "artifacts").mkdir(parents=True, exist_ok=True)
        (task_dir / "output").mkdir(parents=True, exist_ok=True)
        (task_dir / "logs").mkdir(parents=True, exist_ok=True)

    def _save_session(self, sess: SessionState):
        sess_dir = self._data_dir / "sessions" / sess.session_id
        self._atomic_write(
            sess_dir / "session.json",
            _dumps(sess.model_dump(mode="json")),
        )
        # Ensure standard directories
        (sess_dir / "shared_memory").mkdir(parents=True, exist_ok=True)
        (sess_dir / "context").mkdir(parents=True, exist_ok=True)
        (sess_dir / "cache").mkdir(parents=True, exist_ok=True)

    def save_table(self, table_name: str):
        if table_name in ("skills", "node_templates", "workflows"):
            self._save_global()
        elif table_name == "tasks":
            for task in self.tasks.values():
                self._save_task(task)
        elif table_name == "sessions":
            for sess in self.sessions.values():
                self._save_session(sess)
        else:
            for spec in self.room_specs.values():
                self._save_room(spec)

    # ── Room directory helpers ──────────────────────────────────

    def room_dir(self, room_id: str) -> Path:
        return self._data_dir / "rooms" / room_id

    def task_dir(self, task_id: str) -> Path:
        return self._data_dir / "tasks" / task_id

    # ── Heal ────────────────────────────────────────────────────

    def heal(self):
        """Startup self-check: fix crash-caused state inconsistencies."""
        from .models import SeatState, TaskState

        healed = 0

        for task in self.tasks.values():
            if task.state == TaskState.rule_checking:
                print(f"[store] HEAL: task {task.task_id} stuck in rule_checking → blocked")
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
        for sub in ["global", "rooms", "tasks", "sessions"]:
            p = self._data_dir / sub
            if p.exists():
                shutil.rmtree(p)


store = Store()
