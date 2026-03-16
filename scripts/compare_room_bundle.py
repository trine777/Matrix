#!/usr/bin/env python3
"""Bundle-to-bundle replay/reject comparator.

Compares two directory-style RoomBundles and classifies each asset as:
- replay:   same asset_id + same content (idempotent re-publish)
- reject:   same asset_id + different content (must not overwrite)
- upgrade:  new asset_id with supersedes_id pointing to base bundle asset
- new:      asset_id only in target, no supersedes link to base
- removed:  asset_id only in base, not in target

Phase 1 per DEVELOPMENT-EXECUTION §9.3: bundle-to-bundle comparison.
No registry access required.

Usage:
    python3 scripts/compare_room_bundle.py <base_bundle_dir> <target_bundle_dir>

Output:
    comparison-result.yaml written to target bundle's validation/ directory.

Exit codes:
    0 = no rejects found
    1 = one or more rejects found
    2 = usage error
"""

import sys
import json
import hashlib
import yaml
from pathlib import Path
from datetime import datetime, timezone


def main():
    if len(sys.argv) != 3:
        print("Usage: compare_room_bundle.py <base_bundle_dir> <target_bundle_dir>", file=sys.stderr)
        sys.exit(2)

    base_dir = Path(sys.argv[1])
    target_dir = Path(sys.argv[2])

    for d, label in [(base_dir, "base"), (target_dir, "target")]:
        if not d.is_dir():
            print(f"Error: {label} bundle {d} is not a directory", file=sys.stderr)
            sys.exit(2)

    result = compare_bundles(base_dir, target_dir)

    validation_dir = target_dir / "validation"
    validation_dir.mkdir(exist_ok=True)
    output_path = validation_dir / "comparison-result.yaml"

    with open(output_path, "w") as f:
        yaml.dump(result, f, default_flow_style=False, allow_unicode=True, sort_keys=False)

    summary = result["summary"]
    print(f"Comparison: {summary['total']} assets examined")
    print(f"  replay:  {summary['replay']}")
    print(f"  reject:  {summary['reject']}")
    print(f"  upgrade: {summary['upgrade']}")
    print(f"  new:     {summary['new']}")
    print(f"  removed: {summary['removed']}")
    print(f"Result: {'CLEAN' if summary['reject'] == 0 else 'HAS REJECTS'}")
    print(f"Report: {output_path}")

    sys.exit(0 if summary["reject"] == 0 else 1)


# ---------------------------------------------------------------------------
# Core comparison
# ---------------------------------------------------------------------------

# Fields to strip before hashing — build-time metadata, not asset content.
STRIP_FIELDS = {"_source_file", "compile_role", "compile_mode"}

# Fields in provenance/plan that contain absolute paths or build-specific data.
PLAN_STRIP_FIELDS = {"source_dir", "source_file", "source_family"}


def canonical_hash(asset: dict) -> str:
    """Produce a deterministic content hash for an asset, ignoring build metadata."""
    cleaned = strip_metadata(asset)
    canonical = json.dumps(cleaned, sort_keys=True, ensure_ascii=False, default=str)
    return hashlib.sha256(canonical.encode("utf-8")).hexdigest()


def strip_metadata(obj):
    """Recursively strip build-time metadata fields."""
    if isinstance(obj, dict):
        result = {}
        for k, v in obj.items():
            if k in STRIP_FIELDS:
                continue
            if k == "plan" and isinstance(v, dict):
                # Strip build-specific fields from plan
                result[k] = {pk: pv for pk, pv in v.items() if pk not in PLAN_STRIP_FIELDS}
            elif k == "quality_checks" and isinstance(v, list):
                # Strip absolute paths from quality checks
                result[k] = [strip_quality_check(qc) for qc in v]
            else:
                result[k] = strip_metadata(v)
        return result
    if isinstance(obj, list):
        return [strip_metadata(item) for item in obj]
    return obj


def strip_quality_check(qc):
    """Strip absolute path from quality check entries."""
    if isinstance(qc, dict):
        return {k: v for k, v in qc.items() if k != "source_file"}
    return qc


def get_asset_id(asset: dict) -> str:
    """Extract the primary ID from an asset."""
    for key in ["skill_spec_id", "cell_spec_id", "node_template_id",
                "workflow_template_id", "room_definition_id"]:
        if key in asset:
            return asset[key]
    return "unknown"


def get_asset_type(asset: dict) -> str:
    """Determine asset type from its ID field."""
    for key, atype in [("skill_spec_id", "skill"), ("cell_spec_id", "cell"),
                       ("node_template_id", "node"), ("workflow_template_id", "workflow"),
                       ("room_definition_id", "room")]:
        if key in asset:
            return atype
    return "unknown"


def load_all_assets(bundle_dir: Path) -> dict:
    """Load all assets from a bundle, keyed by asset_id."""
    assets = {}
    for subdir in ["skills", "cells", "nodes", "workflows", "room"]:
        d = bundle_dir / subdir
        if not d.is_dir():
            continue
        for f in sorted(d.glob("*.yaml")):
            data = load_yaml(f)
            if data and isinstance(data, dict):
                data["_source_file"] = str(f.relative_to(bundle_dir))
                aid = get_asset_id(data)
                assets[aid] = data
    return assets


def load_yaml(path: Path):
    if not path.exists():
        return None
    with open(path) as f:
        return yaml.safe_load(f)


def compare_bundles(base_dir: Path, target_dir: Path) -> dict:
    base_assets = load_all_assets(base_dir)
    target_assets = load_all_assets(target_dir)

    base_ids = set(base_assets.keys())
    target_ids = set(target_assets.keys())

    comparisons = []

    # Assets in both bundles
    for aid in sorted(base_ids & target_ids):
        base_hash = canonical_hash(base_assets[aid])
        target_hash = canonical_hash(target_assets[aid])
        asset_type = get_asset_type(target_assets[aid])

        if base_hash == target_hash:
            comparisons.append({
                "asset_id": aid,
                "asset_type": asset_type,
                "action": "replay",
                "detail": "same content",
                "base_hash": base_hash[:16],
                "target_hash": target_hash[:16],
            })
        else:
            comparisons.append({
                "asset_id": aid,
                "asset_type": asset_type,
                "action": "reject",
                "detail": "same id but different content — must use new id with supersedes_id",
                "base_hash": base_hash[:16],
                "target_hash": target_hash[:16],
            })

    # Assets only in target
    for aid in sorted(target_ids - base_ids):
        asset = target_assets[aid]
        asset_type = get_asset_type(asset)
        supersedes = asset.get("supersedes_id")

        if supersedes and supersedes in base_ids:
            comparisons.append({
                "asset_id": aid,
                "asset_type": asset_type,
                "action": "upgrade",
                "detail": f"new id, supersedes {supersedes} from base bundle",
                "supersedes_id": supersedes,
            })
        else:
            comparisons.append({
                "asset_id": aid,
                "asset_type": asset_type,
                "action": "new",
                "detail": "asset only in target bundle" + (
                    f" (supersedes_id={supersedes} not in base)" if supersedes else ""),
            })

    # Assets only in base
    for aid in sorted(base_ids - target_ids):
        asset_type = get_asset_type(base_assets[aid])
        comparisons.append({
            "asset_id": aid,
            "asset_type": asset_type,
            "action": "removed",
            "detail": "asset in base but not in target",
        })

    counts = {}
    for c in comparisons:
        action = c["action"]
        counts[action] = counts.get(action, 0) + 1

    return {
        "base_bundle": str(base_dir),
        "target_bundle": str(target_dir),
        "compared_at": datetime.now(timezone.utc).isoformat(),
        "summary": {
            "total": len(comparisons),
            "replay": counts.get("replay", 0),
            "reject": counts.get("reject", 0),
            "upgrade": counts.get("upgrade", 0),
            "new": counts.get("new", 0),
            "removed": counts.get("removed", 0),
        },
        "comparisons": comparisons,
    }


if __name__ == "__main__":
    main()
