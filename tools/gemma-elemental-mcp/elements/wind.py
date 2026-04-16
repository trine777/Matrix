"""Wind (風) — Perception Layer: understand, translate, extract, summarize."""

import json
import logging
import time
from pathlib import Path
from typing import Any

from pydantic import BaseModel, Field

logger = logging.getLogger("gemma.wind")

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

async def structure_intent(ollama_client, model: str, inp: StructureIntentInput, max_retries: int = 3) -> StructureIntentOutput:
    """Natural language → structured intent JSON."""
    schema_hint = ""
    if inp.target_schema:
        schema_hint = f"\n\nTarget schema:\n```json\n{json.dumps(inp.target_schema, indent=2)}\n```"

    prompt = f"""Extract the intent, entities, and structured data from this text.{schema_hint}

Text: {inp.text}

Respond with JSON:
{{"intent": "<primary intent>", "entities": [{{"name": "...", "type": "...", "value": "..."}}], "structured": {{...}}}}"""

    return await _call_with_retry(ollama_client, model, prompt, StructureIntentOutput, max_retries)


async def translate(ollama_client, model: str, inp: TranslateInput, max_retries: int = 3) -> TranslateOutput:
    """Cross-language translation."""
    prompt = f"""Translate the following text from {inp.source_lang} to {inp.target_lang}.
Only output the translation, no explanations.

Text: {inp.text}

Respond with JSON: {{"translated": "<translation>", "confidence": <0.0-1.0>}}"""

    return await _call_with_retry(ollama_client, model, prompt, TranslateOutput, max_retries)


async def extract_entities(ollama_client, model: str, inp: ExtractEntitiesInput, max_retries: int = 3) -> ExtractEntitiesOutput:
    """Named entity extraction."""
    type_hint = ""
    if inp.entity_types:
        type_hint = f"\nOnly extract these entity types: {', '.join(inp.entity_types)}"

    prompt = f"""Extract all named entities from this text.{type_hint}

Text: {inp.text}

Respond with JSON: {{"entities": [{{"name": "...", "type": "...", "value": "...", "span": "..."}}]}}"""

    return await _call_with_retry(ollama_client, model, prompt, ExtractEntitiesOutput, max_retries)


async def summarize(ollama_client, model: str, inp: SummarizeInput, max_retries: int = 3) -> SummarizeOutput:
    """Text compression / summarization."""
    length_hint = f" Maximum {inp.max_length} characters." if inp.max_length else ""
    style_hint = "bullet points" if inp.style == "bullet" else "a single paragraph"

    prompt = f"""Summarize the following text as {style_hint}.{length_hint}

Text: {inp.text}

Respond with JSON: {{"summary": "<summary>", "compression_ratio": <original_len/summary_len>}}"""

    return await _call_with_retry(ollama_client, model, prompt, SummarizeOutput, max_retries)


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

            # Parse and validate
            data = json.loads(raw)
            result = output_model.model_validate(data)

            logger.info(
                "wind tool ok",
                extra={"tool": output_model.__name__, "attempt": attempt, "latency_ms": int(elapsed * 1000)},
            )
            return result

        except Exception as e:
            elapsed = time.monotonic() - start
            last_error = e
            logger.warning(
                "wind tool retry",
                extra={"tool": output_model.__name__, "attempt": attempt, "error": str(e), "latency_ms": int(elapsed * 1000)},
            )
            if attempt < max_retries:
                await _backoff(attempt)

    logger.error("wind tool failed", extra={"tool": output_model.__name__, "attempts": max_retries, "error": str(last_error)})
    raise last_error


async def _backoff(attempt: int):
    import asyncio
    await asyncio.sleep(0.5 * (2 ** (attempt - 1)))
