"""
Matrix Agent Poller — watches for paid orders and revision requests,
triggers agent.py for execution.

Runs as a long-lived process. Checks landing server for:
1. Orders with status "paid" → create Matrix task → run agent
2. Orders with status "revision_requested" → create revision task → run agent

Usage:
  python poller.py

Env vars:
  LANDING_API   — Landing server URL (default: https://windborne-landing.fly.dev)
  ADMIN_TOKEN   — Admin token for orders API
  MATRIX_API    — Matrix API URL
  KIMI_API_KEY  — Moonshot API key
  POLL_INTERVAL — seconds between polls (default: 30)
"""

import os
import sys
import json
import time
import subprocess
import httpx
from datetime import datetime

LANDING_API = os.environ.get("LANDING_API", "https://windborne-landing.fly.dev")
ADMIN_TOKEN = os.environ.get("ADMIN_TOKEN", "windborne-local-dev")
MATRIX_API = os.environ.get("MATRIX_API", "https://matrix-os.fly.dev")

# D34 admin auth: required for /api/admin/* once prod flips warn → enforce.
MATRIX_ADMIN_TOKEN = os.environ.get("MATRIX_ADMIN_TOKEN", "")
MATRIX_CALLER_ID = os.environ.get("MATRIX_CALLER_ID", "agent-poller")
MATRIX_FRAMEWORK = os.environ.get("MATRIX_FRAMEWORK", "python-httpx")
MATRIX_MODEL = os.environ.get("MATRIX_MODEL", "n/a")


def admin_headers() -> dict:
    h = {
        "X-Caller-ID": MATRIX_CALLER_ID,
        "X-Framework": MATRIX_FRAMEWORK,
        "X-Model": MATRIX_MODEL,
    }
    if MATRIX_ADMIN_TOKEN:
        h["Authorization"] = f"Bearer {MATRIX_ADMIN_TOKEN}"
    return h
KIMI_API_KEY = os.environ.get("KIMI_API_KEY", "")
POLL_INTERVAL = int(os.environ.get("POLL_INTERVAL", "30"))
ROOM_ID = os.environ.get("ROOM_ID", "room-seo-engine-v1")

http = httpx.Client(timeout=30)
SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))


def log(msg: str):
    print(f"[{datetime.now().strftime('%H:%M:%S')}] {msg}", flush=True)


def get_orders():
    try:
        resp = http.get(
            f"{LANDING_API}/api/landing/orders",
            headers={"Authorization": f"Bearer {ADMIN_TOKEN}"},
        )
        if resp.status_code != 200:
            return []
        return resp.json().get("orders", [])
    except Exception as e:
        log(f"  Error fetching orders: {e}")
        return []


def update_order(order_id: str, updates: dict):
    """Update order fields on the landing server."""
    # We'll use a simple PATCH-like endpoint. For now, read-modify-write via SSH
    # would work for Fly, but let's add a proper API endpoint instead.
    # For now, the agent will update via the revision flow.
    pass


def create_matrix_task(task_id: str, topic: str, language: str, audience: str,
                        word_count: int, notes: str = "", reference_files=None):
    """Create and accept a Matrix task."""
    payload = {
        "task_id": task_id,
        "task_type": "seo_content",
        "requester_id": "agent:poller",
        "idempotency_key": f"ik-{task_id}",
        "input_payload": {
            "topic": topic,
            "language": language,
            "audience": audience or "auto",
            "style": "professional",
            "word_count": word_count,
            "source": "agent_poller",
            "notes": notes,
        },
    }
    if reference_files:
        payload["input_payload"]["reference_files"] = reference_files

    resp = http.post(f"{MATRIX_API}/api/admin/create-task", json=payload, headers=admin_headers())
    if resp.status_code != 200:
        log(f"  Create task failed: {resp.text}")
        return False

    resp2 = http.post(
        f"{MATRIX_API}/api/admin/accept-task",
        json={"task_id": task_id, "room_definition_id": ROOM_ID},
        headers=admin_headers(),
    )
    if resp2.status_code != 200:
        log(f"  Accept task failed: {resp2.text}")
        return False

    return True


def run_agent(task_id: str) -> bool:
    """Run agent.py as subprocess."""
    env = {
        **os.environ,
        "MATRIX_API": MATRIX_API,
        "KIMI_API_KEY": KIMI_API_KEY,
    }
    result = subprocess.run(
        [sys.executable, os.path.join(SCRIPT_DIR, "agent.py"), task_id],
        env=env,
        capture_output=True,
        text=True,
        timeout=900,  # 15 min max
    )
    for line in result.stdout.strip().split("\n"):
        if line:
            log(f"  agent: {line}")
    if result.returncode != 0:
        for line in result.stderr.strip().split("\n")[-5:]:
            if line:
                log(f"  agent err: {line}")
        return False
    return True


def get_deliverable_text(task_id: str) -> str:
    """Fetch delivered article text from Matrix."""
    try:
        resp = http.get(f"{MATRIX_API}/api/review/deliverable/{task_id}/download")
        if resp.status_code == 200:
            return resp.text
    except:
        pass
    return ""


def process_paid_order(order: dict):
    """Process a newly paid order."""
    order_id = order["order_id"]
    task_id = order.get("task_id")

    if not task_id:
        log(f"  No task_id for {order_id}, skipping")
        return

    log(f"  Running agent for {task_id}...")
    success = run_agent(task_id)
    log(f"  Agent result: {'success' if success else 'failed'}")


def process_revision(order: dict):
    """Process a revision request — create new task with feedback."""
    order_id = order["order_id"]
    original_task_id = order.get("task_id")
    revisions = order.get("revisions", [])
    rev_num = len(revisions)

    if rev_num == 0:
        log(f"  No revision feedback for {order_id}")
        return

    latest_feedback = revisions[-1].get("feedback", "")
    log(f"  Revision #{rev_num} for {order_id}: {latest_feedback[:60]}...")

    # Get the original (or previous revision) article
    # Check if there are previous version task_ids
    versions = order.get("versions", [])
    prev_task_id = versions[-1] if versions else original_task_id
    original_article = get_deliverable_text(prev_task_id) if prev_task_id else ""

    # Create new revision task
    rev_task_id = f"task-landing-{order_id}-rev{rev_num}"
    topic = order.get("topic", "")
    language = order.get("language", "en")
    audience = order.get("audience", "auto")
    word_count = int(order.get("word_count", 4000))

    revision_notes = f"REVISION #{rev_num}. User feedback: {latest_feedback}\n\nRevise the article based on this feedback. Keep the parts that are good, fix what the user asked for."

    reference_files = []
    if original_article:
        reference_files.append({
            "name": f"previous_version_v{rev_num}.md",
            "content": original_article[:50000],  # Truncate if huge
        })

    log(f"  Creating revision task: {rev_task_id}")
    if not create_matrix_task(
        rev_task_id, topic, language, audience, word_count,
        notes=revision_notes, reference_files=reference_files,
    ):
        log(f"  Failed to create revision task")
        return

    log(f"  Running agent for revision...")
    success = run_agent(rev_task_id)

    if success:
        log(f"  Revision #{rev_num} complete: {rev_task_id}")
        # The landing server needs to know about this new version
        # We'll update via a new API endpoint
        try:
            http.post(
                f"{LANDING_API}/api/order/{order_id}/version",
                json={"task_id": rev_task_id, "revision": rev_num},
                headers={"Authorization": f"Bearer {ADMIN_TOKEN}"},
            )
        except:
            pass
    else:
        log(f"  Revision agent failed")


def poll():
    orders = get_orders()
    if not orders:
        return

    for order in orders:
        status = order.get("status", "")

        if status == "paid":
            log(f"Found paid order: {order['order_id']}")
            process_paid_order(order)

        elif status == "revision_requested":
            log(f"Found revision request: {order['order_id']}")
            process_revision(order)


if __name__ == "__main__":
    log("Poller started")
    log(f"  Landing: {LANDING_API}")
    log(f"  Matrix: {MATRIX_API}")
    log(f"  Poll interval: {POLL_INTERVAL}s")

    while True:
        try:
            poll()
        except Exception as e:
            log(f"Poll error: {e}")
        time.sleep(POLL_INTERVAL)
