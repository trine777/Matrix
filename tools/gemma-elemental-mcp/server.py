"""Gemma Elemental MCP Server — Four Elements Cognitive MCP.

MVP v0.1: Wind (感知) + Earth (成形)
Protocol: HTTP (MCP streamable), port 8766
Backend: Any OpenAI-compatible API (MLX, Ollama, LM Studio, etc.)
"""

import json
import logging
import time
from pathlib import Path

import yaml
from mcp.server.fastmcp import FastMCP

from elements import wind, earth

# --- Config ---

CONFIG_PATH = Path(__file__).parent / "config.yaml"
with open(CONFIG_PATH) as f:
    CONFIG = yaml.safe_load(f)

LLM_BASE = CONFIG["llm"]["base_url"]
MODEL = CONFIG["llm"]["model"]
MAX_RETRIES = CONFIG["retry"]["max_attempts"]
LLM_KW = {
    "temperature": CONFIG["llm"].get("temperature", 0.1),
    "max_tokens": CONFIG["llm"].get("max_tokens", 800),
}

# --- Logging ---

logging.basicConfig(
    level=getattr(logging, CONFIG["logging"]["level"]),
    format="%(asctime)s %(name)s %(levelname)s %(message)s",
)
logger = logging.getLogger("gemma.server")

# --- LLM backend URL ---
# Uses curl subprocess internally (avoids Python HTTP lib 502 with mlx_vlm)

# --- Health tracking ---

_stats: dict[str, dict] = {}

def _record(tool_name: str, success: bool, latency_ms: int):
    if tool_name not in _stats:
        _stats[tool_name] = {"calls": 0, "successes": 0, "total_ms": 0}
    s = _stats[tool_name]
    s["calls"] += 1
    if success:
        s["successes"] += 1
    s["total_ms"] += latency_ms

# --- MCP Server ---

mcp = FastMCP(
    "Gemma Elemental MCP",
    instructions="Four Elements Cognitive MCP: Wind (perception) + Earth (shaping)",
    host=CONFIG["server"]["host"],
    port=CONFIG["server"]["port"],
)


# ============================================================
# Wind (風) — Perception Layer
# ============================================================

@mcp.tool()
async def structure_intent(text: str, target_schema: str | None = None) -> str:
    """Wind: Natural language → structured intent JSON.

    Args:
        text: Raw natural language input to structure
        target_schema: Optional JSON Schema string to constrain output structure
    """
    start = time.monotonic()
    try:
        schema = json.loads(target_schema) if target_schema else None
        inp = wind.StructureIntentInput(text=text, target_schema=schema)
        result = await wind.structure_intent(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("structure_intent", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("structure_intent", False, int((time.monotonic() - start) * 1000))
        raise


@mcp.tool()
async def translate(text: str, source_lang: str = "auto", target_lang: str = "en") -> str:
    """Wind: Cross-language translation (primarily zh↔en).

    Args:
        text: Text to translate (best under 2000 chars)
        source_lang: Source language code or 'auto'
        target_lang: Target language code
    """
    start = time.monotonic()
    try:
        inp = wind.TranslateInput(text=text, source_lang=source_lang, target_lang=target_lang)
        result = await wind.translate(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("translate", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("translate", False, int((time.monotonic() - start) * 1000))
        raise


@mcp.tool()
async def extract_entities(text: str, entity_types: str | None = None) -> str:
    """Wind: Named entity extraction from text.

    Args:
        text: Text to extract entities from
        entity_types: Optional comma-separated entity types to filter (e.g. "person,org,date")
    """
    start = time.monotonic()
    try:
        types = [t.strip() for t in entity_types.split(",")] if entity_types else None
        inp = wind.ExtractEntitiesInput(text=text, entity_types=types)
        result = await wind.extract_entities(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("extract_entities", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("extract_entities", False, int((time.monotonic() - start) * 1000))
        raise


@mcp.tool()
async def summarize(text: str, max_length: int | None = None, style: str = "bullet") -> str:
    """Wind: Compress text into a summary.

    Args:
        text: Text to summarize
        max_length: Optional maximum character length
        style: 'bullet' for bullet points, 'paragraph' for prose
    """
    start = time.monotonic()
    try:
        inp = wind.SummarizeInput(text=text, max_length=max_length, style=style)
        result = await wind.summarize(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("summarize", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("summarize", False, int((time.monotonic() - start) * 1000))
        raise


# ============================================================
# Earth (土) — Shaping Layer
# ============================================================

@mcp.tool()
async def transform_format(data: str, from_format: str, to_format: str, mapping: str | None = None) -> str:
    """Earth: Convert data between formats (CSV, JSON, YAML, Markdown).

    Args:
        data: Input data as string
        from_format: Source format (csv, json, yaml, markdown)
        to_format: Target format (csv, json, yaml, markdown)
        mapping: Optional JSON string with field mapping rules
    """
    start = time.monotonic()
    try:
        map_dict = json.loads(mapping) if mapping else None
        parsed = data
        if from_format == "json":
            parsed = json.loads(data)
        inp = earth.TransformFormatInput(data=parsed, from_format=from_format, to_format=to_format, mapping=map_dict)
        result = await earth.transform_format(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("transform_format", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("transform_format", False, int((time.monotonic() - start) * 1000))
        raise


@mcp.tool()
async def fill_template(template: str, variables: str, syntax: str = "mustache") -> str:
    """Earth: Populate a template with provided variables.

    Args:
        template: Template string with placeholders
        variables: JSON string of key-value pairs for substitution
        syntax: Template syntax ('mustache' or 'jinja')
    """
    start = time.monotonic()
    try:
        vars_dict = json.loads(variables)
        inp = earth.FillTemplateInput(template=template, variables=vars_dict, syntax=syntax)
        result = await earth.fill_template(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("fill_template", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("fill_template", False, int((time.monotonic() - start) * 1000))
        raise


@mcp.tool()
async def enforce_schema(data: str, schema_def: str, fix_mode: str = "best_effort") -> str:
    """Earth: Validate data against JSON Schema, optionally fix violations.

    Args:
        data: JSON string of data to validate
        schema_def: JSON Schema string to validate against
        fix_mode: 'strict' (report only) or 'best_effort' (attempt fixes)
    """
    start = time.monotonic()
    try:
        parsed_data = json.loads(data)
        parsed_schema = json.loads(schema_def)
        inp = earth.EnforceSchemaInput(data=parsed_data, schema_def=parsed_schema, fix_mode=fix_mode)
        result = await earth.enforce_schema(LLM_BASE, MODEL, inp, MAX_RETRIES, **LLM_KW)
        _record("enforce_schema", True, int((time.monotonic() - start) * 1000))
        return result.model_dump_json()
    except Exception as e:
        _record("enforce_schema", False, int((time.monotonic() - start) * 1000))
        raise


# ============================================================
# Health
# ============================================================

@mcp.tool()
async def health() -> str:
    """Check server health: LLM backend status and tool statistics."""
    import subprocess
    backend_ok = False
    models = []
    try:
        url = LLM_BASE.rstrip("/").replace("/v1", "") + "/v1/models"
        r = subprocess.run(["curl", "-s", "-m", "5", url], capture_output=True, text=True, timeout=10)
        data = json.loads(r.stdout)
        backend_ok = True
        models = [m["id"] for m in data.get("data", [])]
    except Exception:
        pass

    tool_stats = {}
    for name, s in _stats.items():
        rate = (s["successes"] / s["calls"] * 100) if s["calls"] > 0 else 0
        avg_ms = (s["total_ms"] / s["calls"]) if s["calls"] > 0 else 0
        tool_stats[name] = {
            "calls": s["calls"],
            "success_rate": f"{rate:.1f}%",
            "avg_latency_ms": int(avg_ms),
        }

    return json.dumps({
        "status": "ok" if backend_ok else "degraded",
        "backend_connected": backend_ok,
        "backend_url": LLM_BASE,
        "available_models": models,
        "model_configured": MODEL,
        "tools_registered": 7,
        "tool_stats": tool_stats,
    })


# ============================================================
# Entry point
# ============================================================

if __name__ == "__main__":
    port = CONFIG["server"]["port"]
    host = CONFIG["server"]["host"]
    logger.info(f"Starting Gemma Elemental MCP on {host}:{port}")
    logger.info(f"Backend: {LLM_BASE}, Model: {MODEL}")
    logger.info("Elements: Wind (4 tools) + Earth (3 tools) + health")
    mcp.run(transport="streamable-http")
