"""Pluggable executors for Matrix task nodes.

Each executor takes a task contract and returns an artifact dict.
Register custom executors to handle different node types.
"""

import logging
import subprocess
from typing import Callable

log = logging.getLogger(__name__)

# Type alias for executor functions
Executor = Callable[[dict], dict]

# Registry: node_type -> executor function
_registry: dict[str, Executor] = {}


def register(node_type: str, fn: Executor):
    """Register an executor for a specific node type."""
    _registry[node_type] = fn
    log.info("Registered executor for node_type=%s", node_type)


def get_executor(contract: dict) -> Executor:
    """Get the best executor for a contract. Falls back to default."""
    node = contract.get("current_node", {})
    node_type = node.get("node_type", "")

    if node_type in _registry:
        return _registry[node_type]

    # Check if there's a skill-based executor
    skills = contract.get("skills", {})
    main_skill = skills.get("main", {})
    skill_type = main_skill.get("skill_type", "")
    if skill_type in _registry:
        return _registry[skill_type]

    return _default


def dispatch(contract: dict) -> dict:
    """Dispatch contract to the appropriate executor."""
    executor = get_executor(contract)
    return executor(contract)


# ── Built-in Executors ───────────────────────────────────────────────────────


def _default(contract: dict) -> dict:
    """Default executor: echo back contract metadata."""
    node = contract.get("current_node", {})
    return {
        "executor": "default",
        "node_id": node.get("node_id"),
        "node_name": node.get("name"),
        "status": "completed",
        "output": f"Node '{node.get('name', '?')}' executed by default executor",
    }


def _shell_executor(contract: dict) -> dict:
    """Execute allowed shell scripts from the contract."""
    node = contract.get("current_node", {})
    allowed = node.get("allowed_scripts", [])
    if not allowed:
        return {"executor": "shell", "error": "no scripts allowed"}

    results = {}
    for script_path in allowed:
        try:
            result = subprocess.run(
                [script_path],
                capture_output=True, text=True, timeout=300,
            )
            results[script_path] = {
                "returncode": result.returncode,
                "stdout": result.stdout[:10000],
                "stderr": result.stderr[:2000],
            }
        except subprocess.TimeoutExpired:
            results[script_path] = {"error": "timeout"}
        except Exception as e:
            results[script_path] = {"error": str(e)}

    return {"executor": "shell", "results": results}


def _llm_executor(contract: dict) -> dict:
    """Execute via local LLM (mlx-lm / ollama).
    Requires additional setup - uses skill templates as prompts.
    """
    node = contract.get("current_node", {})
    skills = contract.get("skills", {})
    main_skill = skills.get("main", {})
    templates = main_skill.get("expression", {}).get("templates", [])

    if not templates:
        return {"executor": "llm", "error": "no prompt templates in skill"}

    # Build prompt from skill templates
    prompt_parts = []
    for tmpl in templates:
        if tmpl.get("type") == "prompt":
            prompt_parts.append(tmpl.get("content", ""))

    prompt = "\n\n".join(prompt_parts)

    # Try ollama first, then mlx-lm
    try:
        import httpx
        resp = httpx.post(
            "http://localhost:11434/api/generate",
            json={"model": "llama3.2", "prompt": prompt, "stream": False},
            timeout=120,
        )
        if resp.status_code == 200:
            return {
                "executor": "llm/ollama",
                "node_id": node.get("node_id"),
                "output": resp.json().get("response", ""),
            }
    except Exception:
        pass

    return {
        "executor": "llm",
        "error": "no LLM backend available (install ollama or mlx-lm)",
        "prompt_preview": prompt[:500],
    }


# Register built-in executors
register("production", _default)
register("alignment", _default)
register("validation", _default)
register("acceptance", _default)
register("shell", _shell_executor)
register("llm", _llm_executor)
