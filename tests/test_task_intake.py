#!/usr/bin/env python3
"""Task Intake acceptance tests — covers A1-A8.

Run:  python3 -m pytest tests/test_task_intake.py -v
"""

import json
import os
import sys
import tempfile
from http.server import HTTPServer, BaseHTTPRequestHandler
from pathlib import Path
from threading import Thread

import pytest

# Add project root so we can import the intake script
PROJECT_ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(PROJECT_ROOT / "scripts"))

import task_intake as intake

# ---------------------------------------------------------------------------
# Fixtures
# ---------------------------------------------------------------------------

TEMPLATE_PATH = PROJECT_ROOT / "sources" / "seo_engine" / "task_templates" / "seo_content.yaml"
REGISTRY_PATH = PROJECT_ROOT / "sources" / "seo_engine" / "materials" / "registry.yaml"


@pytest.fixture
def template():
    return intake.load_template("seo_content")


@pytest.fixture
def registry():
    return intake.load_registry("seo_content")


# ---------------------------------------------------------------------------
# A1: required fields missing -> error
# ---------------------------------------------------------------------------

class TestA1RequiredFields:
    def test_missing_topic_raises(self, template):
        """topic is required; omitting it must raise SystemExit."""
        with pytest.raises(SystemExit, match="required fields missing.*topic"):
            intake.validate_request(template["request_schema"], {})

    def test_topic_provided_passes(self, template):
        result = intake.validate_request(template["request_schema"], {"topic": "Test"})
        assert result["topic"] == "Test"


# ---------------------------------------------------------------------------
# A2: context ref resolves via registry
# ---------------------------------------------------------------------------

class TestA2ContextResolve:
    def test_project_context_loaded(self, template, registry):
        ctx, prov = intake.resolve_context(template["context_requirements"], registry)
        assert "project_context" in ctx
        # inject=fields with whitelist
        assert "product_name" in ctx["project_context"]
        assert prov["project_context"]["inject"] == "fields"

    def test_brand_constraints_loaded(self, template, registry):
        ctx, prov = intake.resolve_context(template["context_requirements"], registry)
        # brand_constraints is optional but should load if file exists
        if "brand_constraints" in ctx:
            assert prov["brand_constraints"]["inject"] == "full"


# ---------------------------------------------------------------------------
# A3: required context missing -> error
# ---------------------------------------------------------------------------

class TestA3RequiredContextMissing:
    def test_required_context_missing_raises(self):
        requirements = {
            "missing_ref": {
                "ref": "nonexistent_material",
                "required": True,
                "inject": "full",
            }
        }
        with pytest.raises(SystemExit, match="required context.*not found"):
            intake.resolve_context(requirements, {})


# ---------------------------------------------------------------------------
# A4: optional context missing -> skip with warning
# ---------------------------------------------------------------------------

class TestA4OptionalContextMissing:
    def test_optional_context_missing_skips(self, capsys):
        requirements = {
            "optional_ref": {
                "ref": "nonexistent_material",
                "required": False,
                "inject": "full",
            }
        }
        ctx, prov = intake.resolve_context(requirements, {})
        assert "optional_ref" not in ctx
        captured = capsys.readouterr()
        assert "WARN" in captured.out


# ---------------------------------------------------------------------------
# A5: attachments — inline vs truncated
# ---------------------------------------------------------------------------

class TestA5Attachments:
    def test_small_file_inline(self, tmp_path):
        f = tmp_path / "small.md"
        f.write_text("hello world")
        policy = {"enabled": True, "allowed_types": ["md"], "max_inline_bytes": 50000}
        result = intake.load_attachments([str(f)], policy)
        assert len(result) == 1
        assert result[0]["truncated"] is False
        assert result[0]["content"] == "hello world"

    def test_large_file_truncated(self, tmp_path):
        f = tmp_path / "large.md"
        f.write_text("x" * 60000)
        policy = {"enabled": True, "allowed_types": ["md"], "max_inline_bytes": 50000}
        result = intake.load_attachments([str(f)], policy)
        assert len(result) == 1
        assert result[0]["truncated"] is True
        assert "excerpt" in result[0]
        assert "content" not in result[0]

    def test_disallowed_type_skipped(self, tmp_path, capsys):
        f = tmp_path / "image.png"
        f.write_bytes(b"\x89PNG")
        policy = {"enabled": True, "allowed_types": ["md", "txt"]}
        result = intake.load_attachments([str(f)], policy)
        assert len(result) == 0

    def test_disabled_policy(self, tmp_path):
        f = tmp_path / "note.md"
        f.write_text("test")
        result = intake.load_attachments([str(f)], {"enabled": False})
        assert len(result) == 0


# ---------------------------------------------------------------------------
# A6: flatten produces room-native payload
# ---------------------------------------------------------------------------

class TestA6Flatten:
    def test_flatten_shape(self, template, registry):
        request = intake.validate_request(
            template["request_schema"],
            {"topic": "Test Article", "word_count_target": "3000", "keywords": "a,b,c"},
        )
        ctx, prov = intake.resolve_context(template["context_requirements"], registry)

        internal = {
            "meta": {
                "task_type": "seo_content",
                "template_version": "v1",
                "payload_standard_version": "v1",
                "room_selector": {"strategy": "room_key", "value": "seo_engine_room"},
                "provenance": {},
            },
            "request": request,
            "system_context": ctx,
            "attachments": [],
        }

        flat = intake.flatten_payload(internal)

        # Room-native required fields
        assert flat["task_type"] == "seo_content"
        assert flat["topic"] == "Test Article"
        assert flat["locale"] == "zh-CN"

        # source_context should contain word_count_target and keywords
        assert "source_context" in flat
        assert flat["source_context"]["word_count_target"] == 3000
        assert flat["source_context"]["keywords"] == ["a", "b", "c"]

        # _intake_meta preserved
        assert "_intake_meta" in flat
        assert flat["_intake_meta"]["template_version"] == "v1"


# ---------------------------------------------------------------------------
# A6 supplement: type coercion
# ---------------------------------------------------------------------------

class TestTypeCoercion:
    def test_integer_coercion(self):
        assert intake._coerce_type("f", "42", "integer") == 42
        assert intake._coerce_type("f", 42, "integer") == 42

    def test_integer_invalid_raises(self):
        with pytest.raises(SystemExit, match="must be integer"):
            intake._coerce_type("f", "abc", "integer")

    def test_string_array_from_csv(self):
        assert intake._coerce_type("f", "a, b, c", "string[]") == ["a", "b", "c"]

    def test_string_array_passthrough(self):
        assert intake._coerce_type("f", ["x", "y"], "string[]") == ["x", "y"]

    def test_string_array_invalid_raises(self):
        with pytest.raises(SystemExit, match="must be string"):
            intake._coerce_type("f", 123, "string[]")

    def test_string_passthrough(self):
        assert intake._coerce_type("f", "hello", "string") == "hello"


# ---------------------------------------------------------------------------
# A7: preview output
# ---------------------------------------------------------------------------

class TestA7Preview:
    def test_preview_shows_key_sections(self, template, registry, capsys):
        request = intake.validate_request(
            template["request_schema"], {"topic": "Preview Test"}
        )
        ctx, prov = intake.resolve_context(template["context_requirements"], registry)
        room_id = intake.resolve_room(template["room_selector"], registry)

        internal = {
            "meta": {
                "task_type": "seo_content",
                "template_version": "v1",
                "room_selector": {"strategy": "room_key", "value": "seo_engine_room"},
                "provenance": {"resolved_contexts": prov},
            },
            "request": request,
            "system_context": ctx,
            "attachments": [],
        }

        intake.show_preview(internal, room_id)
        out = capsys.readouterr().out

        assert "seo_content" in out
        assert "Preview Test" in out
        assert "request" in out.lower() or "topic" in out.lower()
        assert "system_context" in out or "project_context" in out


# ---------------------------------------------------------------------------
# A8: create-task + accept-task integration (mock HTTP server)
# ---------------------------------------------------------------------------

class TestA8SubmitIntegration:
    """Proves the full create-task → accept-task HTTP chain works."""

    @staticmethod
    def _make_mock_server():
        """Return a mock Matrix server that accepts create-task and accept-task."""
        calls = {"create": None, "accept": None}

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                if self.path == "/api/admin/create-task":
                    calls["create"] = body
                    self.send_response(201)
                    self.send_header("Content-Type", "application/json")
                    self.end_headers()
                    self.wfile.write(
                        json.dumps({"task_id": body["task_id"], "status": "created"}).encode()
                    )
                elif self.path == "/api/admin/accept-task":
                    calls["accept"] = body
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.end_headers()
                    self.wfile.write(
                        json.dumps({"task_id": body["task_id"], "status": "accepted"}).encode()
                    )
                else:
                    self.send_response(404)
                    self.end_headers()

            def log_message(self, format, *args):
                pass  # suppress output

        server = HTTPServer(("127.0.0.1", 0), Handler)
        return server, calls

    def test_submit_creates_and_accepts(self, template, registry):
        server, calls = self._make_mock_server()
        port = server.server_address[1]
        thread = Thread(target=server.serve_forever, daemon=True)
        thread.start()

        try:
            # Build payload through the full chain
            request = intake.validate_request(
                template["request_schema"], {"topic": "A8 Integration Test"}
            )
            ctx, prov = intake.resolve_context(template["context_requirements"], registry)
            room_id = intake.resolve_room(template["room_selector"], registry)

            internal = {
                "meta": {
                    "task_type": "seo_content",
                    "template_version": "v1",
                    "payload_standard_version": "v1",
                    "room_selector": template["room_selector"],
                    "provenance": {},
                },
                "request": request,
                "system_context": ctx,
                "attachments": [],
            }
            flat = intake.flatten_payload(internal)

            task_id = intake.submit_task(
                f"http://127.0.0.1:{port}", flat, room_id, "seo_content"
            )

            # Verify create-task was called correctly
            assert calls["create"] is not None
            assert calls["create"]["task_type"] == "seo_content"
            assert calls["create"]["requester_id"] == "intake-script"
            assert "input_payload" in calls["create"]
            payload = calls["create"]["input_payload"]
            assert payload["topic"] == "A8 Integration Test"
            assert payload["task_type"] == "seo_content"

            # Verify accept-task was called correctly
            assert calls["accept"] is not None
            assert calls["accept"]["task_id"] == task_id
            assert calls["accept"]["room_definition_id"] == "room-seo-engine-v1"

        finally:
            server.shutdown()


# ---------------------------------------------------------------------------
# Room selector
# ---------------------------------------------------------------------------

# ---------------------------------------------------------------------------
# Fixed sample task-seo-003: repeatable execution
# ---------------------------------------------------------------------------

SAMPLE_REQUEST = PROJECT_ROOT / "sources" / "seo_engine" / "samples" / "task-seo-003.request.yaml"
SAMPLE_ATTACHMENT = PROJECT_ROOT / "sources" / "seo_engine" / "samples" / "competitor-notes.md"


class TestSampleTaskSEO003:
    """Proves the fixed sample task can be stably and repeatedly executed."""

    def test_sample_request_file_exists(self):
        assert SAMPLE_REQUEST.exists(), f"Missing: {SAMPLE_REQUEST}"

    def test_sample_full_dry_run(self, template, registry):
        """End-to-end: load sample request -> validate -> resolve context -> flatten."""
        import yaml as _yaml

        with open(SAMPLE_REQUEST) as f:
            user_input = _yaml.safe_load(f)

        # Validate request
        request = intake.validate_request(template["request_schema"], user_input)
        assert request["topic"].startswith("Matrix TaskContract")
        assert request["word_count_target"] == 2500
        assert isinstance(request["keywords"], list)
        assert "TaskContract" in request["keywords"]

        # Resolve context
        ctx, prov = intake.resolve_context(template["context_requirements"], registry)
        assert "project_context" in ctx
        assert ctx["project_context"]["product_name"] == "Matrix"

        # Resolve room
        room_id = intake.resolve_room(template["room_selector"], registry)
        assert room_id == "room-seo-engine-v1"

        # Flatten
        internal = {
            "meta": {
                "task_type": "seo_content",
                "template_version": "v1",
                "payload_standard_version": "v1",
                "room_selector": template["room_selector"],
                "provenance": {},
            },
            "request": request,
            "system_context": ctx,
            "attachments": [],
        }
        flat = intake.flatten_payload(internal)

        # Verify room-native shape
        assert flat["task_type"] == "seo_content"
        assert flat["topic"].startswith("Matrix TaskContract")
        assert flat["locale"] == "zh-CN"
        assert flat["source_context"]["word_count_target"] == 2500
        assert "brand_constraints" in flat

    def test_sample_with_attachment(self, template, registry):
        """Sample request + competitor-notes.md attachment."""
        import yaml as _yaml

        with open(SAMPLE_REQUEST) as f:
            user_input = _yaml.safe_load(f)

        request = intake.validate_request(template["request_schema"], user_input)
        ctx, _ = intake.resolve_context(template["context_requirements"], registry)
        attachments = intake.load_attachments(
            [str(SAMPLE_ATTACHMENT)], template["attachment_policy"]
        )

        assert len(attachments) == 1
        assert attachments[0]["name"] == "competitor-notes.md"
        assert attachments[0]["truncated"] is False
        assert "LangGraph" in attachments[0]["content"]

    def test_sample_idempotent(self, template, registry):
        """Running the same sample twice produces identical flatten output."""
        import yaml as _yaml

        def run_once():
            with open(SAMPLE_REQUEST) as f:
                user_input = _yaml.safe_load(f)
            request = intake.validate_request(template["request_schema"], user_input)
            ctx, _ = intake.resolve_context(template["context_requirements"], registry)
            internal = {
                "meta": {
                    "task_type": "seo_content",
                    "template_version": "v1",
                    "payload_standard_version": "v1",
                    "room_selector": template["room_selector"],
                    "provenance": {},
                },
                "request": request,
                "system_context": ctx,
                "attachments": [],
            }
            flat = intake.flatten_payload(internal)
            # Remove _intake_meta (contains timestamps)
            flat.pop("_intake_meta", None)
            return flat

        assert run_once() == run_once()


# ---------------------------------------------------------------------------
# Room selector
# ---------------------------------------------------------------------------

class TestRoomSelector:
    def test_resolve_room_from_registry(self, registry):
        selector = {"strategy": "room_key", "value": "seo_engine_room"}
        assert intake.resolve_room(selector, registry) == "room-seo-engine-v1"

    def test_missing_room_key_raises(self, registry):
        selector = {"strategy": "room_key", "value": "nonexistent_room"}
        with pytest.raises(SystemExit, match="not found in registry"):
            intake.resolve_room(selector, registry)

    def test_unsupported_strategy_raises(self, registry):
        selector = {"strategy": "magic", "value": "x"}
        with pytest.raises(SystemExit, match="unsupported room_selector"):
            intake.resolve_room(selector, registry)
