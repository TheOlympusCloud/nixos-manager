{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.services.nixos-manager;
  inherit (lib) mkOption types;
  cache = cfg.binaryCache;
  cacheDir = "/var/lib/nixos-manager-cache";
  # What nixos-manager-update runs, as root.
  selfUpdate = pkgs.writeShellApplication {
    name = "nixos-manager-update";
    runtimeInputs = [
      config.nix.package
      config.system.build.nixos-rebuild
      config.programs.ssh.package # for a flake input over SSH
      pkgs.coreutils
      pkgs.curl
      pkgs.gitMinimal # for a flake in a git repository
      pkgs.util-linux # flock
    ];
    text = ''
      flake=${lib.escapeShellArg cfg.selfUpdate.flake}
      url=http://${lib.optionalString (lib.hasPrefix ":" cfg.listen) "127.0.0.1"}${cfg.listen}
      profile=/nix/var/nix/profiles/system
      current=/run/current-system
      switch_lock=/run/nixos/switch-to-configuration.lock
    ''
    + builtins.readFile ./self-update.sh;
  };
  # The cache's signing key, made once: never in the Nix store or a repository.
  cacheKey = pkgs.writeShellApplication {
    name = "nixos-manager-cache-key";
    runtimeInputs = [
      config.nix.package
      pkgs.coreutils
    ];
    text = ''
      umask 077
      cd "$STATE_DIRECTORY"
      if [ ! -s secret-key ]; then
        nix --extra-experimental-features nix-command key generate-secret --key-name nixos-manager-1 > secret-key.new
        mv secret-key.new secret-key
        rm -f public-key
      fi
      if [ ! -s public-key ]; then
        nix --extra-experimental-features nix-command key convert-secret-to-public < secret-key > public-key.new
        chmod 644 public-key.new
        mv public-key.new public-key
      fi
    '';
  };
in
{
  options.services.nixos-manager = {
    enable = lib.mkEnableOption "nixos-manager, the web console for a NixOS fleet kept in one flake repository";

    package = mkOption {
      type = types.package;
      description = "The nixos-manager package. The flake's `nixosModules.default` sets it to its own build.";
    };

    listen = mkOption {
      type = types.str;
      default = "0.0.0.0:8080";
      description = "Address and port the web UI and the MCP endpoint listen on.";
    };

    openFirewall = mkOption {
      type = types.bool;
      default = false;
      description = "Open the port of `listen` in the firewall.";
    };

    dataDir = mkOption {
      type = types.str;
      default = "/var/lib/nixos-manager";
      description = ''
        State folder: the working copy of the fleet repository, API tokens, and the service user's home,
        where git, SSH and Nix keep their configuration and caches. Must be under /var/lib.
      '';
    };

    author = {
      name = mkOption {
        type = types.str;
        example = "Pablo Saura";
        description = "Name every commit is made with.";
      };
      email = mkOption {
        type = types.str;
        example = "pablo@example.com";
        description = "Email every commit is made with.";
      };
    };

    passwordHashFile = mkOption {
      type = types.str;
      example = "/var/lib/secrets/nixos-manager-password";
      description = ''
        File holding the bcrypt hash of the login password (`nixos-manager hash-password` prints one).
        It is read by systemd and handed to the service as a credential, so it can stay readable by root only.
        A string, not a Nix path, so the hash never lands in the world-readable Nix store.
      '';
    };

    remote = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "ssh://git@forgejo.lan:2222/pablo/nixos-config.git";
      description = ''
        Git remote of the fleet repository (`NIXMGR_REMOTE`), cloned on first start and pushed to.
        It is set as `origin` at every start, over the one saved in Settings; leave it null to
        connect Forgejo in Settings instead. Without any remote the app starts a new repository
        from a starter flake.
      '';
    };

    environmentFile = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "/var/lib/secrets/nixos-manager.env";
      description = "Extra `KEY=value` environment for secrets that must not be in the Nix store.";
    };

    binaryCache = {
      enable = lib.mkEnableOption ''
        a binary cache of this server's Nix store, served by harmonia, so the machines download the
        systems the checks built instead of building them. Only useful with `checks.build = true`, which
        keeps those systems in this server's store. It signs with a key made on the first start in
        `${cacheDir}`: `secret-key` stays there, readable by root only, and `public-key` is what the
        machines trust'';
      openFirewall = mkOption {
        type = types.bool;
        default = false;
        description = "Open the cache's port (harmonia's `bind`, 5000 by default) in the firewall.";
      };
    };

    checks.build = mkOption {
      type = types.bool;
      default = false;
      description = ''
        Whether a check builds the system of every machine a change touches, on this server, and
        keeps each one in its store until a later check replaces it.
        With `false`, the default, it runs `nix flake check --no-build`, evaluates every machine and
        dry-builds the changed ones, but builds nothing: each machine builds itself when comin deploys
        the commit, and keeps its running system if that build fails. Commits and pushes are accepted
        after such a check. A dry build does not verify fixed-output hashes, so a wrong `fetchurl` hash
        only fails on the machine. The binary cache then has no new systems to serve.
        `true` needs the disk and CPU to build every machine's system.
      '';
    };

    minFreeGiB = mkOption {
      type = types.ints.unsigned;
      default = 2;
      description = ''
        Free space, in GiB, under which the service queues no Nix job (evaluation, check, package index,
        installer ISO) and Health warns, on the file system of the Nix store or of `dataDir`. Editing,
        committing and pushing keep working. Every 10 minutes, when the store's file system has less than
        one GiB more than this, the `nixos-manager-gc` service collects garbage; set
        `systemd.services.nixos-manager-gc.enable = false` to keep only the daily collection.
      '';
    };

    selfUpdate = {
      enable = lib.mkEnableOption ''
        updating nixos-manager from its web page: a button there starts the `nixos-manager-update`
        service, which updates the `nixos-manager` input of `flake` and switches this host to it as
        root. Anyone with the login password can then install the newest commit of that input, and
        nothing else. Not for a host that comin or another tool deploys: it would switch it back'';
      flake = mkOption {
        type = types.str;
        default = "/etc/nixos#nixos-manager";
        description = ''
          The flake this host is built from, as for `nixos-rebuild --flake`: a folder with a `flake.nix`
          whose input for this repository is named `nixos-manager`, and this host's name in it.
        '';
      };
    };

    extraEnvironment = mkOption {
      type = types.attrsOf types.str;
      default = { };
      example = {
        NIXMGR_NIXD = "nixd --semantic-tokens=false";
      };
      description = "Extra environment variables for the service.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = lib.hasPrefix "/var/lib/" cfg.dataDir;
        message = "services.nixos-manager.dataDir must be under /var/lib (it is the service's StateDirectory).";
      }
      {
        assertion = !(cfg.selfUpdate.enable && config.services.comin.enable or false);
        message = "services.nixos-manager.selfUpdate is not for a host that comin deploys: comin would switch it back. Update the repository's nixos-manager input instead.";
      }
    ];
    warnings = lib.optional (cache.enable && !cfg.checks.build) (
      "services.nixos-manager.binaryCache is on but checks.build is false: checks build nothing, "
      + "so the cache has no systems of the machines to serve."
    );

    # The server stores the fleet's configuration, evaluates it and orchestrates; the machines build
    # their own systems. Keep its store small: every evaluation of a new nixpkgs revision leaves
    # sources and derivations behind. These apply to the whole host; set your own to override them.
    nix.gc = {
      automatic = lib.mkDefault true; # daily (nix.gc.dates)
      options = lib.mkDefault "--delete-older-than 14d";
    };
    nix.settings = {
      auto-optimise-store = lib.mkDefault true; # identical files in the store are stored once
      # When free space falls under 1 GiB while Nix builds or downloads, collect garbage until 3 GiB are free.
      min-free = lib.mkDefault (1024 * 1024 * 1024);
      max-free = lib.mkDefault (3 * 1024 * 1024 * 1024);
    };

    # The daily collection is not enough when evaluations fill the store within a day: collect garbage
    # whenever the store's file system has less than a GiB above the space the service keeps free.
    systemd.services.nixos-manager-gc = {
      description = "Collect Nix garbage when nixos-manager's disk runs low";
      startAt = lib.mkDefault "*:0/10";
      path = [ config.nix.package ];
      serviceConfig.Type = "oneshot";
      script = ''
        free=$(df --output=avail -B1 /nix/store | tail -n 1)
        if [ "$free" -lt ${toString ((cfg.minFreeGiB + 1) * 1024 * 1024 * 1024)} ]; then
          echo "$((free >> 20)) MiB free on the store's file system: collecting garbage"
          nix-collect-garbage
        fi
      '';
    };

    # The button: the service writes this file, and systemd starts the update.
    systemd.paths.nixos-manager-update = lib.mkIf cfg.selfUpdate.enable {
      description = "Update nixos-manager when it asks for it";
      wantedBy = [ "multi-user.target" ];
      pathConfig.PathChanged = "${cfg.dataDir}/update-request";
    };
    systemd.services.nixos-manager-update = lib.mkIf cfg.selfUpdate.enable {
      description = "Update nixos-manager and switch to it";
      # The switch this makes must not stop it halfway (as nixos-upgrade.service).
      restartIfChanged = false;
      unitConfig.X-StopOnRemoval = false;
      startLimitIntervalSec = 0; # updates that fail fast would stop the path unit, and with it the button
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      environment = config.nix.envVars // { HOME = "/root"; } // config.networking.proxy.envVars;
      serviceConfig = {
        Type = "oneshot";
        ExecStart = lib.getExe selfUpdate;
        ExecStopPost = "${lib.getExe selfUpdate} stopped";
        TimeoutStartSec = "2h"; # a build without the binary cache on a small host is slow, not endless
        TimeoutStopSec = "15min"; # going back is a switch too
        RuntimeDirectory = "nixos-manager-update"; # its state and log, which the web page shows
        RuntimeDirectoryPreserve = true;
      };
    };

    users.users.nixos-manager = {
      isSystemUser = true;
      group = "nixos-manager";
      home = cfg.dataDir;
      description = "nixos-manager";
    };
    users.groups.nixos-manager = { };

    networking.firewall.allowedTCPPorts =
      lib.optional cfg.openFirewall (lib.toInt (lib.last (lib.splitString ":" cfg.listen)))
      ++ lib.optional (cache.enable && cache.openFirewall) (
        lib.toInt (lib.last (lib.splitString ":" config.services.harmonia.cache.settings.bind))
      );

    services.harmonia.cache = lib.mkIf cache.enable {
      enable = true;
      signKeyPaths = [ "${cacheDir}/secret-key" ];
    };
    systemd.services.harmonia = lib.mkIf cache.enable {
      requires = [ "nixos-manager-cache-key.service" ];
      after = [ "nixos-manager-cache-key.service" ];
    };
    systemd.services.nixos-manager-cache-key = lib.mkIf cache.enable {
      description = "nixos-manager binary cache signing key";
      wantedBy = [ "multi-user.target" ];
      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        ExecStart = lib.getExe cacheKey;
        StateDirectory = lib.removePrefix "/var/lib/" cacheDir;
        StateDirectoryMode = "0755"; # for the public key; the script keeps the secret one 0600
      };
    };

    systemd.services.nixos-manager = {
      description = "nixos-manager";
      wantedBy = [ "multi-user.target" ];
      # The first start clones the remote, and every evaluation may fetch flake inputs.
      wants = [ "network-online.target" ];
      after = [
        "network-online.target"
        "nix-daemon.socket"
      ];
      path = [
        config.nix.package
        pkgs.git
        pkgs.openssh
      ];
      environment = {
        NIXMGR_AUTHOR_NAME = cfg.author.name;
        NIXMGR_AUTHOR_EMAIL = cfg.author.email;
        NIXMGR_PASSWORD_HASH_FILE = "%d/password-hash";
        NIXMGR_DATA = cfg.dataDir;
        NIXMGR_LISTEN = cfg.listen;
        # Builds (a check builds the machines a change touches) and store writes go through the daemon.
        NIX_REMOTE = "daemon";
        NIXMGR_CHECK_BUILD = if cfg.checks.build then "1" else "0";
        NIXMGR_MIN_FREE_GIB = toString cfg.minFreeGiB;
      }
      // lib.optionalAttrs (cfg.remote != null) { NIXMGR_REMOTE = cfg.remote; }
      // lib.optionalAttrs cfg.selfUpdate.enable { NIXMGR_SELF_UPDATE = "/run/nixos-manager-update"; }
      // cfg.extraEnvironment;

      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        User = "nixos-manager";
        Group = "nixos-manager";
        StateDirectory = lib.removePrefix "/var/lib/" cfg.dataDir;
        StateDirectoryMode = "0700";
        WorkingDirectory = cfg.dataDir;
        LoadCredential = [ "password-hash:${cfg.passwordHashFile}" ];
        EnvironmentFile = lib.mkIf (cfg.environmentFile != null) cfg.environmentFile;
        Restart = "on-failure";
        RestartSec = 5;
        UMask = "0077";

        # A small host: one evaluation at a time takes about a gigabyte (NIXMGR_EVAL_JOBS), and the
        # service gives way to the host's other work. Builds and downloads run in the nix-daemon.
        # No MemoryHigh or idle IO class: they would slow the web server down with the evaluation it
        # runs, and the machines' reports would time out. Nix runs at the lowest priority instead.
        MemoryMax = lib.mkDefault "2G";
        OOMPolicy = lib.mkDefault "continue"; # the evaluation the kernel stops fails, the service stays
        CPUWeight = lib.mkDefault 20;

        # Hardening. Nix needs: the daemon socket (connecting works on a read-only mount), the network
        # (fetching flake inputs, git and SSH to the remote) and a writable home ($HOME/.cache/nix).
        NoNewPrivileges = true;
        PrivateTmp = true;
        PrivateDevices = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectKernelLogs = true;
        ProtectControlGroups = true;
        ProtectClock = true;
        ProtectHostname = true;
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        LockPersonality = true;
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_INET"
          "AF_INET6"
          "AF_NETLINK"
        ];
        CapabilityBoundingSet = "";
        SystemCallArchitectures = "native";
      };
    };
  };
}
