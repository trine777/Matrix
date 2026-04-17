#!/bin/sh
# pg_restore.sh — Restore a Matrix PostgreSQL database from a dump.
#
# This is a DESTRUCTIVE operation. The target DB is dropped and recreated.
# Use only on test environments or after confirming the target is acceptable.
#
# Usage:
#   DATABASE_URL=postgres://... ./pg_restore.sh backup.sql
#
# Safety: refuses to run if target DB name looks like prod (contains "matrix-os-db"
# host) unless FORCE=1 is set.
set -eu

if [ -z "${DATABASE_URL:-}" ]; then
  echo "pg_restore.sh: DATABASE_URL not set" >&2
  exit 1
fi
IN="${1:-}"
if [ -z "$IN" ] || [ ! -f "$IN" ]; then
  echo "pg_restore.sh: usage: $0 <backup.sql>" >&2
  exit 1
fi

# Safety guard: refuse prod host unless forced
case "$DATABASE_URL" in
  *matrix-os-db*)
    if [ "${FORCE:-0}" != "1" ]; then
      echo "pg_restore.sh: ABORT — target looks like production. Set FORCE=1 if intentional." >&2
      exit 1
    fi
    echo "pg_restore.sh: WARNING — restoring to production, FORCE=1 set" >&2
    ;;
esac

echo "pg_restore.sh: starting restore from $IN"
echo "  size: $(wc -c < "$IN") bytes"
echo "  target: $(echo "$DATABASE_URL" | sed 's|://[^@]*@|://****@|')"
echo ""

# Drop existing objects (schema + data), then restore.
# --clean --if-exists makes the restore idempotent.
# --no-owner --no-privileges again for portability.
pg_restore \
  --dbname="$DATABASE_URL" \
  --clean --if-exists \
  --no-owner --no-privileges \
  --verbose \
  "$IN"

echo ""
echo "pg_restore.sh: done. Verifying schema_migrations..."
psql "$DATABASE_URL" -c "SELECT count(*) AS migrations_applied FROM schema_migrations;"
