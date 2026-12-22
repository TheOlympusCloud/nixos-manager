# Body of the report-deployment command (report-deployments.nix sets url,
# token_file, host, state_dir, silent_after, stalled_after and root before it). comin runs it
# after each deployment, and in newer versions after each build, with COMIN_*
# variables describing it; a timer runs it with "heartbeat" every 15 minutes,
# and another with "eval" every 2 minutes, which reports once a commit comin
# could not evaluate (comin runs no command after an evaluation). A failure
# carries what Nix said about it in comin's log. Every report
# says which system the machine runs, booted, boots next and comin last
# switched to.
# Reports that cannot be delivered wait, in order, in $state_dir/pending.jsonl;
# every later run sends them first. When the reply to the run's own report
# asks for it, the run also posts the closure of the system the machine runs
# (send_closure). It always exits 0: a lost report must never look like a
# failed deployment. A service runs it with "progress", which stays up and
# reports how far a deployment under way is.

mode=${1:-comin}
happened=$EPOCHSECONDS # what comin reports happened just now, however long the report waits
while [[ $mode == progress && ! -r $token_file ]]; do
  sleep 60 # the service is up before the token is there
done
if [[ ! -r $token_file ]]; then
  exit 0 # no token on this machine: reporting is off here
fi
token=$(tr -d '[:space:]' <"$token_file") || exit 0
if [[ -z $token ]]; then
  exit 0
fi
pending=$state_dir/pending.jsonl
reply=$state_dir/reply.json
running= # the system this machine runs, once snapshot has looked
closure_timeout=30 # seconds nix path-info may take before the run gives up on the closure
progress_beat=20 # seconds without news after which progress asks comin whether it still works, and repeats itself

# post sends a report and prints the HTTP status, 000 when nothing answered;
# the reply goes to the file $2 when given. The token goes in a header read
# from a file descriptor, so it never shows in the process list.
post() {
  curl --silent --show-error --connect-timeout 5 --max-time 10 --retry 1 \
    --output "${2:-/dev/null}" --write-out '%{http_code}' \
    --header @<(printf 'Authorization: Bearer %s\n' "$token") \
    --header 'Content-Type: application/json' \
    --data-binary "$1" "${url%/}/api/deployments/report" || true
}
# refused: the manager answered that the report itself is wrong; sending it again cannot help.
refused() { [[ $1 == 400 || $1 == 413 || $1 == 415 ]]; }

# keep makes its arguments the waiting reports, the newest 20 at most.
keep() {
  if (($# == 0)); then
    rm -f "$pending"
    return 0
  fi
  local tmp
  shift $(($# > 20 ? $# - 20 : 0))
  tmp=$(mktemp "$state_dir/.pending.XXXXXX") || return 0
  if printf '%s\n' "$@" >"$tmp" && mv -f "$tmp" "$pending"; then :; else rm -f "$tmp"; fi
}
# spool adds a report after the waiting ones.
spool() {
  local lines=()
  if [[ -s $pending ]]; then
    mapfile -t lines <"$pending" || true
  fi
  keep "${lines[@]}" "$1"
}
# flush sends the waiting reports in order, and stops at the first one that is
# not delivered: it and the later ones keep waiting. True when none waits.
flush() {
  [[ -s $pending ]] || return 0
  local line code waiting=()
  while IFS= read -r line; do
    if [[ -n $line && ${#waiting[@]} -eq 0 ]]; then
      code=$(post "$line")
      if [[ $code == 2?? ]] || refused "$code"; then
        continue
      fi
    fi
    if [[ -n $line ]]; then
      waiting+=("$line")
    fi
  done <"$pending"
  keep "${waiting[@]}"
  [[ ${#waiting[@]} -eq 0 ]]
}

# first_match prints the group v of the first line of file $2 that matches
# the regular expression $1, or nothing.
first_match() { jq -Rr --arg re "$1" 'capture($re) | .v' "$2" 2>/dev/null | head -n 1 || true; }

# boot_default prints the system the boot loader starts next, from its own
# configuration (comin installs systems through system-profiles/comin and
# never sets /nix/var/nix/profiles/system, so no profile says it):
# - systemd-boot: the entry set with bootctl set-oneshot or set-default (EFI
#   variables), else loader.conf's default;
# - GRUB: its first entry, NixOS's default, when grub.cfg's default is 0 and
#   grub-reboot set no entry for the next boot;
# - extlinux: its DEFAULT label;
# - a container: the system /sbin/init starts.
# It prints nothing when it cannot tell (another GRUB default, an entry it
# cannot read, another boot loader): then nixos-manager says nothing about it.
boot_default() {
  local esp id='' var init='' toplevel='' sdboot=''
  for esp in "$root/boot" "$root/efi" "$root/boot/efi"; do
    [[ -r $esp/loader/loader.conf ]] || continue
    sdboot=1
    for var in LoaderEntryOneShot LoaderEntryDefault; do
      var=$root/sys/firmware/efi/efivars/$var-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f
      if [[ -z $id && -r $var ]]; then
        # 4 bytes of attributes, then the name in UTF-16LE; entry names are ASCII.
        id=$(tail -c +5 "$var" | tr -d '\0') || id=''
      fi
    done
    if [[ -z $id ]]; then
      id=$(first_match '^\s*default\s+(?<v>\S+)' "$esp/loader/loader.conf")
    fi
    if [[ -n $id && $id != */* && $id != *'*'* ]]; then
      toplevel=$(first_match '^\s*options\s(?:.*\s)?init=(?<v>/nix/store/\S+)/init(?:\s|$)' "$esp/loader/entries/${id%.conf}.conf")
    fi
    break
  done
  if [[ -z $sdboot && -r $root/boot/grub/grub.cfg ]]; then
    if [[ -z $(first_match '^next_entry=(?<v>.+)' "$root/boot/grub/grubenv") ]]; then
      toplevel=$(jq -nRr '[inputs] as $l
        | select([$l[] | capture("^\\s*set default=\"?(?<v>[^\"]*)\"?\\s*$").v | select(. != "${next_entry}")] == ["0"])
        | first(range(0; $l | length) | select($l[.] | test("^\\s*menuentry\\s"))) as $i
        | first($l[$i:][] | capture("\\sinit=(?<v>/nix/store/\\S+)/init(?:\\s|$)").v)' "$root/boot/grub/grub.cfg" 2>/dev/null) || toplevel=''
    fi
  elif [[ -z $sdboot && -r $root/boot/extlinux/extlinux.conf ]]; then
    toplevel=$(jq -nRr '[inputs] as $l
      | first($l[] | capture("^\\s*DEFAULT\\s+(?<v>\\S+)"; "i").v) as $d
      | first(range(0; $l | length) | select(($l[.] | capture("^\\s*LABEL\\s+(?<v>\\S+)"; "i").v) == $d)) as $i
      | first($l[$i + 1:][] | capture("^\\s*APPEND\\s(?:.*\\s)?init=(?<v>/nix/store/\\S+)/init(?:\\s|$)"; "i").v)' "$root/boot/extlinux/extlinux.conf" 2>/dev/null) || toplevel=''
  elif [[ -z $sdboot ]] && init=$(readlink "$root/sbin/init" 2>/dev/null) && [[ $init == /nix/store/*/init ]]; then
    toplevel=${init%/init} # lxc-container.nix links /sbin/init to the installed system's init
  fi
  # Only a system's store path: the manager refuses a whole report with anything else.
  if [[ $toplevel =~ ^/nix/store/[0-9a-df-np-sv-z]{32}-[A-Za-z0-9+._?=-]+$ ]]; then
    printf '%s\n' "$toplevel"
  fi
}

# snapshot sets system to what runs now. A reboot is needed when the running
# kernel, initrd or kernel modules are not the booted ones (a container has none).
link() { readlink -e "$root$1" 2>/dev/null || true; }
snapshot() {
  local current booted profile switched reboot=false f
  current=$(link /run/current-system)
  booted=$(link /run/booted-system)
  profile=$(boot_default)
  # comin sets its profile on its main branch only: a trial (testing branch) uses test, which installs nothing.
  switched=$(link /nix/var/nix/profiles/system-profiles/comin)
  if [[ -n $current && -n $booted ]]; then
    for f in kernel initrd kernel-modules; do
      if [[ $(link "/run/booted-system/$f") != "$(link "/run/current-system/$f")" ]]; then
        reboot=true
      fi
    done
  fi
  running=${current#"$root"}
  system=(--arg current "$running" --arg booted "${booted#"$root"}" --arg profile "${profile#"$root"}" --arg switched "${switched#"$root"}" --argjson reboot "$reboot")
}

# asked says whether the reply to the run's own report (status $1) asks for
# this machine's closure; older consoles answer 204 and never ask.
asked() { [[ $1 == 200 ]] && jq -e '.closure == "wanted"' "$reply" >/dev/null 2>&1; }

# closure_paths turns nix path-info --recursive --json into what the console
# takes: every store path with its size and the indices of the paths it
# references, itself left out. Nix before 2.19 (and Lix) prints an array of
# objects with a path; later ones an object keyed by path, null for an invalid
# path, and newer ones store paths without /nix/store/.
# shortcut: Nix 2.33 warns that --json without --json-format will become an
# error, and --json-format 2 prints {version, storeDir, info}, which this does
# not read (the tab then shows jq's error); read that shape once Nix drops 1.
closure_paths() {
  jq -c 'def full: if startswith("/") then . else "/nix/store/" + . end;
    (if type == "array" then map(select(. != null)) else to_entries | map(select(.value != null) | .value + {path: .key}) end)
    | map(.path |= full) as $ps
    | (reduce range(0; $ps | length) as $i ({}; .[$ps[$i].path] = $i)) as $ix
    | {paths: [$ps[] | . as $p | {path, narSize: (.narSize // 0),
        refs: [(.references // [])[] | full | select(. != $p.path) | $ix[.] | select(. != null)]}]}' "$1"
}

# send_closure posts the closure of the system this machine runs, or Nix's
# error when it cannot be read. Nix goes through the daemon: the heartbeat's
# file system is read-only. Both steps have a time limit, as the run holds the
# lock comin's next report waits for. A failed upload is only logged, never
# spooled: the reply to the next report asks again.
send_closure() {
  local dir code status=0
  [[ -n $running ]] || return 0
  dir=$(mktemp -d "$state_dir/.closure.XXXXXX") || return 0
  NIX_REMOTE=daemon XDG_CACHE_HOME=$state_dir/cache timeout --kill-after=5 "$closure_timeout" \
    nix --extra-experimental-features nix-command path-info --recursive --json "$running" >"$dir/raw" 2>"$dir/err" || status=$?
  if ((status == 0)); then
    closure_paths "$dir/raw" >"$dir/body" 2>>"$dir/err" || status=$?
  elif ((status == 124 || status == 137)); then
    echo "nix path-info did not finish within $closure_timeout seconds: is the Nix daemon running?" >>"$dir/err"
  fi
  if ((status != 0)); then
    [[ -s $dir/err ]] || echo "reading the closure failed (exit status $status)" >"$dir/err"
    jq -Rsc '{error: (split("\n") | map(select(. != "")) | .[-20:] | join("\n") | .[:1000])}' "$dir/err" >"$dir/body" || true
  fi
  code=000
  if [[ -s $dir/body ]]; then
    code=$(curl --silent --show-error --connect-timeout 5 --max-time 30 \
      --output /dev/null --write-out '%{http_code}' \
      --header @<(printf 'Authorization: Bearer %s\n' "$token") \
      --header 'Content-Type: application/json' \
      --data-binary @"$dir/body" \
      "${url%/}/api/deployments/closure?host=$(jq -rn --arg v "$host" '$v | @uri')&system=$(jq -rn --arg v "$running" '$v | @uri')" || true)
  fi
  rm -rf "$dir"
  if [[ $code != 2?? ]]; then
    echo "report-deployment: $url did not take this machine's closure (HTTP $code); the next report's reply asks again" >&2
  fi
  return 0
}

# comin_log prints what matters of what Nix printed for the failed command:
# comin's own message is only "command '…' fails with exit status 1". That is
# the first error, or the units a switch could not start, with the lines around
# it, and the end, at most 40 lines: after the first error Nix lists all that
# needed what failed, and a switch the status of each unit.
# comin logs each line of Nix's output as msg="logs: <line>", a Go-quoted
# string, and begins a build or a switch with a line naming the generation, an
# evaluation with one naming the commit: only output after the last such line
# counts. Without one, nothing: an older command's output would mislead. jq,
# not sed or awk, which a systemd service does not have on its PATH.
comin_log() {
  # comin runs this the moment the command ends, maybe before the journal has its last lines.
  timeout 5 journalctl --sync >/dev/null 2>&1 || true
  journalctl --unit=comin.service --since=-3h --output=cat --no-pager 2>/dev/null |
    jq -nRr --arg generation "$generation" --arg commit "$commit" '
      def own: contains("msg=\"logs: ") | not;
      # JSON has no \x1b (a colour), \a, \v or \U0001f512, which Go writes.
      def unquote: . as $q | gsub("\\\\(?:x(?<x>[0-9a-f]{2})|(?<none>[av]|U[0-9a-f]{8})|(?<e>.))";
          if .x then "\\u00" + .x elif .none then "" else "\\" + .e end) | try fromjson catch $q[1:-1];
      def line: (capture("msg=(?<m>\"logs: (?:[^\"\\\\]|\\\\.)*\")") | .m | unquote) // ""
        | ltrimstr("logs: ") | gsub("\u001b\\[[0-9;]*[A-Za-z]"; "") | .[:400];
      def fit($bytes; less): until(length == 0 or (join("\n") | utf8bytelength) <= $bytes; less);
      [inputs] as $lines
      | [range(0; $lines | length) | select(($lines[.] | own)
          and (($generation != "" and ($lines[.] | contains($generation))) or ($lines[.] | contains($commit))))] | last
      | if . == null then empty else
          [$lines[. + 1:][] | select(own | not)] as $out # decoded only where sent: a kernel build logs 50,000 lines
          | ($out[-40:] | map(line) | fit(2500; .[1:])) as $end
          | (($out | length) - ($end | length)) as $rest
          | first((range(0; $rest) | select($out[.] | (contains("error:") or contains("units failed:") or contains("Activation script snippet"))
              and (line | test("^\\s*error:|units failed:|^Activation script snippet")))), null) as $key
          | if $key == null then $end[] else
              ($out[([0, $key - 12] | max):$key] | map(line) | fit(1000; .[1:]))[],
              ($out[$key:([$key + 28, $rest] | min)] | map(line) | fit(2000; .[:-1]))[],
              (if $key + 28 < $rest then "[…]" else empty end), $end[]
            end
        end' 2>/dev/null
}

# failed_units prints the units of this machine that failed, "a.service, b.service",
# at most 400 bytes. Some may have failed long before the switch.
failed_units() {
  systemctl list-units --failed --plain --no-legend --full 2>/dev/null |
    jq -nRr '[inputs | split(" ")[0] | select(. != "")] | join(", ") | .[:400]' 2>/dev/null
}

# eval_failure sets what to report when comin's latest evaluation failed and
# has not been reported: it asks comin, which runs no command after an
# evaluation. False otherwise, and with a comin that has no "status --json".
eval_failure() {
  local gen
  gen=$(timeout 20 comin status --json 2>/dev/null |
    jq -c '.builder.generation // empty | select(.eval_status == "failed")' 2>/dev/null) || return 1
  [[ -n $gen ]] || return 1
  generation=$(jq -r '.uuid // ""' <<<"$gen") || return 1
  if [[ -z $generation || $generation == "$(cat "$state_dir/eval-reported" 2>/dev/null)" ]]; then
    return 1
  fi
  phase=eval status=failed
  commit=$(jq -r '.source.git.selected_commit_id // ""' <<<"$gen") || return 1
  ref=$(jq -r '.source.git | if .selected_remote_name and .selected_branch_name then .selected_remote_name + "/" + .selected_branch_name else "" end' <<<"$gen") || ref=
  error=$(jq -r '.eval_err // ""' <<<"$gen") || error=
}

report() {
  if [[ $mode == heartbeat ]]; then
    # Waiting comin reports go first: they say what was deployed. While one
    # still waits, the heartbeat says the machine is up but not what it runs,
    # which the console would compare with an older deployment.
    system=(--arg current "" --arg booted "" --arg profile "" --arg switched "" --argjson reboot false)
    if flush; then
      snapshot
    fi
    # stalled_after: a copy of report-deployments.nix from before it has none.
    body=$(jq -nc --arg host "$host" "${system[@]}" --argjson silentAfter "$silent_after" --argjson stalledAfter "${stalled_after:-3}" \
      '{$host, phase: "heartbeat", $current, $booted, $profile, $switched, $reboot, $silentAfter, $stalledAfter, sendsClosure: true, sendsProgress: true}') || return 0
    code=$(post "$body" "$reply")
    if [[ $code != 2?? ]]; then
      echo "report-deployment: could not report to $url (HTTP $code)" >&2
    elif asked "$code"; then
      send_closure
    fi
    rm -f "$reply"
    return 0
  fi

  if [[ $mode == eval ]]; then
    eval_failure || return 0
  else
    phase=${COMIN_PHASE:-deploy} # comin before postBuildCommand does not set it
    status=${COMIN_STATUS:-}
    commit=${COMIN_GIT_SHA:-}
    ref=${COMIN_GIT_REF:-}
    generation=${COMIN_GENERATION:-}
    error=${COMIN_ERROR_MSG:-}
  fi
  case "$phase/$status" in
    deploy/done | deploy/failed | build/built | "build/already built" | build/failed | eval/failed) ;;
    *) return 0 ;;
  esac
  if [[ ! $commit =~ ^[0-9a-f]{40}$ ]]; then
    return 0
  fi
  log='' units=''
  if [[ $status == failed ]]; then # at most 6000 bytes with both: the manager takes 8 KiB of error
    log=$(comin_log) || true
    if [[ $phase == deploy ]]; then
      units=$(failed_units) || true
    fi
  fi
  snapshot
  body=$(jq -nc \
    --arg host "$host" --arg commit "$commit" --arg phase "$phase" --arg status "$status" \
    --argjson at "$happened" --arg ref "$ref" --arg generation "$generation" --arg error "$error" --arg log "$log" --arg units "$units" "${system[@]}" \
    '{$host, $commit, $phase, $status, $at, ref: $ref[:200], generation: $generation[:64],
      error: ([$log, (if $units == "" then "" else "failed units on this machine: " + $units end), (if $log == "" then $error[:1500] else $error[:500] end)] | map(select(. != "")) | join("\n\n")),
      $current, $booted, $profile, $switched, $reboot, sendsClosure: true}') || return 0
  if [[ $mode == eval ]]; then # once per evaluation, delivered or not: a waiting report goes out later
    printf '%s\n' "$generation" >"$state_dir/eval-reported" || true
  fi
  code=000
  if flush; then # in order: this report is newer than the waiting ones
    code=$(post "$body" "$reply")
  fi
  if refused "$code"; then
    echo "report-deployment: $url refused the report (HTTP $code)" >&2
  elif [[ $code != 2?? ]]; then
    spool "$body"
    echo "report-deployment: could not report to $url (HTTP $code); the next heartbeat sends it" >&2
  elif [[ $phase == deploy ]] && asked "$code"; then
    send_closure # never between a build and its deployment: that report, or the next heartbeat, sends it
  fi
  rm -f "$reply"
  return 0
}

# progress_reports turns comin's journal into progress reports, one for every
# change, and {} when comin has nothing under way. comin names the commit it
# evaluates, the generation it builds, and the commit it deploys next. Nix says
# how much it will build and fetch, then each one it starts, in lines comin
# prints as they are (0.14.0) or as msg="logs: <line>". An evaluation of a newer
# commit goes on while the one before it is still switched to.
progress_reports() {
  jq --unbuffered -nRc --arg host "$host" '
    def announced($what): capture("^th(is|ese (?<n>[0-9]+)) " + $what) | (.n // "1") | tonumber;
    def at($commit; $step): {$host, phase: "progress", $commit, status: $step, generation: "",
      progress: {built: 0, toBuild: 0, fetched: 0, toFetch: 0, item: ""}};
    foreach inputs as $line ({now: {}, before: {}, commit: "", deploys: ""};
      .before = .now
      | if ($line | startswith("time=") and (contains("msg=\"logs: ") | not)) then
          ($line | first(capture("manager: a generation is (?<what>evaluating for|available for deployment with) commit (?<sha>[0-9a-f]{40})")) // null) as $c
          | ($line | first(capture("(?<what>builder: build of|deployer: deploying) generation (?<id>[A-Za-z0-9-]+) ")) // null) as $g
          | if $c.what == "evaluating for" then .commit = $c.sha | .now = at($c.sha; "eval")
            elif $c then .deploys = $c.sha
            elif ($g and ($g.what | startswith("builder")) and .commit != "") then .now = at(.commit; "build") | .now.generation = $g.id
            elif ($g and ($g.what | startswith("deployer")) and .deploys != "") then
              if .now.commit != .deploys then .now = at(.deploys; "deploy") else .now.status = "deploy" end | .now.generation = $g.id
            elif ($line | contains("deployer: skipping deployment")) and .now.commit == .deploys then .now = {}
            elif ($line | contains("nix: deployment ended")) and .now.status == "deploy" then .now = {}
            else . end
        elif .now.status == "build" then
          ($line | if startswith("time=") then .[index("msg=\"logs: ") + 11:] else . end) as $nix
          | if ($nix | startswith("building \u0027/nix/store/")) then
              .now.progress.built += 1 | .now.progress.item = ($nix | (capture("/nix/store/[a-z0-9]{32}-(?<name>[A-Za-z0-9+._?=-]+)\\.drv") | .name) // "")
            elif ($nix | startswith("copying path \u0027/nix/store/") and contains("\u0027 from \u0027")) then .now.progress.fetched += 1
            elif ($nix | startswith("th")) then
              .now.progress.toBuild = (($nix | announced("derivations? will be built")) // .now.progress.toBuild)
              | .now.progress.toFetch = (($nix | announced("paths? will be fetched")) // .now.progress.toFetch)
            else . end
        else . end;
      if .now != .before then .now else empty end)'
}

# comin_works asks comin whether it evaluates, builds or deploys: a build that
# fails ends without a line that says so.
comin_works() {
  timeout 20 comin status --json 2>/dev/null |
    jq -e '.builder.is_evaluating or .builder.is_building or .deployer.is_deploying' >/dev/null 2>&1
}

# progress posts the reports it reads, the newest every 2 seconds at most, and
# again every $progress_beat seconds while comin works. They are never spooled:
# only the newest counts. What the journal says at the start may be a build that
# failed before a reboot, so comin is asked first. It returns when its input ends
# or the token is refused.
progress() {
  local line code status wait until window=10 body='{}' started= # 10: a start reads the journal's past first
  while true; do
    wait=()
    if [[ $body != "{}" ]]; then
      wait=(-t "$progress_beat")
    fi
    status=0
    IFS= read -r "${wait[@]}" line || status=$?
    if ((status == 0)); then
      body=$line until=$((SECONDS + window)) window=2
      while ((SECONDS < until)) && IFS= read -r -t 1 line; do
        body=$line
      done
      if [[ -z $started && $body != "{}" ]] && ! comin_works; then
        body='{}'
      fi
      started=1
    elif ((status <= 128)); then
      return 0 # the end of the input, not of the wait
    elif ! comin_works; then
      body='{}'
    fi
    if [[ $body == "{}" ]]; then
      continue
    fi
    code=$(post "$body")
    if [[ $code == 401 ]]; then
      echo "report-deployment: $url refused this machine's token" >&2
      return 0
    fi
  done
}

if [[ $mode == progress ]]; then
  # The journal's past says what is under way when this starts in the middle, as
  # it does when a switch restarts it; 6 hours hold the longest build.
  progress < <(journalctl --unit=comin.service --since=-6h --no-tail --follow --output=cat | progress_reports)
  exit 1 # systemd starts it again: with the token of then, and a new journalctl
fi

# One run at a time: the waiting reports go out once, in order, before newer ones.
(umask 077 && mkdir -p "$state_dir") 2>/dev/null || true
if ! {
  flock -w 60 9 || true
  report
} 9>>"$state_dir/lock"; then
  report # the lock file cannot be opened: report all the same
fi
exit 0
