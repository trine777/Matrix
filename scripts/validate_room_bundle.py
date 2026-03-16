#!/usr/bin/env python3
"""Offline RoomBundle validator.

Validates a directory-style RoomBundle against ROOM-BUNDLE-SPEC.md:
- Manifest schema (§6)
- Asset file structure (§5.1)
- Asset required fields (v1 Admin API alignment)
- Reference integrity (skill→cell→node→workflow→room)
- Supersedes_id resolution
- Registration order feasibility

Writes validation/bundle-validation.yaml into the bundle directory.

Usage:
    python3 scripts/validate_room_bundle.py <bundle_dir>

Exit codes:
    0 = all checks passed
    1 = one or more checks failed
    2 = usage error
"""

import sys
import yaml
from pathlib import Path
from datetime import datetime, timezone

VALIDATOR_VERSION = "0.1.0"


def main():
    if len(sys.argv) != 2:
        print("Usage: validate_room_bundle.py <bundle_dir>", file=sys.stderr)
        sys.exit(2)

    bundle_dir = Path(sys.argv[1])
    if not bundle_dir.is_dir():
        print(f"Error: {bundle_dir} is not a directory", file=sys.stderr)
        sys.exit(2)

    results = validate_bundle(bundle_dir)

    validation_dir = bundle_dir / "validation"
    validation_dir.mkdir(exist_ok=True)
    output_path = validation_dir / "bundle-validation.yaml"

    with open(output_path, "w") as f:
        yaml.dump(results, f, default_flow_style=False, allow_unicode=True, sort_keys=False)

    status = results["status"]
    errors = results["errors"]
    warnings = results["warnings"]
    total = len(results["checks"])
    passed = total - len(errors) - len(warnings)
    label = "PASSED" if status == "passed" else "FAILED"
    print(f"Validation: {passed}/{total} checks passed, {len(errors)} errors, {len(warnings)} warnings -> {label}")
    print(f"Report: {output_path}")

    sys.exit(0 if status == "passed" else 1)


# ---------------------------------------------------------------------------
# Top-level orchestrator
# ---------------------------------------------------------------------------

def validate_bundle(bundle_dir: Path) -> dict:
    checks = []

    # L1: Structure
    checks.extend(check_structure(bundle_dir))

    # L2: Manifest schema
    manifest = load_yaml(bundle_dir / "manifest.yaml")
    checks.extend(check_manifest(manifest))

    # L3: Asset fields
    assets = load_all_assets(bundle_dir, manifest)
    checks.extend(check_asset_fields(assets))

    # L4: Reference integrity
    checks.extend(check_references(assets))

    # L5: Supersedes
    checks.extend(check_supersedes(assets))

    # L6: Registration order
    checks.extend(check_registration_order(assets))

    errors = [c for c in checks if c["result"] == "fail"]
    warnings = [c for c in checks if c["result"] == "warn"]

    # Extract bundle_id from manifest if available
    manifest = load_yaml(bundle_dir / "manifest.yaml")
    bundle_id = None
    if manifest and isinstance(manifest, dict):
        bundle_section = manifest.get("bundle", {})
        if isinstance(bundle_section, dict):
            bundle_id = bundle_section.get("bundle_id")
        if not bundle_id:
            bundle_id = manifest.get("package_id")  # fallback for old format

    return {
        "validator_version": VALIDATOR_VERSION,
        "bundle_id": bundle_id,
        "validated_at": datetime.now(timezone.utc).isoformat(),
        "status": "passed" if len(errors) == 0 else "failed",
        "checks": checks,
        "errors": [{"check_id": e["check_id"], "description": e["description"],
                     "detail": e.get("detail", "")} for e in errors],
        "warnings": [{"check_id": w["check_id"], "description": w["description"],
                       "detail": w.get("detail", "")} for w in warnings],
    }


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def load_yaml(path: Path):
    if not path.exists():
        return None
    with open(path) as f:
        return yaml.safe_load(f)


def check(check_id: str, description: str, result: str, detail: str = "") -> dict:
    entry = {"check_id": check_id, "description": description, "result": result}
    if detail:
        entry["detail"] = detail
    return entry


def pass_(cid, desc, detail=""):
    return check(cid, desc, "pass", detail)


def fail_(cid, desc, detail=""):
    return check(cid, desc, "fail", detail)


def warn_(cid, desc, detail=""):
    return check(cid, desc, "warn", detail)


# ---------------------------------------------------------------------------
# L1: Structure checks
# ---------------------------------------------------------------------------

def check_structure(bundle_dir: Path) -> list:
    results = []

    # manifest.yaml must exist
    manifest_path = bundle_dir / "manifest.yaml"
    if manifest_path.exists():
        results.append(pass_("L1-01", "manifest.yaml exists"))
    else:
        results.append(fail_("L1-01", "manifest.yaml exists", "manifest.yaml not found"))
        return results  # can't continue without manifest

    # room/ directory
    room_dir = bundle_dir / "room"
    if room_dir.is_dir() and list(room_dir.glob("*.yaml")):
        results.append(pass_("L1-02", "room/ directory has YAML files"))
    else:
        results.append(fail_("L1-02", "room/ directory has YAML files", "room/ missing or empty"))

    # At least one of cells/nodes/workflows should exist
    for subdir in ["cells", "nodes", "workflows"]:
        p = bundle_dir / subdir
        if p.is_dir() and list(p.glob("*.yaml")):
            results.append(pass_(f"L1-03-{subdir}", f"{subdir}/ directory has YAML files"))
        else:
            results.append(warn_(f"L1-03-{subdir}", f"{subdir}/ directory has YAML files", f"{subdir}/ missing or empty"))

    # skills/ is optional
    skills_dir = bundle_dir / "skills"
    if skills_dir.is_dir() and list(skills_dir.glob("*.yaml")):
        results.append(pass_("L1-04", "skills/ directory present (optional)"))

    # manifest lists files that exist on disk
    manifest = load_yaml(manifest_path)
    if manifest and "assets" in manifest:
        asset_section = manifest["assets"]
        for asset_type, file_list in asset_section.items():
            if not isinstance(file_list, list):
                continue
            for filepath in file_list:
                full = bundle_dir / filepath
                if full.exists():
                    results.append(pass_(f"L1-05-{Path(filepath).stem}", f"manifest asset file exists: {filepath}"))
                else:
                    results.append(fail_(f"L1-05-{Path(filepath).stem}", f"manifest asset file exists: {filepath}", "file not found on disk"))
    elif manifest:
        # Old manifest format — check artifacts instead
        artifacts = manifest.get("artifacts", {})
        for asset_type, file_list in artifacts.items():
            if not isinstance(file_list, list):
                continue
            for filepath in file_list:
                full = bundle_dir / filepath
                if full.exists():
                    results.append(pass_(f"L1-05-{Path(filepath).stem}", f"manifest asset file exists: {filepath}"))
                else:
                    results.append(fail_(f"L1-05-{Path(filepath).stem}", f"manifest asset file exists: {filepath}", "file not found on disk"))

    return results


# ---------------------------------------------------------------------------
# L2: Manifest schema checks
# ---------------------------------------------------------------------------

REQUIRED_MANIFEST_SECTIONS = [
    ("bundle", ["bundle_key", "bundle_version", "bundle_id"]),
    ("provenance", ["compiler_version", "build_id"]),
    ("assets", []),  # just needs to exist as a dict
    ("compatibility", []),
]


def check_manifest(manifest) -> list:
    results = []

    if manifest is None:
        results.append(fail_("L2-01", "manifest is loadable YAML", "manifest.yaml missing or unparseable"))
        return results
    results.append(pass_("L2-01", "manifest is loadable YAML"))

    if not isinstance(manifest, dict):
        results.append(fail_("L2-02", "manifest is a YAML mapping", f"got {type(manifest).__name__}"))
        return results

    # Check new-format sections
    for section, required_fields in REQUIRED_MANIFEST_SECTIONS:
        if section in manifest:
            results.append(pass_(f"L2-10-{section}", f"manifest has '{section}' section"))
            if isinstance(manifest[section], dict):
                for field in required_fields:
                    if field in manifest[section] and manifest[section][field]:
                        results.append(pass_(f"L2-11-{section}-{field}", f"manifest.{section}.{field} present"))
                    else:
                        results.append(fail_(f"L2-11-{section}-{field}", f"manifest.{section}.{field} present", "missing or empty"))
        else:
            # Check if this is old format
            if section == "bundle" and "package_id" in manifest:
                results.append(warn_(f"L2-10-{section}", f"manifest has '{section}' section",
                                     "old manifest format detected (has package_id instead of bundle.*). "
                                     "Upgrade to ROOM-BUNDLE-SPEC v0.1 format."))
            elif section == "provenance" and "generated_from" in manifest:
                results.append(warn_(f"L2-10-{section}", f"manifest has '{section}' section",
                                     "old provenance format (generated_from). Upgrade to provenance.*."))
            elif section == "assets" and "artifacts" in manifest:
                results.append(warn_(f"L2-10-{section}", f"manifest has '{section}' section",
                                     "old assets format (artifacts). Upgrade to assets.*."))
            else:
                results.append(fail_(f"L2-10-{section}", f"manifest has '{section}' section", "section missing"))

    # publish section (recommended but not required for draft bundles)
    if "publish" in manifest:
        pub = manifest["publish"]
        if isinstance(pub, dict):
            for field in ["publish_profile", "registration_order"]:
                if field in pub:
                    results.append(pass_(f"L2-20-{field}", f"manifest.publish.{field} present"))
                else:
                    results.append(warn_(f"L2-20-{field}", f"manifest.publish.{field} present", "recommended field missing"))
    else:
        results.append(warn_("L2-20-publish", "manifest has 'publish' section", "recommended section missing"))

    return results


# ---------------------------------------------------------------------------
# L3: Asset field checks
# ---------------------------------------------------------------------------

def load_all_assets(bundle_dir: Path, manifest) -> dict:
    """Load all asset YAML files into a dict keyed by type."""
    assets = {"skills": [], "cells": [], "nodes": [], "workflows": [], "rooms": []}

    for subdir, key in [("skills", "skills"), ("cells", "cells"), ("nodes", "nodes"),
                         ("workflows", "workflows"), ("room", "rooms")]:
        d = bundle_dir / subdir
        if not d.is_dir():
            continue
        for f in sorted(d.glob("*.yaml")):
            data = load_yaml(f)
            if data and isinstance(data, dict):
                data["_source_file"] = str(f.relative_to(bundle_dir))
                assets[key].append(data)

    return assets


CELL_REQUIRED = ["cell_spec_id", "cell_key", "version", "goal"]
NODE_REQUIRED = ["node_template_id", "node_key", "version", "name", "node_type", "main_cell_id"]
WORKFLOW_REQUIRED = ["workflow_template_id", "workflow_key", "version", "name", "steps"]
ROOM_REQUIRED = ["room_definition_id", "room_key", "version", "accepted_task_types",
                 "workflow_paths", "capability_bindings"]
SKILL_REQUIRED = ["skill_spec_id", "skill_key", "version", "name"]
VALID_NODE_TYPES = {"production", "validation", "alignment"}


def check_asset_fields(assets: dict) -> list:
    results = []

    for skill in assets["skills"]:
        sid = skill.get("skill_spec_id", "?")
        for field in SKILL_REQUIRED:
            if field in skill and skill[field] not in (None, "", []):
                results.append(pass_(f"L3-skill-{sid}-{field}", f"skill {sid} has {field}"))
            else:
                results.append(fail_(f"L3-skill-{sid}-{field}", f"skill {sid} has {field}", "missing or empty"))
        v = skill.get("version")
        if isinstance(v, int) and v >= 1:
            results.append(pass_(f"L3-skill-{sid}-version-int", f"skill {sid} version is integer >= 1"))
        else:
            results.append(fail_(f"L3-skill-{sid}-version-int", f"skill {sid} version is integer >= 1", f"got {v!r}"))

    for cell in assets["cells"]:
        cid = cell.get("cell_spec_id", "?")
        for field in CELL_REQUIRED:
            if field in cell and cell[field] not in (None, "", []):
                results.append(pass_(f"L3-cell-{cid}-{field}", f"cell {cid} has {field}"))
            else:
                results.append(fail_(f"L3-cell-{cid}-{field}", f"cell {cid} has {field}", "missing or empty"))
        v = cell.get("version")
        if isinstance(v, int) and v >= 1:
            results.append(pass_(f"L3-cell-{cid}-version-int", f"cell {cid} version is integer >= 1"))
        else:
            results.append(fail_(f"L3-cell-{cid}-version-int", f"cell {cid} version is integer >= 1", f"got {v!r}"))

    for node in assets["nodes"]:
        nid = node.get("node_template_id", "?")
        for field in NODE_REQUIRED:
            if field in node and node[field] not in (None, "", []):
                results.append(pass_(f"L3-node-{nid}-{field}", f"node {nid} has {field}"))
            else:
                results.append(fail_(f"L3-node-{nid}-{field}", f"node {nid} has {field}", "missing or empty"))
        v = node.get("version")
        if isinstance(v, int) and v >= 1:
            results.append(pass_(f"L3-node-{nid}-version-int", f"node {nid} version is integer >= 1"))
        else:
            results.append(fail_(f"L3-node-{nid}-version-int", f"node {nid} version is integer >= 1", f"got {v!r}"))
        nt = node.get("node_type")
        if nt in VALID_NODE_TYPES:
            results.append(pass_(f"L3-node-{nid}-node-type-enum", f"node {nid} node_type is valid"))
        else:
            results.append(fail_(f"L3-node-{nid}-node-type-enum", f"node {nid} node_type is valid",
                                 f"got {nt!r}, expected one of {VALID_NODE_TYPES}"))

    for wf in assets["workflows"]:
        wid = wf.get("workflow_template_id", "?")
        for field in WORKFLOW_REQUIRED:
            if field in wf and wf[field] not in (None, "", []):
                results.append(pass_(f"L3-wf-{wid}-{field}", f"workflow {wid} has {field}"))
            else:
                results.append(fail_(f"L3-wf-{wid}-{field}", f"workflow {wid} has {field}", "missing or empty"))
        v = wf.get("version")
        if isinstance(v, int) and v >= 1:
            results.append(pass_(f"L3-wf-{wid}-version-int", f"workflow {wid} version is integer >= 1"))
        else:
            results.append(fail_(f"L3-wf-{wid}-version-int", f"workflow {wid} version is integer >= 1", f"got {v!r}"))
        # Workflow step structure
        steps = wf.get("steps", [])
        if isinstance(steps, list) and len(steps) > 0:
            results.extend(check_workflow_steps(wid, steps))

    for room in assets["rooms"]:
        rid = room.get("room_definition_id", "?")
        for field in ROOM_REQUIRED:
            if field in room and room[field] not in (None, "", []):
                results.append(pass_(f"L3-room-{rid}-{field}", f"room {rid} has {field}"))
            else:
                results.append(fail_(f"L3-room-{rid}-{field}", f"room {rid} has {field}", "missing or empty"))
        v = room.get("version")
        if isinstance(v, int) and v >= 1:
            results.append(pass_(f"L3-room-{rid}-version-int", f"room {rid} version is integer >= 1"))
        else:
            results.append(fail_(f"L3-room-{rid}-version-int", f"room {rid} version is integer >= 1", f"got {v!r}"))

    if not assets["rooms"]:
        results.append(fail_("L3-room-exists", "bundle contains at least one room definition", "no room definition found"))

    return results


def check_workflow_steps(wid: str, steps: list) -> list:
    """Validate workflow step structure: sequential positions, exactly 1 is_final at max position."""
    results = []
    positions = []
    finals = []

    for step in steps:
        pos = step.get("position")
        if pos is not None:
            positions.append(pos)
        if step.get("is_final"):
            finals.append(pos)

    # Exactly one is_final
    if len(finals) == 1:
        results.append(pass_(f"L3-wf-{wid}-one-final", f"workflow {wid} has exactly 1 is_final step"))
    else:
        results.append(fail_(f"L3-wf-{wid}-one-final", f"workflow {wid} has exactly 1 is_final step",
                             f"found {len(finals)} is_final steps"))

    # is_final at max position
    if finals and positions:
        if finals[0] == max(positions):
            results.append(pass_(f"L3-wf-{wid}-final-at-max", f"workflow {wid} is_final at highest position"))
        else:
            results.append(fail_(f"L3-wf-{wid}-final-at-max", f"workflow {wid} is_final at highest position",
                                 f"is_final at position {finals[0]}, max is {max(positions)}"))

    # Sequential positions
    if positions:
        sorted_pos = sorted(positions)
        sequential = all(sorted_pos[i] == sorted_pos[i - 1] + 1 for i in range(1, len(sorted_pos)))
        if sequential:
            results.append(pass_(f"L3-wf-{wid}-sequential", f"workflow {wid} positions are sequential"))
        else:
            results.append(fail_(f"L3-wf-{wid}-sequential", f"workflow {wid} positions are sequential",
                                 f"positions: {sorted_pos}"))

    return results


# ---------------------------------------------------------------------------
# L4: Reference integrity
# ---------------------------------------------------------------------------

def check_references(assets: dict) -> list:
    results = []

    skill_ids = {s["skill_spec_id"] for s in assets["skills"] if "skill_spec_id" in s}
    cell_ids = {c["cell_spec_id"] for c in assets["cells"] if "cell_spec_id" in c}
    node_ids = {n["node_template_id"] for n in assets["nodes"] if "node_template_id" in n}
    wf_ids = {w["workflow_template_id"] for w in assets["workflows"] if "workflow_template_id" in w}

    # Cells → Skills (skill_refs)
    for cell in assets["cells"]:
        cid = cell.get("cell_spec_id", "?")
        refs = cell.get("skill_refs", [])
        if not refs:
            results.append(pass_(f"L4-cell-{cid}-skill-refs", f"cell {cid} skill_refs (empty, no dependencies)"))
            continue
        for ref in refs:
            if ref in skill_ids:
                results.append(pass_(f"L4-cell-{cid}-skill-{ref}", f"cell {cid} references skill {ref}"))
            else:
                results.append(fail_(f"L4-cell-{cid}-skill-{ref}", f"cell {cid} references skill {ref}",
                                     "skill not found in bundle"))

    # Nodes → Cells (main_cell_id, fallback_cell_id)
    for node in assets["nodes"]:
        nid = node.get("node_template_id", "?")
        main = node.get("main_cell_id")
        if main:
            if main in cell_ids:
                results.append(pass_(f"L4-node-{nid}-main-cell", f"node {nid} main_cell_id {main} exists"))
            else:
                results.append(fail_(f"L4-node-{nid}-main-cell", f"node {nid} main_cell_id {main} exists",
                                     "cell not found in bundle"))
        fallback = node.get("fallback_cell_id")
        if fallback:
            if fallback in cell_ids:
                results.append(pass_(f"L4-node-{nid}-fallback-cell", f"node {nid} fallback_cell_id {fallback} exists"))
            else:
                results.append(fail_(f"L4-node-{nid}-fallback-cell", f"node {nid} fallback_cell_id {fallback} exists",
                                     "cell not found in bundle"))

    # Workflows → Nodes (steps[].node_template_id)
    for wf in assets["workflows"]:
        wid = wf.get("workflow_template_id", "?")
        for step in wf.get("steps", []):
            ntid = step.get("node_template_id")
            if ntid:
                if ntid in node_ids:
                    results.append(pass_(f"L4-wf-{wid}-node-{ntid}", f"workflow {wid} step references node {ntid}"))
                else:
                    results.append(fail_(f"L4-wf-{wid}-node-{ntid}", f"workflow {wid} step references node {ntid}",
                                         "node not found in bundle"))

    # Room → Workflows (workflow_paths)
    for room in assets["rooms"]:
        rid = room.get("room_definition_id", "?")
        paths = room.get("workflow_paths", [])
        if isinstance(paths, list):
            for path in paths:
                wtid = path.get("workflow_template_id") if isinstance(path, dict) else None
                if wtid:
                    if wtid in wf_ids:
                        results.append(pass_(f"L4-room-{rid}-wf-{wtid}", f"room {rid} references workflow {wtid}"))
                    else:
                        results.append(fail_(f"L4-room-{rid}-wf-{wtid}", f"room {rid} references workflow {wtid}",
                                             "workflow not found in bundle"))

    # Room → Cells (capability_bindings)
    for room in assets["rooms"]:
        rid = room.get("room_definition_id", "?")
        bindings = room.get("capability_bindings", {})
        if isinstance(bindings, dict):
            cells_section = bindings.get("cells", {})
            if isinstance(cells_section, dict):
                for binding_key, binding in cells_section.items():
                    if isinstance(binding, dict):
                        # binding_key is the cell_spec_id reference
                        if binding_key in cell_ids:
                            results.append(pass_(f"L4-room-{rid}-cap-{binding_key}",
                                                 f"room {rid} capability binding {binding_key} exists"))
                        else:
                            results.append(warn_(f"L4-room-{rid}-cap-{binding_key}",
                                                 f"room {rid} capability binding {binding_key} exists",
                                                 "cell not found in bundle (may be external)"))

    return results


# ---------------------------------------------------------------------------
# L5: Supersedes checks
# ---------------------------------------------------------------------------

def check_supersedes(assets: dict) -> list:
    results = []

    all_ids = set()
    for asset_type in assets.values():
        for a in asset_type:
            for key in ["skill_spec_id", "cell_spec_id", "node_template_id",
                        "workflow_template_id", "room_definition_id"]:
                if key in a:
                    all_ids.add(a[key])

    for asset_type_name, asset_list in assets.items():
        for a in asset_list:
            sid = a.get("supersedes_id")
            asset_id = (a.get("skill_spec_id") or a.get("cell_spec_id") or
                       a.get("node_template_id") or a.get("workflow_template_id") or
                       a.get("room_definition_id") or "?")
            if sid and sid is not None:
                if sid in all_ids:
                    results.append(pass_(f"L5-{asset_id}-supersedes",
                                         f"{asset_id} supersedes_id {sid} found in bundle"))
                else:
                    results.append(warn_(f"L5-{asset_id}-supersedes",
                                         f"{asset_id} supersedes_id {sid} found in bundle",
                                         "referenced asset not in bundle (may exist in registry)"))

    return results


# ---------------------------------------------------------------------------
# L6: Registration order feasibility
# ---------------------------------------------------------------------------

def check_registration_order(assets: dict) -> list:
    """Verify assets can be registered in skills→cells→nodes→workflows→room order."""
    results = []

    skill_ids = {s["skill_spec_id"] for s in assets["skills"] if "skill_spec_id" in s}
    cell_ids = {c["cell_spec_id"] for c in assets["cells"] if "cell_spec_id" in c}
    node_ids = {n["node_template_id"] for n in assets["nodes"] if "node_template_id" in n}

    # Check cells only reference skills in bundle (or empty)
    unresolved_skills = set()
    for cell in assets["cells"]:
        for ref in cell.get("skill_refs", []):
            if ref not in skill_ids:
                unresolved_skills.add(ref)

    if unresolved_skills:
        results.append(warn_("L6-01", "all cell skill_refs resolvable before cell registration",
                             f"unresolved skill refs: {sorted(unresolved_skills)}. "
                             "These must exist in registry before publish."))
    else:
        results.append(pass_("L6-01", "all cell skill_refs resolvable before cell registration"))

    # Check nodes only reference cells in bundle
    unresolved_cells = set()
    for node in assets["nodes"]:
        main = node.get("main_cell_id")
        if main and main not in cell_ids:
            unresolved_cells.add(main)
        fb = node.get("fallback_cell_id")
        if fb and fb not in cell_ids:
            unresolved_cells.add(fb)

    if unresolved_cells:
        results.append(fail_("L6-02", "all node cell refs resolvable before node registration",
                             f"unresolved cell refs: {sorted(unresolved_cells)}"))
    else:
        results.append(pass_("L6-02", "all node cell refs resolvable before node registration"))

    # Check workflows only reference nodes in bundle
    unresolved_nodes = set()
    for wf in assets["workflows"]:
        for step in wf.get("steps", []):
            ntid = step.get("node_template_id")
            if ntid and ntid not in node_ids:
                unresolved_nodes.add(ntid)

    if unresolved_nodes:
        results.append(fail_("L6-03", "all workflow node refs resolvable before workflow registration",
                             f"unresolved node refs: {sorted(unresolved_nodes)}"))
    else:
        results.append(pass_("L6-03", "all workflow node refs resolvable before workflow registration"))

    return results


if __name__ == "__main__":
    main()
