#!/usr/bin/env python3
"""Task Intake Core — platform-layer mechanism for standardized task creation.

Reads a Task Template, validates request fields, resolves context from Material
Registry, assembles payload, shows preview, and submits via Admin API.

Usage:
    python scripts/task_intake.py --type seo_content --topic "..." [--server URL]
    python scripts/task_intake.py --type seo_content --request request.yaml [--attach file.md]
"""

import argparse
import hashlib
import json
import os
import sys
import uuid
from datetime import datetime, timezone
from pathlib import Path

import yaml

# ---------------------------------------------------------------------------
# Constants
# ---------------------------------------------------------------------------

PROJECT_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_SERVER = os.environ.get("MATRIX_SERVER", "http://localhost:8000")
PAYLOAD_STANDARD_VERSION = "v1"

# ---------------------------------------------------------------------------
# Template loader
# ---------------------------------------------------------------------------


def load_template(task_type: str) -> dict:
    """Load task template by task_type from sources/."""
    pattern = PROJECT_ROOT / "sources" / "**" / "task_templates" / f"{task_type}.yaml"
    import glob as g

    matches = g.glob(str(pattern), recursive=True)
    if not matches:
        raise SystemExit(f"ERROR: no template found for task_type={task_type}")
    with open(matches[0]) as f:
        tpl = yaml.safe_load(f)
    tpl["_path"] = matches[0]
    return tpl


# ---------------------------------------------------------------------------
# Request validation
# ---------------------------------------------------------------------------


def validate_request(schema: dict, user_input: dict) -> dict:
    """Validate user input against request_schema. Fill defaults. Coerce types."""
    result = {}
    errors = []
    for field_name, field_def in schema.items():
        value = user_input.get(field_name)
        required = field_def.get("required", False)
        default = field_def.get("default")
        field_type = field_def.get("type", "string")

        if value is None or value == "":
            if required:
                errors.append(field_name)
            elif default is not None:
                result[field_name] = default
        else:
            result[field_name] = _coerce_type(field_name, value, field_type)

    if errors:
        raise SystemExit(
            f"ERROR: required fields missing: {', '.join(errors)}"
        )
    return result


def _coerce_type(field_name: str, value, field_type: str):
    """Coerce a value to the declared schema type."""
    if field_type == "integer":
        if isinstance(value, int):
            return value
        try:
            return int(value)
        except (ValueError, TypeError):
            raise SystemExit(
                f"ERROR: field '{field_name}' must be integer, got: {value!r}"
            )
    if field_type == "string[]":
        if isinstance(value, list):
            return value
        if isinstance(value, str):
            return [s.strip() for s in value.split(",") if s.strip()]
        raise SystemExit(
            f"ERROR: field '{field_name}' must be string[], got: {type(value).__name__}"
        )
    # string or unknown: pass through
    return value


# ---------------------------------------------------------------------------
# Material Registry
# ---------------------------------------------------------------------------


def load_registry(task_type: str) -> dict:
    """Load material registry for the room that owns this task_type."""
    pattern = PROJECT_ROOT / "sources" / "**" / "materials" / "registry.yaml"
    import glob as g

    matches = g.glob(str(pattern), recursive=True)
    if not matches:
        return {}
    with open(matches[0]) as f:
        return yaml.safe_load(f) or {}


def resolve_context(requirements: dict, registry: dict) -> tuple[dict, dict]:
    """Resolve context_requirements via registry. Returns (system_context, provenance)."""
    system_context = {}
    provenance = {}

    for ctx_name, ctx_def in requirements.items():
        ref = ctx_def.get("ref", ctx_name)
        required = ctx_def.get("required", False)
        inject_mode = ctx_def.get("inject", "full")
        fields_whitelist = ctx_def.get("fields")

        reg_entry = registry.get(ref)
        if not reg_entry:
            if required:
                raise SystemExit(
                    f"ERROR: required context '{ref}' not found in registry"
                )
            print(f"  WARN: optional context '{ref}' not in registry, skipping")
            continue

        # Resolve source
        source_type = reg_entry.get("type", "file")
        source_path = reg_entry.get("path", "")
        full_path = PROJECT_ROOT / source_path

        if source_type == "file":
            if not full_path.exists():
                if required:
                    raise SystemExit(
                        f"ERROR: required context file not found: {full_path}"
                    )
                print(f"  WARN: optional context file not found: {full_path}, skipping")
                continue

            with open(full_path) as f:
                content = yaml.safe_load(f) or {}
            checksum = _file_checksum(full_path)
        else:
            if required:
                raise SystemExit(
                    f"ERROR: unsupported source type '{source_type}' for required context '{ref}'"
                )
            continue

        # Apply inject mode
        if inject_mode == "fields" and fields_whitelist:
            filtered = {k: v for k, v in content.items() if k in fields_whitelist}
            system_context[ctx_name] = filtered
            provenance[ctx_name] = {
                "source_type": source_type,
                "source_path": source_path,
                "checksum": checksum,
                "inject": "fields",
                "fields_used": list(filtered.keys()),
            }
        else:
            system_context[ctx_name] = content
            provenance[ctx_name] = {
                "source_type": source_type,
                "source_path": source_path,
                "checksum": checksum,
                "inject": "full",
            }

    return system_context, provenance


# ---------------------------------------------------------------------------
# Attachments
# ---------------------------------------------------------------------------

MAX_INLINE_BYTES = 50000


def load_attachments(paths: list[str], policy: dict) -> list[dict]:
    """Load attachment files into structured array."""
    if not policy.get("enabled", True):
        return []

    allowed = set(policy.get("allowed_types", []))
    max_bytes = policy.get("max_inline_bytes", MAX_INLINE_BYTES)
    result = []

    for p in paths:
        fp = Path(p)
        if not fp.exists():
            print(f"  WARN: attachment not found: {p}, skipping")
            continue

        ext = fp.suffix.lstrip(".")
        if allowed and ext not in allowed:
            print(f"  WARN: attachment type '.{ext}' not allowed, skipping {fp.name}")
            continue

        size = fp.stat().st_size
        checksum = _file_checksum(fp)
        content_type = _guess_content_type(ext)

        item = {
            "name": fp.name,
            "content_type": content_type,
            "size_bytes": size,
            "checksum": checksum,
        }

        if size <= max_bytes:
            with open(fp, "r", errors="replace") as f:
                item["content"] = f.read()
            item["truncated"] = False
        else:
            with open(fp, "r", errors="replace") as f:
                item["excerpt"] = f.read(2000)
            item["truncated"] = True
            print(f"  WARN: {fp.name} ({size} bytes) exceeds {max_bytes}, truncated")

        result.append(item)

    return result


# ---------------------------------------------------------------------------
# Room selector
# ---------------------------------------------------------------------------


def resolve_room(selector: dict, registry: dict) -> str:
    """Resolve room_selector to a room_definition_id via registry mapping.

    Phase 1: lookup from registry._room_mapping.
    Phase 2 (future): GET /api/admin/rooms?room_key=<value>&status=active
    """
    strategy = selector.get("strategy", "room_key")
    value = selector.get("value", "")

    if strategy == "room_key":
        room_mapping = registry.get("_room_mapping", {})
        resolved = room_mapping.get(value)
        if not resolved:
            raise SystemExit(
                f"ERROR: room_key '{value}' not found in registry._room_mapping"
            )
        return resolved

    raise SystemExit(f"ERROR: unsupported room_selector strategy: {strategy}")


# ---------------------------------------------------------------------------
# Flatten to room-native payload
# ---------------------------------------------------------------------------


def flatten_payload(internal: dict) -> dict:
    """Flatten 4-layer internal payload to room-native flat structure."""
    meta = internal["meta"]
    request = internal["request"]
    sys_ctx = internal.get("system_context", {})
    attachments = internal.get("attachments", [])

    flat = {
        "task_type": meta["task_type"],
        "topic": request.get("topic", ""),
        "target_site": request.get("target_site", ""),
        "locale": request.get("language", "zh-CN"),
        "intent_hint": "article",
    }

    # audience
    audience_str = request.get("target_audience")
    if audience_str:
        flat["audience"] = {"primary": audience_str}

    # source_context: merge project_context + extra request fields
    source_context = {}
    if "project_context" in sys_ctx:
        source_context["project_context"] = sys_ctx["project_context"]

    for key in ("tone", "word_count_target", "keywords", "extra_instructions"):
        if key in request and request[key]:
            source_context[key] = request[key]

    if attachments:
        source_context["attachments"] = attachments

    if source_context:
        flat["source_context"] = source_context

    # brand_constraints
    if "brand_constraints" in sys_ctx:
        flat["brand_constraints"] = sys_ctx["brand_constraints"]

    # _intake_meta (preserved for tracing, room won't validate)
    flat["_intake_meta"] = {
        "template_version": meta.get("template_version"),
        "payload_standard_version": meta.get("payload_standard_version"),
        "room_selector": meta.get("room_selector"),
        "provenance": meta.get("provenance"),
    }

    return flat


# ---------------------------------------------------------------------------
# Preview
# ---------------------------------------------------------------------------


def show_preview(internal: dict, resolved_room_id: str):
    """Display human-readable preview."""
    meta = internal["meta"]
    request = internal["request"]
    sys_ctx = internal.get("system_context", {})
    attachments = internal.get("attachments", [])
    selector = meta.get("room_selector", {})

    print()
    print("=" * 55)
    print(f"  Task Preview - {meta['task_type']} ({meta['template_version']})")
    print(f"  Room: {selector.get('value', '?')} -> {resolved_room_id}")
    print("=" * 55)

    print("\n  -- request --")
    for k, v in request.items():
        if isinstance(v, list) and not v:
            v = "(none)"
        print(f"  {k:20s} {v}")

    print("\n  -- system_context --")
    for ctx_name, ctx_val in sys_ctx.items():
        if isinstance(ctx_val, dict):
            n = len(ctx_val)
            inject = meta.get("provenance", {}).get("resolved_contexts", {}).get(
                ctx_name, {}
            ).get("inject", "full")
            print(f"  {ctx_name:20s} loaded ({n} fields, inject={inject})")
        else:
            print(f"  {ctx_name:20s} loaded")

    print("\n  -- attachments --")
    if not attachments:
        print("  (none)")
    else:
        for att in attachments:
            status = "inline" if not att.get("truncated") else "truncated"
            size_kb = att.get("size_bytes", 0) / 1024
            print(f"  {att['name']:20s} {status} ({size_kb:.1f} KB)")

    print()
    print("=" * 55)


# ---------------------------------------------------------------------------
# Submit
# ---------------------------------------------------------------------------


def submit_task(server_url: str, flat_payload: dict, resolved_room_id: str, task_type: str) -> str:
    """POST create-task + accept-task. Returns task_id."""
    import httpx

    task_id = f"task-{task_type}-{uuid.uuid4().hex[:8]}"
    idem_key = f"intake-{uuid.uuid4().hex[:12]}"

    create_body = {
        "task_id": task_id,
        "task_type": task_type,
        "requester_id": "intake-script",
        "idempotency_key": idem_key,
        "input_payload": flat_payload,
    }

    print(f"  Creating task {task_id}...")
    r = httpx.post(f"{server_url}/api/admin/create-task", json=create_body, timeout=30)
    if r.status_code >= 400:
        raise SystemExit(f"ERROR: create-task failed: {r.status_code} {r.text}")

    accept_body = {
        "task_id": task_id,
        "room_definition_id": resolved_room_id,
    }

    print(f"  Accepting task into {resolved_room_id}...")
    r = httpx.post(f"{server_url}/api/admin/accept-task", json=accept_body, timeout=30)
    if r.status_code >= 400:
        raise SystemExit(f"ERROR: accept-task failed: {r.status_code} {r.text}")

    return task_id


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------


def _file_checksum(path: Path) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(8192), b""):
            h.update(chunk)
    return f"sha256:{h.hexdigest()[:16]}"


def _guess_content_type(ext: str) -> str:
    mapping = {
        "md": "text/markdown",
        "txt": "text/plain",
        "yaml": "application/yaml",
        "yml": "application/yaml",
        "json": "application/json",
        "pdf": "application/pdf",
    }
    return mapping.get(ext, "application/octet-stream")


# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------


def main():
    parser = argparse.ArgumentParser(description="Matrix Task Intake")
    parser.add_argument("--type", required=True, help="task_type (e.g. seo_content)")
    parser.add_argument("--topic", help="Article topic (shorthand for --field topic=...)")
    parser.add_argument("--field", action="append", default=[], help="key=value request field")
    parser.add_argument("--request", help="YAML file with request fields")
    parser.add_argument("--attach", action="append", default=[], help="Attachment file path")
    parser.add_argument("--server", default=DEFAULT_SERVER, help="Matrix server URL")
    parser.add_argument("--yes", action="store_true", help="Skip confirmation prompt")
    parser.add_argument("--dry-run", action="store_true", help="Show preview only, don't submit")
    parser.add_argument("--dump-payload", action="store_true", help="Dump final payload as JSON")

    args = parser.parse_args()

    # 1. Load template
    tpl = load_template(args.type)
    print(f"Template: {tpl['_path']}")

    # 2. Build user input
    user_input = {}
    if args.request:
        with open(args.request) as f:
            user_input = yaml.safe_load(f) or {}
    if args.topic:
        user_input["topic"] = args.topic
    for kv in args.field:
        if "=" not in kv:
            raise SystemExit(f"ERROR: --field must be key=value, got: {kv}")
        k, v = kv.split("=", 1)
        user_input[k] = v

    # 3. Validate request
    request = validate_request(tpl["request_schema"], user_input)

    # 4. Resolve context
    registry = load_registry(args.type)
    system_context, ctx_provenance = resolve_context(
        tpl.get("context_requirements", {}), registry
    )

    # 5. Load attachments
    attachments = load_attachments(args.attach, tpl.get("attachment_policy", {}))

    # 6. Resolve room via registry mapping (freeze)
    resolved_room_id = resolve_room(tpl.get("room_selector", {}), registry)

    # 7. Build internal 4-layer payload
    tpl_checksum = _file_checksum(Path(tpl["_path"]))
    internal = {
        "meta": {
            "task_type": tpl["task_type"],
            "template_version": tpl["template_version"],
            "payload_standard_version": PAYLOAD_STANDARD_VERSION,
            "room_selector": tpl.get("room_selector", {}),
            "resolved_room_definition_id": resolved_room_id,
            "provenance": {
                "template_ref": str(Path(tpl["_path"]).relative_to(PROJECT_ROOT)),
                "template_checksum": tpl_checksum,
                "resolved_contexts": ctx_provenance,
                "resolved_at": datetime.now(timezone.utc).isoformat(),
            },
        },
        "request": request,
        "system_context": system_context,
        "attachments": attachments,
    }

    # 8. Preview
    show_preview(internal, resolved_room_id)

    # 9. Dump payload if requested
    flat_payload = flatten_payload(internal)
    if args.dump_payload:
        print(json.dumps(flat_payload, indent=2, ensure_ascii=False))

    if args.dry_run:
        print("  (dry-run, not submitting)")
        return

    # 10. Confirm
    if not args.yes:
        answer = input("  Submit? [Y/n] ").strip().lower()
        if answer and answer != "y":
            print("  Cancelled.")
            return

    # 11. Submit (uses frozen resolved_room_id)
    task_id = submit_task(args.server, flat_payload, resolved_room_id, tpl["task_type"])
    print(f"\n  task_id: {task_id}")


if __name__ == "__main__":
    main()
