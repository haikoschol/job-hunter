# Job Hunter

## Development environment

Install Nix, devenv, and direnv, then enable the direnv hook for your shell.
From the repository root, run `direnv allow` to load Go 1.27.4 and OpenTofu
automatically whenever you enter the directory. You can also run `devenv shell`
to enter the environment manually.

Run `devenv up postgres` to start the local PostgreSQL database. See
[local database usage](docs/INFRASTRUCTURE.md#local-postgresql) for details.

## Infrastructure

OpenTofu configuration is in `infra/`. See [infrastructure documentation](docs/INFRASTRUCTURE.md)
for credentials, state storage, and local validation commands.
