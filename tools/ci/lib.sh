#!/usr/bin/env bash
# What the live tests share. Source it:   . "$(dirname "$0")/lib.sh"
# macOS has bash 3.2: no associative arrays, no negative indexes, nothing newer than that in here.

# ci_video PATH [SECONDS]: writes a generated test video with sound at PATH (its folder is made). The default length is
# ten minutes.
ci_video() {
  local secs="${2:-600}"
  mkdir -p "$(dirname "$1")"
  ffmpeg -loglevel error -f lavfi -i "testsrc=duration=$secs:size=320x240:rate=5" -f lavfi -i "sine=duration=$secs" \
    -c:v libx264 -preset ultrafast -c:a aac -shortest "$1"
}

# ci_song PATH WORD: writes a generated song of five minutes at PATH (its folder is made), tagged "WORD Song" by "WORD
# Artist" from "WORD Album".
ci_song() {
  mkdir -p "$(dirname "$1")"
  ffmpeg -loglevel error -f lavfi -i "sine=duration=300" -metadata title="$2 Song" -metadata artist="$2 Artist" -metadata album="$2 Album" "$1"
}

# live_test NAME PACKAGE: runs one live test and fails unless it ran and passed. (A live test that is not set up skips,
# and go test counts a skip as a pass.)
live_test() {
  local log; log="$(mktemp)"
  go test -count=1 -v -run "^$1\$" "$2" 2>&1 | tee "$log"
  if [ "${PIPESTATUS[0]}" = 0 ] && grep -q -- "--- PASS: $1 " "$log"; then return 0; fi
  echo "$1 did not pass: it failed, skipped or does not exist"
  return 1
}
