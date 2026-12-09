#!/usr/bin/env bash
# Shared pieces of the CI scripts. Source it:   . "$(dirname "$0")/lib.sh"
# macOS has bash 3.2: no associative arrays, no negative indexes, nothing newer than that in here.

# ci_video PATH [SECONDS]: writes a generated test video with sound at PATH (its folder is made; the generic name is
# the caller's job). The default length is ten minutes.
ci_video() {
  local secs="${2:-600}"
  mkdir -p "$(dirname "$1")"
  ffmpeg -loglevel error -f lavfi -i "testsrc=duration=$secs:size=320x240:rate=5" -f lavfi -i "sine=duration=$secs" \
    -c:v libx264 -preset ultrafast -c:a aac -shortest "$1"
}

# ci_image plex|jellyfin|emby: the official server image a live job runs. The job's install step pulls it first, with
# retries, so that a slow registry fails as an install (which retry.yml re-runs), not as the test.
ci_image() {
  case "$1" in
    plex) echo plexinc/pms-docker:latest ;;
    jellyfin) echo jellyfin/jellyfin:latest ;;
    emby) echo emby/embyserver:latest ;;
    *) echo "ci_image: no image for $1" >&2; return 1 ;;
  esac
}

# wait_socket PATH [TRIES]: waits, a quarter of a second per try, until the Unix socket at PATH exists.
wait_socket() {
  local i
  for i in $(seq 1 "${2:-240}"); do [ -S "$1" ] && return 0; sleep 0.25; done
  echo "no socket at $1"; return 1
}

# wait_bus NAME-PATTERN [TRIES]: waits until a name matching the pattern is on the session bus.
wait_bus() {
  local i
  for i in $(seq 1 "${2:-80}"); do
    dbus-send --session --print-reply --dest=org.freedesktop.DBus / org.freedesktop.DBus.ListNames | grep -qE "\"$1" && return 0
    sleep 0.25
  done
  echo "$1 is not on the bus"; return 1
}

# done_file: the proof for CI that the script got to its very end (run_annotated fails the step without it when
# PASSED_FILE is set). Call it as the last line of a script, never earlier.
done_file() { [ -z "${PASSED_FILE:-}" ] || touch "$PASSED_FILE"; }

# run_annotated "title" COMMAND ARGS...: runs a command; when it fails, puts the tail of its output into a workflow
# annotation so the failure can be read through the check-runs API without downloading job logs. When PASSED_FILE is
# set, the command must also have created that file (done_file): the CI scripts write it as their very last line, so
# one that died early (bash 3.2 on macOS once did that quietly) cannot count as a pass.
#   usage: [PASSED_FILE=...] run_annotated "title" command args...
# A subshell without -e and pipefail (a step's shell has both), so the annotation is written before the step fails.
run_annotated() (
  set +e +o pipefail
  title="$1"; shift
  out="$(mktemp)"
  "$@" 2>&1 | tee "$out"
  code=${PIPESTATUS[0]}
  if [ "$code" -eq 0 ] && [ -n "${PASSED_FILE:-}" ] && [ ! -f "$PASSED_FILE" ]; then
    echo "::error title=${title}::the script stopped before the end"
    code=1
  elif [ "$code" -ne 0 ]; then
    msg="$(tail -n 120 "$out" | tr -d '\r' | cut -c1-400 | head -c 30000 | sed -e 's/%/%25/g' | awk 'BEGIN{ORS="%0A"} {print}')"
    echo "::error title=${title} (exit ${code})::${msg}"
  fi
  exit "$code"
)

# apt_install PACKAGE...: installs Ubuntu packages on a CI runner (Linux only).
# Hosted runners have hung here for the whole step (a slow package mirror, or a dpkg trigger that rebuilds the man-page
# index for minutes), and one hang failed the weekly canary. So: no man-page index, a time limit on each try, three
# tries 20 seconds apart, and an interrupted install repaired before the next try. An install takes under a minute when
# the mirror is well and has taken six; the limit allows that. apt's progress goes to a log, whose last lines (and any
# apt or dpkg still running) are shown after each failed try, so a log says where it stuck.
apt_install() (
  set +e -u +o pipefail
  log="${RUNNER_TEMP:-/tmp}/apt-install.log"
  : > "$log"
  echo 'man-db man-db/auto-update boolean false' | sudo debconf-set-selections
  sudo rm -f /var/lib/man-db/auto-update
  opts="-q -o Acquire::Retries=3 -o Acquire::http::Timeout=30 -o Acquire::https::Timeout=30 -o DPkg::Lock::Timeout=120"
  for try in 1 2 3; do
    start=$SECONDS
    if sudo timeout 120 apt-get $opts update >> "$log" 2>&1 &&
      sudo env DEBIAN_FRONTEND=noninteractive timeout 420 apt-get $opts install -y --no-install-recommends "$@" >> "$log" 2>&1; then
      echo "installed $* (try $try, $((SECONDS - start))s)"
      exit 0
    fi
    echo "apt-get failed or took too long (try $try of 3, after $((SECONDS - start))s); the log's last lines:"
    tail -n 15 "$log" | sed 's/^/  | /'
    pgrep -a 'apt|dpkg' | sed 's/^/  running: /' || true
    sudo dpkg --configure -a >> "$log" 2>&1 || true
    [ "$try" = 3 ] || sleep 20
  done
  exit 1
)
