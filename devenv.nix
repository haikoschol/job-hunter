{ pkgs, ... }:

{
  packages = with pkgs; [
    age
    go_1_27
    opentofu
    sops
  ];

  env.GOTOOLCHAIN = "local";
}
