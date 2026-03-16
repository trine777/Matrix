# 09 源码 → 功能映射

## 核心模块

| 文件 | 行数 | 职责 |
|------|------|------|
| `src/models.py` | ~400 | 12 enum + 20+ Pydantic model（所有实体定义）|
| `src/engine.py` | ~270 | TASK_MACHINE, SEAT_MACHINE, generate_task_contract(), run_structural_validation() |
| `src/store.py` | ~500 | 四层目录持久化 + 原子写入 + heal() 崩溃恢复 |
| `src/app.py` | ~100 | FastAPI 入口 + 中间件（请求日志 + POST 自动保存）|

## API 层

| 文件 | 端点数 | 职责 |
|------|--------|------|
| `src/api/admin.py` | 25 | 资产注册 + 房间管理 + 任务管理 + demo |
| `src/api/plugin.py` | 13 | 认证握手 + 执行循环 + 座位管理 |
| `src/api/review.py` | 4 | 审核决策 + 评分 + HTML 审核页 |
| `src/api/pixel.py` | 3 | 只读渲染 + 家具映射 + 动画状态 |

## 工具层

| 文件 | 职责 |
|------|------|
| `src/nail_compiler.py` | compile_organ() + deploy_compiled()：灵钉 → Workflow |
| `src/skill_loader.py` | nail_to_skill() + deploy_backend_forge()：旧格式加载 |
| `src/runner.py` | AdminRunner + AgentRunner + ReviewRunner：高层接口 |
| `src/memory.py` | on_task_closed() 钩子：任务关闭时记录经验 |
| `src/sdk.py` | MatrixSDK：Agent 侧调用封装 |

## 外部文件

| 文件 | 职责 |
|------|------|
| `matrix_client.py` | MatrixClient：单文件 SDK（deploy/run/approve）|
| `agent/kimi_agent.py` | LangGraph + Kimi K2.5 Agent 实现 |
| `acceptance_test.py` | 端到端验收测试 |
| `run_demo.py` | 演示脚本 |

## 依赖关系

```
models.py ← engine.py ← api/*.py
                ↑
            store.py ← app.py (middleware)

nail_compiler.py ← matrix_client.py (deploy_nail)
skill_loader.py  ← matrix_client.py (deploy_forge, legacy)

runner.py = api/*.py 的高层封装
sdk.py = plugin API 的 client 封装
```
