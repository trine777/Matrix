"""
Matrix store — in-memory singleton holding all collections.
Generated from v2_artifacts.json.
"""
from __future__ import annotations

from typing import Any

from .models import (
    Artifact,
    FinalArtifact,
    HumanReview,
    LogEntry,
    NodeTemplate,
    Plugin,
    Room,
    Seat,
    Skill,
    Task,
    WorkflowDefinition,
)


class Store:
    """
    In-memory store. All collections are plain dicts keyed by their primary id.
    `logs` is keyed by task_id → list[LogEntry].
    No top-level threads collection — threads are embedded in Room.communication.
    """

    def __init__(self) -> None:
        self.skills: dict[str, Skill] = {}
        self.node_templates: dict[str, NodeTemplate] = {}
        self.workflows: dict[str, WorkflowDefinition] = {}
        self.rooms: dict[str, Room] = {}
        self.seats: dict[str, Seat] = {}
        self.tasks: dict[str, Task] = {}
        self.plugins: dict[str, Plugin] = {}
        self.artifacts: dict[str, Artifact] = {}
        self.final_artifacts: dict[str, FinalArtifact] = {}
        self.human_reviews: dict[str, HumanReview] = {}
        self.logs: dict[str, list[LogEntry]] = {}

    def clear(self) -> None:
        """Reset every collection to empty."""
        self.skills.clear()
        self.node_templates.clear()
        self.workflows.clear()
        self.rooms.clear()
        self.seats.clear()
        self.tasks.clear()
        self.plugins.clear()
        self.artifacts.clear()
        self.final_artifacts.clear()
        self.human_reviews.clear()
        self.logs.clear()


# Module-level singleton
store = Store()
