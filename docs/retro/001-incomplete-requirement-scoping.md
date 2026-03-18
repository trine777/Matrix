# Retro 001: 需求分析未走完用户故事，遗漏 create-task 端点

Date: 2026-03-17
Severity: High
Phase: 需求分析
Related PR: #6 (execution contract — embed skills + closure validation)
Fix PR: #7 (create-task + accept-task endpoints, T1 guard)

---

## 1. 事实

> 以下描述的是 **PR #6 评审时的系统状态**（2026-03-17），不是当前仓库状态。
> 修复已在 PR #7 中完成。

用户需求："agent 是员工，在 seat 能执行 task"。

完整调用链（7 步，PR #6 评审时快照）：

```
create-task → accept-task → request-plugin → enter-room → get-contract → submit-artifact → finish-node
     ↑            ↑              ✓              ✓             ✓               ✓               ✓
   缺失         缺失           已有           已有          PR#6修          已有            已有
```

需求文档 `EXECUTION-CONTRACT-GAP.md` 只覆盖了 `get-contract` 这一环（contract 缺 skill 可执行定义），未识别出前两步完全缺失：
- `create-task`：sqlc 有 CreateTask 查询，但无 service 方法、无 HTTP 端点
- `accept-task`：状态机 T1 (created→accepted) 已定义，但无触发入口；enter-room 要求 task.status ∈ {accepted, assigned}

## 2. 根因

需求分析时**从技术断点出发，而非从用户故事出发**。

具体过程：

1. 用户说"agent 在 seat 能执行 task"
2. 分析者沿 `buildContract()` 代码路径往下查，发现 `TaskContractCell.SkillRefs` 只有 ID 没有定义
3. 认定这是唯一阻塞点，写需求、进 review
4. 四轮 review 均在 contract 数据结构和 closure validation 范围内讨论
5. 没有人退一步画完整调用链、逐个检查每个环节是否可用

### 2.1 需求评审方的遗漏

这次不只是需求分析遗漏，**需求评审也没有把用户故事打穿**。

评审过程中的实际失误：

1. 评审聚焦在已发现的技术 gap（contract 缺 skill 定义、closure validation）是否自洽
2. 没有要求需求文档先补一张“用户故事 → API 调用链”表
3. 没有用 `enter-room` 的前置条件反推上游缺口
4. 没有把“agent 能执行 task”转写成最小可验收链路：`create-task → accept-task → request-plugin → enter-room → get-contract`

因此，这次 retro 的责任面应包含两方：

- 需求分析方：过早收敛到中间技术断点
- 需求评审方：没有把需求范围拉回完整用户故事

## 3. 失误模式

**"修了中间一环就交付"**——只解决了技术层面最明显的 gap，没有验证端到端链路是否真的能跑通。

类比：修好了发动机但没装方向盘，然后说车能开了。

## 4. 应有的做法

需求分析阶段，在定位具体 gap 之前，先做一件事：

**列出用户故事的完整 API 调用链，逐个标注状态（已实现 / 缺失 / 有缺陷）。**

对本次 case，正确的分析输出应该是：

| 步骤 | API | 状态 | 问题 |
|------|-----|------|------|
| 1. 创建任务 | `POST /api/admin/create-task` | 缺失 | sqlc 有查询，无 service/HTTP |
| 2. 接受任务 | `POST /api/admin/accept-task` | 缺失 | 状态机 T1 已定义，无触发入口 |
| 3. Agent 认证 | `POST /api/plugin/request-plugin` | 已有 | — |
| 4. Agent 进房 | `POST /api/plugin/enter-room` | 已有 | 要求 task.status ∈ {accepted, assigned} |
| 5. 获取合约 | `GET /api/plugin/get-contract` | 有缺陷 | contract 缺 skill 可执行定义 |
| 6. 提交产出 | `POST /api/plugin/submit-artifact` | 已有 | — |
| 7. 完成节点 | `POST /api/plugin/finish-node` | 已有 | — |

然后需求范围应覆盖步骤 1 + 2 + 5，而非只有步骤 5。

## 5. 后续动作

- [x] 补 `create-task` + `accept-task` 端点 — 已纳入 `EXECUTION-CONTRACT-GAP.md` v0.4.3 返工，作为交付件 D
- [x] 需求文档增加"完整调用链走查"环节 — `EXECUTION-CONTRACT-GAP.md` §0 已补充
- [x] 本 retro 存档，需求文档和实现文档均已引用
- [x] 交付件 D 实现（PR #7）：service、store、HTTP handler、15 个测试全部通过，待端到端集成验收

## 6. 检查清单（后续需求分析必过）

1. 用户故事的完整 API 调用链是否已列出？
2. 每个环节是否标注了实现状态（已有 / 缺失 / 有缺陷）？
3. 需求范围是否覆盖了所有缺失和有缺陷的环节？
4. 是否有端到端的验收用例（从第一个 API 调到最后一个）？
5. 需求评审是否明确检查过“中间技术 gap”之外的上游/下游依赖？
6. 评审结论里是否写明：当前需求覆盖的是完整链路，还是仅覆盖其中某一段？
