# `nix flake check` runs this: it evaluates services.nixos-manager in the Proxmox LXC configuration the
# README gives and asserts the generated service and the host's store defaults, then the same with
# checks that build and the binary cache on, whose key script it runs, with the cache but no builds, and
# with the host's own Nix settings; and programs.nixos-manager-tui on a machine of a fleet. The app
# itself is not built.
{
  nixpkgs,
  pkgs,
  module,
  tui,
}:

let
  inherit (nixpkgs) lib;
  machine =
    extra:
    lib.nixosSystem {
      modules = [
        module
        # README.md's /etc/nixos/configuration.nix; keep the two alike.
        (
          { config, modulesPath, ... }:
          {
            imports = [ (modulesPath + "/virtualisation/proxmox-lxc.nix") ];

            nixpkgs.hostPlatform = pkgs.stdenv.hostPlatform.system;
            nix.settings.experimental-features = [
              "nix-command"
              "flakes"
            ];

            services.nixos-manager = {
              enable = true;
              openFirewall = true;
              author = {
                name = "Your Name";
                email = "you@example.com";
              };
              passwordHashFile = "/var/lib/secrets/nixos-manager-password";
              selfUpdate.enable = true;
            };
            environment.systemPackages = [ config.services.nixos-manager.package ];

            system.stateVersion = "26.05";
          }
        )
        { services.nixos-manager.remote = "ssh://git@forgejo.lan:2222/test/fleet.git"; }
        extra
      ];
    };
  system = machine { };
  cached = machine {
    services.nixos-manager.checks.build = true;
    services.nixos-manager.binaryCache = {
      enable = true;
      openFirewall = true;
    };
  };
  cacheNoBuild = machine { services.nixos-manager.binaryCache.enable = true; };
  own = machine {
    nix.gc.automatic = false;
    nix.settings.min-free = 0;
    services.nixos-manager.minFreeGiB = 5;
    services.nixos-manager.selfUpdate.enable = lib.mkForce false;
    systemd.services.nixos-manager.serviceConfig.MemoryMax = "4G";
    systemd.services.nixos-manager-gc.enable = false;
  };
  deployed = machine {
    options.services.comin.enable = lib.mkEnableOption "a stand-in for comin's module";
    config.services.comin.enable = true;
  };
  # A machine with the console in the terminal, and with fleet.deployReport.url as a fleet sets it or not.
  terminal =
    extra:
    lib.nixosSystem {
      modules = [
        tui
        {
          nixpkgs.hostPlatform = pkgs.stdenv.hostPlatform.system;
          programs.nixos-manager-tui.enable = true;
          system.stateVersion = "26.05";
        }
        extra
      ];
    };
  inFleet = terminal {
    options.fleet.deployReport.url = lib.mkOption { };
    config.fleet.deployReport.url = "http://manager.example.invalid:8080";
  };
  alone = terminal { };
  console =
    m: lib.filter (p: lib.getName p == "nixos-manager-tui") m.config.environment.systemPackages;
  warns = m: lib.any (lib.hasInfix "checks build nothing") m.config.warnings;
  inherit (system) config;
  service = config.systemd.services.nixos-manager;
  update = config.systemd.services.nixos-manager-update;
  path = service.environment.PATH;
  # hasInfix matches with a regex, and a regex may not refer to a store path: compare the plain text.
  onPath = p: lib.hasInfix (builtins.unsafeDiscardStringContext "${lib.getBin p}/bin") path;
  checks = {
    "ExecStart runs the package" =
      service.serviceConfig.ExecStart == lib.getExe config.services.nixos-manager.package;
    "runs as its own user" = service.serviceConfig.User == "nixos-manager";
    "the user's home is the state folder" =
      config.users.users.nixos-manager.home == "/var/lib/nixos-manager";
    "state folder" = service.serviceConfig.StateDirectory == "nixos-manager";
    "nix on PATH" = onPath config.nix.package;
    "git on PATH" = onPath pkgs.git;
    "password hash as a credential" =
      service.serviceConfig.LoadCredential == [
        "password-hash:/var/lib/secrets/nixos-manager-password"
      ]
      && service.environment.NIXMGR_PASSWORD_HASH_FILE == "%d/password-hash";
    "remote" =
      service.environment.NIXMGR_REMOTE == "ssh://git@forgejo.lan:2222/test/fleet.git";
    "listens on every address" = service.environment.NIXMGR_LISTEN == "0.0.0.0:8080";
    "firewall port" = lib.elem 8080 config.networking.firewall.allowedTCPPorts;
    "no binary cache unless asked" =
      !config.services.harmonia.cache.enable && !(config.systemd.services ? nixos-manager-cache-key);
    "binary cache served by harmonia" = cached.config.services.harmonia.cache.enable;
    "it signs with the key made on first start" =
      cached.config.services.harmonia.cache.signKeyPaths == [ "/var/lib/nixos-manager-cache/secret-key" ];
    "harmonia waits for the key" =
      lib.elem "nixos-manager-cache-key.service" cached.config.systemd.services.harmonia.requires
      && lib.elem "nixos-manager-cache-key.service" cached.config.systemd.services.harmonia.after;
    "cache port" = lib.elem 5000 cached.config.networking.firewall.allowedTCPPorts;
    "checks only evaluate by default" = service.environment.NIXMGR_CHECK_BUILD == "0";
    "checks.build = true reaches the service" =
      cached.config.systemd.services.nixos-manager.environment.NIXMGR_CHECK_BUILD == "1";
    "a cache without builds warns" = warns cacheNoBuild && !warns cached && !warns system;
    "garbage collected" = config.nix.gc.automatic && config.nix.gc.options == "--delete-older-than 14d";
    "store optimised" = config.nix.settings.auto-optimise-store;
    "garbage collected when space runs low" =
      config.nix.settings.min-free == 1024 * 1024 * 1024
      && config.nix.settings.max-free == 3 * 1024 * 1024 * 1024;
    "the host's own Nix settings win" = !own.config.nix.gc.automatic && own.config.nix.settings.min-free == 0;
    "memory and CPU limits for a small host" =
      service.serviceConfig.MemoryMax == "2G"
      && service.serviceConfig.OOMPolicy == "continue"
      && service.serviceConfig.CPUWeight == 20;
    "no limit that slows the web server down with an evaluation" =
      !(service.serviceConfig ? MemoryHigh) && !(service.serviceConfig ? IOSchedulingClass);
    "no Nix job under 2 GiB free" = service.environment.NIXMGR_MIN_FREE_GIB == "2";
    "garbage collected every 10 minutes when space runs low" =
      config.systemd.timers ? nixos-manager-gc
      && lib.toList config.systemd.timers.nixos-manager-gc.timerConfig.OnCalendar == [ "*:0/10" ]
      && lib.hasInfix "-lt ${toString (3 * 1024 * 1024 * 1024)} ]" config.systemd.services.nixos-manager-gc.script
      && lib.hasInfix "nix-collect-garbage" config.systemd.services.nixos-manager-gc.script;
    "the file the server writes starts the update" =
      config.systemd.paths.nixos-manager-update.pathConfig.PathChanged
      == "${service.environment.NIXMGR_DATA}/update-request";
    "the server reads where the update writes" =
      service.environment.NIXMGR_SELF_UPDATE == "/run/${update.serviceConfig.RuntimeDirectory}";
    "the update survives the switch it makes" = !update.restartIfChanged;
    "no update from the web page where comin deploys" = lib.any (
      a: !a.assertion && lib.hasInfix "comin" a.message
    ) deployed.config.assertions;
    "no update service unless asked" =
      !(own.config.systemd.services ? nixos-manager-update)
      && !(own.config.systemd.paths ? nixos-manager-update)
      && !(own.config.systemd.services.nixos-manager.environment ? NIXMGR_SELF_UPDATE);
    "the terminal console knows the server the machine reports to" =
      lib.length (console inFleet) == 1
      && lib.hasInfix "--set-default NIXMGR_URL" (lib.head (console inFleet)).buildCommand
      && lib.hasInfix "http://manager.example.invalid:8080" (lib.head (console inFleet)).buildCommand;
    "the terminal console without an address" =
      console alone == [ alone.config.programs.nixos-manager-tui.package ];
    "a host overrides the limits, the threshold and the low-space collection" =
      own.config.systemd.services.nixos-manager.serviceConfig.MemoryMax == "4G"
      && own.config.systemd.services.nixos-manager.serviceConfig.CPUWeight == 20
      && own.config.systemd.services.nixos-manager.environment.NIXMGR_MIN_FREE_GIB == "5"
      && !(own.config.systemd.timers ? nixos-manager-gc);
  };
  makeKey = cached.config.systemd.services.nixos-manager-cache-key.serviceConfig.ExecStart;
  failed = lib.attrNames (lib.filterAttrs (_: ok: !ok) checks);
in
# The whole system must instantiate (module assertions, and the package's derivation too); only the
# plain path text is kept, so the check does not depend on building anything.
assert
  builtins.stringLength (builtins.unsafeDiscardStringContext config.system.build.toplevel.drvPath) > 0;
assert
  builtins.stringLength (builtins.unsafeDiscardStringContext cached.config.system.build.toplevel.drvPath)
  > 0;
if failed != [ ] then
  throw "module check failed: ${lib.concatStringsSep ", " failed}"
else
  # The key script as systemd runs it: the first start makes the key, a restart keeps it, and a lost
  # public key is derived again from the secret one. The update's script only has to build, which runs
  # ShellCheck on it; ./selfupdate_test.go runs it.
  pkgs.runCommand "nixos-manager-module-check" { } ''
    test -x ${update.serviceConfig.ExecStart}
    export HOME=$TMPDIR STATE_DIRECTORY=$TMPDIR/cache
    mkdir -m 755 "$STATE_DIRECTORY"
    ${makeKey}
    test "$(stat -c %a "$STATE_DIRECTORY/secret-key")" = 600
    test "$(stat -c %a "$STATE_DIRECTORY/public-key")" = 644
    grep -Eq '^nixos-manager-1:[A-Za-z0-9+/]{43}=$' "$STATE_DIRECTORY/public-key"
    cp "$STATE_DIRECTORY/public-key" "$STATE_DIRECTORY/secret-key" .
    ${makeKey}
    cmp public-key "$STATE_DIRECTORY/public-key"
    cmp secret-key "$STATE_DIRECTORY/secret-key"
    rm "$STATE_DIRECTORY/public-key"
    ${makeKey}
    cmp public-key "$STATE_DIRECTORY/public-key"
    touch $out
  ''
