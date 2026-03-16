# 08 SDK 接口

## MatrixClient（三步生命周期）

```python
from matrix_client import MatrixClient

m = MatrixClient("http://host:port")

# ── 部署（三选一）──────────────────────

# 从灵钉部署
info = m.deploy_nail("/path/to/organ_dir")

# 批量部署整个冶坊
rooms = m.deploy_forge("/path/to/forge", families=["seo_engine"])

# 手动部署
info = m.deploy("Room Name", "password", [
    {"name": "Step1", "artifact_type": "draft",
     "required_fields": ["title", "body"], "input_source": "external"},
    {"name": "Step2", "artifact_type": "report",
     "required_fields": ["summary"]},
])

# ── 执行 ────────────────────────────

result = m.run(info["room_id"], info["password"], worker_fn)
# result = {task_id, state, artifacts_submitted, error}

# ── 审核 ────────────────────────────

m.approve(result["task_id"], score=4)
m.reject(result["task_id"], feedback="需要更多细节")
m.status(result["task_id"])
```

## Worker 函数签名

```python
def worker(contract: dict) -> dict:
    """
    入参 contract 包含:
      contract["name"]                          — 节点名
      contract["output"]["required_fields"]     — 必须返回的字段列表
      contract["output"]["artifact_type"]       — 制品类型
      contract["skills"]["main"]                — 主 Skill（含 prompt）
      contract["skills"]["attached"]            — 附加 Skill
      contract["_upstream"]                     — 上游节点 content（if any）
      contract["_context"]                      — {node_name: content} 所有前序

    出参:
      dict，必须包含 required_fields 中所有字段
      每个字段值需有实质内容（content_quality 要求总长 ≥ 100 chars）
    """
    fields = contract["output"]["required_fields"]
    return {f: produce(f, contract) for f in fields}
```

## run() 内部流程

```
request-plugin(room_id, credentials, agent_id)
enter-room(room_id, agent_id) → first task_contract

loop:
  fetch upstream artifact (if any)
  attach _context (all previous outputs)
  content = worker(contract)
  submit-artifact(step_id, artifact_type, content)
  finish-node(task_id)
    if pending_review → return
    if fail → re-fetch contract, continue
    if pass → use next_task_contract, continue
```

## 内部 SDK（Agent 侧）

```python
from src.sdk import MatrixSDK

sdk = MatrixSDK("http://host:port")
sdk.request_plugin(room_id, credentials)
sdk.enter_room(room_id, agent_id)
contract = sdk.get_task_contract()
sdk.submit_artifact(node_id, artifact_type, content)
result = sdk.finish_node()
```

## Runner（服务端高层接口）

```python
from src.runner import AdminRunner, AgentRunner, ReviewRunner

# 部署
info = AdminRunner.deploy(room_name, password, nodes)

# 执行
result = AgentRunner.run(room_id, password, worker)

# 审核
ReviewRunner.approve(task_id, score=4)
```
