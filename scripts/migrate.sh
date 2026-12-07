#!/bin/sh
# migrate.sh — Apply pending DB migrations, tracked by schema_migrations table.
#
# Invoked by the API container entrypoint (docker-compose.local.yml)
# and by CI before tests.
# Safe to run repeatedly: already-applied migrations are skipped.
#
# Requires: $DATABASE_URL, psql (postgresql-client)
set -eu

if [ -z "${DATABASE_URL:-}" ]; then
  echo "migrate.sh: DATABASE_URL not set" >&2
  exit 1
fi

MIGRATIONS_DIR="${MIGRATIONS_DIR:-/app/db/migrations}"

if [ ! -d "$MIGRATIONS_DIR" ]; then
  echo "migrate.sh: no migrations dir at $MIGRATIONS_DIR — skipping" >&2
  exit 0
fi

echo "=== migrate.sh: ensuring schema_migrations tracking table ==="
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
CREATE TABLE IF NOT EXISTS schema_migrations (
  version TEXT PRIMARY KEY,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
SQL

applied=0
skipped=0
for f in "$MIGRATIONS_DIR"/*.up.sql; do
  [ -f "$f" ] || continue
  base=$(basename "$f" .up.sql)
  exists=$(psql "$DATABASE_URL" -tAc "SELECT 1 FROM schema_migrations WHERE version='$base'")
  if [ "$exists" = "1" ]; then
    echo "  [skip]  $base"
    skipped=$((skipped + 1))
    continue
  fi
  echo "  [apply] $base"
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f "$f"
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 \
    -c "INSERT INTO schema_migrations (version) VALUES ('$base')"
  applied=$((applied + 1))
done

echo "=== migrate.sh done: $applied applied, $skipped skipped ==="
