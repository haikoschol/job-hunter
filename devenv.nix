{ pkgs, ... }:

{
  packages = with pkgs; [
    age
    go_1_27
    go-migrate
    opentofu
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
}
