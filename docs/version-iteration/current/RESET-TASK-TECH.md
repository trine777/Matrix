# RESET-TASK 技术方案

Version: `v0.1`
Date: `2026-03-24`
Status: `Draft`
Depends: `RESET-TASK.md v0.1`

---

## 1. 改动清单

| 文件 | 改动 |
|------|------|
| `internal/service/admin.go` | 新增 `ResetTaskReq/Resp` 类型 + `ResetTask()` 方法 + `AdminStore` 接口新增 `ResetTask()` |
| `internal/store/postgres/admin_store.go` | 实现 `ResetTask()` — 单事务：task→accepted + instances→failed + seats→released + event log |
| `internal/api/http/admin.go` | 新增路由 `POST /api/admin/reset-task` + handler |
| `internal/service/admin_test.go` | 10 个测试用例 |

## 2. 类型定义

```go
// internal/service/admin.go

type ResetTaskReq struct {
    TaskID     string `json:"task_id"`
    OperatorID string `json:"operator_id"`
    Reason     string `json:"reason,omitempty"`
}

type ResetTaskResp struct {
    TaskID            string `json:"task_id"`
    PreviousStatus    string `json:"previous_status"`
    NewStatus         string `json:"new_status"`
    InstancesCleaned  int    `json:"instances_cleaned"`
    SeatsReleased     int    `json:"seats_released"`
}
```

## 3. AdminStore 接口扩展

```go
type AdminStore interface {
    // ... existing methods ...
    ResetTask(ctx context.Context, params ResetTaskParams) (*ResetTaskResult, error)
}

type ResetTaskParams struct {
    TaskID     string
    OperatorID string
    Reason     string
}

type ResetTaskResult struct {
    PreviousStatus   string
    InstancesCleaned int
    SeatsReleased    int
}
```

## 4. Store 实现（单事务）

```go
func (s *AdminStore) ResetTask(ctx context.Context, params ResetTaskParams) (*ResetTaskResult, error) {
    tx, err := s.pool.Begin(ctx)
    // defer tx.Rollback

    q := New(tx)

    // 1. SELECT task FOR UPDATE — 锁行防并发
    task, err := q.GetTaskForUpdate(ctx, params.TaskID)
    // err → ErrNotFound 上抛
    // task.Status != "failed" && != "in_progress" → ErrConflict 上抛

    prevStatus := task.Status

    // 2. UPDATE task status → accepted
    q.UpdateTaskStatus(ctx, {TaskID, Status: "accepted"})

    // 3. 清理关联 instances
    //    SELECT instance_id FROM room_instances WHERE task_id = ? AND status NOT IN ('completed', 'failed')
    //    → UPDATE status = 'failed', failure_reason = 'admin_reset'
    instances := q.ListActiveInstancesByTask(ctx, params.TaskID)  // 新 query
    for _, inst := range instances {
        q.SetRoomInstanceFailed(ctx, {InstanceID: inst.InstanceID, FailureReason: "admin_reset"})
        instancesCleaned++

        // 4. 清理关联 seats
        seats := q.GetSeatByInstance(ctx, inst.InstanceID)
        for _, seat := range seats {
            if seat.Status != "released" && seat.Status != "recycled" {
                q.ReleaseSeat(ctx, seat.SeatID)
                seatsReleased++
            }
        }
    }

    // 5. 审计日志
    q.CreateEventLog(ctx, {
        EventID:   generateID("evt-"),
        TaskID:    params.TaskID,
        EventType: "admin_reset",
        Entity:    "task",
        FromState: prevStatus,
        ToState:   "accepted",
        EmittedBy: "admin:" + params.OperatorID,
        // reason 存入 metadata 或 description
    })

    tx.Commit()
    return &ResetTaskResult{prevStatus, instancesCleaned, seatsReleased}, nil
}
```

## 5. 错误处理

| 错误 | 处理 | HTTP |
|------|------|------|
| task_id 为空 | validationErr 上抛 | 400 |
| operator_id 为空 | validationErr 上抛 | 400 |
| task 不存在 | ErrNotFound 上抛 | 404 |
| task 状态不是 failed/in_progress | ErrConflict 上抛 | 409 |
| DB 事务失败 | error 上抛 | 500 |

## 6. 新增 SQL Query

```sql
-- name: ListActiveInstancesByTask :many
SELECT instance_id, status
FROM room_instances
WHERE task_id = $1
  AND status NOT IN ('completed', 'failed');
```

不需要新 migration — 用已有的表和字段。

## 7. 与 Reaper 的并发

Reaper 和 reset-task 可能同时操作同一个 task：
- 两者都用 `SELECT ... FOR UPDATE` 锁 task 行
- 先到先得：Reaper 先把 task 推到 failed → reset 仍可从 failed 恢复
- reset 先把 task 推到 accepted → Reaper 拿到的 instance 已被 reset 标记 failed，reaper 跳过

不需要额外协调。
