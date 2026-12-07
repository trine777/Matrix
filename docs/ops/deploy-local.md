# 本地部署（Fly.io 已废弃）

Matrix 不再从 CI 部署到 Fly。生产/试点统一走本地 Docker Compose。

## 一键起栈

```bash
docker compose -f docker-compose.local.yml up -d --build
```

- API：`http://127.0.0.1:8090`（容器内 8000）
- Postgres：`127.0.0.1:5439`
- 迁移：容器入口自动执行 `scripts/migrate.sh`
- 连 wm：`MATRIX_WM_URL=http://host.docker.internal:3001`

## 健康检查

```bash
curl -s http://127.0.0.1:8090/health
curl -s http://127.0.0.1:8090/healthz
```

## 常用操作

```bash
# 日志
docker compose -f docker-compose.local.yml logs -f api

# 重启
docker compose -f docker-compose.local.yml restart api

# 停栈（保留数据卷）
docker compose -f docker-compose.local.yml down

# 清数据重来
docker compose -f docker-compose.local.yml down -v
```

## 不用 Docker 时

```bash
export DATABASE_URL=postgres://matrix:matrix@127.0.0.1:5439/matrix?sslmode=disable
./scripts/migrate.sh
go build -o /tmp/matrix-api ./cmd/matrix-api
PORT=8090 MATRIX_ADMIN_TOKEN=... /tmp/matrix-api
```

## 从 Fly 迁移

旧 Fly 实例（`matrix-os.fly.dev`）只保留历史数据导出用途，不再接收部署。
数据迁移：`pg_dump` 旧库 → 导入本地 `matrix` 库。
