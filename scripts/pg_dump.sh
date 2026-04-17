#!/bin/sh
# pg_dump.sh — Logical backup of Matrix PostgreSQL database
#
# Complement to Fly volume snapshots (5-day retention).
# Produces a portable SQL dump that can be stored externally (R2/S3/local).
#
# Usage:
#   DATABASE_URL=postgres://... ./pg_dump.sh > backup.sql
#   DATABASE_URL=postgres://... ./pg_dump.sh ./backups/$(date +%F).sql
#
# Or inside a Fly machine (where DATABASE_URL is already set):
#   fly ssh console -a matrix-os-test -C "sh -c './app/scripts/pg_dump.sh > /tmp/b.sql && cat /tmp/b.sql'" > local-backup.sql
set -eu

if [ -z "${DATABASE_URL:-}" ]; then
  echo "pg_dump.sh: DATABASE_URL not set" >&2
  exit 1
fi

OUT="${1:-}"
TIMESTAMP=$(date -u +"%Y%m%dT%H%M%SZ")

# --format=custom produces a compressed, restorable archive (preferred).
# --no-owner / --no-privileges strip role references for portable restore.
# Exclude idempotency_records (transient) and audit_events if you want smaller dumps.
DUMP_ARGS="--format=custom --no-owner --no-privileges --verbose --compress=9"

if [ -n "$OUT" ]; then
  echo "pg_dump.sh: dumping to $OUT" >&2
  pg_dump $DUMP_ARGS --file="$OUT" "$DATABASE_URL"
  echo "pg_dump.sh: done, size $(wc -c < "$OUT" | awk '{print $1}') bytes, ts=$TIMESTAMP" >&2
else
  # stream to stdout — caller pipes to file or upload
  pg_dump $DUMP_ARGS "$DATABASE_URL"
fi
