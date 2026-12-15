# Job Hunter

## Development environment

Install Nix, devenv, and direnv, then enable the direnv hook for your shell.
From the repository root, run `direnv allow` to load Go 1.27.4, OpenTofu and
golang-migrate automatically whenever you enter the directory. You can also run
`devenv shell` to enter the environment manually.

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
