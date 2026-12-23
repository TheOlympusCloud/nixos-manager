# nixos-manager

<p align="center">
  <img src="docs/images/intro.gif" width="800" alt="The console's welcome page: 'Every machine. One source of truth.' next to a turning globe drawn in ASCII characters">
</p>

A self-hosted console for all the NixOS machines configured by one git flake
repository. It evaluates every machine with Nix and shows the fleet visually:
what each machine runs, where it comes from, and what a change will do to it.
An MCP server gives automation the same features.

| The fleet graph | A machine's page |
|---|---|
| ![The fleet graph: three machines with the services they run, their packages and users, and their deployment state, linked to the services they share](docs/images/fleet.png) | ![The homeserver's page: its packages, services, users, ports and file systems, its features and the commit it runs](docs/images/machine.png) |
| **Health** | **Packages across the fleet** |
| ![Health: a machine that failed to build, SSH that accepts passwords or root logins, each finding with the machines it concerns and a fix](docs/images/health.png) | ![The packages matrix: every package against every machine, with its version and where it is set](docs/images/packages.png) |

- **Fleet graph**: machines, the services and programs they enable, the shared
  modules that configure them, their packages, users and flake inputs, as an
  interactive graph.
- **Health**: evaluation errors, a disabled firewall, SSH with passwords or
  root logins, no fail2ban or garbage collection, outdated flake inputs,
  unsupported NixOS releases, packages on every machine but one, failed or
  lagging deployments, machines a push does not reach (comin off, or
  pulling another repository), and a last commit on the branch comin deploys
  that has not passed a check. Most findings have a **Fix** button that
  applies the setting to every affected machine, or checks the commit.
- **Forgejo**: connect the fleet repository from Settings with a deploy key
  the app creates; a push webhook keeps the console in step with pushes made
  elsewhere and checks every pushed commit, Forgejo shows each result as a
  commit status, and commits and files link to their Forgejo pages.
- **Deployments**: every machine's comin reports what it deployed, so after a
  push you watch the rollout reach each machine, and see failures with
  comin's error. A failed deployment offers to revert the commits that broke
  the machine, through the usual check, commit and push.
- **Try on one machine**: from Changes, push a checked change to one machine's
  `testing-<host>` branch, which its comin deploys there alone (a reboot undoes
  it), watch it there, then promote it to `main` or end the trial.
- **Secrets** with sops-nix: Wi-Fi passwords, API keys, password hashes,
  comin's pull token for a private repository and each machine's report token,
  encrypted in the repository for this server and the machines that get them
  (every machine, one, or those that turn a fleet module on), each machine
  decrypting its own with its SSH host key. Settings → Secrets
  keeps the machines' keys and `.sops.yaml`, writes values encrypted, and shows
  one only when asked; machine pages list what each machine gets, and option
  forms offer a secret where a file path goes.
- **Machine pages**: packages (with the file that adds each one), services and
  programs, users and SSH keys, their homes, ports and file systems, and **Essentials**:
  time zone, locale, keyboard, garbage collection, store optimisation, zram,
  firewall, SSH, fail2ban and Tailscale, each with its real value and where it
  is set.
- **Change things by clicking**: add or remove packages from a search of the
  nixpkgs the flake locks, add popular services (Jellyfin, Immich, Syncthing,
  Home Assistant, Docker…) from a catalog, add users and SSH keys, and set any
  option through forms built from the NixOS option documentation. These edits
  go into the machine's `hosts/<name>/managed.json`, which `modules/managed.nix`
  applies with priority over hand-written values (but not over `mkForce`);
  hand-written Nix is never rewritten.
- **Any package, your way**: every package of a machine, NixOS's defaults and
  hand-written ones included, can be removed, replaced, taken from another
  nixpkgs (`nixos-unstable`, say) or rebuilt with other arguments, attributes,
  version, source or patches, or with a Nix file of its own; **Reset to
  default** puts it back, and **Copy to…** makes the same
  change on other machines. See [Customise any package](#customise-any-package).
- **Every machine at once**: add, remove, replace or customise a package, and
  a user's home packages, for every machine in one click, in
  `modules/managed.json`; each machine's own `managed.json` still wins. See
  [Every machine at once](#every-machine-at-once).
- **Modules**: bundle packages and settings (a media server, a desktop, a
  build machine) as a NixOS module of their own, turn it on machine by machine
  with one switch, and give it options each machine sets its own way, such as
  a port. See [Fleet modules](#fleet-modules).
- **home-manager**: per machine and user, turn it on, add and remove packages,
  set any home-manager option from a search, keep dotfiles, put secrets in
  `~` (`.netrc`, a token in `gh`'s or `rclone`'s config) without them reaching
  the Nix store, and write a module of your own, all checked, committed and
  deployed like the rest, and copy a home to other machines. See [Homes with
  home-manager](#homes-with-home-manager).
- **Real values**: an option's effective value on each machine and the file
  that sets it, compared across the fleet, with "copy to" other machines.
- **New machines**: a wizard creates `hosts/<name>/` with a role preset
  (server, desktop or minimal), its first user (SSH keys, sudo, home-manager)
  and the hardware configuration; the starter flake picks up every folder in
  `hosts/`. A physical machine or VM can get a
  disk layout instead (ext4 or Btrfs, with disko): its page then fetches the
  installer's SSH host key for its secrets and gives the `nixos-anywhere`
  command that installs it. Or build an **installer ISO** for it: a USB stick
  whose `sudo fleet-install` installs the machine from the repository, already
  enrolled. The console never runs the install itself.
- **Fleet matrices**: which package and which service runs on which machine.
- **What each machine has installed**: every machine reports the closure of
  the system it runs. Its **Dependencies** tab browses it as a tree, like
  `nix-tree`: what each package uses, what uses it, and why it is there. The
  **Dependencies** view lists every package and library against the machines,
  with their versions, and where they differ. See [What each machine has
  installed](#what-each-machine-has-installed).
- **Flake inputs**: each input's revision and age; update one or all and see
  what moved (with compare links) and which package versions change on which
  machine.
- **Scheduled updates**: every week or every day, at the hour you pick, or
  with **Update now**, every input is updated on the `flake-update` branch on
  top of what the machines deploy, and checked. Inputs shows what moved and
  which versions change on each machine, a notification says it is ready (or
  failed), and **Merge** puts it on `main` with one click. Nothing reaches the
  machines before that click.
- **Updates itself**: a banner says when this repository has a newer version,
  and **Update now** installs it and goes back to the old one if it does not
  answer. See [Update from the web interface](#update-from-the-web-interface).
- **Changes in NixOS terms**: before committing, see per machine which
  packages, versions, services, users, ports and settings the working copy
  changes, and which inputs moved. History shows the same for every commit,
  and **Push** first shows it for what the push deploys, compared with what is
  pushed. A machine counts as changed whenever its system derivation
  (`system.build.toplevel`) does; a new kernel, kernel module, initrd or
  kernel parameter shows as "Reboot needed". A machine whose system does not
  evaluate, a failed assertion for instance, shows its error. Each changed
  machine also lists:
  - the systemd units a switch restarts, reloads, starts, stops, or leaves
    running the old version ("Not restarted", e.g. `restartIfChanged = false`),
    decided as `switch-to-configuration` decides for a unit that runs. Units
    are compared by their NixOS settings, so a change to a unit file that
    only a package ships is not listed;
  - the `/etc` files added, removed or changed;
  - when this server has built both systems (with `checks.build = true`, a
    check builds the machines it changes), every dependency whose version or size changes and the system's
    closure size before and after, from `nix store diff-closures`.

  An edit that touches none of these (a sysctl, say) shows as "Other
  configuration".
- **Checks**: on exactly the staged changes, with live output, `nix flake check`
  and then a real build of every machine whose system they change compared with
  the newest pushed commit that passed a check (by system derivation, as Changes
  compares), so a package or system that evaluates but does not build fails the
  check. That is what is pushed, unless it has not passed a check (pushed from
  elsewhere, or failed): then a machine broken there is built again, and fails.
  While no pushed commit has passed, every machine is built. Builds happen only
  with `checks.build = true`: by default a check evaluates and dry-builds those
  machines instead (next point). The result says which machines were built, which
  failed, which need a reboot, and what Nix built and downloaded (from a dry run
  first). Configurations you tick are dry-built on top, which only evaluates
  them. Outside [light mode](#light-mode), a commit needs a passing check of the
  staged changes, and a push needs a
  passing check of the commit being pushed that compared it with the commit a
  check would compare with now (the remote may have moved since, or a check of
  it finished). In the web UI you can override both explicitly; MCP clients
  cannot. Passed checks are kept in `$NIXMGR_DATA/checks.json`, so a restart
  does not ask for them again; checks passed before checks built the machines
  only evaluated, and must run again. Checks run one at a time in their own
  queue, so a long check never holds up package search, Lock or Update; the
  fleet views wait only while its Nix process runs, as one evaluation runs at a
  time ([What it needs](#what-it-needs)).
  With `checks.build = true`, the systems they build can be served to the
  machines as a [binary cache](#binary-cache).
- **Checks that only evaluate**, the default (`services.nixos-manager.checks.build = false;`,
  `NIXMGR_CHECK_BUILD=0`): a check still runs `nix flake check --no-build`
  (the flake's own `checks` are evaluated, not built), evaluates and compares
  every machine, and dry-builds the changed ones, which says what Nix would
  build and download. It builds nothing, and keeps no GC root for those
  machines: the server drops every root earlier checks made when it starts. Each machine builds itself when
  comin deploys the commit, and keeps its running system if that build fails.
  This suits a small server: the machines build their systems anyway, so the
  server's builds are a second copy. The log says, per machine, `hades: not
  built here; it builds itself when comin deploys (checks.build = false).`; the
  result lists those machines under `evaluatedOnly` instead of `built`, and
  commits, pushes and **Try on <machine>** accept it like any passing check. A
  dry build does not verify fixed-output hashes, so a wrong `fetchurl` hash
  only fails on the machine. The check also drops the old GC root of each
  machine it only evaluated, even for changes never committed, so with the
  binary cache on, the cache may lose the system that machine runs now. Back on
  `true`, a machine is built again only once a change touches it.
- **Light mode**, on unless Settings → Checks turns it off: the server's
  checks are off. A commit
  only needs its Nix files to parse (`nix-instantiate --parse`, which evaluates
  nothing), a push needs no check, and pushed commits are not checked: each
  machine evaluates and builds what comin pulls before it switches, keeps its
  running system when that fails, and reports how it went, with what Nix said,
  in Deployments. One push can still be checked here from the push dialog. See
  [Light mode](#light-mode).
- **Checks of pushed commits**: a commit pushed without the console's check
  (from a laptop, Forgejo's web editor, or with Push without checks) is checked
  when the push webhook announces it, on any branch: `nix flake check`, then a
  build (a dry build, with `checks.build = false`) of every machine whose system differs from the newest commit before it
  (on its first-parent line) whose tree passed a check, or of every machine
  when none of the last 100 did. A commit whose tree already passed (a push
  from the console) is not checked again. The result shows in Changes →
  Checks, as a commit status in Forgejo (Settings → Forgejo → Commit
  statuses), and in
  Health while the last commit of the branch comin deploys has not passed:
  Health's **Check** button runs the same check, and MCP's `run_check` takes a
  `commit`. Commits waiting for a check are kept in
  `$NIXMGR_DATA/pushed-checks.json`, so a restart checks them after all. Only
  the commit a push leaves at the tip of its branch is checked: comin deploys
  that one, never the commits before it in the same push. A job's log has
  **Cancel** while a check, lock, update or ISO build runs: its Nix processes
  are killed, and a cancelled check does not count as passed. Asking again for
  a check of the same staged files (or the same lock or update) while one is
  queued or running joins that job instead of queuing another.
- **Git**: stage, commit, branches, push and pull, revert a commit, merge a
  `testing-<host>` branch, delete a branch (the branch menu's **Delete**, here
  and optionally on the remote; see `delete_branch` under [MCP](#mcp) for what
  it refuses), repository and per-file history with diffs and restore. Every
  commit uses the configured person's name and email.
- **Code**: a Nix editor with `nixd` completion, diagnostics and option docs,
  and `nixfmt`, for the hand-written files.
- **Command palette** (Ctrl/Cmd+K): jump to any machine, package, service,
  option, file or action.
- **In the terminal too**: `nixos-manager-tui` is this console as a terminal
  program for every machine of the fleet: the same views and edits, through the
  same server. See [In the terminal](#in-the-terminal).
- Login for the UI, limited against password guessing; named, revocable API
  tokens for MCP clients and scripts, each read-only, edit without push, or
  full, with an optional expiry. Every commit names the session or token that
  made it.

The repository is a normal git repository whose remote is Forgejo. Each machine
runs [comin](https://github.com/nlewo/comin), pulls from Forgejo and switches
to `nixosConfigurations.<its hostname>`.

**Video tutorial:** [Nix, NixOS and nixos-manager](docs/video.md), a narrated
46-minute walkthrough of how Nix works and of every part of the console, also
as one short video per chapter.

<p align="center">
  <a href="https://www.youtube.com/watch?v=6RzpxML3bPw"><img src="https://img.youtube.com/vi/6RzpxML3bPw/hqdefault.jpg" width="480" alt="Watch the video tutorial on YouTube: One Repo, Every Machine: Nix, NixOS and nixos-manager Explained"></a>
</p>

## Run it in a Proxmox LXC (recommended)

nixos-manager is happiest in its own NixOS container: Nix is right there, so it
evaluates, locks and checks the fleet for real, and the container can later
become one of the fleet's machines. The commands below run as root on the
Proxmox host, then in the container. The module builds nixos-manager with the
container's own nixpkgs, which needs Go 1.26: NixOS 26.05 or newer.

1. **Get the NixOS container template.** NixOS's Hydra builds it from
   `nixos/modules/virtualisation/proxmox-lxc.nix` for every 26.05 update
   (x86_64 only):

   ```sh
   wget -O /var/lib/vz/template/cache/nixos-26.05-proxmox-lxc.tar.xz \
     https://hydra.nixos.org/job/nixos/release-26.05/nixos.proxmoxLXC.x86_64-linux/latest/download-by-type/file/system-tarball
   ```

   That folder is the `local` storage's container templates; in the web UI the
   same is **local → CT Templates → Download from URL**.

2. **Create the container.** Put your SSH public key in a file first; Proxmox
   copies it to root in the container (a root password set from Proxmox does
   not work on NixOS).

   ```sh
   echo 'ssh-ed25519 AAAA... you@laptop' > /root/me.pub
   pct create 120 local:vztmpl/nixos-26.05-proxmox-lxc.tar.xz \
     --hostname nixos-manager \
     --ostype nixos --unprivileged 1 --features nesting=1 \
     --cores 4 --memory 4096 --swap 2048 \
     --rootfs local-lvm:30 \
     --net0 name=eth0,bridge=vmbr0,ip=dhcp \
     --ssh-public-keys /root/me.pub \
     --onboot 1 --start 1
   lxc-info -n 120 -iH    # the container's address
   ```

   - `120` is any free ID, and `local-lvm` the storage for its disk
     (`local-zfs` on a ZFS install).
   - `--ostype nixos` makes Proxmox hand the network to systemd-networkd, as the
     image expects. `--features nesting=1` is required: systemd's service
     sandboxing and Nix's build sandbox need it.
   - Size: the command above leaves room. In the default mode the server
     should need about 1 core, 2 GB of RAM and 15 GB of disk, an estimate:
     measure yours with `scripts/footprint.sh` before you make the container
     smaller ([What it needs](#what-it-needs)). Each NixOS evaluation takes
     about 1 GB, and the server runs one at a time.
     `services.nixos-manager.checks.build = true;` makes checks build
     every changed machine here: then size the disk for all their systems
     (a gaming desktop with Steam and the NVIDIA driver takes several GB), and
     give it more cores. An
     [installer ISO](#install-from-an-installer-iso) is always built here, and
     the last 3 are kept, about 1 GB each.

3. **Configure it.** `ssh root@<address>`, then write `/etc/nixos/flake.nix`:

   ```nix
   {
     inputs = {
       nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
       nixos-manager = {
         url = "github:TheOlympusCloud/nixos-manager";
         inputs.nixpkgs.follows = "nixpkgs";
       };
     };

     outputs =
       { nixpkgs, nixos-manager, ... }:
       {
         nixosConfigurations.nixos-manager = nixpkgs.lib.nixosSystem {
           modules = [
             nixos-manager.nixosModules.default
             ./configuration.nix
           ];
         };
       };
   }
   ```

   and `/etc/nixos/configuration.nix`:

   ```nix
   { config, modulesPath, ... }:
   {
     imports = [ (modulesPath + "/virtualisation/proxmox-lxc.nix") ];

     nixpkgs.hostPlatform = "x86_64-linux";
     nix.settings.experimental-features = [
       "nix-command"
       "flakes"
     ];

     services.nixos-manager = {
       enable = true;
       openFirewall = true; # port 8080
       author = {
         name = "Your Name"; # every commit is made as this person
         email = "you@example.com";
       };
       passwordHashFile = "/var/lib/secrets/nixos-manager-password";
       selfUpdate.enable = true; # the Update now button
     };
     # For `nixos-manager hash-password`.
     environment.systemPackages = [ config.services.nixos-manager.package ];

     system.stateVersion = "26.05";
   }
   ```

   Switch to it. The first time builds nixos-manager (Go and the web UI), which
   takes a few minutes:

   ```sh
   nixos-rebuild switch --flake /etc/nixos#nixos-manager
   ```

   On a small container, build on a stronger machine with Nix instead: copy
   the two files to a folder there and run `nixos-rebuild switch --flake
   .#nixos-manager --target-host root@<address>` in it. It builds there and
   copies only the result to the container. Updates of nixos-manager can go
   the same way.

   If this repository lives on your Forgejo instead of GitHub, use
   `url = "git+https://forgejo.lan/you/nixos-manager.git";` and add
   `programs.git.enable = true;`: Nix fetches git inputs with git, which the
   template lacks, so borrow it for the first switch:

   ```sh
   nix --extra-experimental-features 'nix-command flakes' shell nixpkgs#git \
     -c nixos-rebuild switch --flake /etc/nixos#nixos-manager
   ```

4. **Set the login password.** The service waits for this file:

   ```sh
   install -d -m 700 /var/lib/secrets
   read -rsp 'Password: ' pw; echo
   printf '%s\n' "$pw" | nixos-manager hash-password > /var/lib/secrets/nixos-manager-password
   unset pw
   systemctl restart nixos-manager
   ```

5. Open `http://<address>:8080`, log in, and connect Forgejo in **Settings**
   (see [Forgejo access](#forgejo-access)).

The service runs as the `nixos-manager` user, with its working copy, deploy
key, tokens and Nix caches in `/var/lib/nixos-manager`; `journalctl -u
nixos-manager` has its log. Other options: `dataDir` (that folder, default
`/var/lib/nixos-manager`; it must be under `/var/lib`, as it is the service's
state directory), `listen` (default `0.0.0.0:8080`),
`remote` (sets `NIXMGR_REMOTE`; leave it out to connect Forgejo in Settings),
`environmentFile` (extra secrets as `KEY=value`), `extraEnvironment`,
`binaryCache` (see [Binary cache](#binary-cache)), `checks.build` (Checks
that only evaluate, at the top), `minFreeGiB` ([What it needs](#what-it-needs))
and `selfUpdate` ([Update from the web interface](#update-from-the-web-interface)).

The module also keeps the host's Nix store small, as defaults you can
override in the same configuration: `nix.gc` collects garbage every day and
deletes system generations older than 14 days, `auto-optimise-store` stores
identical files once, and when free space falls under 1 GiB (`min-free`)
during a build or download, Nix collects garbage until 3 GiB are free
(`max-free`). Every evaluation of a new nixpkgs revision leaves sources and
derivations behind, which the next collection frees.

### What it needs

In its default mode ([light mode](#light-mode), checks that only evaluate) the
server keeps the repository, edits and pushes it, and reads what the machines
report; the machines evaluate and build what they deploy. It evaluates only
what a view asks for (a machine's page, Health, **Compare**, a commit's diff,
option search), one Nix evaluation at a time, and nothing by itself: not on a
commit, a push or the push webhook, and not for Deployments or the
notifications.

What it should need, estimated rather than measured on a fleet yet
(`scripts/footprint.sh`, below, measures yours):

| | Default mode | `checks.build = true` |
|---|---|---|
| CPU | 1 core; 2 make the views quicker | 4 or more: checks build |
| Memory | About 2 GB: about 1 GB for the one evaluation that runs, 100 MB for the service | 4 to 8 GB, with `NIXMGR_EVAL_JOBS` at 2 |
| Disk | About 15 GB: the host's own system, the sources of the nixpkgs revisions in use (about 0.5 GB each), Nix's cache (at most 2 GiB), 3 installer ISOs (about 1 GB each) and 2 GiB kept free | 30 GB or more: the systems of every machine checks build |

It keeps itself within that, with defaults you can change:

- **One evaluation at a time**, in every job queue together
  (`NIXMGR_EVAL_JOBS`, default 1): a NixOS evaluation, `nix flake check`, a
  build or an installer ISO. **Lock** and **Update** do not wait. A long check
  or ISO build makes the fleet views wait for it: with `checks.build = true`
  on a larger server, set `NIXMGR_EVAL_JOBS` to 2. A newer request for the same
  view (the working copy, the last commit, the pushed tree, one option's
  values) replaces an older one that waits.
- **Nothing written for nothing.** In light mode evaluations write no
  derivation files to the store (`nix eval --read-only`; checks, which build
  from them, are not run). Package search downloads the package list that the
  locked nixpkgs's NixOS release published (`packages.json.br`, about 9 MB; for
  nixos-25.11's 132,579 packages, read in about 10 s, keeping 21 MiB of memory)
  instead of evaluating all of nixpkgs; a
  nixpkgs that no channel released (pinned to another commit by hand) has no
  package search, and says so. Option search still evaluates the one machine
  searched (about 1 GB and a minute), again after a lock change or a commit.
- **No Nix job on a full disk.** Under `minFreeGiB` (2) free on the file system
  of the Nix store or of the data folder, every Nix job is refused with
  `server disk low: <N> GiB free on <path>`, and Health and `fleet_insights`
  show **server-disk-low**. Editing, staging, committing and pushing keep
  working, so git always has room. The module's `nixos-manager-gc` checks every
  10 minutes and collects garbage when the store has less than a GiB above
  that.
- **Caches trimmed.** `$HOME/.cache/nix` (evaluation, fetcher and tarball
  caches, which Nix's garbage collector never touches) is trimmed to
  `NIXMGR_NIX_CACHE_GIB` (2) at start-up and daily, the least recently written
  first, and the temporary folders (`nixmgr-*`) a stop left behind are removed.
- **Service limits** (module, `mkDefault`): `MemoryMax` 2G (an evaluation
  larger than that is stopped and fails, `OOMPolicy` `continue` keeps the
  service) and `CPUWeight` 20. Override them with
  `systemd.services.nixos-manager.serviceConfig`.
- **Answers first.** Nix runs at the lowest priority (`nice` 19), so pages, MCP
  calls and the machines' reports keep answering while it evaluates. Option
  values (**Compare**, `compare_option`) wait for the machine being evaluated,
  not for the whole fleet.

Health shows the server's free space and memory under its title, and MCP's
`status` returns them as `server`. To see where the disk goes, run
`scripts/footprint.sh` as root on the server (copy it there; it needs bash,
coreutils, Nix and systemd): it prints `df` of `/`, `/nix` and the data folder,
the size of the store, of `$HOME/.cache/nix` and of the data folder, and the
service's memory. Run it before an upgrade and a day after (when the nightly
collection has run, or after `systemctl start nix-gc`) to compare.

### Make the container one of the fleet's machines

Once the fleet is on Forgejo and comin deploys it, the container can be managed
like every other machine:

1. In nixos-manager, **New machine**: name it `nixos-manager` (its host name),
   pick a role and the **Proxmox LXC** platform. The server role allows SSH keys
   only and no root login: give your user and key in the wizard's **User**
   step.
2. Add the app to the fleet's flake inputs and run **Lock**:

   ```nix
   nixos-manager = {
     url = "github:TheOlympusCloud/nixos-manager";
     inputs.nixpkgs.follows = "nixpkgs";
   };
   ```

3. Move the service settings into `hosts/nixos-manager/default.nix` (the
   starter flake passes `inputs` to every machine):

   ```nix
   { inputs, modulesPath, ... }:
   {
     imports = [
       (modulesPath + "/virtualisation/proxmox-lxc.nix")
       inputs.nixos-manager.nixosModules.default
     ];

     nixpkgs.hostPlatform = "x86_64-linux";
     proxmoxLXC.manageHostName = true;
     networking.hostName = "nixos-manager";

     services.nixos-manager = {
       enable = true;
       openFirewall = true;
       author = {
         name = "Your Name";
         email = "you@example.com";
       };
       passwordHashFile = "/var/lib/secrets/nixos-manager-password";
     };

     system.stateVersion = "26.05";
   }
   ```

4. Check, commit and push. Then switch the container once from its own working
   copy, as root in the container:

   ```sh
   nixos-rebuild switch --flake path:/var/lib/nixos-manager/repo#nixos-manager
   ```

   From then on comin (on in every machine through `modules/common.nix`) pulls
   from Forgejo and switches the container; `/etc/nixos` is no longer used.
   `path:` reads the files as they are, so do this with nothing uncommitted.
   Updating nixos-manager itself is then an update of its flake input: leave
   `selfUpdate` out here, since comin would switch the container back.

## Run it with Docker Compose

The alternative, on any host with Docker. The image carries its own Nix.

> **Upgrading from an image that ran as root?** The image now runs as the
> `nixos-manager` user (uid 10001). The earlier image left the data volume
> owned by root with mode 0700, so the new server cannot open it and restarts
> in a loop until the volume is given to that user:
>
> - With Compose, take the new `compose.yaml`, or copy its `data-owner` service
>   (and the `depends_on` that waits for it) into yours: it gives the volume to
>   the user before each start. With your old `compose.yaml` unchanged, or with
>   plain `docker run`, run the `chown` command below once.
> - A key mounted at `/root/.ssh` is no longer read: mount it at
>   `/home/nixos-manager/.ssh` instead, readable by uid 10001.

1. Pick a login password and store its hash:

   ```sh
   mkdir -p secrets
   printf '%s\n' 'your password' | docker compose run --rm -T --build nixos-manager hash-password > secrets/password-hash
   ```

2. Edit `compose.yaml`: set `NIXMGR_AUTHOR_NAME` and `NIXMGR_AUTHOR_EMAIL` (the
   identity of every commit).
3. `docker compose up -d --build`, then open `http://<server>:8080`.

The server and its Nix run as the unprivileged `nixos-manager` user (uid and gid
10001), and nothing in its container runs as root. Before each start, Compose runs
`data-owner`, a one-shot container of its own that gives the data volume to that
user: volumes of earlier images, which ran as root, are root-owned. Without
Compose, a new volume needs nothing; give an earlier image's volume to the user
once with `docker run --rm --user root --entrypoint chown -v <volume>:/var/lib/nixos-manager
<image> -R -h nixos-manager:nixos-manager /var/lib/nixos-manager`.

Files you mount must be readable by uid 10001: the password hash, and a key in
`~/.ssh`. An SSH `config` there must also belong to root or to uid 10001, or ssh
refuses it. The user owns the container's Nix store, so it can replace any program
in it: never run commands in the server's container as root
(`docker compose exec` runs them as the user).

**Builds here can read the server's data.** Nix cannot sandbox builds in an
unprivileged container, and the image's single-user Nix builds as the server's
own user. Anything the fleet builds (a check, or an import from a derivation
while the machines are evaluated) can read the data volume: the age key of the
secrets, the tokens and the Forgejo key. Use the Docker image only when everyone
who can push to the fleet repository or holds an edit token may see those.
Otherwise run the [Proxmox LXC](#run-it-in-a-proxmox-lxc-recommended): the
NixOS module builds through the Nix daemon, as the `nixbld` users, which cannot
read the data folder.

Either way, without a remote the app starts a new repository with a starter
flake (an example host, a home-manager user and comin). Run **Lock** once to
create `flake.lock`, then stage, check and commit. Connect Forgejo in
**Settings** when it is ready (below); **Push** publishes the branch.

### Forgejo access

Connect the repository in **Settings → Forgejo**; the steps are numbered there.

1. **Repository.** Paste its SSH URL (`ssh://git@forgejo.lan:2222/you/nixos-config.git`
   or `git@forgejo.lan:you/nixos-config.git`). It is stored as `origin` in the
   working copy's git config. `NIXMGR_REMOTE`, when set, still sets `origin` at
   every start and wins over the value saved in Settings. A URL with a password
   or token in it is refused.
2. **Deploy key.** The app creates an ed25519 key pair the first time Settings
   needs one: `$NIXMGR_DATA/ssh/id_ed25519` (mode 0600, never sent to the
   browser) and its `.pub`. Copy the public key into Forgejo: repository →
   **Settings → Deploy keys → Add deploy key**, and tick **Enable write access**.
   Git then connects with only this key, and records Forgejo's host key in
   `$NIXMGR_DATA/ssh/known_hosts` on first contact.
3. **Test connection** runs `git ls-remote` and says what is wrong in plain
   words: host unreachable, key refused, repository not found, read-only key,
   or a changed host key (with the `ssh-keygen -R` line that forgets the old one).
   If the Forgejo repository already has commits and this working copy has none
   (only the uncommitted starter flake), Settings offers to use the repository
   instead; the starter files are kept in git as `refs/nixmgr/starter-backup`.
   Local commits are never replaced: with two unrelated histories, Pull and the
   switch are refused. If the Forgejo repository is empty, **Push** fills it.
4. **Push webhook** (optional, recommended). Forgejo repository → **Settings →
   Webhooks → Add webhook → Forgejo**: the target URL and the secret shown in
   Settings, method POST, content type `application/json`, trigger on push
   events. On a push nixos-manager fetches; when the push is to the branch the
   console is on, and the working copy is clean and has no commits of its own,
   it fast-forwards, otherwise the top bar shows "N new on Forgejo" and **Pull**
   brings them in. Then it checks the pushed commit, whatever the branch (see
   Checks of pushed commits above); tags and deleted branches are not checked.
   Calls are checked against the secret (HMAC-SHA256), and bodies over 1 MB are
   refused. The secret lives in `$NIXMGR_DATA/webhook-secret`. Without the
   webhook, the console sees a push from elsewhere only at the next Pull or
   connection test, and checks it only when asked (Health).
5. **Commit statuses** (optional). With a Forgejo access token, each check of
   a pushed commit shows next to the commit in Forgejo, on its branch and on
   pull requests, as the status `nixos-manager/check`: pending while it runs,
   then success or failure (error when the check ran out of time), with a link
   to its log in the console. Create the
   token in Forgejo → **Settings → Applications → Generate new token**, as a user
   who can write to the repository, with the **repository** permission **Read and
   write**, and paste it in Settings. It is tried on the repository through
   Forgejo's API (at the web address below, `/api/v1`) before it is kept, in
   `$NIXMGR_DATA/forgejo-status.json` (mode 0600), and never shown again. The
   links open the address you saved the token from. A status Forgejo fails to
   take is sent again twice; the last one sent, and any error, shows in
   Settings. A repository that runs Forgejo Actions can instead, or as well,
   use the starter fleet's `.forgejo/workflows/check.yml` (below).

If a clone at start fails (the key is not on Forgejo yet), the server still
starts with the starter flake and `origin` set, so you can finish the steps above.

Commits in History and files in Code link to Forgejo. The web address is derived
from the remote (`ssh://git@host:2222/o/r.git` → `https://host/o/r`); set
another host, port or http under **Web address** if Forgejo's web UI is elsewhere.
Commit statuses go to Forgejo's API at the same address.

The machines' comin may pull the repository through another address than the
remote here: its name over HTTPS there, an IP over SSH here. Health takes a
comin remote with the same owner and repository on another host for this
repository once the machines that pull it deploy commits this working copy
has, and none it lacks. To say so before anything is deployed, list the
address under **Other addresses of this repository**.

**Forgejo Actions.** The starter fleet has `.forgejo/workflows/check.yml`: on
every push to a branch, a runner runs `nix flake check` and builds every
machine, in the `nixos/nix` image (it fetches the commit and its history with
git, as the image has no Node for `actions/checkout`, and Nix refuses a shallow
clone). It needs Actions turned on for the repository and a runner
with Docker and the label `docker`; change `runs-on` for another label. Each
run starts with an empty Nix store and downloads every machine's system; a
runner that runs jobs on a host with Nix keeps its store. With the push
webhook, the console already checks every push on its own server, so the
workflow is optional: delete it, or keep both. A fleet started before it
existed can copy the file from `templates/fleet/.forgejo/workflows/` here.

Other setups keep working:

- A key you mount at `~/.ssh` (`/home/nixos-manager/.ssh` in the container,
  see `compose.yaml`; it was `/root/.ssh` before the image ran as its own user)
  is used as before, until you choose **Create a deploy key** in
  Settings. A `GIT_SSH_COMMAND` in the environment always wins.
- HTTPS: put `https://<user>:<token>@forgejo.lan` in a git credentials file,
  mount it, and add `GIT_CONFIG_COUNT=1`, `GIT_CONFIG_KEY_0=credential.helper`,
  `GIT_CONFIG_VALUE_0=store --file=/run/secrets/nixmgr/git-credentials` to the
  environment. Use the plain `https://forgejo.lan/you/nixos-config.git` as the
  remote; never put the token in the URL.

### LAN and Tailscale

On the LAN, the container answers on `http://<address>:8080` (`openFirewall`
opens the port); with Docker, the port is published on the host. It is plain
HTTP: the password, the session cookie and the machines' deployment reports
(with their report token) cross the LAN unencrypted. Keep it on a trusted
network, use Tailscale as below, or put a TLS reverse proxy (Caddy or nginx with
a certificate) in front of it.

Tailscale encrypts the traffic, and `tailscale serve` adds HTTPS on the tailnet:

- **LXC.** Tailscale needs the TUN device: on the Proxmox host run
  `pct set 120 --dev0 /dev/net/tun` and restart the container. Add
  `services.tailscale.enable = true;` to its configuration and switch, then
  run `tailscale up` once and `tailscale serve --bg 8080`. It is reachable at
  `https://nixos-manager.<tailnet>.ts.net`.
- **Docker.** Run `tailscale serve --bg 8080` on the host, and set
  `NIXMGR_TRUSTED_PROXIES` in `compose.yaml` (see the login limits under
  Configuration).

If the LAN is not trusted, listen on loopback only and use it through
Tailscale: `listen = "127.0.0.1:8080";` without `openFirewall` in the
container, or `"127.0.0.1:8080:8080"` as the published port with Docker.

## Using it

1. Edit files; **Ctrl+S** saves, **Shift+Alt+F** formats.
2. In **Changes**, stage what you want to commit.
3. In **Checks**, run the check: it evaluates and dry-builds every machine the
   staged changes touch (with `checks.build = true`, builds them).
   Tick other configurations to dry-build them too.
4. Commit with a message, then **Push**. The push dialog shows what each
   machine gets compared with what is pushed; comin deploys it on each machine.

When **Pull** rebases your local commits onto new remote commits, the result
was never checked as a whole, so **Push** refuses it: run the checks again with
nothing staged or changed, then push.

In [light mode](#light-mode), the default, steps 3 and the push dialog's comparison are
skipped: commit, push, and watch the machines in Deployments.

Never store a secret in the repository in plain text: keep it in
[Secrets](#secrets), encrypted. Nix copies what it evaluates into the store,
which every user of the server can read.
**Lock** and **Update** give it only the tracked files (as they are in the
working copy) plus `flake.nix` and `flake.lock`, never `.git` or untracked or
ignored files, and then copy the new `flake.lock` back. If `flake.nix` or
`flake.lock` is saved while they run, they write nothing: run them again.

The machine views, settings, option search and the editor's language server
(`nixd`, on the working copy as it was when the editor opened) evaluate the
flake in pure mode, like `nix build` and comin: a plain read or import of a
server path fails (`builtins.readFile "/var/lib/nixos-manager/sops-age-key"`
gives "forbidden in pure evaluation mode"), fleet code sees no environment, and
only the inputs `flake.lock` pins are fetched. After adding an input to
`flake.nix`, run **Lock**; until then the machines show "flake.lock does not
pin every input".

**This does not keep the server's data from fleet code.** Nix still fetches a
local folder pinned by its hash (`builtins.fetchTree { type = "path"; … }` or a
`path:` input), and a wrong hash makes it print the right one. Checks also run
`nix build` and `nix flake check` as the server's user. So anyone who can push
to the fleet repository or holds an edit token can copy the data folder, age
key included, into the Nix store in two tries. Give push access and edit tokens
only to people who may see the secrets, as in Docker.

### Light mode

Checks make every change wait for `nix flake check` and an evaluation (or,
with `checks.build = true`, a build) of each machine it changes, on this
server. That is the safe way, and the slow part. Light mode, the default,
leaves the validation to the machines, which build their systems anyway;
**Settings → Checks → Light mode** switches it:

<p align="center">
  <img src="docs/images/light-mode.gif" width="800" alt="Light mode: a change that adds three packages is staged and committed without a check, pushed from the light push dialog, then Deployments shows the machines taking the new commit one by one while pi still shows its failed build">
</p>

- **Commit** needs no check: the Nix files the commit adds or changes only have
  to parse (`nix-instantiate --parse`, in milliseconds), so a typo is still
  caught here. Nothing is evaluated or built.
- **Push** needs no check, and its dialog skips the per-machine comparison,
  which evaluates the fleet. Tick **Check this push here first** to push one
  commit the way full mode does: it must have passed a check, and the dialog
  shows what each machine gets. When it has not, the console offers to run the
  checks on it (with nothing staged or changed); push again once they pass.
- The push webhook fetches but checks nothing, and Health no longer flags the
  last commit of the branch for missing a check. Forgejo gets no commit status.
- Each machine validates the commit when comin pulls it: comin evaluates and
  builds it first and switches only when that worked, so a machine whose build
  fails keeps the system it runs. Its report says so in **Deployments**, Health
  and the notifications, with what Nix said about it in comin's log. comin runs
  nothing after an evaluation that fails, so the report module asks it every 2
  minutes (`comin status --json`, on comin versions that have it) and reports
  such a commit once. A machine that is off shows as pending (behind) and
  validates the commit when it is back.
- Checks still run when you start them, MCP's `run_check` included, and
  **Try on <machine>** still needs one. A commit with the console's check
  needs no parse.
- Nothing is evaluated without a view asking for it. Deployments, its
  dependency views and the notifications use the fleet's last evaluation, if
  any; Deployments shows no expected system (so no **Changed by hand** or
  **Switch unfinished**) for a commit full mode has not evaluated; the
  notifications leave a branch that does not evaluate to the machines' reports.
  Evaluations write no derivation files to the store.

Light mode applies to everyone: MCP clients and tokens commit and push without
`run_check` too. Only the web login can switch it; it is kept in
`$NIXMGR_DATA/mode.json` and is on in a new install, or in one where it was
never switched. A machine with an older
report module, or none, sends neither the log excerpt nor the evaluation
reports: Health names it, and **Update the report module** brings this
release's to every machine ([Deployments](#deployments)).

### Try a change on one machine first

comin also follows a testing branch on each machine, `testing-<hostname>`
unless `services.comin.remotes.*.branches.testing.name` names another (`""`
turns it off). While that branch is on top of `main` (it has every commit of
`main` on the remote, and more), comin deploys it on that machine only, with
`switch-to-configuration test`: the boot entry is left alone, so a reboot
brings back what `main` gave the machine. That makes it the safe way to try a
risky change on a remote machine.

1. On `main`, stage the change, write the commit message and run the checks.
2. **Try on <machine>** (next to Commit; a list when the check built several
   machines) commits the staged changes on the machine's testing branch, on
   top of `main`, and pushes that branch. With nothing staged it pushes the
   commits not pushed yet. It needs `main` up to date with the remote (Pull
   first), and a check that built that machine (or evaluated it, with
   `checks.build = false`). If the testing branch holds an
   earlier trial whose changes `main` does not have, it asks before replacing
   it.
3. The console is now on the testing branch, and Changes shows how the machine
   takes it (the same state as Deployments). Commit and push there to try more:
   only that machine gets it.
4. **Promote to main** switches to `main` and stages the testing branch as one
   change, the same merge as the branch menu's: check, commit and push it, and
   every machine gets it. After a single trial, with `main` unchanged, the
   merge is the tree that passed, so it needs no new check. **End the trial** points the testing
   branch on the remote back at `main`'s last commit, so comin switches the
   machine back to `main` (deleting the branch would not do: comin keeps the
   branches it fetched); a console on the testing branch goes back to `main`,
   and the trial's commits stay on its local testing branch (with uncommitted
   changes that conflict with `main`, it stays and says so: switch before you
   push, or the push sends the trial back).

When `main` moves on without the trial, comin leaves it and deploys `main`;
Changes says so. MCP has the same: `try_on_machine` and `end_trial`.

### Update the inputs on a schedule

**Inputs → Scheduled update** updates every flake input by itself: turn it on
and pick a day (or every day) and an hour, on the server's clock (its time
zone, shown next to it: set `TZ` in Docker, which is UTC otherwise). A slot
missed while the server was off runs once when it is back. **Update now** does
the same at once.

1. On an export of the last commit of the fleet's branch on the remote (the
   branch most machines' comin follows, `main` by default, as in Deployments),
   never in the working copy, `nix flake update` moves every input.
2. When nothing moved, that is all. Otherwise the new `flake.lock` is committed
   on top of that commit, as the configured person with `Via: scheduled update`
   (or the session or token that clicked **Update now**), and pushed to the
   `flake-update` branch, which no machine follows. The branch belongs to the
   console: a later update replaces it, but a `flake-update` branch someone
   else pushed is never overwritten (the update fails and says so). Deleting
   the branch on the remote, after merging it in Forgejo say, is fine.
3. The commit is checked like any pushed commit: `nix flake check`, then a
   build of every machine whose system it changes.
4. Inputs shows the result, its log, which inputs moved, and per machine the
   versions that change, the kernel and whether it needs a reboot. A
   notification says it is ready to merge, or that it failed its check (or
   could not run), with the same summary.
5. **Merge into main** pushes the update to `main` (a fast-forward), so comin
   deploys it: only while `main` is still the commit the update was made on
   (otherwise update again), and only once its check compared the machines
   with the newest checked commit of `main`, as **Push** asks (otherwise the
   console checks it again first). A working copy on `main` with nothing of
   its own follows; otherwise **Pull** brings the update in. An update merged
   in Forgejo instead counts as merged. **Discard** sets it aside.

Running an update pushes a branch and merging deploys, so both need the web
login or a full token; the schedule is a setting, for the web login only. The
schedule and the latest update are kept in `$NIXMGR_DATA/updates.json`; an
update a restart interrupts during its check is checked again.

### Add a machine

**New machine** in Machines writes `hosts/<name>/`: `default.nix` for the
platform (a physical machine, a Proxmox VM or a Proxmox LXC), `managed.json`
with the role's preset, and the hardware configuration. Nothing is committed
until you review it in Changes.

No role creates a user, and **Server** allows SSH keys only, so the wizard's
**User** step asks for the first one: a name, the SSH public keys it logs in
with, whether it is an administrator (`wheel`, for sudo) and whether
home-manager is on for it. It goes into `managed.json` as **Users → Add user**
and the **Home** tab would write it, so it stays editable there. home-manager
needs its NixOS module in the flake, as the starter flake has. Leave the name
empty when users come from hand-written Nix. Its password is set on the
machine (`passwd`); the installer ISO offers to.

A physical machine or a VM gets NixOS in one of two ways:

- **Installed by hand**: install NixOS from the installer as usual and paste
  the output of `nixos-generate-config --show-hardware-config` (or leave it
  empty and replace the placeholder before the first deploy). That output has
  no boot loader, so pick the one the installer set up: **UEFI** (systemd-boot)
  or, on x86_64, **BIOS** (GRUB on the disk you give); `default.nix` gets it.
  Then switch it once from a checkout, `nixos-rebuild
  switch --flake .#<name>`; comin keeps it up to date from then on. Step by
  step: [A new machine from the NixOS ISO](docs/new-machine-from-iso.md).
- **nixos-anywhere**: pick a disk layout and the disk to erase, and
  [nixos-anywhere](https://github.com/nix-community/nixos-anywhere) installs
  the machine over SSH, its disks laid out by
  [disko](https://github.com/nix-community/disko) from
  `hosts/<name>/disk-config.nix`:
  - **ext4**: one ext4 file system. **Btrfs**: subvolumes for `/`, `/home` and
    `/nix`, compressed with zstd.
  - Both have a 1 GiB EFI system partition on `/boot` and boot with GRUB. On
    x86_64 a 1 MiB BIOS boot partition lets the same disk boot on BIOS and
    UEFI; aarch64 boots UEFI only.
  - `hardware-configuration.nix` is a placeholder without file systems:
    nixos-anywhere writes the real one.
- **Installer ISO**: a USB stick the console builds for the machine, which
  installs it, its disk layout included: see [Install from an installer
  ISO](#install-from-an-installer-iso).

The page of a machine with a disk layout then shows **Install with
nixos-anywhere**, open until the machine has reported a deployment:

1. Commit and push `hosts/<name>/`.
2. Boot the machine from the NixOS installer and let root log in over SSH
   (`sudo passwd`, or your key in `/root/.ssh/authorized_keys`). Any Linux
   reachable as root works too: nixos-anywhere replaces it with its own
   installer, which keeps the host key.
3. Enter its address (a host name or IPv4 address, SSH on port 22) and
   **Fetch host key**. The server opens an SSH
   connection, reads the host key the machine proves it holds, and closes the
   connection before any login: it sends no credential and runs nothing.
   Compare the fingerprint with `ssh-keygen -lf
   /etc/ssh/ssh_host_ed25519_key.pub` on the machine, since anyone between the
   server and the machine could answer with a key of their own. **Use it for
   secrets** then approves it, as [Settings → Secrets](#secrets) does, and
   encrypts the secrets for it, with the machine's report token: commit and
   push them. Fetching needs the web login or a full token.
4. In a clone of the repository, on a computer with Nix (flakes on), run the
   command it shows:

   ```sh
   git pull --ff-only && nix run github:nix-community/nixos-anywhere -- --flake .#nas --target-host root@192.168.1.50 --copy-host-keys --generate-hardware-config nixos-generate-config ./hosts/nas/hardware-configuration.nix && git commit -m "nas: hardware configuration from nixos-anywhere" -- hosts/nas/hardware-configuration.nix && git push
   ```

   It erases the disk, installs the machine with the installer's host key
   (`--copy-host-keys`: the key approved in step 3, so its secrets, comin's
   pull token for a private repository included, decrypt from the first
   boot), and reboots it. Then it commits and pushes the hardware
   configuration nixos-anywhere wrote, so that comin deploys the same system.
   Once `hardware-configuration.nix` is no longer the placeholder, the
   command keeps it and stops after the install.

The console never runs nixos-anywhere, or anything else, on the machine: the
fetch in step 3 is its only connection to it, and only when you click. Booting
the installer again makes a new host key, so fetch it again before
installing; after the install, a fetch shows whether the machine kept the
approved key.

### Install from an installer ISO

**Machines → Installer ISO** builds, on the server, a NixOS installer for one
machine: the minimal installer from the machine's own nixpkgs (the one the
flake locks), with `sudo fleet-install`, which installs that machine. Pick the
machine, or make one with **New machine** and commit and push it, then
**Build ISO**.

- It builds what is pushed: the commit the machines deploy (the remote's copy
  of the branch, as last fetched), which is also on the ISO.
- Builds run in a job lane of their own, one at a time, so they never hold up
  checks or the fleet views. The log shows while it builds; then **Download**
  gives `nixos-<name>-<commit>.iso` with its SHA-256. The last 3 ISOs are kept
  (about a gigabyte each); an older one loses its GC root and Nix's garbage
  collector frees it.
- The machine needs a disk layout, or its real hardware configuration and boot
  loader: a placeholder without a disk layout is refused, and so is a
  container. As for checks, an `aarch64-linux` ISO on an `x86_64-linux` server
  needs [emulation or a remote builder](#machines-of-another-architecture).
- Nothing secret is on it: no age key and no token. The ISO uses the
  machine's own caches, so the install downloads what checks built when the
  [binary cache](#binary-cache) is on.

**Install steps**, next to each ISO, then says:

1. Check the SHA-256 and write the ISO to a USB stick (`dd`, or any image
   writer).
2. Boot the machine from it and run `sudo fleet-install`. It shows the
   machine's addresses and the SSH host key it will keep, made when the ISO
   booted, in memory, and waits.
3. In the console, **Fetch host key** from one of those addresses, compare the
   fingerprint, and **Use it for secrets**: the key is approved, as Settings →
   Secrets does, and the machine's report token is stored in its secrets.
   Commit and push them.
4. Press Enter on the machine. fleet-install fetches the branch from comin's
   remote: a private repository asks for a Forgejo user and a token that can
   read it, kept in memory only. It shows the disks and, once you type the
   machine's name, partitions them with `disk-config.nix` (a machine without a
   disk layout installs on what you mounted at `/mnt`), writes
   `hardware-configuration.nix` when it is the placeholder, copies the host
   key to the machine and runs `nixos-install --flake`. It offers to set the
   users' passwords, commits the hardware configuration and pushes it (the
   token must be able to write), so that comin deploys the same system, then
   reboots. Like the nixos-anywhere command's, that push does not go through
   the console: the push webhook checks the commit, and **Pull** brings it
   into the console's working copy (a commit made there meanwhile is rebased,
   and needs a new check before it is pushed).

The machine comes up enrolled: comin pulls the repository, its secrets (comin's
pull token for a private repository included) open with the approved key, and
with `fleet.deployReport.url` set it shows in [Deployments](#deployments)
within about 15 minutes. It reports with the repository's report module, so
the ISO panel says when the picked machine would not (no module, an older one,
or no address), and offers **Update the report module**: commit and push it
before you build. Without the network to Forgejo, `sudo fleet-install
--offline` installs the commit on the ISO instead: comin catches up once it
can fetch, and until then the machine cannot open what was encrypted for its
key after the build.

A fleet made before this has no disko input. The wizard says so and gives the
lines to add to `flake.nix`, then run **Lock**:

```nix
disko = {
  url = "github:nix-community/disko";
  inputs.nixpkgs.follows = "nixpkgs";
};
```

`disk-config.nix` takes `inputs` as a module argument, as `modules/secrets.nix`
does, which the starter flake passes (`specialArgs = { inherit inputs; }`).

An encrypted disk (LUKS) is not one of the layouts, as it asks for a passphrase
at every boot: edit `disk-config.nix` following disko's `luks-*` examples, and
give nixos-anywhere the passphrase with `--disk-encryption-keys`.

## In the terminal

`nixos-manager-tui` is the web page as a terminal program: the fleet graph,
Health, machine pages, matrices, modules, options, checks, commits, pushes,
deployments, secrets and settings, with the same questions before anything is
overwritten or deployed. It keeps no copy of the fleet on the machine it runs
on: like the page, it asks the server for everything, and what one changes the
other shows. It has no access to the repository or to Forgejo of its own.

To install it on every machine, add nixos-manager to the fleet's flake inputs
([as above](#make-the-container-one-of-the-fleets-machines), step 2) and to
`modules/common.nix`:

```nix
{ inputs, ... }:
{
  imports = [ inputs.nixos-manager.nixosModules.tui ];
  programs.nixos-manager-tui.enable = true;
}
```

It finds the server at `fleet.deployReport.url`, where the machine reports its
deployments. For another address, or in a fleet without that module, set
`programs.nixos-manager-tui.url`. Without installing anything:

```sh
nix run github:TheOlympusCloud/nixos-manager#tui -- http://nixos-manager.home.lan:8080
```

- **Login**: it asks for the web page's password once per user and machine and
  keeps the session (7 days, as in a browser), never the password, in
  `~/.local/state/nixos-manager-tui`, which only that user can read. The theme,
  what you opened last from the palette and the machines you picked for checks
  and packages are remembered there too. **Log out** ends the session on the
  server and deletes it here, with all of that but the looks. Over plain HTTP
  the password crosses the network as it does from a browser: see
  [LAN and Tailscale](#lan-and-tailscale).
- **Keys**: arrows and Tab move, Enter opens or presses, Esc goes back; `g` and
  a letter opens a view (`g f` the fleet, `g d` deployments), `/` searches,
  Ctrl+K is the command palette, `?` lists the rest, and `q` quits. The mouse
  works as well.
- **Code**: files open in your editor (`$VISUAL`, then `$EDITOR`) and are saved
  on the server when it closes. A graphical editor needs the option that makes
  it wait for that, such as `EDITOR="code --wait"`. If someone saved the same
  file meanwhile it says so, and offers to reload or to overwrite. Completion
  and diagnostics are your editor's: the server's `nixd` serves only the web
  page.
- **Links** to Forgejo and compare pages open in the browser on a desktop, and
  are shown to copy where there is none (over SSH).
- It is drawn for 100×30 characters or more, in the terminal's true or 256
  colours; **Settings** has the web page's two themes. `--still` (or
  `NIXMGR_STILL=1`) stops all motion.
- When its version differs from the server's, the bottom line says so: update the
  flake input that is behind.

## Deployments

<p align="center">
  <img src="docs/images/deployments.png" width="800" alt="Deployments: the rollout of the last commits on main, with each machine on the commit it runs; pi's build failed, with what Nix said and a button to revert the commit that broke it">
</p>

A push is a deploy: every machine's comin pulls the branch and switches to it.
With reporting on, each machine tells nixos-manager what comin did, and the
**Deployments** view shows the latest commits of the branch with the machines
that run each one, so after a push you watch them catch up. Each machine is
compared with the branch its own comin follows, read from
`services.comin.remotes` (the remote this console pushes to, else the first
one): its `branches.main.name`, or its `branches.testing.name`
(`testing-<hostname>` by default) when that branch is on top of the main one. Per machine it shows the
commit, when it was deployed, and comin's error when a build or switch failed;
the machine page has the same in its **Deployment** card, and the fleet graph
marks each machine deployed, behind, failed or silent. **Health** flags a failed
deployment, a machine behind for over an hour, and one that stopped reporting.

**Deploying now.** While a machine deploys, the view starts with one line for
each machine: a bar, the percentage done, how much is left, and what it does
now (evaluating, *building 3 of 12 · linux-6.18*, switching). The machine page
has the same bar, and the navigation a dot. The machines report it as it
happens, every 2 seconds at most, and the page asks as often, so it is at most
a few seconds late. The percentage is an estimate:

- evaluating is 5 %, and switching starts at 90 %: comin says when each
  begins, not how far it is;
- between them it is the derivations started of those to build and the paths
  started of those to fetch, as Nix announces them. Each counts the same, so
  the bar stands still while one large package builds: the text says which.

It is kept in memory only, and goes away when the deployment ends or after 90
seconds without news. A machine needs version 3 of the
[report module](#deployments); an older one shows as before.

**Builds comin cancelled.** comin cancels a running build when a newer commit
arrives, and reports the cancelled one as failed, with only `context canceled`
as the error. Such a report shows as cancelled for a newer commit
(`superseded`), not as a failure, and offers nothing to revert, when both hold:

- its error ends in `context canceled`, with no error from Nix before it
  (`error: …`, `builder failed`, `failed with exit code`). A build that really
  failed while comin cancelled it keeps Nix's error, and stays failed;
- the branch it was built from (its `ref`) already held a newer commit when
  the report arrived: when this working copy's copy of the branch got it, as
  for *behind*.

**Stalled machines.** comin 0.14 can drop the newer commit after such a
cancel: the machine keeps sending heartbeats and reports nothing more. A
machine that is behind, sends heartbeats, and has reported nothing about its
branch's last commit for `fleet.deployReport.stalledAfter` hours since that
commit arrived (3 by default, `null` never) is *stalled*. Health and the
notifications name the commit comin did not pick up, and say to restart comin
there (`systemctl restart comin`) or push a new commit.

Every 15 minutes each machine also sends a heartbeat with the system it runs,
the one it booted, the one it boots next, and the one comin last switched to on
its main branch. comin installs systems through its own profile,
`/nix/var/nix/profiles/system-profiles/comin`, and never sets
`/nix/var/nix/profiles/system` (a trial on a testing branch sets neither), so
what a machine boots next is read from its boot loader: systemd-boot's entry
set with `bootctl set-oneshot` or `set-default`, else `loader.conf`'s default;
GRUB's first entry when `grub.cfg`'s default is `0` and `grub-reboot` set
nothing; extlinux's `DEFAULT` label; or, in a container, what `/sbin/init`
starts. When it cannot tell (another GRUB default, another boot loader), the
heartbeat says nothing about it. When the boot default is not what comin
switched to (someone ran `nixos-rebuild switch` or `boot` there after comin,
rolled back, or picked another entry with `bootctl`), Health says the machine
will boot an older system. A machine that has not reported for
`fleet.deployReport.silentAfter` hours (2 by default) is flagged as silent,
whatever its deployment state: an up-to-date machine that dies no longer stays
green. Set `silentAfter = null;` on a machine that is often off, such as a
laptop, so it is never flagged. No machine is called silent in the first 20
minutes after nixos-manager starts, while the machines report in again.

nixos-manager also evaluates what each machine's deployed commit builds,
the way comin does (the commit itself, `git+file://…?rev=…`, so a
configuration that records `self.rev` matches), one machine at a time in its
own job lane, and compares it with what the machine says it runs:

- **Changed by hand**: it runs a system that neither its commit builds nor it
  boots into from comin, after a `nixos-rebuild` on the machine or a rollback.
  comin replaces it with the next commit that changes the machine.
- **After a restart**: the deployment worked, and its system is installed but
  runs from the next boot: comin's `operation` for the branch is `boot`, or the
  machine was started with another boot entry.
- **Switch unfinished**: a switch failed partway and left the failed commit's
  system running.
- **Reboot pending**: the running kernel, its modules or the initrd are not the
  booted ones.

There is no verdict while comin switches to a new build, or before the commit
is evaluated; the result of each commit is kept, over a restart too,
and a failed evaluation is tried again after an hour. In
[light mode](#light-mode) nothing is evaluated here, so only commits evaluated
before (in full mode) get a verdict.

To turn it on (the **Deployments** view walks you through it):

1. In `modules/common.nix`, set the address the machines reach nixos-manager
   at, then commit and push:

   ```nix
   fleet.deployReport.url = "http://nixos-manager.home.lan:8080";
   ```

   Over plain HTTP the token crosses the LAN readable; a Tailscale address or
   an `https://` one keeps it private.

2. Put each machine's own report token on it. The view shows the token and the
   command for each machine; the token travels on stdin:

   ```sh
   echo 'nxh_…' | ssh root@pi 'install -D -m 600 /dev/stdin /var/lib/nixos-manager-report/token'
   ```

   A token only reports for its own machine: nixos-manager refuses a report
   whose machine name is not the one the token was made for, so a machine (or
   whoever reads its token) cannot pass for another. The tokens are derived
   from a key in `$NIXMGR_DATA/report-key`, so nothing lists them.
   With sops-nix or agenix, point `fleet.deployReport.tokenFile` at the secret
   instead. Never commit a token. **New tokens for every machine** replaces the
   key; machines with an old token stop reporting until they get the new one.
   Those that keep theirs in the secrets get it there at once: commit and push
   it.

3. The first report arrives with the next deployment after both are in place,
   and the first heartbeat a few minutes after the deployment that installs
   the timer.

**Upgrading from one fleet token.** Installs from before machine tokens kept a
single token for every machine in `$NIXMGR_DATA/deploy-token`. This release
still accepts it, and marks the machines that report with it in **Deployments**
and **Health**. Install each machine's own token in its token file (the same
file, step 2), wait for its next report, and when no machine is listed any
more, click **Stop accepting the shared token** in the setup, which deletes the
file. The next release no longer accepts it.

`modules/report-deployments.nix` hooks comin's `postDeploymentCommand` and, on
comin versions that have it, `postBuildCommand`, which also reports failed
builds and commits that leave a machine unchanged. Without it, a machine whose
configuration a commit does not change looks behind until a commit does change
it. A failure carries what matters of comin's log for that command
(`journalctl -u comin`), since comin's own message only says which command
failed: the lines around the first error, the last 40, and after a failed
switch the machine's failed units, some of which may have failed before it.
comin runs no command after an evaluation, so a timer,
`nixos-manager-eval-check.timer`, asks it every 2 minutes (`comin status
--json`) whether its latest evaluation failed, and reports that commit once; a
comin without `status --json` reports nothing there. A systemd timer,
`nixos-manager-heartbeat.timer`, sends the heartbeat. The
hook posts with `curl` to `/api/deployments/report`, does nothing without the
token file, and never fails a deployment. Reports that cannot be delivered
(nixos-manager is down, say) wait in order in
`/var/lib/nixos-manager-report/pending.jsonl` (the newest 20), and the next
heartbeat or comin report sends them first. Each says when it happened, by the
machine's clock (one that is ahead, or more than 90 days behind, is not
believed: the report is then dated when it arrives), and one that arrives twice
is kept once. A build comin tries again, every 30 seconds by default, keeps its
last failure only. The service `nixos-manager-progress` follows comin's journal
and reports how far a deployment under way is; those reports never wait.
nixos-manager keeps the last 20 reports per machine in
`$NIXMGR_DATA/deployments.json`, and what each machine's latest report or
heartbeat said in `$NIXMGR_DATA/heartbeats.json`. The reports of a machine that is no longer in the
flake are deleted once the working copy is exactly the tip of the branch comin
deploys, if the machine last reported a commit of that branch, deployed from
it. A machine deleted but not pushed, or one that comin deploys from another
branch, keeps them. **Forget** on a machine's row deletes its reports by hand; it comes
back if it reports again.

**Keeping the report module current.** The module tells nixos-manager its
version (`fleet.deployReport.version`), and the evaluation says which one
each machine loads and where it reports. Once some machine has
`fleet.deployReport.url`, Health names the machines comin deploys with an older
module, none, or no address. **Update the report module** there, on the
Installer ISO page, or in Deployments → Setup (MCP: `update_report_module`):

- writes this release's `modules/report-deployment.sh` and
  `modules/report-deployments.nix`, replacing changes made to them by hand. It
  refuses when the repository's module is newer than this nixos-manager's;
- has each machine comin deploys that does not load the module load it, from a
  new `custom.nix` next to its `managed.json` (`managed.nix` loads that file);
- gives each machine that loads it without an address the one most of the
  fleet reports to, or, when none reports yet, the address the page is open
  at, as `fleet.deployReport.url` in its `managed.json`;
- names the machines it cannot set up without editing a file of yours (a
  `custom.nix` of their own, no `managed.nix`, or a `managed.json` outside
  `hosts/<name>/`): add the import of `modules/report-deployments.nix`, or the
  address, by hand. It also names the machines that did not evaluate.

Review it in Changes, commit and push: comin deploys it on every machine. In
the starter fleet, `modules/common.nix` already loads the module on every
machine, so only the files and the address change. A machine with an older
module and no heartbeats is only flagged as silent when it is behind and has
not reported for 7 days.

### Rolling back

When a machine's deployment fails on its main branch, Deployments and its
machine page offer **Revert the commit that broke <machine>**: the commits
after the last one it deployed, up to the one that failed (all of them, as one
change, when several were pushed at once, since any of them may be at fault;
the dialog lists them). It stages the revert with its commit message, starts
the checks, and once they pass **Commit** goes on to the push dialog. The
revert is a new commit, so every machine those commits changed gets it. It is
offered for up to 10 commits without a merge; otherwise revert from History.
A failed trial offers **End the trial** instead. MCP: `deployments` names the
commits as `culprits`, and `revert_commit` takes `since`.

**No "pin a machine to a commit".** comin cannot do it cleanly:

- it only moves forward: it refuses a main branch that does not descend from
  the last main commit it deployed, and has no setting to allow it, so
  pointing a branch at an older commit does nothing;
- a testing branch must stay on top of the main branch, so it cannot hold an
  older configuration either, and it is dropped as soon as `main` moves on;
- it has no command to deploy a chosen commit: `comin deployment
  submit-latest` redeploys the latest one, and `comin suspend` stops all
  deployments on the machine (it needs a shell there);
- a branch of its own per machine would need a configuration change deployed
  first, and still could not go back.

So a rollback is a revert: a new commit with the old configuration, which the
history keeps, as above.

**A change that cuts a machine off the network.** comin pulls from the
machine, so a machine that lost its network cannot pull the fix. This is why
risky changes (network, firewall, VPN, SSH) are best tried first.

- During a trial: **End the trial** first, then reboot the machine (power
  cycle, or its console). The trial was applied with `test`, so it boots what
  `main` gave it; comin then finds the testing branch back on `main` and stays
  there. Rebooting first also brings back `main`'s configuration, but comin
  most likely does not notice (it skips a system it last deployed) and keeps
  the trial as its last deployment until the trial ends.
- On `main`: push the fix first (the revert above, or one from History), then
  get the machine back on the network from its console or the boot menu: pick
  the previous generation in the boot menu, or run `nixos-rebuild switch
  --rollback`. Once it is online, comin pulls the fix and deploys it.

### What each machine has installed

With reporting on, each machine also tells nixos-manager what it has
installed: the closure of the system it runs, every store path with its size
and the paths it references. A machine's page shows it in its
**Dependencies** tab as a tree from the system, like `nix-tree`: open an entry
to see what it uses, search for a package, and select one for its version,
size, what uses it, and **Why it is here**, a shortest chain of references from
the system down to it. The **Dependencies** view lists every package and
library with a version against the machines, with the versions each one has.
**Versions differ** keeps the rows where the machines that have one disagree,
and a cell opens that machine's tree at the entry. The MCP tools
`machine_dependencies` and `fleet_dependencies` give the same. Packages
installed outside the system, with `nix profile` or `nix-env`, are not in it;
home-manager homes of the system are.

nixos-manager builds and evaluates nothing for it, so it works with
`checks.build = false` too. The reply to a report asks the machine for its
closure when nixos-manager lacks the one of the system the machine runs. The
report script then reads it through the machine's Nix daemon
(`nix path-info --recursive --json`) and posts it to `/api/deployments/closure`
with the machine's own token, typically well under a megabyte. It arrives
right after each deployment that changes the system, or with the next
heartbeat; never between comin's build and its deployment. When Nix fails on
the machine, or takes more than 30 seconds, the script posts the error
instead, which the tab shows; an upload that fails is asked for again by the
next report. A machine that reports with the shared fleet token gets no tree:
give it its own. nixos-manager refuses a closure with an invalid entry, or one
larger than 16 MiB or 50 000 store paths, shows why, and asks again only once
the machine runs another system. It keeps the latest closure of each machine in
`$NIXMGR_DATA/closures/<host>.json`, and deletes it with the machine's reports.

A repository made from an older starter fleet sends no closures: **Update the
report module** in Health, then commit and push. Each machine sends its tree with its first
report after it deploys them; until then its tab says what is missing.

## Secrets

Passwords, tokens and keys the machines need live in the repository,
encrypted with [sops](https://github.com/getsops/sops) for this server and the
machines that get them, and [sops-nix](https://github.com/Mic92/sops-nix) puts
each one on its machine as a file, `/run/secrets/<name>`, decrypted there with
the machine's SSH host key. **Settings → Secrets** keeps them:

```
.sops.yaml                     who can open each file below, written by the console
secrets/common.json            what every machine with a key gets
secrets/hosts/<name>.pub       a machine's SSH host key (public): its age key comes from it
secrets/hosts/<name>.json      what that machine alone gets
secrets/modules/<module>.json  what the machines that turn that fleet module on get
```

- **This server's key.** The first time Settings needs it, the server makes an
  age key in `$NIXMGR_DATA/sops-age-key` (mode 0600). It is never in the
  repository, never logged and never sent to the browser. **Back it up**:
  without it nobody can change the secrets (the machines keep decrypting
  theirs), and a server set up again from scratch makes a new one that opens
  nothing. To move the console, copy it and `sops-machines.json` (the approved
  machine keys) to the new server; without the latter, approve each machine's
  key again under Keys waiting for approval.
- **Machine keys.** A machine gets secrets once its SSH host key is approved:
  paste `/etc/ssh/ssh_host_ed25519_key.pub` from the machine (or an
  `ssh-keyscan -t ed25519 <machine>` line, after comparing its fingerprint with
  `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on the machine: whoever
  holds that key gets the secrets). A machine that nixos-anywhere installs
  gets its key from its page before the install ([Add a
  machine](#add-a-machine)). The console turns it into an age key with
  `ssh-to-age`, writes `secrets/hosts/<name>.pub` and `.sops.yaml`, and
  encrypts the files again for the new set of keys. Approving, changing and
  removing keys needs the web login or a full token. The approved keys are kept
  on the server, in `$NIXMGR_DATA/sops-machines.json`, never taken from the
  repository: a key that arrives in `secrets/hosts/` another way (a pull, an
  edit in Code, a token that can only edit) is listed under **Keys waiting for
  approval**, and nothing is encrypted for it until a person approves it there.
  Re-encrypt writes back the approved key of a machine whose `.pub` was changed.
  The starter's `modules/secrets.nix` finds a machine's approved age key in
  `.sops.yaml` (its `- age1… # <name>` line) and gives the machine only the
  files encrypted for it. So adding a secret for every machine never fails a
  deployment on one that cannot decrypt it, and neither does a key that only
  waits for approval or a file not encrypted again yet. A fleet started before
  this keeps its own copy of the module, which gives a machine its secrets as
  soon as its `.pub` exists: copy `templates/fleet/modules/secrets.nix` over it.
  The starter fleet makes an SSH host key on every machine, even
  without an SSH server (`services.openssh.generateHostKeys`). **Remove**
  deletes the machine's own secrets and encrypts the others again without it,
  with a new data key, so it cannot open what is added later; change the values
  it knew if it is not to be trusted. A machine that left the flake is marked
  "not in the flake" until its key is removed.
- **Values.** A value goes to sops on a pipe and only its encrypted form is
  written (the console checks that every value came back encrypted). Names are
  letters, digits, `.`, `_` and `-` (not ending in `_unencrypted`, which sops
  would leave readable). **Show** decrypts one value for the person who asked,
  and nothing keeps it. Over the API that needs a token with full access; no
  MCP tool reads a value. Listing the names needs read access, writing a value
  needs edit access.
- **A fleet module's secrets.** For a credential only one module uses (a
  printer login, an API key), pick **Machines with module `<module>`** in the
  form, or use the Secrets section of the module's page: the value goes into
  `secrets/modules/<module>.json`, encrypted for this server and every machine
  with an approved key whose evaluation of the working copy turns the module
  on (`fleet.modules.<module>.enable`, wherever it is set). A name belongs to
  one module. On a machine, its own value of a name wins over a module's, and
  a module's over `common.json`'s. When a machine turns the module on or off,
  the file says which machine and needs **Re-encrypt** (after the working copy
  is evaluated again), which then belongs in the same commit. Until then a
  machine that turned it on deploys without the secret, and one that turned it
  off keeps being able to open the file, though it no longer gets the secret;
  change a value it should not know. A machine that does not evaluate keeps
  what it had, and the file says so; one no longer in the flake loses them.
  While the fleet does not evaluate at all, nothing changes and a module's
  secret cannot be written. Deleting the module deletes its secrets.
- **Re-encrypt** appears when a file, `.sops.yaml` or a `.pub` does not match
  the approved keys, after it changed outside this page (a pull, an edit in
  Code), or when a machine turned a fleet module with secrets on or off. A file
  this server's key cannot open is never overwritten.
- **Removing a key** makes the machine's settings that use a secret (an option
  set to its path, `neededForUsers`) fail its check: remove them too.

Every change here is a change of the working copy: stage it in **Changes**, run
the check (it builds the machines whose secrets changed, and sops-nix checks the
files as part of the build), commit and push. On the machines,
`modules/secrets.nix` declares every value of `secrets/common.json`, of each
module's file where the module is on and of the machine's own file (its own
wins, then the module's) as `sops.secrets.<name>`. Owner, mode or
`neededForUsers` go next to it in Nix as usual:

```nix
sops.secrets.wifi.owner = "wpa_supplicant";
networking.wireless.secretsFile = config.sops.secrets.wifi.path;
```

A module's secret is declared only once its file is encrypted for the machine,
so Nix that uses it checks first, as in a module's `custom.nix`:

```nix
systemd.services.printer-login = lib.mkIf (config.sops.secrets ? printer-password) { … };
```

Never make a module's `enable` depend on `config.sops.secrets`: which secrets
exist depends on it. A fleet started before module secrets keeps its own copy
of `modules/secrets.nix`, which ignores `secrets/modules/`: copy
`templates/fleet/modules/secrets.nix` over it.

The machine page lists the secrets the machine decrypts and where. An option
that takes a file path (a password, token or environment file) offers the
machine's secrets in its form; for a user's `hashedPasswordFile` it also sets
`neededForUsers`, as the hash must be there before users are made.

### Private repository and report tokens

Two setup steps under **Settings → Secrets**:

- **Private repository.** comin on each machine pulls with a read-only Forgejo
  token: in Forgejo, **Settings → Applications → Generate new token**, as a user
  who can read the repository, with the **repository** permission **Read**.
  Saved as the secret `comin-token` for every machine with a key, which the
  starter fleet's `modules/common.nix` gives comin
  (`auth.access_token_path`). A machine pulls the repository before it
  decrypts anything, so it needs the token before the repository turns
  private: push the secrets while it is still readable, or switch a new
  machine once by hand from a checkout (`nixos-rebuild switch --flake
  .#<name>`) with its key already added.
- **Report tokens.** **Store every machine's token** saves each machine's own
  [report token](#deployments) as its secret `nixos-manager-report`, which
  `modules/secrets.nix` points the report hook at, instead of copying it over
  SSH. **New tokens for every machine** stores the new ones again for the
  machines that have theirs there; commit and push them.

**A fleet made before secrets** has neither `modules/secrets.nix` nor the
sops-nix input. Add the input to `flake.nix` and run **Lock**:

```nix
sops-nix = {
  url = "github:Mic92/sops-nix";
  inputs.nixpkgs.follows = "nixpkgs";
};
```

then copy `modules/secrets.nix` from `templates/fleet/modules/` here, import it
from `modules/common.nix` next to `report-deployments.nix` (it sets that
module's token file), and add the `auth.access_token_path` line of the
starter's `common.nix` to the comin remote. A fleet that already uses sops-nix
with its own layout keeps it: the console only touches `.sops.yaml` and
`secrets/` as above, and lists the machines' secrets either way.

The server runs `sops`, `age-keygen` and `ssh-to-age`: the Nix package and the
Docker image bring them; Settings says which one is missing otherwise.

## Notifications

**Settings → Notifications** sends a message when:

- a machine fails to build or deploy a commit (once per machine and commit);
- a machine has been behind its branch for over an hour (and is not silent),
  or comin did not pick up its branch's last commit (stalled);
- a machine stops reporting (see `silentAfter` above);
- the commit the fleet's branch points at does not evaluate, as a whole or for
  a machine, so comin cannot deploy it (told only after a second evaluation
  fails too, so a network hiccup does not page you);
- a NixOS release the machines run reaches, or is a month from, its end of
  life, or a flake input follows a release branch whose support ended;
- a [scheduled update](#update-the-inputs-on-a-schedule) of the inputs is
  ready to merge, failed its check, or could not run (until it is merged or
  discarded).

Channels, any or all of them:

- **ntfy**: the topic's address (`https://ntfy.sh/<topic>` or a server of your
  own) and, for a protected topic, an access token. On ntfy.sh anyone who
  knows the topic can read it, so pick a name nobody guesses.
- **Webhook**: a JSON `POST` with `key`, `kind` (`deploy-failed`,
  `deploy-stuck`, `host-silent`, `eval-failed`, `eol`, `update-ready`,
  `update-failed`, `test`), `severity`,
  `title`, `message`, `hosts`, `url` (a link into the console) and `at`.
- **Email** over SMTP, with STARTTLS (587), TLS (465) or, to a local relay
  only, none. A password is only ever sent encrypted.

Each event goes once to each channel while it lasts; when it ends it is
forgotten, so it is sent again only if it comes back. A channel only gets
events that start after it was set up or pointed somewhere new: what is
already wrong is in **Health**. A failed send is tried again a minute later,
then waiting twice as long each time, up to an hour; Settings shows how the
last send to each channel went, and **Send a test message** checks a channel
right away. Nothing is sent in the first 20 minutes after a start, while the
machines report in. The channels are in `$NIXMGR_DATA/notify.json`. The ntfy
token and the SMTP password are never shown again once saved, but the ntfy
topic and the webhook address are, to whoever is logged in: for ntfy.sh, Slack,
Discord or Home Assistant those addresses are secrets too. What was sent is in
`$NIXMGR_DATA/notify-state.json`, so a restart does not send it twice.

## Binary cache

With `checks.build = true`, a check builds the systems of the machines a
change touches. With the binary cache on as well, the server serves its Nix
store to the machines, signed, so comin downloads those systems instead of
building them: a Raspberry Pi no longer compiles anything the server already
built. It needs the NixOS module (the LXC setup above); with Docker, checks
build as well (`NIXMGR_CHECK_BUILD=1`), but nothing serves the results. Checks
build nothing by default, so the cache would have no new systems to serve (the
module warns), and the server's disk must hold every machine's system.

1. On the server, add to its configuration and switch:

   ```nix
   services.nixos-manager.checks.build = true;
   services.nixos-manager.binaryCache = {
     enable = true;
     openFirewall = true; # port 5000
   };
   ```

   [harmonia](https://github.com/nix-community/harmonia) serves the store on
   port 5000 (`services.harmonia.cache.settings.bind` changes it). On the first
   start, `nixos-manager-cache-key.service` makes the signing key in
   `/var/lib/nixos-manager-cache`: `secret-key`, readable by root only, and
   `public-key`. It is never in the Nix store or the repository; delete both
   files and restart the service to make a new one, then give the machines
   the new public key.

2. In the fleet's `modules/common.nix`, set the address the machines reach the
   cache at and the public key (`cat /var/lib/nixos-manager-cache/public-key`
   on the server), then check, commit and push:

   ```nix
   fleet.binaryCache = {
     url = "http://nixos-manager.home.lan:5000";
     publicKey = "nixos-manager-1:…";
   };
   ```

   `modules/binary-cache.nix` adds the cache next to cache.nixos.org, with a
   5 s connection timeout (a laptop away from home does not stall) and
   fallback to building when a download fails. A repository made from an older
   starter fleet has no such module: copy `modules/binary-cache.nix` from
   `templates/fleet/` and import it from `common.nix`.

Anyone who can reach port 5000 can download any path of the server's store
whose name they know, so keep it on the LAN or the tailnet. Nix trusts only
what the key signed. Each machine's last system a check built has a GC root in
`$NIXMGR_DATA/gcroots`, so `nix.gc` keeps it until a later check replaces it;
the roots of machines removed from the flake go with the next check.

### Machines of another architecture

With `checks.build = true`, a check builds every changed machine on the
server, so an `aarch64-linux` machine (a Raspberry Pi) on an `x86_64-linux`
server needs one of these, or its builds fail and so does the check (by
default checks only evaluate, and need none):

- **Emulation, server in a VM or on bare metal.** Add
  `boot.binfmt.emulatedSystems = [ "aarch64-linux" ];` and switch. Builds that
  are not in cache.nixos.org run emulated, which is slow.
- **Emulation, server in a Proxmox LXC.** A container cannot register
  emulators: install `qemu-user-static` and `binfmt-support` on the Proxmox
  host, check that `/proc/sys/fs/binfmt_misc/qemu-aarch64` lists the `F`
  flag (the container then uses the host's emulator), and add
  `nix.settings.extra-platforms = [ "aarch64-linux" ];` to the container.
- **A remote builder.** Any aarch64 machine with Nix (a Pi 4 or 5 will do)
  builds for the server over SSH: give root on the server an SSH key the
  builder accepts for a user listed in its `nix.settings.trusted-users`, then
  on the server:

  ```nix
  nix.distributedBuilds = true;
  nix.buildMachines = [
    {
      hostName = "pi5.home.lan";
      sshUser = "nixbuild";
      sshKey = "/root/.ssh/nixbuild";
      system = "aarch64-linux";
      maxJobs = 2;
    }
  ];
  ```

Either way, the built paths land in the server's store and the binary cache
serves them to the machines.

## MCP

Create a token on the **Tokens** page and point the client at `/mcp`:

```json
{
  "mcpServers": {
    "nixos-manager": {
      "type": "http",
      "url": "http://<server>:8080/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Fleet tools: `fleet_overview`, `fleet_insights`, `host_details`, `model_diff`,
`compare_option`, `search_packages`, `search_options`, `add_packages`,
`remove_packages`, `edit_packages` (any package removed by name, and a
home-manager user's packages), `set_package_override`, `set_home_manager`,
`link_home_secret`, `set_home_config`, `set_home_config_key`, `remove_home_config_key`, `set_keyring_entry`,
`remove_keyring_entry`, `copy_to_machines`, `update_managed_module`, `update_report_module`, `set_option`, `unset_option`, `create_machine`,
`list_modules`, `create_module`, `edit_module`, `delete_module`; the
package and option tools take host `*` for every machine
(`modules/managed.json`), and `module:<name>` for a [fleet module](#fleet-modules). File and git
tools: `list_files`, `read_file`, `write_file`, `create_folder`, `move_path`,
`delete_path`, `format_nix`, `status`, `diff`, `stage`, `unstage`, `discard`,
`commit`, `log`, `show_commit`, `read_file_at`, `restore_file`,
`list_branches`, `create_branch`, `switch_branch`, `revert_commit`,
`merge_branch`, `delete_branch`, `push`, `pull`,
`list_targets`, `run_check`, `flake_lock`, `flake_update`, `get_job`,
`cancel_job`. Deployments:
`deployments`, `try_on_machine`, `end_trial`, and what the machines have
installed: `machine_dependencies`, `fleet_dependencies`. Secrets:
`list_secrets` (names, keys, and which machines open each file), `set_secret`,
`delete_secret` (with `host` for one machine or `module` for a fleet module's
machines), `reencrypt_secrets`; no tool reads a value back. They call the same
code as the web UI, including the check rules for commit and push, which MCP
clients cannot override (in [light mode](#light-mode) there are none to
override). Writes and restores need the `base_hash` from
`read_file`, so a client never overwrites an edit it has not seen.

### Long jobs and reverse proxies

A reverse proxy (nginx, openresty, Caddy) drops a request that sends nothing
for a while, 60 s by default in nginx. No MCP tool waits that long: each tool
that waits for a job takes `wait`, the seconds to wait, at most and by default
`NIXMGR_MCP_WAIT` (45 s).

- `run_check`, `flake_lock` and `flake_update` answer with the job: its `id`,
  `kind` and `state`, a check's `summary`, once a lock or update passed the
  inputs it changed in `flake.lock` (`result.inputs`), and the end of its
  output (the last 12 000 characters). While the job is still `queued` or
  `running`, call `get_job` with its `id` (it takes `wait` too) until the state
  is `passed`, `failed` or `cancelled`.
- The tools that need the fleet's evaluation, a search index or option values
  (`fleet_overview`, `fleet_insights`, `host_details`, `model_diff`,
  `compare_option`, `search_packages`, `search_options`,
  `update_report_module`, `reencrypt_secrets`, and `set_secret` or
  `delete_secret` with a `module`) answer `{id, kind, state, next}` while it
  runs. Poll `get_job`, then call the same tool again with the same arguments:
  the result is kept, so it answers at once.
- The same request while its job is queued or running joins that job: a client
  that retries after a timeout does not queue a second check. This holds for
  the web API's `POST /api/jobs` too.
- `cancel_job` (edit and full tokens) stops a queued or running job and kills
  its Nix processes; the web UI has **Cancel** on a job's log. A cancelled
  evaluation or index is not kept: the next request starts it again.

Results stay under the 20 KB some clients cut a tool result at:
`deployments` takes `host` and `history` (reports per machine, default 3; a
failure keeps 40 lines of its log, from just before the error, or all of it
with `host`; older reports the line with the error),
`model_diff` takes a `host`, `host_details` a `package` filter,
`log` lists 30 commits unless given a `limit`, `search_options` 20 options,
`machine_dependencies` 10 entries and `fleet_dependencies` 100 rows, and the
diffs of `diff` and `show_commit` are cut at 15 000 characters.

`delete_branch` (full tokens; the branch menu's **Delete** in the web UI)
deletes a local branch, and with `remote` its branch on the remote. It refuses
the current branch, a branch the machines deploy (`main`, or the main branch
their comin follows), and a `testing-<host>` branch with a trial on it (end the
trial first). Until the working copy is evaluated, which branches the machines
deploy is not known, so it refuses then too: try again once it is. A branch
with commits that no deploy branch has, here or on the remote, is refused
unless `discard_unmerged`: the answer lists them, and `commit` is the branch's
last commit, so `create_branch` with `from` brings it back while git keeps it. A branch squashed into `main` with `merge_branch`
still has its own commits, so it needs `discard_unmerged` too.

### Token scopes

Each token gets a scope when it is created, and optionally an expiry date:

| Scope | What it can do |
|---|---|
| Read only | Read files, history, the fleet model, checks, jobs, deployments, the secrets' names and the scheduled update; it may also start a re-evaluation or search-index refresh, which uses CPU but changes nothing |
| Edit, no push | Also edit files, stage, run checks, cancel jobs, commit, branch, revert, merge, pull, lock or update inputs, write secrets, and discard a scheduled update. Fleet code it writes can still copy the data folder, secrets included, into the Nix store: see the pure-mode notes in [Using it](#using-it) |
| Full | Also push, which deploys, delete a branch (here or on the remote), run a scheduled update now (it pushes `flake-update`) and merge one (it deploys), read a secret's value (`POST /api/secrets/reveal`), approve or remove machine keys, which decide who can decrypt, and fetch a machine's SSH host key (`POST /api/hostkey`), which connects from the server to an address |

The MCP endpoint offers only the tools of the token's scope. The same token
works on the HTTP API, on the routes its scope covers:

```sh
curl -H "Authorization: Bearer <token>" http://<server>:8080/api/deployments
```

Managing tokens, Settings, the update schedule, the deployment report token
(and storing the report tokens as secrets) and the editor's language server
need the web login. Only the person logged in to the web UI
can commit or push without a passing check, except in light mode, where
nobody needs one. Tokens created before scopes
existed are full tokens, as before; an expired token stays listed, refused,
until you revoke it.

Every commit made through the console ends with a trailer that says how it
arrived: `Via: web session 3fa2c1d9` (the same label as the `login` line in the
service log) or `Via: token ci (K3J9QW2M4X1A)`, the token's name and id. A
commit message may not bring its own `Via` trailer.

## Upgrading

### Update from the web interface

A banner above every page says when `main` of this repository has commits the
server was not built from, with a link to them. The server asks GitHub at most
once an hour, while someone has the page open, and sends nothing but its own
commit. **Settings → Version** shows the commit it runs and has **Check now**.

**Update now** in the banner installs the newest version. It needs one line in
the server's configuration, because it changes the server as root:

```nix
services.nixos-manager.selfUpdate.enable = true;
```

Install the version that has this option by hand once, with that line added:

```sh
nix flake update nixos-manager --flake /etc/nixos
nixos-rebuild switch --flake /etc/nixos#nixos-manager
```

From then on the button runs those two commands (`nixos-manager-update.service`).
The page follows it, loses the server for a moment at the end and then offers to
reload on the new version. When something goes wrong the server keeps, or gets
back, what it had, `flake.lock` included:

- a version that does not download or build, or that NixOS refuses to switch to,
  is not installed;
- a version that is installed but does not answer within about 90 seconds is
  undone: the server switches back to the system it ran before;
- so is an update that is stopped or killed halfway. A power cut is the
  exception: it leaves things as they were at that moment.

The banner then says so, and Settings → Version shows the end of the log
(`journalctl -u nixos-manager-update` has all of it).

- The web server itself stays unprivileged: it can only ask for the update,
  never say what to install. Anyone with the login password can start one; API
  tokens and MCP cannot.
- The switch applies whatever else changed in the server's configuration since
  its last switch.
- If the server's flake is not `/etc/nixos#nixos-manager`, set
  `services.nixos-manager.selfUpdate.flake`. Its input must be named
  `nixos-manager`.
- With Docker, or on a machine comin deploys, there is a banner but no button:
  build the new image, or update the fleet's `nixos-manager` input. (The option
  is refused where comin is on, since comin would switch it back.) An image
  built without `--build-arg VERSION=$(git rev-parse --short HEAD)` does not
  know its commit, so it shows no banner either.

### Notes for older versions

From a version before cancelled builds, stalled machines and **Deploying now**:
update the server first, then the report module from Health (version 3), and
commit and push it. The deployment that brings it to a machine is the last one
without a percentage there. Older copies read what a machine boots next from
`/nix/var/nix/profiles/system`, which comin never sets, so Deployments showed
the system `nixos-rebuild` last installed there; they also send no
`stalledAfter`, so 3 hours applies, and only the last 40 lines of a failure.

From a version before the server kept its own footprint small:

- **One evaluation at a time.** `NIXMGR_EVAL_JOBS` now defaults to 1 and
  counts every Nix evaluation of the server, not only the fleet views'. With
  `checks.build = true` on a large server, set it to 2 or more.
- **Package search** reads the package list of the locked nixpkgs's NixOS
  release: a nixpkgs pinned by hand to a commit no channel released has none.
  The package and the Docker image bring `brotli` for it.
- **Light mode evaluates nothing by itself**: Deployments has no expected
  systems ([Deployments](#deployments)) unless full mode evaluated them.
- **The NixOS module** limits the service's memory to 2G and runs
  `nixos-manager-gc` every 10 minutes ([What it needs](#what-it-needs)).
- **A full disk** refuses Nix jobs under 2 GiB free (`minFreeGiB`).

From a version before the light defaults, which keep the server from
building:

- **Light mode is on** unless it was switched in Settings before (a
  `mode.json` in the data folder): commits and pushes need no check. Turn it
  off in Settings → Checks to keep checking every change here.
- **Checks only evaluate.** `checks.build` (`NIXMGR_CHECK_BUILD`) is now
  `false` (`0`), and the first start drops every GC root in
  `$NIXMGR_DATA/gcroots`, so the next garbage collection frees the systems
  earlier checks built. Set `services.nixos-manager.checks.build = true;`
  (`NIXMGR_CHECK_BUILD=1` with Docker) to build here as before; the [binary
  cache](#binary-cache) needs it.
- **The NixOS module collects garbage** every day, optimises the store and
  frees space when it runs low (the end of [Run it in a Proxmox
  LXC](#run-it-in-a-proxmox-lxc-recommended)). A `nix.gc` of your own still
  wins: drop the README's earlier `nix.gc` block, or keep it.

From a version before token scopes, machine tokens and the other changes of
this release:

- **Data.** The data folder and the fleet repository need no migration. Old
  tokens keep working, as full tokens, and so do the shared report token and
  old reports. Sessions are not kept: everyone logs in again.
- **The shared fleet token.** The old version always made
  `$NIXMGR_DATA/deploy-token`, so every upgraded install logs "machines may
  still report with the shared fleet token" at each start until you stop
  accepting it ([Upgrading from one fleet token](#deployments)).
- **Scripts that create tokens.** `POST /api/tokens` now needs a `scope`
  (`read`, `edit` or `full`) and answers 400 without one. Add
  `"scope": "full"` to get what the old version made.
- **Fleet modules.** A fleet keeps its own copies of the starter's modules:
  copy the new `modules/secrets.nix` over yours ([Secrets](#secrets)), and
  update the report module from Health for the machines' dependency trees
  ([What each machine has installed](#what-each-machine-has-installed)).
- **Pure evaluation.** The machine views and the editor's completion evaluate
  the flake as `nix build` does: run **Lock** if `flake.lock` misses an input
  ([Using it](#using-it)). Package completion now comes only from the flake's
  `nixpkgs` input, never from `<nixpkgs>` on the server.
- **Docker.** The image runs as uid 10001: see the upgrade note in
  [Run it with Docker Compose](#run-it-with-docker-compose).
- **Rolling back** to the old version gives every read and edit token full
  access, as it knows no scopes, and accepts expired tokens again. Revoke them
  on the Tokens page before you roll back, and make new ones after.

## Configuration

| Variable | Meaning |
|---|---|
| `NIXMGR_AUTHOR_NAME`, `NIXMGR_AUTHOR_EMAIL` | Commit identity (required) |
| `NIXMGR_PASSWORD_HASH` or `NIXMGR_PASSWORD_HASH_FILE` | bcrypt hash of the login password (required) |
| `NIXMGR_DATA` | State folder: working copy, tokens, sessions, passed checks, light mode (`mode.json`), the fleet's evaluations (`evaluations/`: the last 16 evaluations of the fleet and the system each machine builds at its deployed commit, so a restart evaluates nothing it evaluated before), pushed commits waiting for a check, the commit status token, GC roots of the systems checks built, deployment reports, the age key of the secrets (`sops-age-key`: back it up), the approved machine keys (`sops-machines.json`), and the update schedule with the latest update (`updates.json`) (default `/var/lib/nixos-manager`) |
| `NIXMGR_REPO` | Working copy (default `$NIXMGR_DATA/repo`) |
| `NIXMGR_REMOTE` | Remote to clone from and push to |
| `NIXMGR_LISTEN` | Listen address (default `127.0.0.1:8080`; `0.0.0.0:8080` in the image) |
| `NIXMGR_TRUSTED_PROXIES` | Reverse proxies besides loopback, as addresses or CIDR ranges, whose `X-Forwarded-For` names the client for the login limits (e.g. the Docker gateway) |
| `NIXMGR_MCP_WAIT` | Seconds an MCP tool waits for its job, at most, before it answers with the job's state for `get_job` (default 45: under the 60 s after which a reverse proxy commonly drops a request that sends nothing; lower it below your proxy's read timeout) |
| `NIXMGR_NIX`, `NIXMGR_NIXFMT`, `NIXMGR_NIXD` | Tool commands (default `nix`, `nixfmt`, `nixd`) |
| `NIXMGR_SELF_UPDATE` | Folder where the host's update service keeps its state and log; set by `services.nixos-manager.selfUpdate`. Without it there is no **Update now** |
| `TZ` | Time zone of the update schedule (default the system's; UTC in the Docker image) |
| `NIXMGR_CHECK_BUILD` | `1`: checks build the machines a change touches on the server (`services.nixos-manager.checks.build = true`). Default `0`: checks evaluate and dry-build them without building them, each machine builds itself when comin deploys, and a start drops the GC roots of the systems earlier checks built |
| `NIXMGR_EVAL_JOBS` | Nix evaluations at once, in every job queue together: NixOS evaluations, `nix flake check`, builds and installer ISOs (default 1). Each machine is a whole NixOS evaluation, about 1 GB of memory. **Evaluate again** after a failure re-evaluates only the machines that failed |
| `NIXMGR_MIN_FREE_GIB` | No Nix job runs while the file system of the Nix store or of `NIXMGR_DATA` has less free, in GiB (default 2; `services.nixos-manager.minFreeGiB`) |
| `NIXMGR_NIX_CACHE_GIB` | `$HOME/.cache/nix` is trimmed to this many GiB at start-up and daily (default 2; 0 never trims) |

Sessions last 7 days and survive a restart: `$NIXMGR_DATA/sessions.json` keeps
a keyed hash of each one, never the session itself. Changing the password ends
every session.

Logins are limited before the password is checked: 10 attempts per 10
minutes from one address, and 50 per 10 minutes from all addresses together.
More get `429 Too Many Requests` with `Retry-After`; successful logins do not
count. A browser that has logged in before keeps a cookie that gives it its own
limit of 10, outside the shared one, so someone guessing from elsewhere cannot
lock you out of a browser you already use. Behind a proxy on the same machine
(`tailscale serve`, Caddy, nginx) the address is the last one the proxy added
to `X-Forwarded-For`. With Docker, a proxy on the host reaches the container
from the Docker gateway rather than loopback: set `NIXMGR_TRUSTED_PROXIES` to
that address (the `remote=` of the `login` lines in the log), or every proxied
login shares one address's limit. List only proxies there, since anything in
that list can claim any client address. The counts are kept in memory.

## Customise any package

On a machine's **Packages** tab, every package has three actions, whoever adds
it: NixOS (`perl`, `rsync`, `strace`… marked Default), a flake input, a
hand-written file, or a click here.

- **Remove** takes it out of the machine by name, wherever it is added:
  `removedPackages` in `managed.json`. The Nix that adds it stays as it is, and
  **Restore** gives it back. A package NixOS needs for a working system (`bash`,
  `coreutils`…) asks before it goes. What `managed.json` itself installs is
  never taken out by a removed name, nor is what a [fleet module](#fleet-modules)
  the machine has on installs (turn the module off instead), and adding a
  removed name back clears it.
- **Replace** removes it the same way and installs another package you pick,
  even one of the same name: replacing `nodejs_20` with `nodejs_24` keeps
  `nodejs_24`.
- **Customise** changes how it is built on the machine, by attribute, in
  `packageOverrides`:
  - **From another nixpkgs**: a flake input that is another nixpkgs, such as
    `nixpkgs-unstable` for a newer version than the machine's release. The
    drawer offers the locked inputs that are a nixpkgs. **Another input…**
    shows the line to add to the `inputs` in `flake.nix`
    (`nixpkgs-unstable.url = "github:NixOS/nixpkgs/nixos-unstable";`), then
    **Lock**: the console never edits `flake.nix` itself. `managed.json` keeps
    the input's name in `from`. `modules/managed.nix` imports that nixpkgs once
    per machine, for the machine's platform and with its `nixpkgs.config` (so
    `allowUnfree` applies), without its overlays, and takes the package from
    it. The changes below apply on top. This needs `inputs` in the
    `specialArgs` of `nixosSystem`, as the starter fleet has. An input that
    follows another (`x.follows = "…"`) is not listed in `flake.lock` as an
    input of its own, so the drawer shows the line to add for it; it works
    as it is. It suits
    applications best: a library from another nixpkgs may not fit what the
    machine builds against it;
  - arguments for `.override` (`withVimKeys = true`) and attributes for
    `.overrideAttrs` (`doCheck = false`), written as `name = value` with JSON
    values, as `managed.json` keeps them;
  - a version with its source: a URL, or a GitHub repository at a tag or
    commit. Leave the hash empty and the check fails with the right one in its
    log;
  - patches after the package's own, from a URL or a file in the machine's
    folder;
  - for anything else, `hosts/<name>/packages/<attribute>.nix`, opened in Code:
    `{ pkgs, prev, lib, ... }: pkg: <package>`, where `pkg` already has the
    changes above.

  The change is an overlay (`nixpkgs.overlays`), so everything on the machine
  that uses the package gets it, home-manager included when it shares the
  system's packages (`home-manager.useGlobalPkgs`, as in the starter fleet).
  Nix then builds the package, and what depends on it, instead of downloading
  it. **Reset to default** clears it and deletes its Nix file.

**Nix for \<machine\>** opens `hosts/<name>/custom.nix`, a NixOS module of the
machine's own for anything the console does not model; it is created the
first time.

Every change is a change in the working copy: Changes shows what it does to
each machine (a removed package as removed, a rebuilt one with its new
version), the check builds it, and a push deploys it. History and revert work
as for any commit. You can edit `managed.json` and these files by hand too:
the console reads them each time and never writes over a change it has not
seen.

### Every machine at once

The Packages tab, and a user's packages on the Home tab, switch between the
machine and **Every machine**. With Every machine, the same actions (add,
remove, restore, replace, customise) write `modules/managed.json`, which
`modules/managed.nix` applies to every machine that loads it, as it applies a
machine's own `managed.json`. **Add packages** offers Every machine too. Where
both files set something, the machine's own wins:

- Packages and removed packages are joined. A name a machine removes takes a
  shared package out of that machine; a name removed for every machine never
  takes out what either file adds, so adding it on one machine keeps it there.
  A machine cannot restore a shared removal or reset a shared change on its
  own: it adds the package, or sets a change of its own, which then wins.
- A machine's own change to a package replaces the shared one whole. A shared
  patch file is a path in `modules/`.
- A user's shared home packages reach the machines whose `managed.json` has that
  user's home (turned on in the Home tab): never a machine without the user.
- Options in `settings` apply at priority 95: they still win over hand-written
  values, and a machine's own (90) wins over them. There is no form for shared
  options yet: set them with MCP's `set_option` and host `*`, or in Code.
  `settings.home-manager.users.<user>` applies as home packages do.

The Packages tab and the Packages matrix show what comes from
`modules/managed.json` (⇉ Every machine) and what a machine sets itself
(✎ Set here). Files next to `modules/managed.json` (`custom.nix`, `packages/`,
`home/`) are not read: those stay per machine. MCP's `add_packages`,
`remove_packages`, `edit_packages`, `set_package_override`, `set_option` and
`unset_option` take host `*` for the same file.

### Fleet modules

**Modules** in the navigation lists the fleet's modules; **New module** makes
one. A module is `modules/fleet/<name>/managed.json`, which `modules/managed.nix`
(7) turns into a real NixOS module: an option `fleet.modules.<name>.enable`, an
option `fleet.modules.<name>.<option>` for each option it declares, and, under
`lib.mkIf enable`, its packages and settings. Its page has:

- **Machines**: a switch per machine, and one for every machine
  (`modules/managed.json`), which a machine can still turn off. A switch writes
  `fleet.modules.<name>.enable` into that machine's `managed.json`, so it is
  checked, committed and pushed like any other change. Each machine's options
  show next to it, with where they are set.
- **Options**: name, type (`bool`, `int`, `port`, `str`, `listOf str` or
  `anything`), default and description. An option without a default must be
  set by every machine that turns the module on; the check fails, naming it,
  where one does not. Removing an option also removes the values machines and
  other modules set for it; one the settings still use cannot be removed.
- **Packages**: installed where the module is on. A name the machine removes
  (`removedPackages`) does not take them out, as with the machine's own.
- **Settings**: NixOS options the module sets, written as `option = value`
  (JSON, or plain text). `"@option:port@"` as a value is the option `port`'s
  value on each machine; inside a longer text (`"http://0.0.0.0:@option:port@"`),
  its text. Settings apply as hand-written Nix does, at the default priority:
  lists and sets merge with the machine's hand-written ones (a module's
  firewall port joins them), and two different values of one option fail the
  check with both files named. A value set by clicking, on the machine or for
  every machine, wins whole: a list such as `networking.firewall.allowedTCPPorts`
  set there replaces the module's, so the module's ports are not added. Set
  such a list in Nix, or in a module, to merge it.
- **Add Nix** opens `modules/fleet/<name>/custom.nix`, a NixOS module loaded
  with it on every machine, for what JSON cannot say (a package as a value, a
  `let`); keep its settings under `lib.mkIf config.fleet.modules.<name>.enable`,
  as the file it starts from does.
- **Secrets**: passwords and tokens only the machines with the module on get,
  in `secrets/modules/<name>.json` (see [Secrets](#secrets)), with which
  machines open them and **Re-encrypt** after one turned the module on or off.
- **Delete** removes the folder, its secrets and every `fleet.modules.<name>`
  setting in the machines' `managed.json`, `modules/managed.json` and the other
  modules (one can turn another on). Hand-written Nix that
  still sets one fails the next check, which names the file.

A machine's **Modules** tab has the same switches and a field per option: a
value saved there goes into the machine's `managed.json` and **Reset** takes it
out, back to the default or to what the fleet sets. The options are ordinary
NixOS options, so search, option forms, **Compare** and hand-written Nix
(`fleet.modules.media.enable = true;`) work on them too. A machine needs
`managed.nix` 7 for modules; one with an older file says so and offers
**Update managed.nix**. A module's `managed.json` has no homes, removed or
customised packages: those stay per machine. MCP: `list_modules`,
`create_module`, `edit_module`, `delete_module`; `add_packages`,
`remove_packages`, `set_option` and `unset_option` with host `module:<name>`
for its packages and settings, and `set_option` with
`["fleet","modules","<name>","enable"]` to turn it on.

### Homes with home-manager

The **Home** tab of a machine has one section per user, through home-manager's
NixOS module (the starter fleet loads it on every machine, with
`useGlobalPkgs` and `useUserPackages`).

- **Turn on home-manager for \<user\>** adds the user to `managed.json`'s
  `home`, with `home.stateVersion` at the machine's release. A user already
  configured by hand (as `home/pablo.nix` in the starter fleet) keeps that
  configuration; what is set here goes on top.
- **Packages**: add from a search of the locked nixpkgs, remove (the user's own
  ones from `managed.json`, any other by name, as for the system), restore.
- **Options**: a search of every home-manager option, set by clicking as NixOS
  options are; values go in `settings.home-manager.users.<user>`.
- **Files in ~**: files in `hosts/<name>/home/<user>/files/` are linked at the
  same path in the user's home (`home.file`; `.config/…` is where
  `xdg.configFile` puts files). The tab creates one and opens it in Code; it
  also lists what home-manager's modules link there. These files are copied to
  the Nix store, which every user of the machine can read: never keep a token
  or password there (`.netrc`, `.config/gh/hosts.yml`…); use Secrets in ~.
- **Secrets in ~**: a machine's [secrets](#secrets), decrypted on the machine
  by sops-nix with its SSH host key as any other, put in the user's home. No
  value reaches the Nix store or is kept unencrypted in the repository:
  - **a whole file**: pick a path in `~` and one of the machine's secrets
    (`~/.netrc` = the secret `netrc`). `managed.json` keeps it in
    `home.<user>.secrets`. The secret becomes the user's (`owner`), and
    `~/.netrc` a link to `/run/secrets/netrc`. A secret has one owner, so one
    linked for two users, or owned by a service in hand-written Nix, fails the
    check: use a file with secrets for the second;
  - **a file with secrets**: text in `hosts/<name>/home/<user>/templates/<path>`,
    opened in Code, where each `@secret:<name>@` stands for that secret
    (`oauth_token: @secret:gh-token@`). sops-nix fills it in on the machine
    (`sops.templates`), as a file only the user can read, which `~/<path>`
    links to. The text itself is not secret: it goes to the store.

  The machine must get the secret (common to every machine, or its own): one
  it lacks, removed in Settings or not encrypted for it, fails its check with
  a message that names it. A secret's file is read-only, so a program that
  rewrites it (`gh auth refresh`) cannot. A link for every machine,
  in `modules/managed.json` (MCP's `link_home_secret` with host `*`), reaches
  the machines with the user's home, as shared home packages do.
- **Apps**: settings of apps that rewrite their own files, keyring entries,
  and what known apps keep to themselves; see below.
- **Nix for \<user\>**: `hosts/<name>/home/<user>/custom.nix`, a home-manager
  module of the user's own. The options it declares (an `olympus.supersonic.*`
  of your own) show in **Options**, search and `compare_option` as
  `home-manager.users.<user>.…`, and are set by clicking like the others.

Changes, checks and pushes show each home's packages, programs and files that
move, next to the system's. **Stop managing here** removes what is set here for
the user; the files stay until you delete them.

#### Apps: their settings, keyring entries and what stays theirs

Many desktop apps rewrite their own settings file (Supersonic's
`config.toml`, Vesktop's `settings.json`, Claude Code's `.claude/settings.json`),
often whole, through a new file renamed over the old one. A file home-manager
links is read-only and would break them, and a link is replaced at their next
save. The **Apps** section of the Home tab (`managed.nix` 6) manages each
thing an app keeps by what fits it:

| Kind | Example | Managed as |
|---|---|---|
| A. A file the app never writes | kitty, Waybar, Hyprland | **Files in ~**, or home-manager's own options: linked, read-only |
| B. A file the app also writes | Supersonic's `config.toml`, Vencord's `settings.json`, unbraid's `.properties` | **An app settings file**: only the keys set here are written, at every switch and login; the app's other keys stay |
| C. A password in the keyring | Supersonic's server password | **A keyring entry**, stored after you log in |
| D. Opaque or rotating storage | Discord's login, OAuth tokens, sealed stores, Brave's protected preferences | **Kept in the app only**: listed, never managed |

- **An app settings file** is a path in `~` with its format (JSON, TOML,
  YAML, INI or Java `.properties`) and a tree of keys. `managed.json` keeps it
  in `home.<user>.configs.<path>`:

  ```json
  "configs": { ".config/supersonic/config.toml": {
    "format": "toml", "mode": "merge", "process": "supersonic",
    "settings": { "Application": { "EnableSystemTray": true },
                  "Servers[ID=8f2c…]": { "Hostname": "https://music.example" } },
    "secrets": { "Servers[ID=8f2c…]": { "Token": "music-token" } } } }
  ```

  - `merge` (the default) writes the keys set here at every home-manager
    activation (each switch and boot) and again at login, and keeps every
    other key in the file. An object merges key by key; any other value, a
    list included, replaces the app's whole. A key `Name[Field=Value]` is the
    item of the list `Name` whose `Field` is `Value` (Supersonic's servers by
    `ID`), added when missing. An INI file is `{ section: { key: value } }`,
    a properties file `{ key: value }`, dots in keys and all.
  - `seed` writes the whole file only when there is none.
  - A **secret** goes where a value would, by name: one of the machine's
    secrets, picked or created in place (Settings → Secrets). It becomes the
    user's, as a linked one does, and is read on the machine from
    `/run/secrets` when the file is written: no value reaches the Nix store,
    the repository unencrypted, a log, or the API and MCP tools. A value set
    here, by contrast, is copied to the Nix store, which every user of the
    machine can read.
  - Apps that keep their settings in memory and write them whole on exit
    (Supersonic, Vesktop, unbraid, xodus-nexus) would undo a change made
    while they run: give **wait while running** a text of their command line,
    and the file waits for the next activation or login (where it is written
    before the apps start), with a `deferred` line in the log. The text is
    matched anywhere in a command line, so make it the app's own (its package
    name), not a word other programs show. Claude Code takes a lock folder
    (`~/.claude/settings.json.lock`) to write: give **its lock**, and the file
    is written holding it; a lock untouched for a minute is taken over.
  - On the machine, `modules/managed-configs.py` writes a file only when its
    content changes, through a new file renamed over it, parsed again first.
    It keeps the file's mode, less access for others once it holds a secret
    (a new file is 0600 with a secret, else 0644), and keeps comments in TOML,
    YAML, INI and properties files, and their line endings. A file that does
    not parse, or is not UTF-8, is left as it is, with a line in the activation
    log (`journalctl -u home-manager-<user>`) saying so, and so is one whose
    result would not parse. A file that cannot be written (a missing secret, an
    INI value with a line break) is logged as failed, the others are still
    written and the switch goes on; the login unit `nixos-manager-configs`
    then fails, so `systemctl --user --failed` shows it.
  - A path home-manager also links (a file in **Files in ~**, `xdg.configFile`)
    fails the check: keep one of the two.
- **A keyring entry** is `{ label, attributes, secret }` in
  `home.<user>.keyring`. Once the user's graphical session starts (the login
  keyring is unlocked then), a user service stores it in the Secret Service
  (GNOME Keyring), in the `login` collection, else the default one, as
  go-keyring does, and only when no item with exactly those attributes has
  that value and label. It never logs a value. Supersonic's password is
  `service=supersonic`, `username=<the server's ID in config.toml>`. Never
  write a key an app made for itself (Brave Safe Storage, unbraid's store key,
  Hydra's safeStorage key): a new one breaks what it encrypts.
- **Kept in the app only** lists, for the known apps the home has, what they
  keep to themselves: logins in their own LevelDB, IndexedDB or SQLite
  stores, OAuth tokens that rotate, sealed files. Writing those from outside
  breaks the login or is refused, so nixos-manager never reads or writes them.
  Brave is managed through its policies (`/etc/brave/policies/managed`), a
  setting of the machine, not of the home.
- A standalone home has `configs` at the top of its `managed.json`, without
  secrets or keyring entries, which need a machine's secrets.

MCP: `set_home_config`, `set_home_config_key`, `remove_home_config_key`,
`set_keyring_entry`, `remove_keyring_entry`. Their results, as every view of
`managed.json`, name secrets and never hold a value.

### Standalone homes

A standalone home-manager configuration (`homeConfigurations.<name>`, for a
machine that is not NixOS or not managed here) has its own page: its card
under **Machines** → Home configurations, or the fleet graph's inspector,
opens it. It has the Home tab's **Packages**, **Options** (home-manager's
options at the top: `programs.git.enable`), **Files in ~** and **Nix**, kept
in `homes/<name>/`:

- `managed.json`: `packages`, `removedPackages` and `settings`, as a machine's
  has them for its system, and `configs`, app settings as in a machine's
  home but without secrets;
- `files/<path>`: linked at `~/<path>`, copied to the Nix store as on a
  machine: never a token or password;
- `custom.nix`: a home-manager module of the home's own.

`modules/managed-home.nix` applies them. A home is editable once its modules in
`flake.nix` load its `homes/<name>/managed.json` (one loaded from another
folder stays Code only, as does a name with characters other than letters,
digits and `_ . @ + -`); **Turn on editing** on its page gives the line and
creates the module:

```nix
homeConfigurations."pablo@laptop" = home-manager.lib.homeManagerConfiguration {
  inherit pkgs;
  modules = [
    ./home/pablo.nix
    (import ./modules/managed-home.nix (./homes + "/pablo@laptop/managed.json"))
  ];
};
```

A name a Nix path can hold needs no string: `./homes/pablo/managed.json`. A
home has no secrets (it has no host key), package customisation or Copy to…,
and `modules/managed.json` does not reach it. A check does not build it unless
you tick it among the other configurations. A home is deployed as before, with
`home-manager switch --flake .#<name>` on its machine. MCP: the tools that
take a machine take `home:<name>` too (`edit_packages`, `set_option`,
`unset_option`, `search_options`, `compare_option`), and
`update_managed_module` with `home` writes the module.

### Copy to other machines

**Copy to…**, in a package's **Customise** drawer and on the **Home** tab,
writes what this machine has to the machines you pick, each in its own
`managed.json` and folder:

- a package's change: its `packageOverrides` entry, the patch files it names
  and `packages/<attribute>.nix`;
- a user's home: the packages, removed packages and linked secrets in
  `home.<user>` (joined with the machine's own), the options in
  `settings.home-manager.users.<user>` except `home.stateVersion`,
  `home/<user>/custom.nix` and the files in `home/<user>/files/` and
  `home/<user>/templates/`. Only machines with the user and home-manager are
  offered, and for a home with secrets, those on managed.nix 5. A machine
  without one of those secrets fails its check until it gets it. Where the user has no home yet, home-manager is turned on there at
  that machine's release, as **Turn on** does.

A copy never overwrites. A machine that already has another value for anything
copied (another change to the package, an option set differently, a file with
other content or executable bit, a package the home adds that it removes) is
left untouched, and the result names what differs. What a machine already has
the same is skipped. A symbolic link is copied as the file it points to.
Home-manager configuration written by hand outside the machine's folder is not
copied. To change something on every machine for good, use
[Every machine](#every-machine-at-once) instead. MCP: `copy_to_machines`.

### Upgrading a fleet's managed.nix

Removing and customising packages, and homes, need a `modules/managed.nix` with
`nixosManager.version = 2`, Every machine needs 3, a package from another
nixpkgs 4, secrets in homes 5, app settings and keyring entries in homes 6,
and fleet modules this release's (7). A fleet
made by an earlier nixos-manager still has an older one: **Health** and the
machine's Packages and Home tabs say so and offer **Update managed.nix**, which writes this
release's file, and `modules/managed-configs.py` next to it, for you to review in Changes. Changes you made to them by hand are replaced,
so check the diff. A `managed.json` written for an older module stays valid. MCP: `update_managed_module`.

### Updating a fleet's comin

Since 22 December 2026, comin's module takes its package from `pkgs`. A fleet
made before that needs one more line in its `flake.nix`, below
`inputs.comin.nixosModules.comin`; the comin it has locked works with it too:

```nix
{ nixpkgs.overlays = [ inputs.comin.overlays.default ]; }
```

Without it, the next update of the comin input fails on every machine with
"comin cannot be found in pkgs".

## Visual editing on an existing repository

The starter flake loads each machine's `managed.json`. In a repository you
bring yourself, add this line to a machine's `modules` list to turn visual
editing on for it (the machine page shows it too):

```nix
(import ./modules/managed.nix ./hosts/<name>/managed.json)
```

and create `modules/managed.nix`: **Create it** on the machine page's Turn on
editing card writes it (or copy it from `templates/fleet/modules/`). A
[standalone home](#standalone-homes) loads `modules/managed-home.nix` the same
way.

## Development

```sh
cd web && npm ci && npm test && npm run check && npm run build && cd ..
go test -race ./...
go build ./cmd/nixos-manager
```

Package search reads a NixOS release's package list with `brotli`, which the
package and the Docker image put on `PATH`; without it on yours, the tests
leave package search untested (CI, where `CI` is set, fails instead).

CI (`.github/workflows/ci.yml`) runs all of this on every branch push and
nightly on `main`: Go, web, the stubbed end-to-end run and ShellCheck, the tests
and the end-to-end run below with real Nix, and `scripts/docker-smoke.sh`, which
builds the Docker image and checks that it runs as its own user (an earlier
image's volume included) with real Nix inside. When a Nix or Docker step fails,
the end of its output is repeated as an annotation on the run's page.

`scripts/e2e.sh` runs the real server against a fresh flake and a bare git
remote: login, lock, check, commit gate, commit, push, edit, history and
restore, Health naming an unchecked commit, a commit pushed from another
clone checked through the signed webhook, a trial, a rollback, light mode (a
file that does not parse refused, then a commit and push without a check, timed
against the checked push before it: with real Nix in CI the two times are a
notice on the run's page), and (with Nix stubbed) an installer ISO built from
what is pushed and downloaded, and an update of the inputs on `flake-update`
merged with one click. It uses `nix`
from `PATH`; `E2E_STUB_NIX=1` stubs Nix out. `go test ./internal/core` runs
`fleet-install` itself against stand-ins for the installer's tools.

`NIXMGR_NIX_TESTS=1 go test -timeout 30m ./templates ./nix ./internal/core`
runs the checks that need real Nix (network needed): values set by clicking win
without dropping the hand-written users and SSH settings around them, a secret
linked into a home and a file with secrets become the user's and are linked
from `/run/secrets`, while a secret the machine lacks fails with its name, the
deployment reporter wires into comin, the binary cache module adds the fleet's
cache next to cache.nixos.org, new LXC and VM machines evaluate (one with a
first user and home-manager), a sysctl shows
as a change and kernel parameters as a reboot while a container never needs
one, a check builds the one machine an edit changes and fails on a system that
does not build, a commit pushed from elsewhere is built against the last
checked commit before it, the starter fleet's Forgejo Actions check passes on
the starter fleet and fails on a machine that does not build, a standalone
home-manager configuration shows its packages and programs, and the packages,
options, files and Nix its managed.json and managed-home.nix give it, the installer
ISO of a machine with a disk layout evaluates and its `fleet-install` builds
(with ShellCheck), and the flake
builds the package and passes `nix flake check`, which also makes and keeps a
binary cache key with the module's script, and an update of a local input is
locked on `flake-update`, checked and merged.

`NIXMGR_VM_TESTS=1 go test -v -timeout 40m -run InVMWithRealNix ./internal/core`
installs a machine as on a real computer, in QEMU (KVM, a few GB of downloads
and about six minutes on GitHub's runners; `internal/core/testdata/install-vm.nix`). A
machine made in New machine with a disk layout and a home-manager user, then
customised as by clicking (packages added, a NixOS default removed, a package
built differently, the user's own package and a file in their `~`), has its
installer ISO booted; `fleet-install --yes --offline` installs it on an empty
disk; the disk boots, and the user logs in on the console with those packages
on the `PATH` and that file in `~`. The VM has no network, so the test gives the
machine a QEMU hardware configuration instead of the placeholder (which
`fleet-install` would replace, so the VM would have to build the system) and
puts the system's closure and the flake inputs on the ISO. CI
(`.github/workflows/vm-tests.yml`) runs it nightly on `main`, on demand (Run
workflow), and on a push that changes the test itself.

`scripts/dev/fake-nix` stands in for Nix on machines without it: it answers
the app's evaluations with a fixture fleet of four machines
(`internal/core/testdata/fleet/`), and `scripts/dev/nix-instantiate` next to it
parses for light mode's commits. Run the server with
`NIXMGR_NIX=$PWD/scripts/dev/fake-nix` (and `NIXMGR_FAKE_DELAY=1` to see the
progress states) to work on the UI. The pictures in `docs/images/` are this console on
that fixture fleet, without its broken machine, with deployment reports posted
by hand.

`go run ./cmd/nixos-manager-tui http://127.0.0.1:8080` is the terminal console on
that server. Its code is in `internal/tui`: `api` talks to the server, `app` has
the state and the actions (the page's `web/src/lib/*.svelte.ts`), `logic` what is
computed from them, `ui` draws, and `views` has one package a view. Its tests use
each view on a real server with Nix stubbed (`internal/tui/tuitest`), and one
fails when the web page makes a server call no terminal view makes.

`npm run dev` in `web/` serves the UI with hot reload and proxies `/api` to a
backend on `127.0.0.1:8080`.
