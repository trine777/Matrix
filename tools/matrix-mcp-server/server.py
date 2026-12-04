"""Matrix MCP Server — Zero-code Agent onboarding to Matrix.

D27: Any MCP client can become a Matrix Worker via 5 tools.
Identity: caller_id × framework × model (no fake agent_id).
"""

import asyncio
import json
import logging
import sys
import time
import uuid
from pathlib import Path

import yaml
from mcp.server.fastmcp import FastMCP

from matrix_client import MatrixClient
from settings import SettingsError, resolve_matrix_settings

# --- Config ---

CONFIG_PATH = Path(__file__).parent / "config.yaml"
with open(CONFIG_PATH) as f:
    CONFIG = yaml.safe_load(f)

try:
    MATRIX_BASE, ADMIN_SECRET = resolve_matrix_settings(CONFIG)
except SettingsError as exc:
    print(f"[matrix-mcp] {exc}", file=sys.stderr)
    raise SystemExit(2)
HB_INTERVAL = CONFIG["heartbeat"]["interval"]
HB_ENABLED = CONFIG["heartbeat"]["enabled"]

# --- Logging ---

logging.basicConfig(
    level=getattr(logging, CONFIG["logging"]["level"]),
    format="%(asctime)s %(name)s %(levelname)s %(message)s",
)
logger = logging.getLogger("matrix.mcp")

# --- Matrix HTTP client ---

matrix = MatrixClient(MATRIX_BASE, ADMIN_SECRET)

# --- Session state ---
# Per MCP session: who is this caller, what are they working on?

_sessions: dict[str, dict] = {}  # session_key → {caller_id, framework, model, agent_id, instances: {instance_id: {seat_id, lease_gen}}}
_heartbeat_tasks: dict[str, asyncio.Task] = {}


def _sid() -> str:
    """Generate a session key."""
    return uuid.uuid4().hex[:16]


def _make_agent_id(caller_id: str, framework: str, model: str) -> str:
    """D27: agent_id = caller/framework/model, auto-generated."""
    return f"{caller_id}/{framework}/{model}"


# --- Heartbeat background task ---

async def _heartbeat_loop(session_key: str):
    """Auto-send heartbeat for all active instances in this session."""
    while True:
        await asyncio.sleep(HB_INTERVAL)
        sess = _sessions.get(session_key)
        if not sess:
            break
        for iid, info in list(sess.get("instances", {}).items()):
            try:
                await matrix.heartbeat(iid, info["seat_id"], info["lease_gen"])
                logger.debug("heartbeat sent: %s", iid)
            except Exception as e:
                logger.warning("heartbeat failed: %s %s", iid, e)


# --- MCP Server ---

mcp = FastMCP(
    "Matrix MCP Server",
    instructions="Matrix Worker protocol: claim tasks, submit artifacts, finish nodes. Identity = caller × framework × model.",
    host=CONFIG["server"]["host"],
    port=CONFIG["server"]["port"],
)


@mcp.tool()
async def matrix_auth(caller_id: str, framework: str, model: str, credential: str) -> str:
    """Authenticate to Matrix. Must be called first before other tools.

    Identity = caller_id × framework × model. No pre-registered agent_id needed.

    Args:
        caller_id: Who authorized this (e.g. 'trine')
        framework: Execution framework (e.g. 'claude-code', 'openclaw', 'crewai')
        model: LLM model (e.g. 'claude-opus-4-6', 'qwen-2.5')
        credential: Authentication credential/token
    """
    agent_id = _make_agent_id(caller_id, framework, model)
    session_key = _sid()

    _sessions[session_key] = {
        "caller_id": caller_id,
        "framework": framework,
        "model": model,
        "agent_id": agent_id,
        "credential": credential,
        "instances": {},
        "created_at": time.time(),
    }

    # Start heartbeat
    if HB_ENABLED:
        _heartbeat_tasks[session_key] = asyncio.create_task(_heartbeat_loop(session_key))

    logger.info("auth ok: %s (session=%s)", agent_id, session_key)
    return json.dumps({
        "session_key": session_key,
        "agent_id": agent_id,
        "status": "authenticated",
    })


@mcp.tool()
async def matrix_claim_task(session_key: str, room_key: str = "", task_type: str = "") -> str:
    """Claim an available task and enter the room. Atomic: find task + enter room + return contract.

    Args:
        session_key: From matrix_auth response
        room_key: Filter by room (optional, e.g. 'matrix_iteration')
        task_type: Filter by task type (optional, e.g. 'feature_implementation')
    """
    sess = _sessions.get(session_key)
    if not sess:
        return json.dumps({"error": "not authenticated, call matrix_auth first"})

    agent_id = sess["agent_id"]

    # Find accepted tasks
    tasks_resp = await matrix.list_tasks(status="accepted", limit=10)
    tasks = tasks_resp.get("tasks", [])

    # Filter
    candidates = []
    for t in tasks:
        if room_key and t.get("requested_room_key", "") != room_key:
            continue
        if task_type and t.get("task_type", "") != task_type:
            continue
        candidates.append(t)

    if not candidates:
        return json.dumps({"status": "no_tasks", "message": "No matching tasks available"})

    task = candidates[0]
    task_id = task["task_id"]
    room_def_id = task.get("matched_room_definition_id", "")

    # Verify agent access — try multiple identity forms for compatibility.
    # D27 long-term: rooms will use allowed_caller_ids instead of authorized_agents.
    # For now, try: agent_id (new) → caller_id → room's registered agent names.
    verify = await matrix.request_plugin(room_def_id, agent_id, sess["credential"])
    if not verify.get("verified"):
        verify = await matrix.request_plugin(room_def_id, sess["caller_id"], sess["credential"])
    if not verify.get("verified"):
        # Compat: credential matches a room's authorized agent — use that agent_id for enter-room
        # The room's authorized_agents have fixed agent_ids. Try common patterns.
        for prefix in ["agent-", ""]:
            compat_id = f"{prefix}{room_key.replace('_', '-')}" if room_key else ""
            if compat_id:
                verify = await matrix.request_plugin(room_def_id, compat_id, sess["credential"])
                if verify.get("verified"):
                    agent_id = compat_id  # Use the compat ID for enter-room
                    break
        if not verify.get("verified"):
            return json.dumps({"error": f"not authorized for room {room_def_id}", "detail": verify})

    # Enter room
    enter_id = f"mcp-{uuid.uuid4().hex[:12]}"
    resp = await matrix.enter_room(room_def_id, task_id, agent_id, enter_id)

    if "instance_id" not in resp:
        return json.dumps({"error": "enter_room failed", "detail": resp})

    instance_id = resp["instance_id"]
    seat_id = resp.get("seat_id", "")
    lease_gen = resp.get("lease_generation", 1)

    # Track instance
    sess["instances"][instance_id] = {"seat_id": seat_id, "lease_gen": lease_gen, "task_id": task_id}

    logger.info("claimed: task=%s instance=%s by %s", task_id, instance_id, agent_id)
    return json.dumps({
        "status": "claimed",
        "task_id": task_id,
        "instance_id": instance_id,
        "room_definition_id": room_def_id,
        "contract": resp.get("contract"),
    })


@mcp.tool()
async def matrix_get_contract(session_key: str, instance_id: str) -> str:
    """Get the current contract for an active instance.

    Args:
        session_key: From matrix_auth
        instance_id: From matrix_claim_task
    """
    sess = _sessions.get(session_key)
    if not sess:
        return json.dumps({"error": "not authenticated"})

    inst = sess.get("instances", {}).get(instance_id)
    if not inst:
        return json.dumps({"error": f"instance {instance_id} not found in session"})

    # Re-enter room to get fresh contract (idempotent)
    task_id = inst["task_id"]
    task_detail = await matrix.get_task(task_id)
    room_def_id = task_detail.get("matched_room_definition_id", "")

    enter_id = f"mcp-refresh-{uuid.uuid4().hex[:8]}"
    resp = await matrix.enter_room(room_def_id, task_id, sess["agent_id"], enter_id)

    return json.dumps({
        "instance_id": instance_id,
        "contract": resp.get("contract"),
    })


@mcp.tool()
async def matrix_submit_artifact(session_key: str, instance_id: str, node_id: str, content: str) -> str:
    """Submit an artifact for the current node.

    Args:
        session_key: From matrix_auth
        instance_id: From matrix_claim_task
        node_id: Current node from contract (e.g. 'node-issue-intake')
        content: JSON string of artifact content
    """
    sess = _sessions.get(session_key)
    if not sess:
        return json.dumps({"error": "not authenticated"})

    if instance_id not in sess.get("instances", {}):
        return json.dumps({"error": f"instance {instance_id} not in session"})

    try:
        content_obj = json.loads(content) if isinstance(content, str) else content
    except json.JSONDecodeError:
        return json.dumps({"error": "content must be valid JSON"})

    submit_id = f"mcp-art-{uuid.uuid4().hex[:12]}"
    resp = await matrix.submit_artifact(instance_id, node_id, content_obj, submit_id)

    if "artifact_id" in resp:
        logger.info("artifact submitted: %s node=%s by %s", resp["artifact_id"], node_id, sess["agent_id"])

    return json.dumps(resp)


@mcp.tool()
async def matrix_finish_node(session_key: str, instance_id: str, used_skills: str = "", rationale: str = "") -> str:
    """Finish the current node and get next contract (or completion status).

    Args:
        session_key: From matrix_auth
        instance_id: From matrix_claim_task
        used_skills: Comma-separated skill IDs used (optional)
        rationale: Brief explanation of what was done (optional)
    """
    sess = _sessions.get(session_key)
    if not sess:
        return json.dumps({"error": "not authenticated"})

    if instance_id not in sess.get("instances", {}):
        return json.dumps({"error": f"instance {instance_id} not in session"})

    skills = [s.strip() for s in used_skills.split(",") if s.strip()] if used_skills else []
    finish_id = f"mcp-fin-{uuid.uuid4().hex[:12]}"

    resp = await matrix.finish_node(instance_id, finish_id, {
        "execution_mode": "mixed",
        "used_skills": skills,
        "rationale": rationale or f"Executed by {sess['agent_id']}",
    })

    result = resp.get("result", "")
    if result == "next_node":
        # Update lease info if present
        next_contract = resp.get("next_contract", {})
        logger.info("node finished → next: %s", next_contract.get("current_node", {}).get("node_id", "?"))
    elif result == "approved":
        # Task complete, clean up instance
        sess["instances"].pop(instance_id, None)
        logger.info("task completed: instance=%s", instance_id)

    return json.dumps(resp)


@mcp.tool()
async def matrix_status(session_key: str = "") -> str:
    """Check Matrix MCP Server status and active sessions.

    Args:
        session_key: Optional, show details for specific session
    """
    if session_key and session_key in _sessions:
        sess = _sessions[session_key]
        return json.dumps({
            "agent_id": sess["agent_id"],
            "caller_id": sess["caller_id"],
            "framework": sess["framework"],
            "model": sess["model"],
            "active_instances": len(sess["instances"]),
            "instances": {k: v["task_id"] for k, v in sess["instances"].items()},
        })

    return json.dumps({
        "status": "ok",
        "matrix_url": MATRIX_BASE,
        "active_sessions": len(_sessions),
        "tools": ["matrix_auth", "matrix_claim_task", "matrix_get_contract",
                  "matrix_submit_artifact", "matrix_finish_node", "matrix_status"],
    })


# --- Entry point ---

if __name__ == "__main__":
    port = CONFIG["server"]["port"]
    host = CONFIG["server"]["host"]
    logger.info(f"Starting Matrix MCP Server on {host}:{port}")
    logger.info(f"Matrix API: {MATRIX_BASE}")
    logger.info("Identity model: caller × framework × model")
    logger.info("Tools: auth → claim_task → submit_artifact → finish_node")
    mcp.run(transport="streamable-http")
