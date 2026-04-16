"""Tests for Gemma Elemental MCP Server.

Covers Wind (4 tools) and Earth (3 tools) with mock OpenAI-compatible backend.
"""

import json
import pytest
from unittest.mock import AsyncMock
from types import SimpleNamespace

from elements.wind import (
    StructureIntentInput, TranslateInput, ExtractEntitiesInput, SummarizeInput,
    structure_intent, translate, extract_entities, summarize,
)
from elements.earth import (
    TransformFormatInput, FillTemplateInput, EnforceSchemaInput,
    transform_format, fill_template, enforce_schema,
    _try_code_render,
)


# --- Mock OpenAI client ---

def make_mock_client(response_json: dict):
    """Create a mock AsyncOpenAI client that returns the given JSON."""
    mock = AsyncMock()
    mock.chat = AsyncMock()
    mock.chat.completions = AsyncMock()
    mock.chat.completions.create = AsyncMock(return_value=SimpleNamespace(
        choices=[SimpleNamespace(message=SimpleNamespace(content=json.dumps(response_json)))],
        usage=SimpleNamespace(completion_tokens=10, prompt_tokens=50, total_tokens=60),
    ))
    return mock


def make_mock_fenced(response_json: dict):
    """Mock that wraps response in markdown fences (common with Gemma)."""
    fenced = f"```json\n{json.dumps(response_json)}\n```"
    mock = AsyncMock()
    mock.chat = AsyncMock()
    mock.chat.completions = AsyncMock()
    mock.chat.completions.create = AsyncMock(return_value=SimpleNamespace(
        choices=[SimpleNamespace(message=SimpleNamespace(content=fenced))],
        usage=SimpleNamespace(completion_tokens=10, prompt_tokens=50, total_tokens=60),
    ))
    return mock


# ============================================================
# Wind tests
# ============================================================

class TestStructureIntent:
    @pytest.mark.asyncio
    async def test_basic(self):
        mock = make_mock_client({"intent": "create_report", "entities": [{"name": "Q1", "type": "period", "value": "Q1 2026"}], "structured": {"report_type": "quarterly"}})
        result = await structure_intent(mock, "gemma", StructureIntentInput(text="Generate Q1 2026 report"), max_retries=1)
        assert result.intent == "create_report"
        assert len(result.entities) == 1

    @pytest.mark.asyncio
    async def test_with_fences(self):
        mock = make_mock_fenced({"intent": "search", "entities": [], "structured": {"query": "test"}})
        result = await structure_intent(mock, "gemma", StructureIntentInput(text="search test"), max_retries=1)
        assert result.intent == "search"

    @pytest.mark.asyncio
    async def test_retry_on_invalid_json(self):
        mock = AsyncMock()
        mock.chat = AsyncMock()
        mock.chat.completions = AsyncMock()
        mock.chat.completions.create = AsyncMock(side_effect=[
            SimpleNamespace(choices=[SimpleNamespace(message=SimpleNamespace(content="not json"))], usage=SimpleNamespace(completion_tokens=5, prompt_tokens=50, total_tokens=55)),
            SimpleNamespace(choices=[SimpleNamespace(message=SimpleNamespace(content=json.dumps({"intent": "ok", "entities": [], "structured": {}})))], usage=SimpleNamespace(completion_tokens=10, prompt_tokens=50, total_tokens=60)),
        ])
        result = await structure_intent(mock, "gemma", StructureIntentInput(text="test"), max_retries=2)
        assert result.intent == "ok"
        assert mock.chat.completions.create.call_count == 2


class TestTranslate:
    @pytest.mark.asyncio
    async def test_zh_to_en(self):
        mock = make_mock_client({"translated": "Hello world", "confidence": 0.95})
        result = await translate(mock, "gemma", TranslateInput(text="你好世界", source_lang="zh", target_lang="en"), max_retries=1)
        assert result.translated == "Hello world"
        assert result.confidence == 0.95


class TestExtractEntities:
    @pytest.mark.asyncio
    async def test_basic(self):
        mock = make_mock_client({"entities": [{"name": "Apple", "type": "org", "value": "Apple Inc."}, {"name": "Tim Cook", "type": "person", "value": "Tim Cook"}]})
        result = await extract_entities(mock, "gemma", ExtractEntitiesInput(text="Tim Cook is CEO of Apple"), max_retries=1)
        assert len(result.entities) == 2

    @pytest.mark.asyncio
    async def test_with_type_filter(self):
        mock = make_mock_client({"entities": [{"name": "Apple", "type": "org", "value": "Apple Inc."}]})
        result = await extract_entities(mock, "gemma", ExtractEntitiesInput(text="Tim Cook CEO Apple", entity_types=["org"]), max_retries=1)
        assert all(e.type == "org" for e in result.entities)


class TestSummarize:
    @pytest.mark.asyncio
    async def test_bullet(self):
        mock = make_mock_client({"summary": "- Point 1\n- Point 2", "compression_ratio": 3.5})
        result = await summarize(mock, "gemma", SummarizeInput(text="A" * 1000, style="bullet"), max_retries=1)
        assert result.summary.startswith("- ")


# ============================================================
# Earth tests
# ============================================================

class TestTransformFormat:
    @pytest.mark.asyncio
    async def test_csv_to_json(self):
        mock = make_mock_client({"result": [{"name": "Alice", "age": 30}], "format": "json"})
        result = await transform_format(mock, "gemma", TransformFormatInput(data="name,age\nAlice,30", from_format="csv", to_format="json"), max_retries=1)
        assert result.format == "json"
        assert isinstance(result.result, list)


class TestFillTemplate:
    @pytest.mark.asyncio
    async def test_mustache_code_path(self):
        mock = make_mock_client({})
        result = await fill_template(mock, "gemma", FillTemplateInput(template="Hello {{name}}", variables={"name": "Alice"}, syntax="mustache"), max_retries=1)
        assert result.rendered == "Hello Alice"
        mock.chat.completions.create.assert_not_called()

    @pytest.mark.asyncio
    async def test_mustache_fallback_to_llm(self):
        mock = make_mock_client({"rendered": "Hello Alice, status: active"})
        result = await fill_template(mock, "gemma", FillTemplateInput(template="Hello {{name}}, status: {{computed}}", variables={"name": "Alice"}, syntax="mustache"), max_retries=1)
        assert "Alice" in result.rendered
        mock.chat.completions.create.assert_called_once()


class TestEnforceSchema:
    @pytest.mark.asyncio
    async def test_valid(self):
        mock = make_mock_client({"valid": True, "violations": []})
        result = await enforce_schema(mock, "gemma", EnforceSchemaInput(data={"age": 25}, schema_def={"type": "object", "properties": {"age": {"type": "integer"}}}), max_retries=1)
        assert result.valid is True

    @pytest.mark.asyncio
    async def test_invalid_with_fix(self):
        mock = make_mock_client({"valid": False, "fixed_data": {"age": 25}, "violations": [{"field": "age", "reason": "string→int"}]})
        result = await enforce_schema(mock, "gemma", EnforceSchemaInput(data={"age": "25"}, schema_def={"type": "object", "properties": {"age": {"type": "integer"}}}, fix_mode="best_effort"), max_retries=1)
        assert result.valid is False
        assert result.fixed_data is not None


# ============================================================
# Utility tests
# ============================================================

class TestTryCodeRender:
    def test_mustache_simple(self):
        assert _try_code_render("Hi {{x}}", {"x": "world"}, "mustache") == "Hi world"

    def test_mustache_unresolved(self):
        assert _try_code_render("Hi {{x}} {{y}}", {"x": "world"}, "mustache") is None

    def test_mustache_multiple(self):
        assert _try_code_render("{{a}}-{{b}}", {"a": "1", "b": "2"}, "mustache") == "1-2"


class TestStripFences:
    def test_json_fence(self):
        from elements.llm import strip_fences
        assert strip_fences('```json\n{"a": 1}\n```') == '{"a": 1}'

    def test_bare_fence(self):
        from elements.llm import strip_fences
        assert strip_fences('```\n{"a": 1}\n```') == '{"a": 1}'

    def test_no_fence(self):
        from elements.llm import strip_fences
        assert strip_fences('{"a": 1}') == '{"a": 1}'
