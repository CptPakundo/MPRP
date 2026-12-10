#!/usr/bin/env bash
# Runs the live engine test (internal/engine/live_test.go) against real players on a CI machine, each with the test's
# own fake Discord. Linux: mpv over its IPC socket, VLC and mpv (mpv-mpris) through MPRIS, Celluloid through MPRIS.
# macOS: mpv over its IPC socket, then IINA after the real program has set it up ("Set up the player connection").
# Linux runs it inside its own session bus:   dbus-run-session -- tools/ci/live-players.sh
set -euo pipefail
. "$(dirname "$0")/lib.sh"
os="$(uname -s)"
work="$(mktemp -d)"
video="$work/Sample Show S01E02.mkv"
ci_video "$video"
tmp="${TMPDIR:-/tmp}"; tmp="${tmp%/}"
pid="" # the player started last (one at a time; macOS has bash 3.2, so no arrays)
finished="" # bash 3.2 can end a script early and still report success: only one that reached its last line passes
cleanup() { [ -z "$pid" ] || kill "$pid" 2> /dev/null || true; [ -n "$finished" ] || exit 1; }
trap cleanup EXIT

# wait_socket PATH: waits up to a minute for the Unix socket at PATH.
wait_socket() {
  for _ in $(seq 1 240); do [ -S "$1" ] && return 0; sleep 0.25; done
  echo "no socket at $1"; return 1
}

# wait_bus NAME-PATTERN: waits up to a minute for a name matching the pattern on the session bus.
wait_bus() {
  for _ in $(seq 1 240); do
    dbus-send --session --print-reply --dest=org.freedesktop.DBus / org.freedesktop.DBus.ListNames | grep -qE "\"$1" && return 0
    sleep 0.25
  done
  echo "$1 is not on the bus"; return 1
}

# live NAME [VAR=value...]: the engine must find the player under NAME and show the sample title
live() {
  local name="$1"; shift
  echo "== $name"
  (export MPRP_LIVE_PLAYER="$name" MPRP_LIVE_TITLE="Sample Show" "$@"; live_test TestLivePlayer ./internal/engine)
}
stop_last() { kill "$pid" 2> /dev/null || true; wait "$pid" 2> /dev/null || true; pid=""; sleep 1; }

# mpv over its IPC socket (both systems)
mpv --no-config --vo=null --ao=null --loop-file=inf --input-ipc-server="$tmp/mpvsocket" "$video" > /dev/null 2>&1 &
pid=$!
wait_socket "$tmp/mpvsocket"
live mpv MPRP_LIVE_EVENTS=pipe # also: a pause shows at once, from mpv's event
stop_last

# a song in mpv, shown by the tags in its file (both systems)
song="$work/01 - Track.mp3"
ffmpeg -loglevel error -f lavfi -i "sine=duration=60" -metadata title="Sample Song" -metadata artist="Sample Artist" "$song"
mpv --no-config --vo=null --ao=null --loop-file=inf --input-ipc-server="$tmp/mpvsocket" "$song" > /dev/null 2>&1 &
pid=$!
wait_socket "$tmp/mpvsocket"
live mpv MPRP_LIVE_TITLE="Sample Artist - Sample Song"
stop_last

if [ "$os" = Linux ]; then
  none="MPRP_LIVE_MPV_PIPE=/nonexistent/none" # so that mpv can only be found through MPRIS below

  cvlc --intf dummy --extraintf dbus --no-video --aout dummy --loop "$video" > /dev/null 2>&1 &
  pid=$!
  wait_bus org.mpris.MediaPlayer2.vlc
  live VLC "$none" MPRP_LIVE_EVENTS=mpris
  stop_last

  mpv --vo=null --ao=null --loop-file=inf "$video" > /dev/null 2>&1 & # the mpv-mpris script is loaded from /etc/mpv/scripts
  pid=$!
  wait_bus org.mpris.MediaPlayer2.mpv
  live mpv "$none" MPRP_LIVE_EVENTS=mpris
  stop_last

  xvfb-run -a celluloid --mpv-options="--ao=null --loop-file=inf" "$video" > /dev/null 2>&1 &
  pid=$!
  wait_bus "org.mpris.MediaPlayer2.*[Cc]elluloid"
  live Celluloid "$none" MPRP_LIVE_EVENTS=mpris
  stop_last
  pkill -x celluloid || true # xvfb-run does not pass the signal on
else
  echo "== IINA: the real program sets it up"
  go build -o "$work/MPRP" ./cmd/mprp
  export MPRP_HOME="$work/home" MPRP_BROWSER=none MPRP_FOREGROUND=1
  mkdir -p "$MPRP_HOME"
  printf '%s' '{"app":{"openWindow":false,"startPresence":false,"checkUpdates":false,"welcomeSeen":true},"port":1}' > "$MPRP_HOME/config.json"
  app="" port="" token=""
  # every wait below has a limit: a CI machine has nobody to answer a dialog
  start_app() {
    "$work/MPRP" &
    app=$!
    for _ in $(seq 1 60); do [ -s "$MPRP_HOME/ipc.json" ] && break; sleep 0.25; done
    [ -s "$MPRP_HOME/ipc.json" ] || { echo "the program did not start"; exit 1; }
    port="$(jq -r .port "$MPRP_HOME/ipc.json")"; token="$(jq -r .token "$MPRP_HOME/ipc.json")"
  }
  api() { curl -sf -m 60 -H "X-Token: $token" -H 'Content-Type: application/json' -X POST --data "$2" "http://127.0.0.1:$port/api/$1"; }
  stop_app() {
    api quit '{}' > /dev/null || true
    for _ in $(seq 1 40); do kill -0 "$app" 2> /dev/null || return 0; sleep 0.25; done
    echo "the program did not quit"; kill "$app"; exit 1
  }
  echo "-- first setup"
  start_app
  api player-setup '{"closePlayers":false}' | tee "$work/setup.json"
  echo
  stop_app
  defaults read com.colliderli.iina enableAdvancedSettings | grep -qx 1 || { echo "IINA's advanced settings are off"; exit 1; }
  defaults read com.colliderli.iina userOptions | grep -q "input-ipc-server" || { echo "IINA has no input-ipc-server"; exit 1; }
  echo "-- second setup keeps what is there"
  start_app
  api player-setup '{"closePlayers":false}' > "$work/setup2.json" || true
  cat "$work/setup2.json"; echo
  stop_app
  grep -q "IINA was already set up" "$work/setup2.json" || { echo "the second setup should find IINA set up"; exit 1; }
  unset MPRP_HOME MPRP_BROWSER MPRP_FOREGROUND

  echo "-- opening IINA"
  # by its path, not its name: a freshly installed app is not always registered with LaunchServices yet ("Unable to
  # find application named IINA"); in the background, so that a prompt makes the wait below fail instead of hanging
  open -a /Applications/IINA.app "$video" &
  pid=$!
  wait_socket "$tmp/iina-mpvsocket" || { pgrep -lf IINA || echo "IINA is not running"; ls -la "$tmp"; exit 1; }
  live IINA MPRP_LIVE_EVENTS=pipe || {
    # what IINA itself says, so a failure on a machine nobody can look at shows whether it answered, and with what
    echo "-- IINA's own answers on its socket:"
    for p in idle-active path pause time-pos vo-configured current-vo hwdec-current; do
      printf '{"command":["get_property","%s"]}\n' "$p"
    done | nc -U -w 3 "$tmp/iina-mpvsocket" || echo "(no answer)"
    pgrep -lf IINA || echo "IINA is not running"
    for f in "$HOME"/Library/Logs/com.colliderli.iina/*/*.log "$HOME"/Library/Logs/com.colliderli.iina/*.log; do
      [ -f "$f" ] && { echo "-- $f (last lines)"; tail -n 30 "$f"; }
    done
    for f in "$HOME"/Library/Logs/DiagnosticReports/IINA* /Library/Logs/DiagnosticReports/IINA*; do
      [ -f "$f" ] && {
        echo "-- crash report $f: why, and the first named frames"
        grep -oE '"(exception|termination|type|signal|codes|indicator|reason|faultingThread)":("[^"]*"|[0-9]+|\{[^}]*\})' "$f" | head -n 20 || true
        grep -oE '"symbol":"[^"]*"' "$f" | head -n 25 || true
      }
    done
    echo "-- the system log about IINA (last lines):"
    log show --last 3m --style compact --predicate 'process == "IINA"' 2> /dev/null | tail -n 25 || true
    exit 1
  }
  pkill -x IINA || true # not AppleScript: macOS would ask whether this may control IINA, and nobody can answer
fi
echo "live player tests passed"
finished=1
