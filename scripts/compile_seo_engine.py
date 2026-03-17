#!/usr/bin/env python3
from __future__ import annotations

from pathlib import Path
import argparse
import shutil
import yaml


ROOT = Path(__file__).resolve().parents[1]
INVENTORY_PATH = ROOT / "docs" / "version-iteration" / "archive" / "v0.3" / "supporting" / "SEO-ENGINE-INVENTORY.yaml"
ROOM_DRAFT_PATH = ROOT / "docs" / "version-iteration" / "archive" / "v0.3" / "supporting" / "seo_engine_room_definition.draft.yaml"


WORKFLOW_NODE_MAP = {
    "wf-seo-article-v1": [
        "node-keyword-research",
        "node-article-write",
        "node-content-optimize",
        "node-deliver",
    ],
    "wf-seo-programmatic-v1": [
        "node-keyword-research",
        "node-programmatic-generate",
        "node-deliver",
    ],
    "wf-seo-audit-v1": [
        "node-site-audit",
        "node-competitor-analysis",
        "node-deliver",
    ],
}


NODE_OUTPUT_FIELDS = {
    "node-keyword-research": ["keyword_clusters", "intent_map", "writer_ready_input"],
    "node-article-write": ["article_draft", "final_output"],
    "node-programmatic-generate": ["page_bundle", "generation_manifest"],
    "node-competitor-analysis": ["competitor_insights", "content_gap_report"],
    "node-site-audit": ["audit_report", "risk_levels", "findings"],
    "node-content-optimize": ["optimized_output"],
    "node-internal-linking": ["internal_link_plan", "optimized_output"],
    "node-schema-markup": ["schema_markup"],
    "node-deliver": ["primary_output"],
}


def load_yaml(path: Path):
    with path.open("r", encoding="utf-8") as fh:
        return yaml.safe_load(fh)


def dump_yaml(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", encoding="utf-8") as fh:
        yaml.safe_dump(data, fh, allow_unicode=True, sort_keys=False, width=120)


def slug_to_title(value: str) -> str:
    return value.replace("_", " ").replace("-", " ").title()


def family_name(source_dir: Path, fallback: str) -> str:
    family_map_path = source_dir / "family_map.yaml"
    lineage_path = source_dir / "lineage.yaml"
    if family_map_path.exists():
        data = load_yaml(family_map_path) or {}
        family = data.get("family") or {}
        name = family.get("name")
        if name:
            return str(name)
    if lineage_path.exists():
        data = load_yaml(lineage_path) or {}
        lineage = data.get("lineage") or {}
        name = lineage.get("family_name")
        if name:
            return str(name)
    return fallback


# ---------------------------------------------------------------------------
# Skill compilation: read action nails from 灵钉冶坊, convert to Matrix format
# ---------------------------------------------------------------------------

def compile_skills_for_family(source_dir: Path, family_id: str) -> tuple[list[dict], list[str]]:
    """Read action nails from a family directory and return (skill_dicts, skill_ref_ids)."""
    family_map_path = source_dir / "family_map.yaml"
    if not family_map_path.exists():
        return [], []

    family_data = load_yaml(family_map_path) or {}
    family = family_data.get("family") or {}
    member_nails = family.get("member_nails") or {}
    action_nail_ids = member_nails.get("action_nails") or []
    if not action_nail_ids:
        return [], []

    primary_version = (family.get("versioning") or {}).get("primary_version", "S0.1-E0-A0-L1")
    versions_dir = source_dir / "versions"

    skills = []
    skill_refs = []

    for nail_id in action_nail_ids:
        nail_file = versions_dir / f"{nail_id}.{primary_version}.yaml"
        if not nail_file.exists():
            print(f"  WARN: skill file missing: {nail_file}")
            continue

        nail_data = load_yaml(nail_file) or {}
        nail = nail_data.get("nail") or {}

        skill_spec_id = f"{family_id}.{nail_id}"
        signature = nail.get("signature") or {}
        implementation = nail.get("implementation") or {}
        atom = nail.get("atom") or {}
        scope = nail.get("scope") or {}

        skill = {
            "skill_spec_id": skill_spec_id,
            "skill_key": f"{family_id}.{nail_id}",
            "version": 1,
            "name": signature.get("description", slug_to_title(nail_id)),
            "skeleton": {
                "input": signature.get("input", {}),
                "output": signature.get("output", {}),
                "atom": atom,
                "effect": signature.get("effect"),
                "idempotent": signature.get("idempotent"),
            },
            "expression": implementation,
            "constraints": {
                "scope": scope,
            },
        }
        skills.append(skill)
        skill_refs.append(skill_spec_id)

    return skills, skill_refs


def build_cell(item: dict, source_root: Path, skill_refs: list[str]) -> dict:
    source_name = item.get("source") or item.get("source_family") or item["id"]
    source_dir = source_root / source_name
    readable_name = family_name(source_dir, slug_to_title(item["id"]))
    quality_check = source_dir / "quality_check.py"

    quality_checks = []
    if quality_check.exists():
        quality_checks.append(
            {
                "type": "external_python_check",
                "source_file": str(quality_check),
            }
        )

    return {
        "cell_spec_id": item["target_cell"],
        "cell_key": item["target_cell"],
        "version": 1,
        "name": readable_name,
        "goal": item.get("role", "compiled capability"),
        "input_schema": {"type": "object"},
        "output_schema": {"type": "object"},
        "skill_refs": skill_refs,
        "plan": {
            "compile_mode": "skill_linked",
            "source_family": source_name,
            "source_dir": str(source_dir),
            "role": item.get("role"),
            "notes": item.get("notes", []),
        },
        "retry_policy": {"max_retries": 3},
        "exit_conditions": {"mode": "artifact_emitted"},
        "quality_checks": quality_checks,
    }


def build_node(node_id: str, cell_id: str, role: str) -> dict:
    node_type = "production"
    if node_id == "node-deliver":
        node_type = "validation"

    return {
        "node_template_id": node_id,
        "node_key": node_id,
        "version": 1,
        "name": slug_to_title(node_id.replace("node-", "")),
        "node_type": node_type,
        "main_cell_id": cell_id,
        "output_required_fields": NODE_OUTPUT_FIELDS.get(node_id, []),
        "compile_role": role,
    }


def build_workflow(workflow_id: str, path_id: str) -> dict:
    nodes = WORKFLOW_NODE_MAP[workflow_id]
    steps = []
    for idx, node_id in enumerate(nodes):
        steps.append(
            {
                "position": idx,
                "node_template_id": node_id,
                "is_final": idx == len(nodes) - 1,
            }
        )
    return {
        "workflow_template_id": workflow_id,
        "workflow_key": path_id,
        "version": 1,
        "name": slug_to_title(path_id),
        "steps": steps,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="Compile seo_engine workshop assets into Matrix draft package")
    parser.add_argument(
        "--out",
        default=str(ROOT / "build" / "seo_engine"),
        help="Output directory for compiled draft assets",
    )
    args = parser.parse_args()

    inventory = load_yaml(INVENTORY_PATH)
    room_draft = load_yaml(ROOM_DRAFT_PATH)
    source_root = Path(inventory["meta"]["source_root"])
    out_dir = Path(args.out)

    if out_dir.exists():
        shutil.rmtree(out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)

    skills_dir = out_dir / "skills"
    cells_dir = out_dir / "cells"
    nodes_dir = out_dir / "nodes"
    workflows_dir = out_dir / "workflows"
    room_dir = out_dir / "room"
    sources_dir = out_dir / "sources"

    # --- Phase 1: Compile skills from all families ---
    # Map: family source_name -> (skills, skill_refs)
    family_skills: dict[str, tuple[list[dict], list[str]]] = {}

    cell_items = []
    cell_items.extend(inventory.get("trunk_organs", []))
    cell_items.extend(inventory.get("core_organs", []))
    cell_items.extend(inventory.get("extensions", []))
    cell_items.append(
        {
            "id": "seo_production_line",
            "role": "delivery",
            "source": "seo_production_line",
            "target_cell": "cell-seo-delivery",
        }
    )

    all_skills = []
    for item in cell_items:
        source_name = item.get("source") or item.get("source_family") or item["id"]
        if source_name in family_skills:
            continue
        source_dir = source_root / source_name
        skills, refs = compile_skills_for_family(source_dir, source_name)
        family_skills[source_name] = (skills, refs)
        all_skills.extend(skills)

    # Write skill files
    for skill in all_skills:
        dump_yaml(skills_dir / f"{skill['skill_spec_id']}.yaml", skill)

    # --- Phase 2: Build cells with skill_refs ---
    seen_cells = set()
    for item in cell_items:
        cell_id = item["target_cell"]
        if cell_id in seen_cells:
            continue
        seen_cells.add(cell_id)
        source_name = item.get("source") or item.get("source_family") or item["id"]
        _, refs = family_skills.get(source_name, ([], []))
        cell = build_cell(item, source_root, refs)
        dump_yaml(cells_dir / f"{cell_id}.yaml", cell)

    # --- Phase 3: Build nodes ---
    node_to_cell = {}
    for section in ("trunk_organs", "core_organs"):
        for item in inventory.get(section, []):
            node_to_cell[item["target_node"]] = (item["target_cell"], item["role"])

    node_to_cell["node-content-optimize"] = ("cell-seo-content-optimizer", "extension")
    node_to_cell["node-internal-linking"] = ("cell-seo-internal-linking", "extension")
    node_to_cell["node-schema-markup"] = ("cell-seo-schema-markup", "extension")
    node_to_cell["node-deliver"] = ("cell-seo-delivery", "delivery")

    for node_id, (cell_id, role) in node_to_cell.items():
        dump_yaml(nodes_dir / f"{node_id}.yaml", build_node(node_id, cell_id, role))

    # --- Phase 4: Build workflows ---
    for path in room_draft["workflow_paths"]:
        workflow_id = path["workflow_template_id"]
        workflow = build_workflow(workflow_id, path["path_id"])
        dump_yaml(workflows_dir / f"{workflow_id}.yaml", workflow)

    # --- Phase 5: Room + sources ---
    dump_yaml(room_dir / f"{room_draft['room_definition_id']}.yaml", room_draft)
    dump_yaml(sources_dir / INVENTORY_PATH.name, inventory)
    dump_yaml(sources_dir / ROOM_DRAFT_PATH.name, room_draft)

    # --- Phase 6: Manifest ---
    manifest = {
        "bundle": {
            "bundle_id": "seo-engine-bundle-v1",
            "bundle_key": "seo_engine",
            "bundle_version": "1",
        },
        "provenance": {
            "compiler_version": "0.3.0",
            "build_id": "compile_seo_engine",
        },
        "assets": {
            "skills": sorted([f"skills/{p.name}" for p in skills_dir.glob("*.yaml")]) if skills_dir.exists() else [],
            "cells": sorted([f"cells/{p.name}" for p in cells_dir.glob("*.yaml")]),
            "nodes": sorted([f"nodes/{p.name}" for p in nodes_dir.glob("*.yaml")]),
            "workflows": sorted([f"workflows/{p.name}" for p in workflows_dir.glob("*.yaml")]),
            "room": [f"room/{room_draft['room_definition_id']}.yaml"],
        },
        "compatibility": {
            "min_matrix_version": "1.0",
        },
        "publish": {
            "publish_profile": "content_room_profile",
            "registration_order": ["skills", "cells", "nodes", "workflows", "room"],
        },
    }
    dump_yaml(out_dir / "manifest.yaml", manifest)

    print(f"compiled seo_engine draft package -> {out_dir}")
    print(f"skills: {len(all_skills)}")
    print(f"cells: {len(list(cells_dir.glob('*.yaml')))}")
    print(f"nodes: {len(list(nodes_dir.glob('*.yaml')))}")
    print(f"workflows: {len(list(workflows_dir.glob('*.yaml')))}")


if __name__ == "__main__":
    main()
