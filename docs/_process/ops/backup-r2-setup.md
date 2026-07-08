# R2 Off-site Backup Setup

One-time setup for weekly automated DB backups to Cloudflare R2.

Complements Fly's 5-day volume snapshots with 90-day off-site archive.

---

## 1. Create R2 bucket (Cloudflare)

1. Sign in to Cloudflare dashboard → **R2** (left nav)
2. Create a bucket: `matrix-db-backups` (name can be anything — remember it)
3. Region: "Automatic" (R2 picks closest)
4. Copy the **Account ID** from the R2 page (top right, looks like `a1b2c3d4e5f6...`)

## 2. Create R2 API token

1. R2 dashboard → **Manage R2 API Tokens** → **Create API token**
2. Permissions: **Object Read & Write**
3. Bucket scope: select `matrix-db-backups` only (least privilege)
4. TTL: leave blank or set long (e.g. 1 year)
5. Copy the **Access Key ID** and **Secret Access Key** — shown only once

## 3. Add GitHub secrets

Repo **Settings** → **Secrets and variables** → **Actions** → **New repository secret**.

Add all five:

| Name | Value |
|------|-------|
| `R2_ACCOUNT_ID` | Cloudflare account id from step 1 |
| `R2_ACCESS_KEY_ID` | from step 2 |
| `R2_SECRET_ACCESS_KEY` | from step 2 |
| `R2_BUCKET` | `matrix-db-backups` (or the name you chose) |
| `BACKUP_DB_URL` | prod DATABASE_URL — get via `fly ssh console -a matrix-os -C env \| grep DATABASE_URL` |

`FLY_API_TOKEN` already exists (reused from ci.yml).

## 4. First run (manual)

GitHub repo → **Actions** → **DB Backup** → **Run workflow** → select `main` branch → **Run workflow**

Watch the run. Expected steps:
- ✓ Install postgres-client-17
- ✓ Install flyctl
- ✓ Start Fly proxy to prod DB
- ✓ pg_dump (takes 10-30s)
- ✓ Upload to R2
- ✓ Prune backups older than 90 days

Verify in R2 dashboard:

```
matrix-db-backups/
└── weekly/
    └── matrix-os-prod-<timestamp>.dump   (~300KB+ depending on DB size)
```

## 5. Schedule verification

After first manual success, the cron `0 3 * * 1` runs every Monday at 03:00 UTC (11:00 HKT).

No further action needed — backups appear in R2 weekly.

## 6. Retention

- **Fly volume snapshots**: 5 days (Fly default)
- **R2 weekly backups**: 90 days (this workflow auto-prunes older)

If longer retention needed (e.g. yearly archive), extend the prune script or add a separate `monthly/` folder with different cutoff.

## 7. Cost

- R2 Class A operations (uploads): ~4 ops/week × 52 = 208/year (free tier: 1M/month)
- R2 storage: ~5 MB × 12 backups = ~60 MB at any time (free tier: 10 GB)
- **Net cost: $0/month** for this usage

## 8. Restore drill

See `docs/ops/disaster-recovery.md` §5 for the full procedure.

Quick download from R2 (after configuring rclone or aws-cli locally):

```bash
aws --endpoint-url "https://${R2_ACCOUNT_ID}.r2.cloudflarestorage.com" \
    s3 cp "s3://matrix-db-backups/weekly/matrix-os-prod-20260417T030000Z.dump" \
    ./restore.dump \
    --region auto

# Then restore via scripts/pg_restore.sh (test env first!)
DATABASE_URL="postgres://..." ./scripts/pg_restore.sh ./restore.dump
```

---

## Troubleshooting

**"fly proxy" hangs** — FLY_API_TOKEN scope might be too narrow. Needs at minimum `matrix-os-db` access.

**pg_dump "server version mismatch"** — workflow installs postgres-client-17 matching prod server. If prod upgrades, bump the client version in `.github/workflows/backup.yml`.

**R2 403 Forbidden** — token scope doesn't include the bucket, or wrong `R2_ACCOUNT_ID`.

**Prune doesn't delete** — check the filename pattern matches `matrix-os-prod-YYYYMMDDTHHMMSSZ.dump`. The regex `[0-9]{8}` captures the date.
