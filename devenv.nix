{ pkgs, ... }:

let
  go = pkgs.go_1_27.overrideAttrs (finalAttrs: _: {
    version = "1.27.5";
    src = pkgs.fetchurl {
      url = "https://go.dev/dl/go${finalAttrs.version}.src.tar.gz";
      hash = "sha256-cri6xmlmaxpycG8HA7q/iTbzFhg6/UzcR5rbKlmzR3k=";
    };
  });
  nodejs = pkgs.nodejs_26;
  pgconsole = pkgs.callPackage ./devenv/pgconsole { inherit nodejs; };
in
{
  packages = with pkgs; [
    age
    go
    go-migrate
    jq
    opentofu
    restic
    sops
  ];

  env.GOTOOLCHAIN = "local";

  scripts.db-migrate = {
    description = "Create SQL migrations or run them against local PostgreSQL or DATABASE_URL.";
    exec = ''
      exec bash "$DEVENV_ROOT/scripts/db-migrate.sh" "$@"
    '';
  };

  services.postgres = {
    enable = true;
    # Match the PostgreSQL major version shipped by Ubuntu 26.04 LTS.
    package = pkgs.postgresql_18;
    initialDatabases = [ { name = "job_hunter"; } ];
  };

  processes.pgconsole = {
    after = [ "devenv:processes:postgres@ready" ];
    exec = ''
      PGCONSOLE_CONFIG="$(
        jq -nr --arg host "$DEVENV_RUNTIME/postgres" --arg user "$(id -un)" \
          --arg port "$PGPORT" '[
            "[[connections]]",
            "id = \"job_hunter\"",
            "name = \"Job Hunter local\"",
            "database = \"job_hunter\"",
            "host = \($host | @json)",
            "port = \($port | tonumber)",
            "username = \($user | @json)",
            "ssl_mode = \"disable\""
          ] | join("\n")'
      )"
      export PGCONSOLE_CONFIG
      unset PGHOST PGPORT PGUSER PGDATABASE PGPASSWORD PGSSLMODE
      exec ${pgconsole}/bin/pgconsole --port 3001
    '';
  };
}
