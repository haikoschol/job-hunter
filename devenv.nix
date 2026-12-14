{ pkgs, ... }:

{
  packages = with pkgs; [
    age
    go_1_27
    opentofu
    sops
  ];

  env.GOTOOLCHAIN = "local";

  services.postgres = {
    enable = true;
    # Match the PostgreSQL major version shipped by Ubuntu 26.04 LTS.
    package = pkgs.postgresql_18;
    initialDatabases = [ { name = "job_hunter"; } ];
  };
}
