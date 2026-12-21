# Database backup and recovery

Build the standalone helper with
`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/job-hunter-backup ./cmd/db-backup`.
It uses PostgreSQL clients and restic with `--stdin-from-command` support: a failed
export cannot become a successful snapshot, and no plaintext dump is staged during
backup. Use a dedicated private R2 bucket and bucket-scoped credentials, separate
from infrastructure state. Keep a recovery copy of the R2 credentials and restic
password outside the database server; losing the password makes recovery impossible.

On the server, provide `/etc/job-hunter/backup.env` using
[`infra/backup.env.example`](../infra/backup.env.example), `backup.pgpass` in PostgreSQL
password-file format, and `backup.password` containing an independently generated
random restic password of at least 32 characters on one line.
All three files must be mode 0600 or stricter, in the root-owned mode-0700 directory.
Connection URLs must be passwordless; use the password file for authentication.
As root, run `/tmp/job-hunter-backup install`; this installs the helper and embedded
units without starting them. Initialize a new repository explicitly with
`systemctl start job-hunter-backup@init.service`, then create and verify the first
backup with `systemctl start job-hunter-backup@run.service`. Enable both
`job-hunter-backup.timer` and `job-hunter-backup-status.timer` after checking recovery.

The nightly timer runs at 04:15 UTC with up to six minutes of scheduling delay and
catches up after downtime. Backups cover the database, including its migration
table; database roles, server configuration and external document files need their
own recovery sources. Snapshots from the last 30 days relative to the newest are
retained, with at least the latest kept. Integrity is checked before expiration
and after pruning. The accepted normal recovery gap is approximately 24 hours,
plus export and scheduling time; failed or missed runs can increase data loss.

The hourly status service fails for a failed/interrupted run or a successful backup
older than 26 hours. Inspect `systemctl --failed`,
`journalctl -u job-hunter-backup@run.service -u job-hunter-backup-status.service`,
or `/usr/local/libexec/job-hunter-backup status` as root. These checks are local;
they do not send external notifications or detect a completely offline server.

For recovery, set the same backup environment, `PGPASSFILE`, `RESTIC_PASSWORD_FILE`
and `RESTORE_DATABASE_URL` with credentials for a newly created, empty database
named `job_hunter_restore_<name>`. Run `job-hunter-backup snapshots`, then
`job-hunter-backup restore SNAPSHOT_ID` (or `restore latest`). Recovery never drops
or replaces existing objects and uses one transaction; verify the restored data
before explicitly switching the application. `--local-repository` permits an
absolute local restic repository path for isolated tests only.
