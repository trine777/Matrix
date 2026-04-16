"""Wind (風) — Perception Layer: understand, translate, extract, summarize."""

import json
from pathlib import Path

from pydantic import BaseModel

from .llm import call_with_retry

SYSTEM_PROMPT = (Path(__file__).parent.parent / "prompts" / "wind_system.md").read_text()


# --- Schemas ---

class StructureIntentInput(BaseModel):
    text: str
    target_schema: dict | None = None

class Entity(BaseModel):
    name: str
    type: str
    value: str
    span: str | None = None

class StructureIntentOutput(BaseModel):
    intent: str
    entities: list[Entity] = []
    structured: dict = {}

class TranslateInput(BaseModel):
    text: str
    source_lang: str = "auto"
    target_lang: str = "en"

class TranslateOutput(BaseModel):
    translated: str
    confidence: float = 1.0

class ExtractEntitiesInput(BaseModel):
    text: str
    entity_types: list[str] | None = None

class ExtractEntitiesOutput(BaseModel):
    entities: list[Entity] = []

class SummarizeInput(BaseModel):
    text: str
    max_length: int | None = None
    style: str = "bullet"  # bullet | paragraph

class SummarizeOutput(BaseModel):
    summary: str
    compression_ratio: float = 0.0


# --- Tool implementations ---

async def structure_intent(base_url: str, model: str, inp: StructureIntentInput, max_retries: int = 3, **kw) -> StructureIntentOutput:
    schema_hint = ""
    if inp.target_schema:
        schema_hint = f"\n\nTarget schema:\n```json\n{json.dumps(inp.target_schema, indent=2)}\n```"

    prompt = f"""Extract the intent, entities, and structured data from this text.{schema_hint}

Text: {inp.text}

Respond with JSON:
{{"intent": "<primary intent>", "entities": [{{"name": "...", "type": "...", "value": "..."}}], "structured": {{...}}}}"""

    return await call_with_retry(base_url, model, SYSTEM_PROMPT, prompt, StructureIntentOutput, max_retries, element="wind", **kw)


async def translate(base_url: str, model: str, inp: TranslateInput, max_retries: int = 3, **kw) -> TranslateOutput:
    prompt = f"""Translate the following text from {inp.source_lang} to {inp.target_lang}.
Only output the translation, no explanations.

Text: {inp.text}

Respond with JSON: {{"translated": "<translation>", "confidence": <0.0-1.0>}}"""

    return await call_with_retry(base_url, model, SYSTEM_PROMPT, prompt, TranslateOutput, max_retries, element="wind", **kw)


async def extract_entities(base_url: str, model: str, inp: ExtractEntitiesInput, max_retries: int = 3, **kw) -> ExtractEntitiesOutput:
    type_hint = ""
    if inp.entity_types:
        type_hint = f"\nOnly extract these entity types: {', '.join(inp.entity_types)}"

    prompt = f"""Extract all named entities from this text. Return ONLY the top 10 most important entities. Keep each entity concise.{type_hint}

Text: {inp.text}

Respond with a single compact JSON object (no trailing commas): {{"entities": [{{"name": "...", "type": "...", "value": "..."}}]}}"""

    return await call_with_retry(base_url, model, SYSTEM_PROMPT, prompt, ExtractEntitiesOutput, max_retries, element="wind", **kw)


async def summarize(base_url: str, model: str, inp: SummarizeInput, max_retries: int = 3, **kw) -> SummarizeOutput:
    length_hint = f" Maximum {inp.max_length} characters." if inp.max_length else ""
    style_hint = "bullet points" if inp.style == "bullet" else "a single paragraph"

    prompt = f"""Summarize the following text as {style_hint}.{length_hint}

Text: {inp.text}

Respond with JSON: {{"summary": "<summary>", "compression_ratio": <original_len/summary_len>}}"""

    return await call_with_retry(base_url, model, SYSTEM_PROMPT, prompt, SummarizeOutput, max_retries, element="wind", **kw)
