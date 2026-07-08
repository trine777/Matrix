# Matrix Disaster Recovery Runbook

Status: `v0.1 — baseline`
Last updated: `2026-04-17`

---

## 1. Posture Summary

| Capability | State | Mechanism |
|---|---|---|
| Volume snapshots (daily) | ✅ Automatic | Fly.io platform, 5-day retention |
| Logical dump (pg_dump) | ✅ Manual | `scripts/pg_dump.sh`, run on demand |
| Automated off-site archive | ❌ Manual today | TODO: R2/S3 cron |
| Migration replay | ✅ Idempotent | `scripts/migrate.sh` via release_command |
| Application state | ✅ Stateless | All state in Postgres; reaper replays |
| Audit trail | ✅ Append-only | `audit_events` + `execution_event_logs` tables |
| Cross-region failover | ❌ Not configured | Single-node nrt |

**Stated RTO (Recovery Time Objective):** 15-60 minutes for disk failure.
**Stated RPO (Recovery Point Objective):** Up to 24 hours (daily snapshot).

---

## 2. What Exists

### 2.1 Fly volume snapshots
- DB: `matrix-os-db` volume `vol_vje0ngnyg9e6kkz4`
- DB-test: `matrix-os-test-db` volume `vol_vly5oyzq3k3pkg84`
- Retention: 5 days (Fly default)
- Visible: `fly volumes snapshots list <vol-id> -a <db-app>`

### 2.2 Logical backup scripts
- `scripts/pg_dump.sh` — custom format, compressed, portable
- `scripts/pg_restore.sh` — refuses prod unless `FORCE=1`

### 2.3 Migration pipeline
- `scripts/migrate.sh` — runs on every Fly deploy via `[deploy] release_command`
- Idempotent: tracked by `schema_migrations` table

---

## 3. Scenarios & Procedures

### 3.1 Accidental data deletion (table / rows)

**When:** Someone truncates a table, wrong `DELETE`, bad migration.

**Recovery:**

1. **Stop writes immediately** — scale machines to 0:
   ```bash
   fly scale count 0 -a matrix-os
   ```
2. **Assess:** what was lost? Check `audit_events` + `execution_event_logs` — may be reconstructable without restore.
3. **If restore needed:** use latest Fly volume snapshot (last 5 days):
   ```bash
   # Find snapshots
   fly volumes snapshots list vol_vje0ngnyg9e6kkz4 -a matrix-os-db

   # Restore to NEW volume (don't overwrite live)
   fly volumes create pg_data_restore --snapshot-id <snapshot-id> -a matrix-os-db --region nrt
   # Attach to a recovery machine, extract needed data via pg_dump, apply to live DB.
   ```
4. **Scale back up:** `fly scale count 2 -a matrix-os`

**RTO:** 30-60 min · **RPO:** up to 24h (last snapshot)

---

### 3.2 Full DB corruption (volume damaged)

**When:** Fly disk failure, filesystem corruption, ransomware.

**Recovery:**

1. Fly PostgreSQL attempts auto-failover (if replica exists — currently NOT configured).
2. Provision new volume from latest snapshot:
   ```bash
   fly volumes create pg_data --snapshot-id <latest> -a matrix-os-db --region nrt
   ```
3. Start a new Postgres machine attached to the restored volume.
4. Update `DATABASE_URL` secret on `matrix-os` if hostname changed.
5. Redeploy app (release_command replays any missing migrations — idempotent).

**RTO:** 45-90 min · **RPO:** up to 24h

---

### 3.3 Region outage (nrt goes down)

**When:** Fly nrt region becomes unreachable.

**Recovery (today — no cross-region setup):**

1. **Wait for Fly resolution** — no infra-level failover available.
2. **If prolonged (>4h):** manual rebuild in different region:
   - Create DB volume from most recent snapshot in alternate region (hnd / sjc).
   - Spin up DB machine there.
   - Update DNS / app `primary_region` to match.
   - RPO: depends on snapshot recency (up to 24h).

**RTO:** 2-4h · **RPO:** up to 24h

**P2 fix:** Configure cross-region standby replica (Fly Unmanaged PG supports this).

---

### 3.4 Schema drift (migration divergence)

**When:** Prod missed migrations (the 2026-04-15 incident).

**Diagnosis:**

```bash
# Check which migrations are tracked
fly ssh console -a matrix-os -C "sh -c \"PGPASSWORD=... psql -h matrix-os-db.internal -U postgres -t -c 'SELECT version FROM schema_migrations ORDER BY version'\""

# Compare with db/migrations/*.up.sql
ls db/migrations/*.up.sql | awk -F/ '{print $NF}' | sed 's/\.up\.sql//' | sort
```

**Recovery:**

```bash
# migrate.sh is idempotent — just trigger it
fly deploy -a matrix-os  # release_command re-runs migrate.sh
# OR manually:
fly ssh console -a matrix-os -C "sh /app/scripts/migrate.sh"
```

**RTO:** 5-15 min

---

## 4. Making a Backup

### 4.1 Ad-hoc pg_dump to local machine

Requires Docker (or pg_dump 17 client installed locally):

```bash
# Test env
fly proxy 15432:5432 -a matrix-os-test-db &
docker run --rm --network host -e PGPASSWORD=<pw> postgres:17 \
  pg_dump --host=host.docker.internal --port=15432 \
    --username=postgres --dbname=postgres \
    --format=custom --no-owner --no-privileges --compress=9 \
  > backups/test-$(date -u +%Y%m%d).dump
kill %1  # stop proxy

# Verify
docker run --rm -i postgres:17 pg_restore --list < backups/test-*.dump | head
```

Backups go to `backups/` which is **gitignored** — do NOT commit dumps.

### 4.2 Scheduled backups — Weekly → R2

Implemented via `.github/workflows/backup.yml`:
- Cron: Monday 03:00 UTC
- Flow: `fly proxy` → `pg_dump` → upload to Cloudflare R2
- Retention: 90 days (auto-prune)
- Cost: $0/month (within R2 free tier)

Setup guide: [`./backup-r2-setup.md`](./backup-r2-setup.md) (one-time secrets + bucket).

Manual trigger: Actions tab → "DB Backup" → Run workflow.

---

## 5. Doing a Restore Drill (recommended monthly)

**On test env** — never on prod without explicit ticket.

```bash
# 1. Take a dump
./scripts/pg_dump.sh > /tmp/drill.dump   # via Docker flow above

# 2. Scale test app to 0
fly scale count 0 -a matrix-os-test

# 3. Restore (to test DB)
fly proxy 15432:5432 -a matrix-os-test-db &
DATABASE_URL="postgres://postgres:<pw>@localhost:15432/postgres?sslmode=disable" \
  ./scripts/pg_restore.sh /tmp/drill.dump
kill %1

# 4. Scale back
fly scale count 1 -a matrix-os-test

# 5. Verify
curl -s https://matrix-os-test.fly.dev/health
fly ssh console -a matrix-os-test -C "sh -c 'PGPASSWORD=<pw> psql ... -c \"SELECT count(*) FROM schema_migrations\"'"
```

Log each drill: date, duration, any surprises.

---

## 6. Known Gaps (Tracked in Memory)

See `memory/project_migration_pipeline_incident.md` for the 2026-04-15 incident that motivated this runbook.

### Open

- [ ] Cross-region standby replica
- [ ] Monthly restore drill cadence (schedule)
- [ ] Rotate `BACKUP_DB_URL` secret (6-month cadence)

### Closed

- [x] `[deploy] release_command` wired (PR #35, 2026-04-17)
- [x] Migrations 014/015 idempotent (PR #36, 2026-04-17)
- [x] Off-site R2 backup workflow + 90-day retention (PR #37, 2026-04-17)
- [x] `scripts/migrate.sh` committed (2b61131)
- [x] Dockerfile has postgresql17-client (2b61131)

---

## 7. Secrets

Current production secrets (managed via `fly secrets`):
- `DATABASE_URL` — postgres connection string (do NOT log or commit)
- `JWT_SECRET` — JWT signing key (rotating breaks all sessions)
- `MATRIX_DEPLOY_TOKEN` — CI deploy auth
- `COCKPIT_PUBLIC` (test env only) — disables auth for cockpit testing

If secrets are lost:
- `DATABASE_URL` — can be reconstructed from `fly postgres attach`
- `JWT_SECRET` — generate new, **all users must re-login**
- `MATRIX_DEPLOY_TOKEN` — regenerate in CI config

---

## 8. Escalation

| Severity | Trigger | Response |
|---|---|---|
| **P0** | Prod down > 10 min | Immediate: check Fly status, scale up, restore from snapshot |
| **P1** | Data loss reported | Stop writes, diagnose, restore or reconstruct from audit |
| **P2** | Schema drift | Run `migrate.sh`, redeploy |
| **P3** | Backup drift (missing archives) | Scheduled within 24h |
