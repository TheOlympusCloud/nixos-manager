#!/usr/bin/env bash
# What nixos-manager takes of its host: the free space where it writes, what
# fills it, and its memory. Run it as root on the server before an upgrade and
# a day after (once the nightly garbage collection has run), and compare.
#   footprint.sh [data folder] [Nix cache]
# The defaults are the NixOS module's: /var/lib/nixos-manager, whose user has
# it as home, so Nix's cache is in its .cache/nix.
set -u
data=${1:-/var/lib/nixos-manager}
cache=${2:-$data/.cache/nix}
unit=nixos-manager

echo "== free space"
df -h / /nix "$data"

echo "== what takes it"
for dir in /nix/store "$cache" "$data"; do
  printf '%-40s %s\n' "$dir" "$(du -sh "$dir" 2> /dev/null | cut -f1)"
done
printf '%-40s %s\n' "  of which the data folder's ISOs" "$(du -sh "$data/isos" 2> /dev/null | cut -f1)"
printf '%-40s %s\n' "  of which its evaluations" "$(du -sh "$data/evaluations" 2> /dev/null | cut -f1)"
printf '%-40s %s\n' "left-over temporary folders" "$(find /tmp /var/tmp -maxdepth 3 -name 'nixmgr-*' 2> /dev/null | wc -l)"

echo "== memory"
pid=$(systemctl show -P MainPID "$unit" 2> /dev/null)
if [[ ${pid:-0} != 0 ]]; then
  printf '%-40s %s\n' "the service's process (RSS)" "$(ps -o rss= -p "$pid" | awk '{printf "%.0f MiB", $1 / 1024}')"
fi
for p in MemoryCurrent MemoryPeak; do
  v=$(systemctl show -P "$p" "$unit" 2> /dev/null)
  [[ $v =~ ^[0-9]+$ ]] && v="$((v >> 20)) MiB"
  printf '%-40s %s\n' "$unit $p (with its Nix processes)" "$v"
done
printf '%-40s %s\n' "active since" "$(systemctl show -P ActiveEnterTimestamp "$unit" 2> /dev/null)"
