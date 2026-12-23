{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.programs.nixos-manager-tui;
in
{
  options.programs.nixos-manager-tui = {
    enable = lib.mkEnableOption "nixos-manager-tui, the nixos-manager console in the terminal";
    package = lib.mkOption {
      type = lib.types.package;
      description = "The nixos-manager-tui package.";
    };
    url = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      # Where the machine already reports its deployments, in a fleet with modules/report-deployments.nix.
      default = config.fleet.deployReport.url or null;
      defaultText = lib.literalExpression "config.fleet.deployReport.url";
      example = "http://nixos-manager.home.lan:8080";
      description = "nixos-manager's address as this machine reaches it. Without one, it is given on the command line: nixos-manager-tui http://….";
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [
      (
        if cfg.url == null then
          cfg.package
        else
          # Not a session variable, which only the next login would have.
          pkgs.runCommand "nixos-manager-tui" { nativeBuildInputs = [ pkgs.makeWrapper ]; } ''
            makeWrapper ${lib.getExe cfg.package} $out/bin/nixos-manager-tui \
              --set-default NIXMGR_URL ${lib.escapeShellArg cfg.url}
          ''
      )
    ];
  };
}
