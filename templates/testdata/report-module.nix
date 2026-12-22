# A machine with the deployment reporter on, a laptop that is never flagged as
# silent, and a machine with reporting off.
# Run by TestReportModuleWiresComin (needs real Nix and network).
let
  nixpkgs = builtins.getFlake "github:NixOS/nixpkgs/nixos-26.05";
  comin = builtins.getFlake "github:nlewo/comin";
  inherit (nixpkgs) lib;
  machine =
    url: extra:
    nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        comin.nixosModules.comin
        { nixpkgs.overlays = [ comin.overlays.default ]; }
        ../fleet/modules/report-deployments.nix
        {
          boot.loader.grub.enable = false;
          fileSystems."/" = {
            device = "nodev";
            fsType = "tmpfs";
          };
          system.stateVersion = "26.05";
          networking.hostName = "pi";
          services.comin = {
            enable = true;
            remotes = [
              {
                name = "origin";
                url = "https://forgejo.example.invalid/fleet.git";
                branches.main.name = "main";
              }
            ];
          };
          fleet.deployReport.url = url;
        }
        extra
      ];
    };
  on = machine "http://manager.example.invalid:8080" { };
  laptop = machine "http://manager.example.invalid:8080" { fleet.deployReport.silentAfter = null; };
  off = machine null { };
  c = on.config.services.comin;
  beat = on.config.systemd.services.nixos-manager-heartbeat;
in
{
  deploy = c.postDeploymentCommand != null;
  build = if on.options.services.comin ? postBuildCommand then c.postBuildCommand == c.postDeploymentCommand else "absent";
  off = off.config.services.comin.postDeploymentCommand == null && !(off.config.systemd.services ? nixos-manager-heartbeat);
  heartbeat = beat.serviceConfig.ExecStart == "${c.postDeploymentCommand} heartbeat"
    && on.config.systemd.timers.nixos-manager-heartbeat.timerConfig.OnUnitActiveSec == "15min"
    && builtins.elem "timers.target" on.config.systemd.timers.nixos-manager-heartbeat.wantedBy;
  version = on.config.fleet.deployReport.version;
  evalCheck = on.config.systemd.services.nixos-manager-eval-check.serviceConfig.ExecStart == "${c.postDeploymentCommand} eval"
    && on.config.systemd.timers.nixos-manager-eval-check.timerConfig.OnUnitActiveSec == "2min";
  progress =
    let
      follow = on.config.systemd.services.nixos-manager-progress;
    in
    follow.serviceConfig.ExecStart == "${c.postDeploymentCommand} progress"
    && follow.serviceConfig.Restart == "always"
    && builtins.elem "multi-user.target" follow.wantedBy
    && !(off.config.systemd.services ? nixos-manager-progress);
  # comin and journalctl are on the script's PATH. A regex may not refer to a
  # store path (hasInfix matches one), so the folder is compared as plain text.
  tools =
    map
      (
        t:
        lib.hasInfix (builtins.unsafeDiscardStringContext "${lib.getBin t}/bin") (
          builtins.readFile c.postDeploymentCommand
        )
      )
      [
        on.config.services.comin.package
        on.config.systemd.package
      ];
  # How many hours each machine may stay silent, as the script sends it.
  silentAfter = [
    (lib.hasInfix "silent_after=2\n" (builtins.readFile c.postDeploymentCommand))
    (lib.hasInfix "silent_after=0\n" (builtins.readFile laptop.config.services.comin.postDeploymentCommand))
  ];
  # Building this builds the script, which runs shellcheck on it.
  script = on.pkgs.runCommand "report-deployment-check" { } "test -x ${c.postDeploymentCommand} && touch $out";
}
