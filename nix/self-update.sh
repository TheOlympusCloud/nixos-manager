# Body of nixos-manager-update (module.nix sets the variables it uses before
# it), which systemd runs as root when nixos-manager asks for an update, and
# once more with "stopped" after it. Nothing here comes from nixos-manager,
# which runs unprivileged: it only decides when.
# state and log in $RUNTIME_DIRECTORY tell nixos-manager how it goes. Until the
# new version answers, "before" is there too, and "stopped" goes back to it: so
# the page with the button always comes back, also after a kill.

dir=$RUNTIME_DIRECTORY
source=${flake%%#*}
state() {
  printf '%s\n' "$1" >"$dir/state.new"
  mv "$dir/state.new" "$dir/state"
}

undo() {
  local before
  before=$(<"$dir/before")
  cp "$dir/flake.lock" "$source/flake.lock" || true # the system matters more
  if [[ $(readlink -f "$profile") == "$before" ]]; then
    return
  fi
  state reverting
  echo "Going back to the system before the update."
  # nixos-rebuild switches in a unit of its own, which a kill of this one does
  # not reach, and NixOS refuses a second switch meanwhile.
  flock --timeout 300 "$switch_lock" true || true
  nix-env --profile "$profile" --set "$before"
  "$before/bin/switch-to-configuration" switch
}

if [[ ${1:-} == stopped ]]; then
  if [[ $SERVICE_RESULT != success ]]; then
    trap 'rm -f "$dir/before"; state failed' EXIT # whatever becomes of the undo
    if [[ -e $dir/before ]]; then
      undo >>"$dir/log" 2>&1
    fi
  fi
  exit 0
fi

update() {
  local before
  before=$(readlink -f "$profile")
  cp "$source/flake.lock" "$dir/flake.lock"
  printf '%s\n' "$before" >"$dir/before.new"
  mv "$dir/before.new" "$dir/before"

  state fetching
  nix --extra-experimental-features 'nix-command flakes' flake update nixos-manager --flake "$source" --refresh

  state building
  # A switch also fails when some other service does not start: what counts is
  # that it was made. One that NixOS refuses has moved the profile, no more.
  if ! nixos-rebuild switch --flake "$flake"; then
    local now
    now=$(readlink -f "$profile")
    if [[ $now == "$before" || $now != "$(readlink -f "$current")" ]]; then
      echo "The new version was not installed."
      exit 1
    fi
  fi

  state checking
  # Past any proxy, which is for the downloads.
  if ! curl --silent --show-error --fail --output /dev/null --noproxy '*' --max-time 10 \
    --retry 45 --retry-delay 2 --retry-max-time 90 --retry-all-errors "$url"; then
    echo "The new version does not answer at $url."
    exit 1
  fi
  echo "nixos-manager is up to date and answers."
  rm "$dir/before"
  state 'done'
}

rm -f "$dir/before"
: >"$dir/log" # before the first state: the log of an earlier update is not this one's
update 2>&1 | tee "$dir/log"
