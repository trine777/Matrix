#!/usr/bin/env python3
"""Test harness for compare_room_bundle.py — covers all 5 judgment cases.

Creates temporary fixture bundles and verifies each action type:
  1. replay:   same id + same content
  2. reject:   same id + different content
  3. upgrade:  new id with supersedes_id pointing to base
  4. new:      id only in target, no supersedes link
  5. removed:  id only in base

Usage:
    python3 scripts/test_compare_bundle.py
"""

import sys
import os
import shutil
import tempfile
import yaml
from pathlib import Path

# Ensure scripts/ is importable
sys.path.insert(0, str(Path(__file__).parent))
from compare_room_bundle import compare_bundles, canonical_hash


def write_yaml(path: Path, data: dict):
    path.parent.mkdir(parents=True, exist_ok=True)
    with open(path, "w") as f:
        yaml.dump(data, f, default_flow_style=False, allow_unicode=True, sort_keys=False)


def make_base_bundle(d: Path):
    """Create a minimal base bundle with 3 cells."""
    write_yaml(d / "manifest.yaml", {
        "bundle": {"bundle_key": "test", "bundle_version": "0.1.0", "bundle_id": "test-0.1.0"},
        "assets": {"cells": ["cells/cell-a.yaml", "cells/cell-b.yaml", "cells/cell-c.yaml"]},
    })
    write_yaml(d / "cells" / "cell-a.yaml", {
        "cell_spec_id": "cell-a-v1", "cell_key": "cell-a", "version": 1,
        "goal": "do A", "skill_refs": [],
    })
    write_yaml(d / "cells" / "cell-b.yaml", {
        "cell_spec_id": "cell-b-v1", "cell_key": "cell-b", "version": 1,
        "goal": "do B", "skill_refs": [],
    })
    write_yaml(d / "cells" / "cell-c.yaml", {
        "cell_spec_id": "cell-c-v1", "cell_key": "cell-c", "version": 1,
        "goal": "do C", "skill_refs": [],
    })


def make_target_bundle(d: Path):
    """Create a target bundle that exercises all 5 comparison cases against base.

    cell-a-v1:  unchanged           → replay
    cell-b-v1:  content modified    → reject
    cell-c-v1:  absent              → (base only → removed)
    cell-b-v2:  new id, supersedes cell-b-v1 → upgrade
    cell-d-v1:  brand new           → new
    """
    write_yaml(d / "manifest.yaml", {
        "bundle": {"bundle_key": "test", "bundle_version": "0.2.0", "bundle_id": "test-0.2.0"},
        "assets": {"cells": [
            "cells/cell-a.yaml", "cells/cell-b-old.yaml",
            "cells/cell-b-v2.yaml", "cells/cell-d.yaml",
        ]},
    })
    # replay: identical to base
    write_yaml(d / "cells" / "cell-a.yaml", {
        "cell_spec_id": "cell-a-v1", "cell_key": "cell-a", "version": 1,
        "goal": "do A", "skill_refs": [],
    })
    # reject: same id, different content
    write_yaml(d / "cells" / "cell-b-old.yaml", {
        "cell_spec_id": "cell-b-v1", "cell_key": "cell-b", "version": 1,
        "goal": "do B MODIFIED", "skill_refs": [],
    })
    # upgrade: new id with supersedes
    write_yaml(d / "cells" / "cell-b-v2.yaml", {
        "cell_spec_id": "cell-b-v2", "cell_key": "cell-b", "version": 2,
        "goal": "do B better", "skill_refs": [], "supersedes_id": "cell-b-v1",
    })
    # new: no supersedes link to base
    write_yaml(d / "cells" / "cell-d.yaml", {
        "cell_spec_id": "cell-d-v1", "cell_key": "cell-d", "version": 1,
        "goal": "do D", "skill_refs": [],
    })
    # cell-c-v1 intentionally absent → removed


def test_all_five_cases():
    tmpdir = Path(tempfile.mkdtemp(prefix="compare_test_"))
    base = tmpdir / "base"
    target = tmpdir / "target"

    try:
        make_base_bundle(base)
        make_target_bundle(target)

        result = compare_bundles(base, target)
        comparisons = {c["asset_id"]: c for c in result["comparisons"]}

        failures = []

        # 1. replay
        c = comparisons.get("cell-a-v1")
        if not c or c["action"] != "replay":
            failures.append(f"FAIL: cell-a-v1 expected replay, got {c}")

        # 2. reject
        c = comparisons.get("cell-b-v1")
        if not c or c["action"] != "reject":
            failures.append(f"FAIL: cell-b-v1 expected reject, got {c}")

        # 3. upgrade
        c = comparisons.get("cell-b-v2")
        if not c or c["action"] != "upgrade":
            failures.append(f"FAIL: cell-b-v2 expected upgrade, got {c}")

        # 4. new
        c = comparisons.get("cell-d-v1")
        if not c or c["action"] != "new":
            failures.append(f"FAIL: cell-d-v1 expected new, got {c}")

        # 5. removed
        c = comparisons.get("cell-c-v1")
        if not c or c["action"] != "removed":
            failures.append(f"FAIL: cell-c-v1 expected removed, got {c}")

        # Summary counts
        s = result["summary"]
        if s["replay"] != 1:
            failures.append(f"FAIL: expected 1 replay, got {s['replay']}")
        if s["reject"] != 1:
            failures.append(f"FAIL: expected 1 reject, got {s['reject']}")
        if s["upgrade"] != 1:
            failures.append(f"FAIL: expected 1 upgrade, got {s['upgrade']}")
        if s["new"] != 1:
            failures.append(f"FAIL: expected 1 new, got {s['new']}")
        if s["removed"] != 1:
            failures.append(f"FAIL: expected 1 removed, got {s['removed']}")

        if failures:
            print("FAILURES:")
            for f in failures:
                print(f"  {f}")
            return False

        print(f"All 5 cases passed: {s}")
        return True

    finally:
        shutil.rmtree(tmpdir)


if __name__ == "__main__":
    ok = test_all_five_cases()
    sys.exit(0 if ok else 1)
