# Job Hunter

## Development environment

Install Nix, devenv, and direnv, then enable the direnv hook for your shell.
From the repository root, run `direnv allow` to load Go 1.27.5, OpenTofu and
golang-migrate automatically whenever you enter the directory. You can also run
`devenv shell` to enter the environment manually.

## Run the application

In the development environment, start PostgreSQL with `devenv up postgres`
in another terminal, then run `go run ./cmd/job-hunter`.

Run `go run ./cmd/importer` for a single importer connection check. It logs
`ok` and exits on success, or reports an error and exits with a non-zero status.

Use `go run ./cmd/importer extract FILE.html [FILE.html ...]` to read saved
UTF-8 HTML job postings without a database connection or AI service. It writes
one JSON result per file to stdout, including readable description text and the
original JobPosting JSON. Errors go to stderr; other files continue processing,
and any extraction error results in a non-zero exit status.

The default HTTP address is `127.0.0.1:8080`; override it with `HTTP_ADDR`.
`GET /health/live` checks liveness; `GET /health/ready` also checks the database
and returns HTTP 503 when it is unavailable.

Outside devenv, `DATABASE_URL` is required and must specify the PostgreSQL host,
user and database. It also overrides the local connection inside devenv.
Use `PGPASSFILE` or `PGPASSWORD` for the password. `LOG_LEVEL` defaults to `INFO`.

## Database migrations

Run these commands in the development environment:

```bash
devenv up postgres                         # Keep running in another terminal.
db-migrate create add_job_postings         # Fill in both generated SQL files.
db-migrate local up
db-migrate local version
```

For the server, supply `DATABASE_URL` through your protected local configuration
or the existing encrypted secrets setup, then run `db-migrate remote up` or
`db-migrate remote version`. The URL must specify the host, user and database;
use `PGPASSFILE` or `PGPASSWORD` for the password. An SSH tunnel can forward a
local port to PostgreSQL on the server. `db-migrate --help` lists the commands.

## Database backups

Nightly PostgreSQL backups use restic encryption, a dedicated R2 bucket and 30-day
retention. The standalone Go helper also restores into a separate empty database;
systemd checks for failures and overdue backups. See
[backup configuration and recovery](docs/BACKUPS.md) for the custom commands,
protected configuration and accepted recovery gap.

## Server releases

Successful checks on `main` publish immutable `jh-<12-character-commit>` releases
with Linux/amd64 programs, an embedded forward migrator, a schema manifest and
SHA-256 checksums. The server downloads these files; Actions needs no SSH key.

Build the deployment helper on the development machine with
`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/job-hunter-deploy ./cmd/deploy`.
Copy it, `scripts/`, and `infra/deployment/` to the server for initial setup.
The server downloads public releases without GitHub credentials. Make the
repository public before activating deployment.
The server needs PostgreSQL, systemd, Caddy, webhook and jq. Supply three protected
files (mode 0600): an application environment file, a PostgreSQL password file,
and a webhook secret of 32–256 URL-safe characters. Do not commit these files.
The environment file accepts an optional `LOG_LEVEL` and a line like:

```text
DATABASE_URL=postgresql://DATABASE_USER@127.0.0.1:5432/job_hunter?sslmode=disable&connect_timeout=5
```

As root, run `bash scripts/setup-deployment.sh DOMAIN APP_ENV PGPASS WEBHOOK_SECRET DEPLOY_BINARY`.
This installs files without activating services or changing PostgreSQL networking.
After the domain's DNS points to the server and ports 80/443 are reachable, run
`bash scripts/activate-deployment.sh FIRST_RELEASE_TAG` for a published release of
the current `main`. In GitHub's repository webhook settings, add
`https://DOMAIN/hooks/deploy-release`, JSON, the same secret, SSL verification
enabled, and only the **Releases** event. HTTP 202 confirms durable queuing.

The application runs as `job-hunter`, starts after reboot and stores files under
`/var/lib/job-hunter`; PostgreSQL data stays outside release directories. The
receiver only queues signed notifications. A separate worker verifies the release,
tag and current `main`, checks downloads, locks deployment and switches `current`
atomically. It requires three successful checks of both health endpoints.
On failure it restores the previous application only if the database is clean and
compatible. It never runs down migrations. Current and previous releases survive
successful cleanup. Inspect failures with `journalctl -u job-hunter-deploy.service`;
fix the cause before manually redelivering the GitHub webhook.
For a deliberate application rollback, run `/usr/local/libexec/job-hunter-deploy rollback`
as root; the same database compatibility and health checks still apply.

`migrations/compatibility.json` declares the schema versions a release can use.
For schema changes, first deploy an application whose reviewed compatibility range
includes the upcoming schema, then add the forward migration in a later release.
Existing migration files must remain unchanged. Back up PostgreSQL before a schema
change. A dirty migration stops deployment and requires manual recovery. After a
worker crash, inspect `processing-*` in `/var/lib/job-hunter-webhook`, remove the
resolved marker, then redeliver; interrupted deployments are never retried blindly.

## Server database console

pgconsole has read-only access throughout `job_hunter`, including future objects
created by the migration role. Dedicated authentication rules limit its database
login to this database over the local Unix socket.

Copy `infra/pgconsole/` and `scripts/setup-pgconsole.sh` to the server, preserving
their relative paths. With Docker Compose v2, jq, OpenSSL and the existing
PostgreSQL/Caddy services available, run `bash scripts/setup-pgconsole.sh user`
as root; `user` is the production migration role. Apply the DNS records in
`infra/` before exposing the HTTPS site. Manage the service directly with:

```bash
docker compose --project-name job-hunter-pgconsole \
  --env-file /etc/job-hunter-pgconsole/runtime.env \
  -f /opt/job-hunter-pgconsole/compose.yaml up -d --force-recreate --wait
```

Use the same Compose arguments with `stop`, `restart`, `ps` or `logs`.
Read `/etc/job-hunter-pgconsole/login` privately over SSH and store it in your
password manager. Setup preserves credentials. Access policy lives in
`infra/pgconsole/access.sql` and `pgconsole.toml.template`; enabling writes later
also requires updating the IAM permissions and production banner in the template.
