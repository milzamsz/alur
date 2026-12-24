# Backup and restore

`backup.sh` makes one `pg_dump` and stores it encrypted in two independent [restic](https://restic.net) repositories with
separate passwords: **R2** (or any S3-compatible bucket) and **Drive** (Google Drive through rclone). If one destination
fails, the other still gets its copy and the script exits with an error, so your scheduler can alert you.

| Script | What it does |
|---|---|
| `backup.sh` | dump, checksums and manifest, then a snapshot in both repositories. Writes `BACKUP_STATUS_FILE` |
| `restore.sh` | restores one snapshot to a **new** folder, checks it, and loads it into an **empty** database if asked |
| `forget.sh` | applies retention to **one** destination. Only prints the plan unless you add `--apply` |
| `test.sh` | proves all of this against a real PostgreSQL 19 and restic, with two local folders as destinations |

`make backup-test` runs the test. It does not reach your bucket, your Drive or your data: only a restore from the real
destinations proves your backup.

## Set up

Install the **PostgreSQL 19** client tools, restic and rclone on a trusted machine.

```bash
# two different passwords; also keep them offline, somewhere that does not depend on R2 or Drive
openssl rand -base64 32 > /secure/r2.pw; openssl rand -base64 32 > /secure/drive.pw; chmod 600 /secure/*.pw

export R2_REPOSITORY='s3:https://ACCOUNT_ID.r2.cloudflarestorage.com/BUCKET/prod'
export DRIVE_REPOSITORY='rclone:REMOTE:backups/alur/prod'   # a remote you made with `rclone config`
export R2_PASSWORD_FILE=/secure/r2.pw DRIVE_PASSWORD_FILE=/secure/drive.pw
# AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY for that bucket only
restic -r "$R2_REPOSITORY" --password-file "$R2_PASSWORD_FILE" init
restic -r "$DRIVE_REPOSITORY" --password-file "$DRIVE_PASSWORD_FILE" init
```

Use a read-only database role (`pg_read_all_data`) and give its password through `PGPASSFILE`, not in a URL. Then run this
every day from cron or a systemd timer:

```bash
export PGSERVICE=alur_backup BACKUP_CLIENT=alur BACKUP_WORKDIR=/secure/staging BACKUP_STATUS_FILE=/var/lib/alur/backup-status
/path/to/backup/backup.sh
```

To see the age of backups in the metrics, let `alur server` read the same `BACKUP_STATUS_FILE`. The alerts are in
[`deploy/alerts.yml`](../deploy/alerts.yml).

## Practise a restore every month

Use a **new, empty** database, never production, and do it for **both** destinations:

```bash
./restore.sh r2 latest /secure/restore-r2 --into-database alur_restore_test
./restore.sh drive latest /secure/restore-drive --into-database alur_restore_test2
restic -r "$R2_REPOSITORY" --password-file "$R2_PASSWORD_FILE" check
restic -r "$DRIVE_REPOSITORY" --password-file "$DRIVE_PASSWORD_FILE" check
```

Then run `alur migrate` and open the app on the restored database. Leave the `STORAGE_*` variables out: with them, the copy
could delete files from the real bucket.

## Restore for real

Stop every Alur process (`server`, `worker`, `dev`) that uses the old database **before** you restore, and do not start them on it
again. They share the bucket with the restored database but do not know what it holds, so they would go on deleting files
that it needs.

## Retention

The default is 30 daily, 8 weekly and 12 monthly snapshots (`KEEP_DAILY`, `KEEP_WEEKLY`, `KEEP_MONTHLY`). Nothing is
removed automatically. Run `forget.sh r2`, read the plan, then `forget.sh r2 --apply`. Do Drive on another day.

## Limits

- Only the PostgreSQL database is covered. Back up the attachment bucket separately.
- With a daily backup you can lose up to 24 hours of work. For less, use point-in-time recovery from your PostgreSQL
  provider or a tool such as pgBackRest.
- After a restore into a new cluster, open browsers reload their state: old live-update events are not replayed.
