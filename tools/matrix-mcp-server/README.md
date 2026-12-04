# Matrix MCP Server

把 Matrix 的 Worker 协议暴露成 6 个 MCP 工具，任何 MCP 客户端（Claude Code / Codex / 自建 agent）都能零代码接入：

```
matrix_auth → matrix_claim_task → matrix_get_contract
→ matrix_submit_artifact → matrix_finish_node → matrix_status
```

## 配置（fail-closed）

仓库**不再携带可用默认口令**。只读 `MATRIX_ADMIN_SECRET` 环境变量：

```bash
export MATRIX_BASE_URL="http://127.0.0.1:8000"     # 可选，默认读 config.yaml
export MATRIX_ADMIN_SECRET="<你的 admin secret>"    # 必填，缺失/弱口令直接退出码 2
python3 server.py
```

弱口令（`admin-secret`、`changeme`、`secret` 等）会被拒绝，见 `settings.py`。

## 依赖

```bash
pip install "mcp[cli]" pyyaml
```

## 接入 Codex（示例）

`~/.codex/config.toml`：

```toml
[mcp_servers.matrix]
command = "python3"
args = ["/Users/trine/meme/Matrix/tools/matrix-mcp-server/server.py"]
env = { MATRIX_ADMIN_SECRET = "<你的 admin secret>", MATRIX_BASE_URL = "http://127.0.0.1:8000" }
```

## 测试

```bash
python3 -m unittest test_settings -v
```

## 相关

- 协议与工具语义：`docs/30-integration/`
- 质量门（含计划中的外挂命令校验）：`docs/40-governance/P1.2-quality-gate-command.md`
