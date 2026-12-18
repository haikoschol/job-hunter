# Job Hunter

## Development environment

Install Nix, devenv, and direnv, then enable the direnv hook for your shell.
From the repository root, run `direnv allow` to load Go 1.27.4, OpenTofu and
golang-migrate automatically whenever you enter the directory. You can also run
`devenv shell` to enter the environment manually.

## Run the application

In the development environment, start PostgreSQL with `devenv up postgres`
in another terminal, then run `go run ./cmd/job-hunter`.

Run `go run ./cmd/importer` for a single importer connection check. It logs
`ok` and exits on success, or reports an error and exits with a non-zero status.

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
