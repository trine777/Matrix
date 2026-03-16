# Matrix Demo — 设计知识提取

> 从 Demo 原型（Python 3.14 / FastAPI / 文件系统存储）完整提取。
> 所有规则、实体、状态机、API 已验证对齐（2026-03-15）。
> 技术栈相关细节在此归档，v1 重写参见 `../v1-design/`。

## 文件清单

| 文件 | 内容 |
|------|------|
| `01-philosophy.md` | 设计哲学：三公理、四层边界、八大不变量 |
| `02-entities.md` | 完整实体模型（4 层 × 所有字段） |
| `03-state-machines.md` | 状态机：Task / Seat / Room（已验证对齐）|
| `04-api-contract.md` | 45 端点：路径 + 入参 + 出参 + 行为 |
| `05-flows.md` | 关键流程：生命周期、审核、验证、Contract 生成 |
| `06-storage.md` | 四层目录结构 + 原子写入协议 |
| `07-nail-compiler.md` | 灵钉编译器：输入规范 + 认知映射 + 切分规则 |
| `08-sdk.md` | Client SDK 接口 + Worker 签名 |
| `09-source-map.md` | 源码 → 功能映射 |
| `10-known-limits.md` | Demo 局限性 + 未回答的问题 |
