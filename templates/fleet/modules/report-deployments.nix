# Tells nixos-manager what comin did on this machine, so its Deployments view
# shows which commit every machine runs and why a deployment failed, with the
# end of comin's log. comin runs no command after an evaluation, so a timer
# asks it every 2 minutes whether it could not evaluate a commit. Another
# reports every 15 minutes that the machine is up and which system it runs,
# so nixos-manager notices a machine that stops, or that runs something else
# than its commit builds. While comin deploys, a service follows its journal and
# reports how far it is every few seconds. When nixos-manager asks in its reply, a report
# also sends the closure of the system the machine runs (every store path, its
# size and what it references), for its Dependencies views.
#
# On when fleet.deployReport.url is set (common.nix). Each machine also needs
# its own report token from the Deployments view in a file, never in this
# repository: without the file it reports nothing. It never fails a deployment.
{
  config,
  lib,
  options,
  pkgs,
  ...
}:
let
  cfg = config.fleet.deployReport;
  report = pkgs.writeShellApplication {
    name = "report-deployment";
    runtimeInputs = [
      pkgs.coreutils
      pkgs.curl
      pkgs.jq
      pkgs.util-linux # flock
      config.nix.package # reads the closure through this machine's own Nix daemon
      config.systemd.package # journalctl: what Nix said when a build failed
    ]
    # comin status: whether its latest evaluation failed
    ++ lib.optional (options.services.comin ? package) config.services.comin.package;
    text = ''
      url=${lib.escapeShellArg cfg.url}
      token_file=${lib.escapeShellArg cfg.tokenFile}
      host=${lib.escapeShellArg config.services.comin.hostname}
      state_dir=${stateDir}
      silent_after=${toString (if cfg.silentAfter == null then 0 else cfg.silentAfter)}
      stalled_after=${toString (if cfg.stalledAfter == null then 0 else cfg.stalledAfter)}
      root=
    ''
    + builtins.readFile ./report-deployment.sh;
  };
  # Holds the default token file and a report that could not be delivered yet.
  stateDir = "/var/lib/nixos-manager-report";
in
{
  options.fleet.deployReport = {
    url = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "http://nixos-manager.home.lan:8080";
      description = "nixos-manager's address as this machine reaches it (LAN or Tailscale); null turns reporting off.";
    };
    tokenFile = lib.mkOption {
      # A string, not a path: a path would copy the token into the world-readable Nix store.
      type = lib.types.str;
      default = "/var/lib/nixos-manager-report/token";
      example = lib.literalExpression "config.sops.secrets.nixos-manager-report.path";
      description = "File holding this machine's report token. Put it there over SSH, or point this at a sops-nix or agenix secret.";
    };
    silentAfter = lib.mkOption {
      type = lib.types.nullOr (lib.types.ints.between 1 8784);
      default = 2;
      example = null;
      description = "Hours without a report after which nixos-manager flags this machine as silent. null for a machine that is often off, like a laptop: it is never flagged.";
    };
    stalledAfter = lib.mkOption {
      type = lib.types.nullOr (lib.types.ints.between 1 8784);
      default = 3;
      example = 12;
      description = "Hours this machine may send heartbeats without reporting anything about the last commit of the branch comin follows, after that commit arrived, before nixos-manager flags it as stalled: comin dropped the commit. Raise it for a machine that builds for hours; null never flags it.";
    };
    version = lib.mkOption {
      type = lib.types.int;
      default = 3;
      readOnly = true;
      internal = true;
      description = "What this module sends, so nixos-manager can offer a newer one: 2 adds the end of comin's log to a failure and reports commits comin cannot evaluate; 3 reads what the machine boots next from its boot loader (comin never sets /nix/var/nix/profiles/system), adds the system comin last switched to, stalledAfter, how far a deployment under way is, when each report happened, and the first error of a failure and the machine's failed units. Copies without this option send deployments, builds and heartbeats only.";
    };
  };

  config = lib.mkIf (cfg.url != null) {
    services.comin = {
      postDeploymentCommand = lib.getExe report;
    }
    # Newer comin also runs a command after every build: failed builds, and new
    # commits that leave this machine unchanged (so nothing is deployed), get reported too.
    // lib.optionalAttrs (options.services.comin ? postBuildCommand) {
      postBuildCommand = lib.getExe report;
    };

    systemd.services.nixos-manager-heartbeat = {
      description = "Tell nixos-manager this machine is up and what it runs";
      serviceConfig = {
        Type = "oneshot";
        ExecStart = "${lib.getExe report} heartbeat";
        StateDirectory = "nixos-manager-report";
        StateDirectoryMode = "0700";
        ProtectSystem = "strict";
        PrivateTmp = true;
        NoNewPrivileges = true;
      };
    };
    systemd.timers.nixos-manager-heartbeat = {
      wantedBy = [ "timers.target" ];
      timerConfig = {
        OnBootSec = "2min";
        OnUnitActiveSec = "15min";
        RandomizedDelaySec = "1min";
      };
    };

    # Waits for comin's next line, so it costs nothing between deployments.
    systemd.services.nixos-manager-progress = {
      description = "Tell nixos-manager how far comin is with a deployment";
      wantedBy = [ "multi-user.target" ];
      serviceConfig = {
        ExecStart = "${lib.getExe report} progress";
        Restart = "always";
        RestartSec = "30s";
        StateDirectory = "nixos-manager-report";
        StateDirectoryMode = "0700";
        ProtectSystem = "strict";
        PrivateTmp = true;
        NoNewPrivileges = true;
      };
    };

    # Reports once a commit comin could not evaluate: nothing else would say why
    # the machine stays behind. It only posts when there is one.
    systemd.services.nixos-manager-eval-check = {
      description = "Tell nixos-manager when comin cannot evaluate a commit";
      serviceConfig = {
        Type = "oneshot";
        ExecStart = "${lib.getExe report} eval";
        StateDirectory = "nixos-manager-report";
        StateDirectoryMode = "0700";
        ProtectSystem = "strict";
        PrivateTmp = true;
        NoNewPrivileges = true;
      };
    };
    systemd.timers.nixos-manager-eval-check = {
      wantedBy = [ "timers.target" ];
      timerConfig = {
        OnBootSec = "3min";
        OnUnitActiveSec = "2min";
      };
    };
  };
}
