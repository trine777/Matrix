# Area：铸形层·产品（成路）

Version: `v0.1`
Date: `2026-04-02`
Status: `Draft — 铸形层·产品`
Owner: `Matrix post-v1`
Layer: `铸形层（成路·产品工程层）`
Related: `../construction/PRODUCT.md v0.1, KERNEL.md v0.1`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

Area v1 是纯后端 API，没有独立前端页面。用户通过 curl / Landing 代理 / 其他 Agent 调用。

---

## 1. 用户路径 → API 调用链

```
创建工作区:
  POST /api/admin/create-area { area_key, owner_id }

加 Room:
  POST /api/area/register-room { area_id, room_definition_id }

开启入站:
  POST /api/admin/set-room-inbound { area_id, room_definition_id, accept: true }

定义规则:
  POST /api/area/define-flow { area_id, source_room_key, source_output_type, target_room_key, target_task_type }

查看规则:
  GET /api/area/list-flows?area_id=xxx

触发:
  POST /api/area/trigger-flow { flow_id, source_artifact_id }
```

## 2. 通知

v1 无通知。trigger-flow 的结果通过 API 响应同步返回。

## 3. 错误映射

| API 错误 | 用户语言 |
|---------|---------|
| 403 | "你不是这个工作区的创建者" |
| 409 (inbound) | "目标 Room 未开启接收" |
| 422 (type mismatch) | "产出类型与规则不匹配" |
| 422 (room provenance) | "产出不来自指定的源 Room" |
| 422 (schema) | "产出格式与匹配条件不符" |
| 404 | "找不到指定的工作区/规则/产出" |

## 4. 不在本文档范围

- 前端页面（v1 纯 API）
- 组件设计
- 通知系统
