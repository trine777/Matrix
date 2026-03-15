"""Matrix FastAPI application — entry point."""

import logging
import time
from pathlib import Path
from fastapi import FastAPI, Request, Response
from fastapi.responses import PlainTextResponse
from fastapi.middleware.cors import CORSMiddleware
from starlette.middleware.base import BaseHTTPMiddleware
from .api import admin, plugin, review, pixel
from .store import store

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(name)s] %(levelname)s %(message)s",
    datefmt="%H:%M:%S",
)
logger = logging.getLogger("matrix")


class _RequestLogMiddleware(BaseHTTPMiddleware):
    """Log every API request with timing."""
    async def dispatch(self, request: Request, call_next):
        if request.url.path in ("/", "/docs", "/openapi.json", "/agent-kit"):
            return await call_next(request)
        t0 = time.time()
        response: Response = await call_next(request)
        dt = (time.time() - t0) * 1000
        logger.info(
            "%s %s → %d (%.0fms)",
            request.method, request.url.path, response.status_code, dt,
        )
        return response


class _PersistMiddleware(BaseHTTPMiddleware):
    """Auto-save store after every successful POST (state mutation)."""
    async def dispatch(self, request: Request, call_next):
        response: Response = await call_next(request)
        if request.method == "POST" and response.status_code < 400:
            store.save()
        return response


app = FastAPI(
    title="Matrix",
    description="Room-Seat-OpenClaw Execution Governance Layer",
    version="0.1.0",
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

app.add_middleware(_PersistMiddleware)
app.add_middleware(_RequestLogMiddleware)

app.include_router(admin.router, prefix="/api/admin", tags=["admin"])
app.include_router(plugin.router, prefix="/api/plugin", tags=["plugin"])
app.include_router(review.router, prefix="/api/review", tags=["review"])
app.include_router(pixel.router, prefix="/api/pixel", tags=["pixel"])

# Serve pixel frontend static files
_pixel_dir = Path(__file__).parent.parent / "pixel"
if _pixel_dir.exists():
    from fastapi.staticfiles import StaticFiles
    app.mount("/pixel", StaticFiles(directory=str(_pixel_dir), html=True), name="pixel")


@app.on_event("startup")
async def startup_heal():
    """启动时自检：修复崩溃导致的状态不一致。"""
    store.heal()


@app.get("/")
async def root():
    return {
        "name": "Matrix",
        "version": "0.1.0",
        "endpoints": {
            "admin": "/api/admin",
            "plugin": "/api/plugin",
            "review": "/api/review",
            "docs": "/docs",
            "agent_kit": "/agent-kit",
        },
    }


@app.get("/agent-kit", response_class=PlainTextResponse)
async def agent_kit():
    """Everything a remote agent needs to connect — single fetch, no docs browse needed."""
    client_path = Path(__file__).parent.parent / "matrix_client.py"
    client_code = client_path.read_text() if client_path.exists() else "# matrix_client.py not found"
    return f"""# ══════════════════════════════════════════════════════════
# Matrix Agent Kit
# Fetch this once, then use httpx to interact with the API.
# ══════════════════════════════════════════════════════════

# ── QUICK START ──────────────────────────────────────────
#
# 1. pip install httpx
# 2. Save the CLIENT CODE section below as matrix_client.py
# 3. Run:
#
#   from matrix_client import MatrixClient
#   m = MatrixClient("{'{BASE_URL}'}")  # replace with actual URL
#
#   # Execute a task:
#   result = m.run("ROOM_ID", "PASSWORD", my_worker_function)
#
#   # my_worker_function receives a TaskContract dict, returns artifact content dict.
#   # The contract contains:
#   #   contract["name"]                              — node name
#   #   contract["description"]                       — what to do
#   #   contract["output"]["required_fields"]          — fields your output MUST have
#   #   contract["output"]["artifact_type"]            — artifact type to produce
#   #   contract["skills"]["main"]["expression"]       — execution prompts/templates
#   #   contract["skills"]["main"]["constraints"]      — input/output schemas
#   #   contract["skills"]["attached"]                 — additional skills (validators etc.)
#   #   contract["runtime"]["retry_count"]             — current retry count
#   #   contract["runtime"]["max_retries"]             — max retries allowed
#
#   # When all nodes pass, task enters pending_review.
#   # Reviewer calls: m.approve(task_id) or m.reject(task_id)

# ── API SUMMARY ──────────────────────────────────────────
#
# Admin (setup):
#   POST /api/admin/setup-demo              → quick 3-node demo
#   POST /api/admin/register-skill          → register a skill
#   POST /api/admin/create-node-template    → create node template
#   POST /api/admin/create-workflow         → create workflow
#   POST /api/admin/create-room             → create room
#   POST /api/admin/create-task             → create task
#
# Plugin (agent execution):
#   POST /api/plugin/request-plugin         → authenticate {{room_id, credentials}}
#   POST /api/plugin/enter-room             → enter room {{room_id, agent_id}}
#   GET  /api/plugin/task-contract/{{id}}     → get current contract
#   POST /api/plugin/submit-artifact        → submit work {{node_id, artifact_type, content, task_id}}
#   POST /api/plugin/finish-node            → finish node {{task_id}}
#   POST /api/plugin/input-ref              → get upstream artifact {{task_id, ref_id}}
#
# Review (human):
#   GET  /api/review/status/{{task_id}}       → see artifacts + state
#   POST /api/review/submit                 → approve/reject {{task_id, decision, feedback}}
#   POST /api/review/score                  → score {{task_id, score, comment}}
#
# ── CLIENT CODE ──────────────────────────────────────────

{client_code}
"""
