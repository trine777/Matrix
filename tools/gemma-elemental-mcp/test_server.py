"""Tests for Gemma Elemental MCP Server.

Covers Wind (4 tools) and Earth (3 tools) with mock Ollama backend.
"""

import json
import pytest
from unittest.mock import AsyncMock, MagicMock, patch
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


# --- Mock Ollama client ---

def make_mock_ollama(response_json: dict):
    """Create a mock Ollama client that returns the given JSON."""
    mock = AsyncMock()
    mock.chat = AsyncMock(return_value=SimpleNamespace(
        message=SimpleNamespace(content=json.dumps(response_json))
    ))
    return mock


# ============================================================
# Wind tests
# ============================================================

class TestStructureIntent:
    @pytest.mark.asyncio
    async def test_basic(self):
        mock = make_mock_ollama({
            "intent": "create_report",
            "entities": [{"name": "Q1", "type": "period", "value": "Q1 2026"}],
            "structured": {"report_type": "quarterly"},
        })
        inp = StructureIntentInput(text="Generate a Q1 2026 quarterly report")
        result = await structure_intent(mock, "gemma2:9b", inp, max_retries=1)
        assert result.intent == "create_report"
        assert len(result.entities) == 1
        assert result.entities[0].type == "period"

    @pytest.mark.asyncio
    async def test_with_schema(self):
        mock = make_mock_ollama({
            "intent": "search",
            "entities": [],
            "structured": {"query": "test", "limit": 10},
        })
        schema = {"type": "object", "properties": {"query": {"type": "string"}, "limit": {"type": "integer"}}}
        inp = StructureIntentInput(text="Search for test, limit 10", target_schema=schema)
        result = await structure_intent(mock, "gemma2:9b", inp, max_retries=1)
        assert result.structured["query"] == "test"

    @pytest.mark.asyncio
    async def test_retry_on_invalid_json(self):
        mock = AsyncMock()
        # First call: invalid JSON, second call: valid
        mock.chat = AsyncMock(side_effect=[
            SimpleNamespace(message=SimpleNamespace(content="not json")),
            SimpleNamespace(message=SimpleNamespace(content=json.dumps({
                "intent": "ok", "entities": [], "structured": {},
            }))),
        ])
        inp = StructureIntentInput(text="test")
        result = await structure_intent(mock, "gemma2:9b", inp, max_retries=2)
        assert result.intent == "ok"
        assert mock.chat.call_count == 2


class TestTranslate:
    @pytest.mark.asyncio
    async def test_zh_to_en(self):
        mock = make_mock_ollama({"translated": "Hello world", "confidence": 0.95})
        inp = TranslateInput(text="你好世界", source_lang="zh", target_lang="en")
        result = await translate(mock, "gemma2:9b", inp, max_retries=1)
        assert result.translated == "Hello world"
        assert result.confidence == 0.95


class TestExtractEntities:
    @pytest.mark.asyncio
    async def test_basic(self):
        mock = make_mock_ollama({
            "entities": [
                {"name": "Apple", "type": "org", "value": "Apple Inc.", "span": "Apple"},
                {"name": "Tim Cook", "type": "person", "value": "Tim Cook", "span": "Tim Cook"},
            ]
        })
        inp = ExtractEntitiesInput(text="Tim Cook is the CEO of Apple")
        result = await extract_entities(mock, "gemma2:9b", inp, max_retries=1)
        assert len(result.entities) == 2
        types = {e.type for e in result.entities}
        assert "org" in types
        assert "person" in types

    @pytest.mark.asyncio
    async def test_with_type_filter(self):
        mock = make_mock_ollama({"entities": [{"name": "Apple", "type": "org", "value": "Apple Inc."}]})
        inp = ExtractEntitiesInput(text="Tim Cook is the CEO of Apple", entity_types=["org"])
        result = await extract_entities(mock, "gemma2:9b", inp, max_retries=1)
        assert all(e.type == "org" for e in result.entities)


class TestSummarize:
    @pytest.mark.asyncio
    async def test_bullet(self):
        mock = make_mock_ollama({"summary": "- Point 1\n- Point 2", "compression_ratio": 3.5})
        inp = SummarizeInput(text="A" * 1000, style="bullet")
        result = await summarize(mock, "gemma2:9b", inp, max_retries=1)
        assert result.summary.startswith("- ")
        assert result.compression_ratio > 0


# ============================================================
# Earth tests
# ============================================================

class TestTransformFormat:
    @pytest.mark.asyncio
    async def test_csv_to_json(self):
        mock = make_mock_ollama({
            "result": [{"name": "Alice", "age": 30}, {"name": "Bob", "age": 25}],
            "format": "json",
        })
        inp = TransformFormatInput(data="name,age\nAlice,30\nBob,25", from_format="csv", to_format="json")
        result = await transform_format(mock, "gemma2:9b", inp, max_retries=1)
        assert result.format == "json"
        assert isinstance(result.result, list)
        assert len(result.result) == 2


class TestFillTemplate:
    @pytest.mark.asyncio
    async def test_mustache_code_path(self):
        """Simple mustache templates should use code path, no LLM."""
        mock = make_mock_ollama({})  # Should not be called
        inp = FillTemplateInput(
            template="Hello {{name}}, you have {{count}} items.",
            variables={"name": "Alice", "count": "5"},
            syntax="mustache",
        )
        result = await fill_template(mock, "gemma2:9b", inp, max_retries=1)
        assert result.rendered == "Hello Alice, you have 5 items."
        mock.chat.assert_not_called()

    @pytest.mark.asyncio
    async def test_mustache_fallback_to_llm(self):
        """Unresolved placeholders fall back to LLM."""
        mock = make_mock_ollama({"rendered": "Hello Alice, status: active"})
        inp = FillTemplateInput(
            template="Hello {{name}}, status: {{computed_status}}",
            variables={"name": "Alice"},
            syntax="mustache",
        )
        result = await fill_template(mock, "gemma2:9b", inp, max_retries=1)
        assert "Alice" in result.rendered
        mock.chat.assert_called_once()


class TestEnforceSchema:
    @pytest.mark.asyncio
    async def test_valid_data(self):
        mock = make_mock_ollama({"valid": True, "violations": []})
        inp = EnforceSchemaInput(
            data={"name": "test", "age": 25},
            schema_def={"type": "object", "properties": {"name": {"type": "string"}, "age": {"type": "integer"}}},
        )
        result = await enforce_schema(mock, "gemma2:9b", inp, max_retries=1)
        assert result.valid is True
        assert len(result.violations) == 0

    @pytest.mark.asyncio
    async def test_invalid_with_fix(self):
        mock = make_mock_ollama({
            "valid": False,
            "fixed_data": {"name": "test", "age": 25},
            "violations": [{"field": "age", "reason": "was string, converted to integer"}],
        })
        inp = EnforceSchemaInput(
            data={"name": "test", "age": "25"},
            schema_def={"type": "object", "properties": {"age": {"type": "integer"}}},
            fix_mode="best_effort",
        )
        result = await enforce_schema(mock, "gemma2:9b", inp, max_retries=1)
        assert result.valid is False
        assert result.fixed_data is not None
        assert len(result.violations) == 1


# ============================================================
# Code-path template tests
# ============================================================

class TestTryCodeRender:
    def test_mustache_simple(self):
        assert _try_code_render("Hi {{x}}", {"x": "world"}, "mustache") == "Hi world"

    def test_mustache_unresolved(self):
        assert _try_code_render("Hi {{x}} {{y}}", {"x": "world"}, "mustache") is None

    def test_mustache_multiple(self):
        result = _try_code_render("{{a}}-{{b}}", {"a": "1", "b": "2"}, "mustache")
        assert result == "1-2"
