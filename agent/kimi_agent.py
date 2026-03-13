"""Matrix Agent — Kimi K2.5 + LangGraph 执行器

agent 自带判断层：
  skill prompt (合同) + agent prompt (角色/约束) → 模型
  → 解析输出 → 验证（字数/字段） → 不合格自动重试

Usage:
    python agent/kimi_agent.py room-xxx password
"""

from __future__ import annotations

import json
import re
import sys
import os
from typing import Any, TypedDict

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from openai import OpenAI
from langgraph.graph import StateGraph, END
from matrix_client import MatrixClient


def log(msg: str):
    print(msg, flush=True)


KIMI_API_KEY = "sk-5fKaa2rnwNJCzPmBPt0RplVjcrq908AxtsRib6XtqUCMcOui"
KIMI_BASE_URL = "https://api.moonshot.cn/v1"
KIMI_MODEL = "kimi-k2.5"

MATRIX_URL = os.environ.get("MATRIX_URL", "http://192.168.31.206:8000")

MAX_RETRIES = 2


# ── Agent Prompt ──────────────────────────────────────────────

AGENT_SYSTEM = """你是 Matrix 工作流的执行 agent。严格按照下方 SKILL 指令产出内容。"""


# ── State ─────────────────────────────────────────────────────

class AgentState(TypedDict):
    contract: dict
    skill_system: str
    skill_user: str
    raw_output: str
    result: dict
    errors: list[str]
    retry_count: int


# ── Graph Nodes ───────────────────────────────────────────────

def build_prompt(state: AgentState) -> dict:
    """从合同构建 skill prompt，组合 agent prompt。"""
    contract = state["contract"]
    required_fields = contract["output"]["required_fields"]
    retry = state.get("retry_count", 0)

    log(f"  │  [build_prompt] retry={retry}")

    skill_main = contract.get("skills", {}).get("main", {})
    expression = skill_main.get("expression", {}) if skill_main else {}
    templates = expression.get("templates", [])

    upstream = contract.get("_upstream")
    context = contract.get("_context", {})

    # 分隔符格式
    field_markers = "\n".join(f"---{f}---\n{f}的内容" for f in required_fields)
    separator_fmt = f"\n\n输出格式：用分隔符标记每个字段，直接写 markdown，不要 JSON：\n{field_markers}"

    if templates:
        t = templates[0]
        skill_system = t.get("content", "")
        params = t.get("parameters", [])
        skill_user = params[0].get("user_template", "") if params else ""
        log(f"  │  [build_prompt] skill template found, content={len(skill_system)}chars")

        # 填充变量 — 先处理内置变量，再通用解析上下文变量
        if "{materials}" in skill_user:
            mat = json.dumps(upstream, ensure_ascii=False)[:30000] if upstream else "(无材料)"
            skill_user = skill_user.replace("{materials}", mat)
            log(f"  │  [build_prompt] filled {{materials}} {len(mat)}chars")
        if "{upstream}" in skill_user:
            up = json.dumps(upstream, ensure_ascii=False)[:15000] if upstream else "(无上游)"
            skill_user = skill_user.replace("{upstream}", up)
            log(f"  │  [build_prompt] filled {{upstream}} {len(up)}chars")

        # 通用上下文变量解析：{节点名} → _context[节点名]
        for var_name in re.findall(r'\{([^}]+)\}', skill_user):
            if var_name in ("materials", "upstream"):
                continue  # 已处理
            if var_name in context:
                val = json.dumps(context[var_name], ensure_ascii=False)[:15000]
                skill_user = skill_user.replace(f"{{{var_name}}}", val)
                log(f"  │  [build_prompt] filled {{{var_name}}} {len(val)}chars")
    else:
        name = contract["name"]
        description = contract.get("description", "")
        artifact_type = contract["output"]["artifact_type"]
        skill_system = f"你正在执行工作流节点「{name}」。任务：{description}"
        parts = [f"产出类型：{artifact_type}。"]
        if upstream:
            parts.append(f"\n上游产出：\n{json.dumps(upstream, ensure_ascii=False)[:15000]}")
        if context:
            parts.append(f"\n前序上下文：\n{json.dumps(context, ensure_ascii=False)[:10000]}")
        skill_user = "\n".join(parts)
        log(f"  │  [build_prompt] no skill, generic prompt")

    # 组合: agent prompt + skill prompt + format
    system = f"{AGENT_SYSTEM}\n\n--- SKILL 指令 ---\n{skill_system}{separator_fmt}"

    # 重试时附加错误反馈
    errors = state.get("errors", [])
    if errors:
        feedback = "\n".join(f"- {e}" for e in errors)
        skill_user += f"\n\n⚠️ 上次输出不合格，请修正：\n{feedback}\n请重新输出。"
        log(f"  │  [build_prompt] appended {len(errors)} error(s) as feedback")

    log(f"  │  [build_prompt] system={len(system)}chars user={len(skill_user)}chars")
    return {"skill_system": system, "skill_user": skill_user}


def call_model(state: AgentState) -> dict:
    """调用 Kimi K2.5。"""
    log(f"  │  [call_model] sending to {KIMI_MODEL}...")
    client = OpenAI(api_key=KIMI_API_KEY, base_url=KIMI_BASE_URL)
    completion = client.chat.completions.create(
        model=KIMI_MODEL,
        messages=[
            {"role": "system", "content": state["skill_system"]},
            {"role": "user", "content": state["skill_user"]},
        ],
        temperature=1,
        max_tokens=16384,
    )
    choice = completion.choices[0]
    reasoning = getattr(choice.message, "reasoning_content", None)
    if reasoning:
        log(f"  │  [call_model] thinking: {len(reasoning)}chars")
    raw = choice.message.content
    log(f"  │  [call_model] response: {len(raw)}chars")
    log(f"  │  [call_model] preview: {raw[:120]}...")
    return {"raw_output": raw}


def parse_output(state: AgentState) -> dict:
    """解析模型输出为 dict。"""
    raw = state["raw_output"]
    required_fields = state["contract"]["output"]["required_fields"]

    result = _parse_sections(raw, required_fields)
    if result:
        log(f"  │  [parse] mode=SECTIONS")
        return {"result": result}

    result = _parse_json(raw, required_fields)
    log(f"  │  [parse] mode=JSON_FALLBACK")
    return {"result": result}


def validate(state: AgentState) -> dict:
    """验证输出结构完整性（不检查内容质量，那是 skill 的职责）。"""
    result = state["result"]
    required_fields = state["contract"]["output"]["required_fields"]
    errors = []
    retry = state.get("retry_count", 0) + 1

    log(f"  │  [validate] round={retry}")
    for f in required_fields:
        val = result.get(f, "")
        vlen = len(val) if isinstance(val, str) else len(json.dumps(val, ensure_ascii=False))
        tag = "OK"
        if vlen == 0 or val == f"[未提取: {f}]":
            tag = "MISSING"
            errors.append(f"字段 '{f}' 缺失或为空")
        log(f"  │  [validate] {f}: {vlen}chars [{tag}]")

    if errors:
        log(f"  │  [validate] FAIL: {errors}")
    else:
        log(f"  │  [validate] PASS")

    return {"errors": errors, "retry_count": retry}


def should_retry(state: AgentState) -> str:
    """决定是否重试。"""
    if not state.get("errors"):
        return "done"
    if state.get("retry_count", 0) >= MAX_RETRIES:
        log(f"  │  [route] retries exhausted ({MAX_RETRIES}), accepting")
        return "done"
    log(f"  │  [route] → retry")
    return "retry"


# ── Graph ─────────────────────────────────────────────────────

def build_graph() -> Any:
    g = StateGraph(AgentState)
    g.add_node("build_prompt", build_prompt)
    g.add_node("call_model", call_model)
    g.add_node("parse_output", parse_output)
    g.add_node("validate", validate)

    g.set_entry_point("build_prompt")
    g.add_edge("build_prompt", "call_model")
    g.add_edge("call_model", "parse_output")
    g.add_edge("parse_output", "validate")
    g.add_conditional_edges("validate", should_retry, {
        "done": END,
        "retry": "build_prompt",
    })
    return g.compile()


# ── Parsing helpers ───────────────────────────────────────────

def _parse_sections(text: str, required_fields: list[str]) -> dict | None:
    found_any = any(f"---{f}---" in text for f in required_fields)
    if not found_any:
        return None
    result = {}
    for f in required_fields:
        marker = f"---{f}---"
        start = text.find(marker)
        if start == -1:
            continue
        start += len(marker)
        next_start = len(text)
        for other_f in required_fields:
            if other_f == f:
                continue
            pos = text.find(f"---{other_f}---", start)
            if pos != -1 and pos < next_start:
                next_start = pos
        result[f] = text[start:next_start].strip()
    for f in required_fields:
        if f not in result:
            result[f] = f"[未提取: {f}]"
    return result


def _parse_json(text: str, required_fields: list[str]) -> dict:
    if "```json" in text:
        text = text.split("```json")[1].split("```")[0]
    elif "```" in text:
        parts = text.split("```")
        if len(parts) >= 3:
            text = parts[1]
    text = text.strip()
    try:
        result = json.loads(text)
        if isinstance(result, dict):
            for f in required_fields:
                if f not in result:
                    result[f] = f"[待补充: {f}]"
            return result
    except json.JSONDecodeError:
        pass
    return {f: text[:3000] for f in required_fields}


# ── Worker (Matrix interface) ─────────────────────────────────

graph = build_graph()


def worker(contract: dict) -> dict:
    """Matrix worker — 用 LangGraph 执行单个节点。"""
    name = contract["name"]
    step_id = contract.get("step_id", "?")
    required_fields = contract["output"]["required_fields"]
    artifact_type = contract["output"]["artifact_type"]
    has_skill = bool(contract.get("skills", {}).get("main", {}).get("expression", {}).get("templates"))

    log(f"\n  ┌─ Node: {name}")
    log(f"  │  step_id:      {step_id}")
    log(f"  │  artifact_type: {artifact_type}")
    log(f"  │  required:      {required_fields}")
    log(f"  │  skill:         {'YES' if has_skill else 'NO'}")

    state = graph.invoke({
        "contract": contract,
        "skill_system": "",
        "skill_user": "",
        "raw_output": "",
        "result": {},
        "errors": [],
        "retry_count": 0,
    })

    result = state["result"]
    retries = state["retry_count"] - 1
    had_errors = bool(state.get("errors"))
    log(f"  └─ Done: {name} (retries={retries}, final_pass={'NO' if had_errors else 'YES'})")
    return result


# ── Main ──────────────────────────────────────────────────────

def main():
    if len(sys.argv) < 3:
        log("Usage: python agent/kimi_agent.py <room_id> <password>")
        sys.exit(1)

    room_id = sys.argv[1]
    password = sys.argv[2]

    log(f"Matrix: {MATRIX_URL}")
    log(f"Model:  {KIMI_MODEL}")
    log(f"Room:   {room_id}")
    log("")

    m = MatrixClient(MATRIX_URL)
    result = m.run(room_id, password, worker, agent_id="kimi-k2.5")

    log(f"\nResult: {result}")
    m.close()


if __name__ == "__main__":
    main()
