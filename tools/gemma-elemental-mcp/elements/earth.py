"""Earth (土) — Shaping Layer: transform, template, enforce schema."""

import json
import logging
import time
from pathlib import Path
from typing import Any

from pydantic import BaseModel

logger = logging.getLogger("gemma.earth")

SYSTEM_PROMPT = (Path(__file__).parent.parent / "prompts" / "earth_system.md").read_text()


# --- Schemas ---

class TransformFormatInput(BaseModel):
    data: Any
    from_format: str  # csv | json | yaml | markdown
    to_format: str    # csv | json | yaml | markdown
    mapping: dict | None = None

class TransformFormatOutput(BaseModel):
    result: Any
    format: str

class FillTemplateInput(BaseModel):
    template: str
    variables: dict
    syntax: str = "mustache"  # mustache | jinja

class FillTemplateOutput(BaseModel):
    rendered: str

class EnforceSchemaInput(BaseModel):
    data: Any
    schema_def: dict  # JSON Schema
    fix_mode: str = "best_effort"  # strict | best_effort

class SchemaViolation(BaseModel):
    field: str
    reason: str

class EnforceSchemaOutput(BaseModel):
    valid: bool
    fixed_data: Any | None = None
    violations: list[SchemaViolation] = []


# --- Tool implementations ---

async def transform_format(ollama_client, model: str, inp: TransformFormatInput, max_retries: int = 3) -> TransformFormatOutput:
    """Convert data between formats."""
    data_str = inp.data if isinstance(inp.data, str) else json.dumps(inp.data, ensure_ascii=False)
    mapping_hint = ""
    if inp.mapping:
        mapping_hint = f"\n\nField mapping: {json.dumps(inp.mapping)}"

    prompt = f"""Convert the following data from {inp.from_format} to {inp.to_format}.{mapping_hint}

Input data ({inp.from_format}):
{data_str}

Respond with JSON: {{"result": <converted data in {inp.to_format}>, "format": "{inp.to_format}"}}"""

    return await _call_with_retry(ollama_client, model, prompt, TransformFormatOutput, max_retries)


async def fill_template(ollama_client, model: str, inp: FillTemplateInput, max_retries: int = 3) -> FillTemplateOutput:
    """Populate template with variables."""
    # For simple mustache/jinja, try pure code first
    rendered = _try_code_render(inp.template, inp.variables, inp.syntax)
    if rendered is not None:
        logger.info("earth fill_template: code path (no LLM)", extra={"tool": "FillTemplateOutput"})
        return FillTemplateOutput(rendered=rendered)

    # Fall back to LLM for semantic template filling
    prompt = f"""Fill the following template with the provided variables.

Template ({inp.syntax}):
{inp.template}

Variables:
{json.dumps(inp.variables, ensure_ascii=False, indent=2)}

Respond with JSON: {{"rendered": "<filled template>"}}"""

    return await _call_with_retry(ollama_client, model, prompt, FillTemplateOutput, max_retries)


async def enforce_schema(ollama_client, model: str, inp: EnforceSchemaInput, max_retries: int = 3) -> EnforceSchemaOutput:
    """Validate data against JSON Schema, optionally fix violations."""
    data_str = json.dumps(inp.data, ensure_ascii=False)
    schema_str = json.dumps(inp.schema_def, ensure_ascii=False)

    if inp.fix_mode == "strict":
        prompt = f"""Validate this data against the JSON Schema. Do NOT fix anything, only report violations.

Data: {data_str}

Schema: {schema_str}

Respond with JSON: {{"valid": true/false, "violations": [{{"field": "path.to.field", "reason": "..."}}]}}"""
    else:
        prompt = f"""Validate this data against the JSON Schema. If invalid, attempt to fix violations.

Data: {data_str}

Schema: {schema_str}

Respond with JSON: {{"valid": true/false, "fixed_data": <fixed data or null>, "violations": [{{"field": "path.to.field", "reason": "..."}}]}}"""

    return await _call_with_retry(ollama_client, model, prompt, EnforceSchemaOutput, max_retries)


# --- Code-path template rendering ---

def _try_code_render(template: str, variables: dict, syntax: str) -> str | None:
    """Attempt pure-code template rendering without LLM."""
    try:
        if syntax == "mustache":
            result = template
            for key, value in variables.items():
                result = result.replace("{{" + key + "}}", str(value))
            # Check if any unresolved placeholders remain
            if "{{" in result:
                return None
            return result
        elif syntax == "jinja":
            try:
                from jinja2 import Template
                return Template(template).render(**variables)
            except ImportError:
                return None
    except Exception:
        return None
    return None


# --- Retry + validation helper ---

async def _call_with_retry(ollama_client, model: str, prompt: str, output_model: type[BaseModel], max_retries: int) -> Any:
    last_error = None
    for attempt in range(1, max_retries + 1):
        start = time.monotonic()
        try:
            response = await ollama_client.chat(
                model=model,
                messages=[
                    {"role": "system", "content": SYSTEM_PROMPT},
                    {"role": "user", "content": prompt},
                ],
                format="json",
            )
            elapsed = time.monotonic() - start
            raw = response.message.content

            data = json.loads(raw)
            result = output_model.model_validate(data)

            logger.info(
                "earth tool ok",
                extra={"tool": output_model.__name__, "attempt": attempt, "latency_ms": int(elapsed * 1000)},
            )
            return result

        except Exception as e:
            elapsed = time.monotonic() - start
            last_error = e
            logger.warning(
                "earth tool retry",
                extra={"tool": output_model.__name__, "attempt": attempt, "error": str(e), "latency_ms": int(elapsed * 1000)},
            )
            if attempt < max_retries:
                await _backoff(attempt)

    logger.error("earth tool failed", extra={"tool": output_model.__name__, "attempts": max_retries, "error": str(last_error)})
    raise last_error


async def _backoff(attempt: int):
    import asyncio
    await asyncio.sleep(0.5 * (2 ** (attempt - 1)))
