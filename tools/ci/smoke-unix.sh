#!/usr/bin/env bash
# Smoke test of the real program on macOS or Linux, in throwaway folders: start, API, run at login on and off, player
# setup, diagnostics, a second start, quit. On macOS, given the .app, it also opens the app the way the Finder does
# and checks that the program keeps running and that opening it again does not start a second copy.
#   usage: smoke-unix.sh PROGRAM VERSION [APP]
set -euo pipefail
finished="" # macOS's bash 3.2 can end a script early and still report success: only one that reached its last line passes
trap '[ -n "$finished" ] || exit 1' EXIT
exe="$1"; version="$2"; app="${3:-}"
os="$(uname -s)"
work="$(mktemp -d)"
export MPRP_HOME="$work/home" MPRP_BROWSER=none MPRP_FOREGROUND=1
export XDG_CONFIG_HOME="$work/config" # mpv.conf and the Linux autostart entry are written here, not in the real home
mkdir -p "$MPRP_HOME" "$XDG_CONFIG_HOME/mpv" # an mpv folder: mpv counts as present for the setup
quiet='{"app":{"openWindow":false,"startPresence":false,"checkUpdates":false,"welcomeSeen":true},"port":1}'
printf '%s' "$quiet" > "$MPRP_HOME/config.json"

fail() { echo "::error title=smoke-unix::$*"; [ -f "$MPRP_HOME/mprp.log" ] && tail -n 40 "$MPRP_HOME/mprp.log"; exit 1; }
wait_for() { # wait_for "what" command...
  local what="$1"; shift
  for _ in $(seq 1 60); do "$@" && return 0; sleep 0.25; done
  fail "timed out waiting for $what"
}
have_ipc() { [ -s "$MPRP_HOME/ipc.json" ] && curl -sf "http://127.0.0.1:$(jq -r .port "$MPRP_HOME/ipc.json")/api/ping" > /dev/null; }
port=""; token=""
read_ipc() { port="$(jq -r .port "$MPRP_HOME/ipc.json")"; token="$(jq -r .token "$MPRP_HOME/ipc.json")"; }
get() { curl -sf -m 60 -H "X-Token: $token" "http://127.0.0.1:$port/api/$1"; }
post() { curl -sf -m 60 -H "X-Token: $token" -H 'Content-Type: application/json' -X POST --data "${2:-"{}"}" "http://127.0.0.1:$port/api/$1"; }
gone() { ! kill -0 "$1" 2> /dev/null; }

echo "== start"
"$exe" --version | grep -qx "$version" || fail "--version is not $version"
"$exe" &
pid=$!
wait_for "the program to answer" have_ipc
read_ipc
[ "$(curl -sf "http://127.0.0.1:$port/api/ping" | jq -r .version)" = "$version" ] || fail "ping: wrong version"
[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'X-Token: wrong' "http://127.0.0.1:$port/api/state")" = 401 ] || fail "a wrong token must be refused"

state="$(get state)"
want_os=linux; [ "$os" = Darwin ] && want_os=darwin
[ "$(jq -r .os <<< "$state")" = "$want_os" ] || fail "state.os"
keys="$(jq -r '[.schema[].fields[].key] | join(" ")' <<< "$state")"
if [ "$want_os" = darwin ]; then
  [[ " $keys " == *" iinaPipe "* && " $keys " != *" mpris "* ]] || fail "macOS shows the IINA setting only: $keys"
else
  [[ " $keys " == *" mpris "* && " $keys " != *" iinaPipe "* ]] || fail "Linux shows the MPRIS setting only: $keys"
fi
echo "state ok ($want_os)"

echo "== run at login"
if [ "$want_os" = darwin ]; then item_dir="$HOME/Library/LaunchAgents"; item_glob="io.github.cptpakundo.mprp-*.plist"
else item_dir="$XDG_CONFIG_HOME/autostart"; item_glob="mprp-*.desktop"; fi
[ "$(post save '{"app":{"autoStart":true}}' | jq -r .autoStart)" = true ] || fail "autoStart did not switch on"
item="$(find "$item_dir" -name "$item_glob" 2> /dev/null | head -n 1)"
[ -n "$item" ] || fail "no login item in $item_dir"
grep -qF -- "--background" "$item" || fail "the login item does not start in the background"
grep -qF -- "$MPRP_HOME" "$item" || fail "the login item does not keep the data folder"
if [ "$want_os" = darwin ]; then plutil -lint "$item"
elif command -v desktop-file-validate > /dev/null; then desktop-file-validate "$item"
else echo "::warning title=smoke test::desktop-file-validate is not installed here, so the login item was not validated"; fi
cat "$item"
[ "$(post save '{"app":{"autoStart":false}}' | jq -r .autoStart)" = false ] || fail "autoStart did not switch off"
[ ! -e "$item" ] || fail "the login item was not removed"
echo "login item ok"

echo "== player setup"
r="$(post player-setup '{"closePlayers":false}')"
echo "$r"
if [ "$want_os" = darwin ] && [ ! -d /Applications/IINA.app ]; then
  ! grep -q IINA <<< "$r" || fail "IINA is not installed here, yet the setup touched it: $r"
  ! defaults read com.colliderli.iina userOptions > /dev/null 2>&1 || fail "settings were written for an IINA that is not installed"
fi
grep -qE "^input-ipc-server=/.+/mpvsocket$" "$XDG_CONFIG_HOME/mpv/mpv.conf" || fail "mpv.conf has no absolute input-ipc-server: $(cat "$XDG_CONFIG_HOME/mpv/mpv.conf")"
r="$(post player-setup '{"closePlayers":false}')"
jq -e '.message | contains("already set up")' <<< "$r" > /dev/null || fail "a second setup should find mpv set up: $r"

echo "== diagnostics"
diag="$(get diagnostics | jq -r .text)"
grep -q "MPRP diagnostics" <<< "$diag" || fail "diagnostics"
! grep -qF "$work" <<< "$diag" || fail "diagnostics leak a path"
grep -m1 -i "system" <<< "$diag" || true

echo "== second start hands over"
"$exe" || fail "the second start failed"
kill -0 "$pid" || fail "the first copy died"

echo "== presence on and off (nothing plays: Discord stays on standby)"
[ "$(post start | jq -r .running)" = true ] || fail "start"
[ "$(post stop | jq -r .running)" = false ] || fail "stop"

echo "== quit"
post quit > /dev/null
wait_for "the program to quit" gone "$pid"
[ ! -e "$MPRP_HOME/ipc.json" ] || fail "ipc.json left behind"

if [ -n "$app" ]; then
  echo "== macOS: open the app like the Finder does"
  unset MPRP_FOREGROUND MPRP_BROWSER # the app's own window this time
  swift tools/ci/windows.swift > /dev/null # compiled once, so the checks below are quick
  windows() { swift tools/ci/windows.swift | awk -F'\t' -v p="$1" -v l="$2" '$1 == p && $2 == l' | wc -l | tr -d ' '; }
  icons() { swift tools/ci/windows.swift | awk -F'	' '$2 == 25' | wc -l | tr -d ' '; } # menu bar icons, whoever draws them (macOS 26: Control Center)
  shot="${SCREENSHOT:-$work/screen.png}"
  icons_before="$(icons)"
  open --env "MPRP_HOME=$MPRP_HOME" "$app"
  wait_for "the app to answer" have_ipc
  read_ipc
  server="$(jq -r .pid "$MPRP_HOME/ipc.json")"
  sleep 5
  kill -0 "$server" || fail "the program did not keep running after the launcher left"
  ps -o args= -p "$server" | grep -q -- "--serve" || fail "the running copy should be the --serve one"
  [ "$(get state | jq -r .tray)" = true ] || fail "the program says it has no menu bar icon"
  screencapture -x "${shot%.png}-menubar.png" 2> /dev/null || true
  icons_after="$(icons)"
  echo "menu bar icons: $icons_before before, $icons_after after"
  [ "$(windows "$server" 25)" -ge 1 ] || [ "$icons_after" -gt "$icons_before" ] || { swift tools/ci/windows.swift; fail "no menu bar icon on screen"; }
  echo "menu bar icon ok"
  [ "$(windows "$server" 0)" = 0 ] || fail "a window is open although openWindow is off"

  echo "== macOS: the settings window"
  open "$app" # opening the app again: macOS tells the running app, which shows its window
  sleep 5 # also the time a wrongly started second copy would need to show up below
  [ "$(jq -r .pid "$MPRP_HOME/ipc.json")" = "$server" ] || fail "opening the app again started another copy"
  n="$(pgrep -f "MPRP.app/Contents/MacOS/MPRP" | wc -l | tr -d ' ')"
  [ "$n" = 1 ] || fail "$n copies are running"
  # up to 30 s for the window, and when it does not come, what tells why: whether the program still runs and answers,
  # whether a direct request shows the window, a sample of its main thread, what macOS logged as errors, and any crash
  # report (on GitHub's Intel Macs the window never came until the program stopped waiting there on macOS's icon
  # service; the sample showed it)
  shown=""
  for s in $(seq 5 30); do [ "$(windows "$server" 0)" = 1 ] && { shown=$s; break; }; sleep 1; done
  if [ -z "$shown" ]; then
    swift tools/ci/windows.swift
    kill -0 "$server" 2> /dev/null && echo "the program still runs" || echo "the program is gone"
    get state > /dev/null && echo "the program answers" || echo "the program does not answer"
    post open > /dev/null && echo "asked the program itself to show its window" || echo "the request to show the window failed"
    sleep 10
    echo "windows of its own after that: $(windows "$server" 0)"
    echo "-- where the program's main thread is (the window is made there):"
    sample "$server" 2 -file "$work/sample.txt" > /dev/null 2>&1 || true
    grep -A 45 'com.apple.main-thread' "$work/sample.txt" 2> /dev/null | cut -c 1-170 | head -n 45 || echo "(no sample)"
    echo "-- errors macOS logged for the app (last lines):"
    log show --last 3m --style compact --predicate 'process == "MPRP" AND (messageType == error OR messageType == fault)' 2> /dev/null | tail -n 30 || true
    for f in "$HOME"/Library/Logs/DiagnosticReports/MPRP* "$HOME"/Library/Logs/DiagnosticReports/com.apple.WebKit* /Library/Logs/DiagnosticReports/MPRP*; do
      [ -f "$f" ] && { echo "-- crash report $f:"; grep -oE '"(exception|termination|type|signal|codes|indicator|reason|faultingThread)":("[^"]*"|[0-9]+|\{[^}]*\})' "$f" | head -n 20 || true; }
    done
    fail "the app should show exactly one window of its own (waited 30 s)"
  fi
  echo "window shown after about $shown s"
  ! pgrep -f -- "--user-data-dir=$MPRP_HOME/window" > /dev/null || fail "a browser was started for the window"
  post open > /dev/null # once more: the same window comes forward, no second one
  sleep 2
  [ "$(windows "$server" 0)" = 1 ] || fail "a second window was opened"
  if screencapture -x "$shot" 2> /dev/null; then echo "screenshot: $shot"; fi
  echo "window ok"
  grep -c "starting" "$MPRP_HOME/mprp.log" || true
  post quit > /dev/null
  wait_for "the app to quit" gone "$server"
fi
echo "smoke test passed"
finished=1
