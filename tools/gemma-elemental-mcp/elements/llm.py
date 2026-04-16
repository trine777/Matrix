"""Shared LLM client — OpenAI-compatible API (works with MLX, Ollama, LM Studio, etc.)."""

import json
import logging
import re
import time
from typing import Any

from openai import AsyncOpenAI
from pydantic import BaseModel

logger = logging.getLogger("gemma.llm")

_FENCE_RE = re.compile(r"^```(?:json)?\s*", re.MULTILINE)
_FENCE_END_RE = re.compile(r"\s*```\s*$")


def strip_fences(text: str) -> str:
    """Remove markdown code fences from LLM output."""
    text = _FENCE_RE.sub("", text.strip())
    text = _FENCE_END_RE.sub("", text.strip())
    return text


async def call_with_retry(
    client: AsyncOpenAI,
    model: str,
    system_prompt: str,
    user_prompt: str,
    output_model: type[BaseModel],
    max_retries: int,
    temperature: float = 0.1,
    max_tokens: int = 800,
    element: str = "",
) -> Any:
    """Call LLM with retry + pydantic validation."""
    last_error = None
    for attempt in range(1, max_retries + 1):
        start = time.monotonic()
        try:
            response = await client.chat.completions.create(
                model=model,
                messages=[
                    {"role": "system", "content": system_prompt},
                    {"role": "user", "content": user_prompt},
                ],
                temperature=temperature,
                max_tokens=max_tokens,
            )
            elapsed = time.monotonic() - start
            raw = response.choices[0].message.content
            clean = strip_fences(raw)

            data = json.loads(clean)
            result = output_model.model_validate(data)

            tps = 0
            if response.usage and response.usage.completion_tokens and elapsed > 0:
                tps = response.usage.completion_tokens / elapsed

            logger.info(
                "%s tool ok", element,
                extra={"tool": output_model.__name__, "attempt": attempt,
                       "latency_ms": int(elapsed * 1000), "tps": f"{tps:.0f}"},
            )
            return result

        except Exception as e:
            elapsed = time.monotonic() - start
            last_error = e
            logger.warning(
                "%s tool retry", element,
                extra={"tool": output_model.__name__, "attempt": attempt,
                       "error": str(e), "latency_ms": int(elapsed * 1000)},
            )
            if attempt < max_retries:
                import asyncio
                await asyncio.sleep(0.5 * (2 ** (attempt - 1)))

    logger.error(
        "%s tool failed", element,
        extra={"tool": output_model.__name__, "attempts": max_retries, "error": str(last_error)},
    )
    raise last_error
