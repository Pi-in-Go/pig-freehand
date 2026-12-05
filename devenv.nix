{ pkgs, ... }:

{
  languages.go.enable = true;
  languages.go.package = pkgs.go_1_26;

  packages = [
    pkgs.bash
    pkgs.git
    pkgs.jq
  ];

  enterTest = ''
    bash scripts/e2e_verify.sh
  '';
}
