"""Earth (土) — Shaping Layer: transform, template, enforce schema."""

import json
import logging
from pathlib import Path
from typing import Any

from openai import AsyncOpenAI
from pydantic import BaseModel

from .llm import call_with_retry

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

async def transform_format(client: AsyncOpenAI, model: str, inp: TransformFormatInput, max_retries: int = 3, **kw) -> TransformFormatOutput:
    data_str = inp.data if isinstance(inp.data, str) else json.dumps(inp.data, ensure_ascii=False)
    mapping_hint = ""
    if inp.mapping:
        mapping_hint = f"\n\nField mapping: {json.dumps(inp.mapping)}"

    prompt = f"""Convert the following data from {inp.from_format} to {inp.to_format}.{mapping_hint}

Input data ({inp.from_format}):
{data_str}

Respond with JSON: {{"result": <converted data in {inp.to_format}>, "format": "{inp.to_format}"}}"""

    return await call_with_retry(client, model, SYSTEM_PROMPT, prompt, TransformFormatOutput, max_retries, element="earth", **kw)


async def fill_template(client: AsyncOpenAI, model: str, inp: FillTemplateInput, max_retries: int = 3, **kw) -> FillTemplateOutput:
    # For simple mustache/jinja, try pure code first
    rendered = _try_code_render(inp.template, inp.variables, inp.syntax)
    if rendered is not None:
        logger.info("earth fill_template: code path (no LLM)")
        return FillTemplateOutput(rendered=rendered)

    # Fall back to LLM for semantic template filling
    prompt = f"""Fill the following template with the provided variables.

Template ({inp.syntax}):
{inp.template}

Variables:
{json.dumps(inp.variables, ensure_ascii=False, indent=2)}

Respond with JSON: {{"rendered": "<filled template>"}}"""

    return await call_with_retry(client, model, SYSTEM_PROMPT, prompt, FillTemplateOutput, max_retries, element="earth", **kw)


async def enforce_schema(client: AsyncOpenAI, model: str, inp: EnforceSchemaInput, max_retries: int = 3, **kw) -> EnforceSchemaOutput:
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

    return await call_with_retry(client, model, SYSTEM_PROMPT, prompt, EnforceSchemaOutput, max_retries, element="earth", **kw)


# --- Code-path template rendering ---

def _try_code_render(template: str, variables: dict, syntax: str) -> str | None:
    try:
        if syntax == "mustache":
            result = template
            for key, value in variables.items():
                result = result.replace("{{" + key + "}}", str(value))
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
