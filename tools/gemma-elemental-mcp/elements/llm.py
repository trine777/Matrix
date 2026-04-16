"""Shared LLM client — OpenAI-compatible API (works with MLX, Ollama, LM Studio, etc.).

Uses subprocess curl as HTTP backend to avoid Python HTTP library
compatibility issues with some servers (e.g. mlx_vlm returns 502 to
Python urllib/httpx/aiohttp but works fine with curl).
"""

import asyncio
import json
import logging
import re
import subprocess
import time
from typing import Any

from pydantic import BaseModel

logger = logging.getLogger("gemma.llm")

_FENCE_RE = re.compile(r"^```(?:json)?\s*", re.MULTILINE)
_FENCE_END_RE = re.compile(r"\s*```\s*$")


def strip_fences(text: str) -> str:
    """Remove markdown code fences from LLM output."""
    text = _FENCE_RE.sub("", text.strip())
    text = _FENCE_END_RE.sub("", text.strip())
    return text


async def _curl_chat(base_url: str, model: str, messages: list[dict],
                     temperature: float, max_tokens: int, timeout: int = 300) -> dict:
    """Call OpenAI-compatible chat API via curl (avoids Python HTTP lib 502 with mlx_vlm)."""
    url = base_url.rstrip("/")
    if not url.endswith("/chat/completions"):
        url += "/chat/completions"

    body = json.dumps({
        "model": model,
        "messages": messages,
        "temperature": temperature,
        "max_tokens": max_tokens,
    })

    proc = await asyncio.create_subprocess_exec(
        "curl", "-s", url,
        "-H", "Content-Type: application/json",
        "-d", body,
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.PIPE,
    )
    stdout, stderr = await asyncio.wait_for(proc.communicate(), timeout=timeout)

    if proc.returncode != 0:
        raise RuntimeError(f"curl failed ({proc.returncode}): {stderr.decode()[:200]}")

    return json.loads(stdout.decode())


async def call_with_retry(
    base_url: str,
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
    messages = [
        {"role": "system", "content": system_prompt},
        {"role": "user", "content": user_prompt},
    ]

    for attempt in range(1, max_retries + 1):
        start = time.monotonic()
        try:
            response = await _curl_chat(base_url, model, messages, temperature, max_tokens)
            elapsed = time.monotonic() - start

            raw = response["choices"][0]["message"]["content"]
            clean = strip_fences(raw)

            data = json.loads(clean)
            result = output_model.model_validate(data)

            tps = response.get("usage", {}).get("generation_tps", 0)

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
                await asyncio.sleep(0.5 * (2 ** (attempt - 1)))

    logger.error(
        "%s tool failed", element,
        extra={"tool": output_model.__name__, "attempts": max_retries, "error": str(last_error)},
    )
    raise last_error
