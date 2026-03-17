#!/usr/bin/env python3
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from urllib import error, request

import yaml


ROOT = Path(__file__).resolve().parents[1]
DEFAULT_BUNDLE = ROOT / "build" / "seo_engine"


ENDPOINTS = {
    "skills": "/api/admin/register-skill",
    "cells": "/api/admin/register-cell",
    "nodes": "/api/admin/register-node-template",
    "workflows": "/api/admin/register-workflow",
    "room": "/api/admin/register-room",
}


def load_yaml(path: Path):
    with path.open("r", encoding="utf-8") as fh:
        return yaml.safe_load(fh)


def post_json(base_url: str, endpoint: str, payload: dict) -> tuple[int, dict | str]:
    body = json.dumps(payload).encode("utf-8")
    req = request.Request(
        base_url.rstrip("/") + endpoint,
        data=body,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with request.urlopen(req) as resp:
            raw = resp.read().decode("utf-8")
            try:
                return resp.status, json.loads(raw)
            except json.JSONDecodeError:
                return resp.status, raw
    except error.HTTPError as exc:
        raw = exc.read().decode("utf-8")
        try:
            return exc.code, json.loads(raw)
        except json.JSONDecodeError:
            return exc.code, raw


def artifact_paths(bundle_dir: Path, section: str, manifest: dict) -> list[Path]:
    return [bundle_dir / rel for rel in manifest.get("artifacts", {}).get(section, [])]


def register_group(
    *,
    base_url: str,
    section: str,
    files: list[Path],
    dry_run: bool,
    skip_existing: bool,
) -> tuple[int, int]:
    endpoint = ENDPOINTS[section]
    ok = 0
    skipped = 0

    for path in files:
        payload = load_yaml(path)
        label = f"{section}:{path.name}"
        if dry_run:
            print(f"[dry-run] POST {endpoint} <- {label}")
            ok += 1
            continue

        status, resp = post_json(base_url, endpoint, payload)
        if status in (200, 201):
            print(f"[ok]     {label} -> {status}")
            ok += 1
            continue

        if status == 409 and skip_existing:
            print(f"[skip]   {label} -> 409 already exists")
            skipped += 1
            continue

        print(f"[fail]   {label} -> {status} {resp}")
        raise SystemExit(1)

    return ok, skipped


def main() -> None:
    parser = argparse.ArgumentParser(description="Register compiled seo_engine draft bundle into Matrix Admin API")
    parser.add_argument("--base-url", default="http://127.0.0.1:8000", help="Matrix API base URL")
    parser.add_argument("--bundle", default=str(DEFAULT_BUNDLE), help="Path to compiled seo_engine bundle")
    parser.add_argument("--dry-run", action="store_true", help="Print operations without sending requests")
    parser.add_argument(
        "--no-skip-existing",
        action="store_true",
        help="Fail on 409 instead of skipping existing assets",
    )
    args = parser.parse_args()

    bundle_dir = Path(args.bundle)
    manifest_path = bundle_dir / "manifest.yaml"
    if not manifest_path.exists():
        raise SystemExit(f"manifest not found: {manifest_path}")

    manifest = load_yaml(manifest_path)
    skip_existing = not args.no_skip_existing

    order = ["skills", "cells", "nodes", "workflows", "room"]
    total_ok = 0
    total_skipped = 0

    print(f"bundle: {bundle_dir}")
    print(f"base_url: {args.base_url}")
    print(f"dry_run: {args.dry_run}")
    print(f"skip_existing: {skip_existing}")
    print("---")

    for section in order:
        files = artifact_paths(bundle_dir, section, manifest)
        if not files:
            continue
        ok, skipped = register_group(
            base_url=args.base_url,
            section=section,
            files=files,
            dry_run=args.dry_run,
            skip_existing=skip_existing,
        )
        total_ok += ok
        total_skipped += skipped

    print("---")
    print(f"done: ok={total_ok} skipped={total_skipped}")


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(130)
