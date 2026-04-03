# Area：行世层·内核（入世）

Version: `v0.1`
Date: `2026-04-02`
Status: `Draft — 行世层·内核`
Owner: `Matrix post-v1`
Layer: `行世层（入世·运行实现层）`
Related: `../engineering/KERNEL.md v0.1`

---

## 1. Migration 004

```sql
-- 004_area.up.sql

-- D2: output_type
ALTER TABLE artifacts ADD COLUMN IF NOT EXISTS output_type TEXT NOT NULL DEFAULT 'artifact';

-- areas
CREATE TABLE IF NOT EXISTS areas (
    area_id     TEXT        PRIMARY KEY,
    area_key    TEXT        NOT NULL UNIQUE,
    owner_id    TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- area_rooms
CREATE TABLE IF NOT EXISTS area_rooms (
    area_id              TEXT    NOT NULL REFERENCES areas(area_id),
    room_definition_id   TEXT    NOT NULL REFERENCES room_definitions(room_definition_id),
    room_key             TEXT    NOT NULL,
    accept_inbound_flows BOOLEAN NOT NULL DEFAULT false,
    registered_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (area_id, room_definition_id),
    UNIQUE (area_id, room_key)
);

-- area_flows
CREATE TABLE IF NOT EXISTS area_flows (
    flow_id              TEXT    PRIMARY KEY,
    area_id              TEXT    NOT NULL REFERENCES areas(area_id),
    source_room_key      TEXT    NOT NULL,
    source_output_type   TEXT    NOT NULL,
    source_schema_filter JSONB,
    target_room_key      TEXT    NOT NULL,
    target_task_type     TEXT    NOT NULL,
    enabled              BOOLEAN NOT NULL DEFAULT true,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_area_flows_area ON area_flows (area_id);
CREATE INDEX IF NOT EXISTS idx_area_flows_source ON area_flows (area_id, source_room_key, source_output_type);
```

## 2. Go 文件清单

| 文件 | 职责 |
|------|------|
| `internal/service/area.go` | AreaService + AreaStore 接口 + DTO |
| `internal/store/postgres/area_store.go` | AreaStore 实现 |
| `internal/api/http/area.go` | 5 + 2 端点 handler |
| `db/migrations/004_area.up.sql` | Migration up |
| `db/migrations/004_area.down.sql` | Migration down |
| `db/query/area.sql` | sqlc 查询 |

## 3. Handler 注册

```go
func RegisterAreaRoutes(mux *http.ServeMux, svc *service.AreaService) {
    h := &areaHandler{svc: svc}
    mux.HandleFunc("POST /api/area/register-room", h.registerRoom)
    mux.HandleFunc("POST /api/area/deregister-room", h.deregisterRoom)
    mux.HandleFunc("POST /api/area/define-flow", h.defineFlow)
    mux.HandleFunc("GET /api/area/list-flows", h.listFlows)
    mux.HandleFunc("POST /api/area/trigger-flow", h.triggerFlow)
}
```

## 4. 实现顺序

| 阶段 | 交付 | 依赖 |
|------|------|------|
| 1 | Migration 004 + sqlc | 无 |
| 2 | AreaStore（CRUD） | 阶段 1 |
| 3 | AreaService（register/deregister/define/list） | 阶段 2 |
| 4 | AreaService（trigger-flow 含校验链） | 阶段 3 |
| 5 | HTTP handler + main.go 接线 | 阶段 4 |
| 6 | 测试 | 阶段 5 |
| 7 | Review + PR | 阶段 6 |
