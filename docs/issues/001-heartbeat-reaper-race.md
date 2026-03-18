# ISSUE-001: heartbeat reaper 在 submit-artifact 与 finish-node 之间触发状态冲突

Created: 2026-03-17T20:44+08:00
Status: open (本次实例已通过 resume-instance 恢复，根因未修)
Severity: Medium
Component: heartbeat reaper / seat lifecycle

---

## 现象

task-seo-002, instance `inst-5da04d0ca3319b14280f98f4`, node `content-optimize`:

```
20:43:49  submit-artifact OK
20:43:52  S7 heartbeat_lost → released, R18 running → blocked
          finish-node 失败：状态冲突（实例已 blocked）
```

Agent 正常执行中，submit-artifact 到 finish-node 间隔 3 秒，被 reaper 判定 agent_lost。

## 影响

- 实例 blocked (resumable=true)，可通过 resume-instance 恢复
- 第 4 节点 node-deliver 未执行

## 根因

TTL/grace_period 配置过短，或 Agent 未在执行期间持续发心跳。正常操作间隔即可触发掉线判定。

## 修复方向

1. **配置**：TTL / grace_period 应大于 Agent 单步最大耗时
2. **Agent SDK**：后台持续心跳（间隔 = TTL/3）
3. **协议层（优先）**：Plugin API 调用（submit-artifact/finish-node 等）自动刷新心跳。Agent 在跟 Matrix 通信即证明在线，不应依赖独立心跳。这是第三方 Agent 接入的兜底——不能假设所有 Agent 都用我们的 SDK 或实现了后台心跳
