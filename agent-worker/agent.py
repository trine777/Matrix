from __future__ import annotations
"""
Matrix Agent Worker — LangGraph + Kimi k2.5

Architecture:
  Matrix: defines workflow (room → nodes → skills), quality gates, lifecycle
  LangGraph: manages agent reasoning loop (ReAct), tool calls, web search
  Kimi k2.5: LLM with built-in web search

Usage:
  python agent.py <task_id>

Env vars:
  MATRIX_API    — Matrix API base URL (default: https://matrix-os.fly.dev)
  KIMI_API_KEY  — Moonshot API key
  AGENT_ID      — agent identity (default: agent-seo-writer)
  AGENT_CRED    — agent credential (default: seo-writer-hash)
  ROOM_ID       — room definition (default: room-seo-engine-v1)
"""

import os
import sys
import json
import time
import httpx
from typing import Annotated, TypedDict, Optional
from datetime import datetime

from langchain_openai import ChatOpenAI
from langchain_core.messages import SystemMessage, HumanMessage
from langchain_core.tools import tool
from langgraph.graph import StateGraph, START, END
from langgraph.graph.message import add_messages
from langgraph.prebuilt import ToolNode

# ── Config ──

MATRIX_API = os.environ.get("MATRIX_API", "https://matrix-os.fly.dev")
KIMI_API_KEY = os.environ.get("KIMI_API_KEY", "")
AGENT_ID = os.environ.get("AGENT_ID", "agent-seo-writer")
AGENT_CRED = os.environ.get("AGENT_CRED", "seo-writer-hash")
ROOM_ID = os.environ.get("ROOM_ID", "room-seo-engine-v1")

http = httpx.Client(timeout=60)


def log(msg: str):
    print(f"[{datetime.now().strftime('%H:%M:%S')}] {msg}")


# ── Matrix API helpers ──

def matrix_post(path: str, body: dict) -> dict:
    resp = http.post(f"{MATRIX_API}{path}", json=body)
    return resp.json()


def matrix_get(path: str):
    resp = http.get(f"{MATRIX_API}{path}")
    if resp.status_code != 200:
        return None
    return resp.json()


# ── Tools for the agent ──

@tool
def web_search(query: str) -> str:
    """Search the web for real-time information, data, statistics, and sources.
    Use this to find real citations and data points for the article.
    Returns search results as text."""
    # Use Kimi's built-in search via a separate call
    resp = http.post(
        "https://api.moonshot.cn/v1/chat/completions",
        headers={"Authorization": f"Bearer {KIMI_API_KEY}"},
        json={
            "model": "kimi-k2.5",
            "temperature": 0.6,
            "max_tokens": 2000,
            "tools": [{"type": "builtin_function", "function": {"name": "$web_search"}}],
            "thinking": {"type": "disabled"},
            "messages": [
                {"role": "system", "content": "Search the web and return factual results with source URLs."},
                {"role": "user", "content": [{"type": "text", "text": f"Search for: {query}. Return the key facts, data points, and source URLs you find."}]},
            ],
        },
        timeout=120,
    )
    if resp.status_code != 200:
        return f"Search failed: {resp.status_code}"

    data = resp.json()
    choice = data["choices"][0]

    # Handle tool_calls loop
    messages = [
        {"role": "system", "content": "Search the web and return factual results with source URLs."},
        {"role": "user", "content": [{"type": "text", "text": f"Search for: {query}. Return the key facts, data points, and source URLs you find."}]},
    ]

    if choice["finish_reason"] == "tool_calls" and choice["message"].get("tool_calls"):
        messages.append(choice["message"])
        for tc in choice["message"]["tool_calls"]:
            messages.append({"role": "tool", "tool_call_id": tc["id"], "content": tc["function"].get("arguments", "{}")})

        # Second call to get actual results
        for retry in range(3):
            resp2 = http.post(
                "https://api.moonshot.cn/v1/chat/completions",
                headers={"Authorization": f"Bearer {KIMI_API_KEY}"},
                json={
                    "model": "kimi-k2.5",
                    "temperature": 0.6,
                    "max_tokens": 2000,
                    "tools": [{"type": "builtin_function", "function": {"name": "$web_search"}}],
                    "thinking": {"type": "disabled"},
                    "messages": messages,
                },
                timeout=120,
            )
            if resp2.status_code == 429:
                time.sleep((retry + 1) * 10)
                continue
            if resp2.status_code == 200:
                data2 = resp2.json()
                return data2["choices"][0]["message"].get("content", "No results")
            break

    return choice["message"].get("content", "No results")


# ── LangGraph state ──

class AgentState(TypedDict):
    messages: Annotated[list, add_messages]
    node_id: str
    artifact: str
    done: bool


# ── Build agent graph ──

def build_agent():
    """Build a ReAct agent with web search tool."""
    llm = ChatOpenAI(
        model="kimi-k2.5",
        api_key=KIMI_API_KEY,
        base_url="https://api.moonshot.cn/v1",
        temperature=0.6,
        max_tokens=8000,
        extra_body={"thinking": {"type": "disabled"}},
    )

    tools = [web_search]
    llm_with_tools = llm.bind_tools(tools)

    def agent_node(state: AgentState):
        response = llm_with_tools.invoke(state["messages"])
        return {"messages": [response]}

    def should_continue(state: AgentState):
        last_msg = state["messages"][-1]
        if hasattr(last_msg, "tool_calls") and last_msg.tool_calls:
            return "tools"
        return "end"

    tool_node = ToolNode(tools)

    graph = StateGraph(AgentState)
    graph.add_node("agent", agent_node)
    graph.add_node("tools", tool_node)
    graph.add_edge(START, "agent")
    graph.add_conditional_edges("agent", should_continue, {"tools": "tools", "end": END})
    graph.add_edge("tools", "agent")

    return graph.compile()


# ── Contract-driven node executor ──

def execute_node(agent, contract: dict, upstream_data: dict) -> str:
    """Execute a single node by reading the contract and invoking the agent."""
    node = contract["current_node"]
    cell = contract["cell"]
    task_input = contract.get("input", {}).get("task_input", {})
    upstream_artifacts = contract.get("input", {}).get("upstream_artifacts", {})
    skills = cell.get("skills", [])

    # Build system prompt from contract
    system_parts = [
        f"You are an AI agent executing node '{node['node_id']}' in a workflow.",
        f"Cell: {cell['cell_id']} | Goal: {cell.get('goal', 'execute')}",
        f"\nTASK INPUT:\n{json.dumps(task_input, ensure_ascii=False, indent=2)}",
    ]

    if upstream_artifacts:
        # Only include metadata, not full content (too large)
        upstream_summary = {k: {"type": v.get("artifact_type", ""), "keys": list(v.get("content", {}).keys()) if isinstance(v.get("content"), dict) else "text"} for k, v in upstream_artifacts.items()}
        system_parts.append(f"\nUPSTREAM NODES COMPLETED: {json.dumps(upstream_summary, ensure_ascii=False)}")

    if upstream_data:
        # Include previous node outputs (summarized)
        for nid, data in upstream_data.items():
            if isinstance(data, str) and len(data) > 500:
                system_parts.append(f"\nPrevious node '{nid}' output: [{len(data)} chars, article content]")
            else:
                summary = json.dumps(data, ensure_ascii=False)[:800] if isinstance(data, dict) else str(data)[:800]
                system_parts.append(f"\nPrevious node '{nid}' output: {summary}")

    system_prompt = "\n".join(system_parts)

    # Build user prompt from skill definitions
    user_parts = [f"Execute node '{node['node_id']}'. Here are your skills:\n"]

    for skill in skills:
        expr = skill.get("skeleton", {}).get("expression", {})
        if expr.get("prompt"):
            user_parts.append(f"### Skill: {skill['skill_id']}")
            user_parts.append(f"Purpose: {skill.get('name', '')}")
            sys_prompt = expr["prompt"].get("system", "")
            if sys_prompt:
                # Truncate long prompts
                user_parts.append(f"Instructions:\n{sys_prompt[:1200]}\n")

    # Add output requirements
    is_article = "article" in node["node_id"] or "write" in node["node_id"]
    is_deliver = "deliver" in node["node_id"]
    is_optimize = "optim" in node["node_id"]

    if is_article:
        lang = task_input.get("language", "en")
        topic = task_input.get("topic", "")
        wc = task_input.get("word_count", 4000)
        user_parts.append(f"""
OUTPUT INSTRUCTIONS:
Write a complete {wc}-word SEO article in {"Chinese" if lang == "zh" else "English"}.
Topic: {topic}

CRITICAL REQUIREMENTS:
1. Use the web_search tool to find real data, statistics, and sources BEFORE writing
2. Make at least 3 searches on different aspects of the topic
3. Every factual claim must cite a real source: [Source Name](URL)
4. At least 6 ## headings
5. At least 15 real citations throughout
6. Output raw Markdown text, NOT JSON
""")
    elif is_deliver:
        user_parts.append("\nOUTPUT: Return JSON: {\"primary_output\": {\"task_id\": \"" + contract["task_id"] + "\", \"format\": \"markdown\", \"status\": \"delivered\"}}")
    elif is_optimize:
        user_parts.append("\nOUTPUT: Return the optimized content. If the previous node produced an article, return it with any improvements. Wrap in JSON with an 'optimized_output' field containing the text.")
    else:
        required = contract.get("constraints", {}).get("output_required_fields", [])
        if required:
            user_parts.append(f"\nOUTPUT: Return valid JSON with these required fields: {', '.join(required)}")
        else:
            user_parts.append("\nOUTPUT: Return valid JSON with your analysis results.")

    user_prompt = "\n".join(user_parts)

    # Run agent
    result = agent.invoke({
        "messages": [
            SystemMessage(content=system_prompt),
            HumanMessage(content=user_prompt),
        ],
        "node_id": node["node_id"],
        "artifact": "",
        "done": False,
    })

    # Extract final content from last AI message
    for msg in reversed(result["messages"]):
        if hasattr(msg, "content") and msg.content and not hasattr(msg, "tool_calls"):
            return msg.content
        if hasattr(msg, "content") and msg.content and hasattr(msg, "tool_calls") and not msg.tool_calls:
            return msg.content

    return ""


def parse_artifact(raw: str, node_id: str, contract: dict) -> tuple[dict, str]:
    """Parse agent output into artifact content and type."""
    is_article = "article" in node_id or "write" in node_id
    is_deliver = "deliver" in node_id
    is_optimize = "optim" in node_id

    if is_article:
        article = raw.replace("```markdown\n", "").replace("```\n", "").replace("```", "").strip()
        return {"article_draft": article, "final_output": article}, "seo_article"
    elif is_deliver:
        return {"primary_output": {"task_id": contract["task_id"], "format": "markdown", "status": "delivered"}}, "delivery_manifest"
    elif is_optimize:
        text = raw.replace("```markdown\n", "").replace("```\n", "").replace("```", "").strip()
        # Try JSON parse
        try:
            parsed = json.loads(text)
            if "optimized_output" in parsed:
                return parsed, "content_optimization"
        except json.JSONDecodeError:
            pass
        return {"optimized_output": text}, "content_optimization"
    else:
        # Try JSON
        try:
            cleaned = raw.replace("```json\n", "").replace("```\n", "").replace("```", "").strip()
            return json.loads(cleaned), "keyword_strategy"
        except json.JSONDecodeError:
            required = contract.get("constraints", {}).get("output_required_fields", [])
            content = {f: raw for f in required} if required else {"output": raw}
            return content, "node_output"


# ── Main pipeline ──

def run_pipeline(task_id: str):
    log(f"Processing {task_id}")

    agent = build_agent()

    # Verify agent
    matrix_post("/api/plugin/request-plugin", {
        "room_definition_id": ROOM_ID, "agent_id": AGENT_ID, "credentials": AGENT_CRED,
    })

    # Enter room
    enter = matrix_post("/api/plugin/enter-room", {
        "task_id": task_id,
        "room_definition_id": ROOM_ID,
        "agent_id": AGENT_ID,
        "enter_room_request_id": f"enter-{task_id}-{int(time.time())}",
    })

    if "detail" in enter and "instance_id" not in enter:
        log(f"  Enter failed: {enter['detail']}")
        return enter["detail"]

    instance_id = enter["instance_id"]
    seat_id = enter["seat_id"]
    lease_gen = enter.get("lease_generation", 1)
    contract = enter["contract"]

    log(f"  Instance: {instance_id}")

    upstream_data = {}
    node_count = 0

    while True:
        node_count += 1
        node_id = contract["current_node"]["node_id"]
        skills = [s["skill_id"] for s in contract.get("cell", {}).get("skills", [])]
        log(f"  [{node_count}] {node_id} ({len(skills)} skills)")

        retries = 0
        while True:
            # Heartbeat
            matrix_post("/api/plugin/heartbeat", {
                "seat_id": seat_id, "agent_id": AGENT_ID,
                "instance_id": instance_id, "lease_generation": lease_gen,
            })

            # Execute via LangGraph agent
            raw_output = execute_node(agent, contract, upstream_data)
            artifact_content, artifact_type = parse_artifact(raw_output, node_id, contract)

            # Submit artifact
            req_id = f"{task_id}-{node_id}-{int(time.time())}"
            matrix_post("/api/plugin/submit-artifact", {
                "instance_id": instance_id,
                "node_id": node_id,
                "artifact_type": artifact_type,
                "content": artifact_content,
                "submit_request_id": f"sub-{req_id}",
            })

            # Finish node
            result = matrix_post("/api/plugin/finish-node", {
                "instance_id": instance_id,
                "finish_request_id": f"fin-{req_id}",
                "execution_summary": {
                    "execution_mode": "automated",
                    "used_skills": skills,
                    "upstream_consumed": list(contract.get("input", {}).get("upstream_artifacts", {}).keys()),
                    "deviations": [],
                    "rationale": f"LangGraph agent executed {len(skills)} skills via Kimi k2.5",
                },
            })

            status = result.get("result", "error")
            reasons = result.get("failure_reasons", [])
            log(f"  [{node_count}] Result: {status}" + (f" — {', '.join(reasons)}" if reasons else ""))

            if status == "retry" and retries < 2:
                retries += 1
                log(f"  [{node_count}] Retrying ({retries}/2)...")
                continue

            # Save for downstream
            upstream_data[node_id] = artifact_content if not isinstance(raw_output, str) or len(raw_output) < 500 else raw_output
            break

        if status == "next_node" and "next_contract" in result:
            contract = result["next_contract"]
            continue

        log(f"Pipeline finished: {status}")
        return status


if __name__ == "__main__":
    if len(sys.argv) < 2:
        print("Usage: python agent.py <task_id>")
        sys.exit(1)

    task_id = sys.argv[1]
    log(f"LangGraph Agent Worker")
    log(f"  Matrix: {MATRIX_API}")
    log(f"  LLM: Kimi k2.5 + web search tool")

    result = run_pipeline(task_id)
    log(f"Done: {result}")
    sys.exit(0 if result == "pending_review" else 1)
