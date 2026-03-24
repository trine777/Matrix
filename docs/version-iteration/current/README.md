# Current Version Iteration

Version: `v0.9`
Date: `2026-03-24`
Status: `Active — 遗留项处理`
Owner: `Matrix post-v1`

---

## 已归档

1. `v0.1` Room Bundle design
2. `v0.2` Single-command room deployment
3. `v0.3` SEO Room Evolution
4. `v0.4` Execution Contract
5. `v0.5` Task Intake
6. `v0.6` SEO Quality Runtime
7. `v0.7` Task Deliverable Access
8. `v0.8` Node Quality Gate（三门骨架 + 评定轨 + 执行摘要）→ PR #13 合并，已部署

## v0.8 遗留项

### Module D：评定轨 shadow → enforced（进行中）

- **状态**：数据积累中
- **gate_status 记录**：10 条（硬规则 + 过程门全部通过）
- **评定轨 LLM 服务**：`matrix-quality-gate.fly.dev` 已部署（Kimi k2.5），2026-03-24 上线
- **下一步**：再积累 20-30 条评定轨评分数据，分析 quality_score vs 实际文章质量的相关性
- **决策条件**：相关性 > 0.7 且误判率 < 10% 时切换为 enforced
- **预计时间**：2-4 周

### Issue-006：failed 任务无管理恢复路径

- **文档**：`docs/issues/006-failed-task-no-recovery-path.md`
- **状态**：open
- **方案**：新增 `POST /api/admin/reset-task` 端点
- **优先级**：High（已在生产中遇到 2 次）

## 开发规则

1. 新文档必须带 Version / Date / Status / Owner
2. 引用历史结论应指向归档目录（如 `../archive/v0.8/`）
3. 当前轮次完成后整体归档
