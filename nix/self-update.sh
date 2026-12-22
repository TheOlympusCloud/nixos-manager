# Body of nixos-manager-update (module.nix sets flake, url and profile before
# it), which systemd runs as root when nixos-manager asks for an update, and
# once more with "stopped" after it. Nothing here comes from nixos-manager,
# which runs unprivileged: it only decides when.
# state and log in $RUNTIME_DIRECTORY tell nixos-manager how it goes. A new
# version that does not build changes nothing; one that does not answer is
# undone, so the page with the button always comes back.

dir=$RUNTIME_DIRECTORY
source=${flake%%#*}
state() {
  printf '%s\n' "$1" >"$dir/state.new"
  mv "$dir/state.new" "$dir/state"
}

if [[ ${1:-} == stopped ]]; then # also after a kill, which leaves the script no last word
  if [[ $SERVICE_RESULT != success ]]; then
    state failed
  fi
  exit 0
fi

update() {
  local before
  before=$(readlink -f "$profile")
  cp "$source/flake.lock" "$dir/flake.lock"
  trap 'cp "$dir/flake.lock" "$source/flake.lock"' EXIT # until the new version answers

  state fetching
  nix --extra-experimental-features 'nix-command flakes' flake update nixos-manager --flake "$source" --refresh

  state building
  # A switch also fails when some other service does not start: what counts is that it was made.
  if ! nixos-rebuild switch --flake "$flake" && [[ $(readlink -f "$profile") == "$before" ]]; then
    echo "The new version was not installed: this host runs what it ran before."
    exit 1
  fi

  state checking
  if curl --silent --show-error --fail --output /dev/null --max-time 10 --retry 45 --retry-delay 2 --retry-all-errors "$url"; then
    trap - EXIT
    echo "nixos-manager is up to date and answers."
    state 'done'
    exit 0
  fi
  echo "The new version does not answer at $url: going back to the system before it."
  state reverting
  nix-env --profile "$profile" --set "$before"
  "$before/bin/switch-to-configuration" switch
  exit 1
}

: >"$dir/log" # before the first state: the log of an earlier update is not this one's
update 2>&1 | tee "$dir/log"
