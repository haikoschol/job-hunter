#!/usr/bin/env bash

set +x
set -euo pipefail

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage:
  db-migrate create <name>
  db-migrate local <up|down|version>
  db-migrate remote <up|down|version>

create   Create timestamped .up.sql and .down.sql files in migrations/.
local    Use the running devenv PostgreSQL database job_hunter.
remote   Use the PostgreSQL connection in DATABASE_URL.
up       Apply all pending migrations.
down     Revert one migration using its .down.sql file.
version  Show the database migration version (an empty database has no version).

Start local PostgreSQL with `devenv up postgres` in another terminal.
For remote connections, use PGPASSFILE or PGPASSWORD for the password.
EOF
}

if [[ $# -eq 0 || ${1:-} == --help || ${1:-} == -h ]]; then
  usage
  exit 0
fi

[[ $# -eq 2 ]] || fail "Expected two arguments. Run db-migrate --help."
command -v migrate >/dev/null || fail "migrate is required. Run this from a devenv shell."

project_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
migrations_dir="$project_root/migrations"

case "$1" in
  create)
    [[ $2 =~ ^[a-z][a-z0-9_]*$ ]] || fail "Use a migration name containing lowercase letters, digits and underscores, starting with a letter."
    exec migrate create -ext sql -dir "$migrations_dir" "$2"
    ;;
  local|remote)
    case "$2" in
      up|down|version) ;;
      *) fail "Expected up, down or version. Run db-migrate --help." ;;
    esac
    ;;
  *) fail "Expected create, local or remote. Run db-migrate --help." ;;
esac

if [[ $1 == local ]]; then
  [[ -n ${DEVENV_RUNTIME:-} ]] || fail "Run local migrations from a devenv shell."
  export PGHOST="$DEVENV_RUNTIME/postgres"
  PGUSER=$(id -un)
  export PGUSER
  database_url='postgresql:///job_hunter?sslmode=disable'
else
  database_url=${DATABASE_URL:-}
  case "$database_url" in
    postgres://*|postgresql://*) ;;
    *) fail "Set DATABASE_URL to an explicit PostgreSQL connection URL for the remote database." ;;
  esac
  authority=${database_url#*://}
  authority=${authority%%[/?#]*}
  host=${authority##*@}
  [[ -n "$host" && "$host" != :* ]] || fail "DATABASE_URL must include a host for the remote database."
  unset PGHOST PGHOSTADDR PGPORT PGUSER PGDATABASE PGSERVICE PGSERVICEFILE
fi

arguments=("$2")
if [[ $2 == down ]]; then
  arguments+=(1)
fi
exec migrate -path "$migrations_dir" -database "$database_url" "${arguments[@]}"
