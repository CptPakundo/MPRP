#!/usr/bin/env bash
# Runs the live tests against a real media server on a Linux CI machine, with the engine test's own fake Discord: the
# official server image; a generated sample episode, then a tagged song; and a stand-in player that reports playback the
# way the server's apps do. The engine follows it (Plex: the server's play notifications at a fixed address, without plex.tv).
#   plex:         internal/engine/live_test.go (TestLivePlayer). The image is unclaimed (no Plex account) and lets this
#                 machine in without signing in; the stand-in player reports through /:/timeline.
#   jellyfin, emby: internal/jellyfin/live_test.go (TestLiveJellyfin) and the engine's TestLivePlayer. The server is set
#                 up through its first-run wizard with a made-up user; the stand-in player starts with /Sessions/Playing,
#                 then reports /Sessions/Playing/Progress every few seconds.
#   usage: live-servers.sh plex|jellyfin|emby
set -euo pipefail
. "$(dirname "$0")/lib.sh"
kind="${1:?plex, jellyfin or emby}"
# api is the family of the server's web API: the functions below are named after it
case "$kind" in
  plex) image=plexinc/pms-docker:latest; api=plex; product=Plex; show="Sample Show"; port=32400; container=pms ;;
  # "Example", not "Sample": Emby skips any file with "sample" in its name (release groups use it for preview clips)
  jellyfin) image=jellyfin/jellyfin:latest; api=jellyfin; product=Jellyfin; show="Example Show"; port=8096; container="ci-$kind" ;;
  emby) image=emby/embyserver:latest; api=jellyfin; product=Emby; show="Example Show"; port=8097; container="ci-$kind" ;;
  *) echo "unknown server: $kind"; exit 2 ;;
esac
work="$(mktemp -d)"
S="http://127.0.0.1:$port"
P="$S"
cleanup() { [ -z "${feed:-}" ] || kill "$feed" 2> /dev/null || true; docker rm -f "$container" > /dev/null 2>&1 || true; }
trap cleanup EXIT

# ---- Plex: the server is unclaimed; the stand-in player reports through /:/timeline
plex_start() {
  player=(-H "Accept: application/json" -H "X-Plex-Client-Identifier: ci-sample-player" -H "X-Plex-Product: CI Player"
    -H "X-Plex-Device-Name: CI" -H "X-Plex-Platform: Linux" -H "X-Plex-Version: 1.0")
  mkdir -p "$work/config"
  docker run -d --name "$container" --network host -e TZ=UTC -e "ALLOWED_NETWORKS=127.0.0.1/255.255.255.255" \
    -v "$work/config:/config" -v "$work/media:/data" "$image" > /dev/null
}

plex_wait() {
  # up once /identity has a machine identifier and no start-up state
  for i in $(seq 1 150); do
    s="$(curl -s -H "Accept: application/json" "$P/identity" || true)"
    if echo "$s" | grep -q machineIdentifier && ! echo "$s" | grep -q startState; then break; fi
    [ "$i" = 150 ] && { echo "the Plex server did not start"; docker logs "$container" 2>&1 | tail -n 30; exit 1; }
    sleep 2
  done
  echo "Plex Media Server $(echo "$s" | sed -E 's/.*"version":"([^"]*)".*/\1/')"
}

# plex_library SECTION FOLDER LIBRARY-TYPE SCANNER ITEM-TYPE: adds /data/FOLDER as library number SECTION and waits for its
# one video or song (rk)
plex_library() {
  curl -sS --fail-with-body -X POST "${player[@]}" \
    "$P/library/sections?name=$2&type=$3&agent=tv.plex.agents.none&scanner=$4&language=xn&location=%2Fdata%2F$2" > /dev/null
  curl -sf -o /dev/null "${player[@]}" "$P/library/sections/$1/refresh"
  rk=""
  for i in $(seq 1 90); do
    rk="$(curl -s "${player[@]}" "$P/library/all?type=$5" | sed -nE 's/.*"ratingKey":"([0-9]+)".*/\1/p')"
    [ -n "$rk" ] && break
    [ "$i" = 90 ] && { echo "nothing was added from $2"; exit 1; }
    sleep 2
  done
  echo "from $2: $rk"
}
plex_prepare() { plex_library 1 TV show Plex%20TV%20Series 4; }
plex_song() { plex_library 2 Music artist Plex%20Music 10; }

# the stand-in player: reports playback every 3 seconds, like a Plex app
plex_report() {
  t=0
  while :; do
    curl -s -m 5 -o /dev/null "${player[@]}" "$P/:/timeline?ratingKey=$rk&key=%2Flibrary%2Fmetadata%2F$rk&state=playing&time=$t&duration=300000" || true
    t=$((t + 3000)); sleep 3
  done
}

plex_test() {
  export MPRP_LIVE_PLEX_ADDRESS="$P"
  MPRP_LIVE_PLAYER=Plex MPRP_LIVE_TITLE="Sample Show - S01E02" live_test TestLivePlayer ./internal/engine
}

# ---- Jellyfin and Emby: set up through the first-run wizard; the stand-in player starts, then reports its position
hdr() { echo "MediaBrowser Client=\"CI Player\", Device=\"CI\", DeviceId=\"ci-player-$kind\", Version=\"1.0\"${1:+, Token=\"$1\"}"; }
call() { # call METHOD PATH [JSON] [TOKEN]
  local h; h="$(hdr "${4:-}")"
  curl -sS --fail-with-body -X "$1" -H "Authorization: $h" -H "X-Emby-Authorization: ${h/MediaBrowser/Emby}" ${4:+-H "X-Emby-Token: $4"} \
    -H "Content-Type: application/json" -H "Accept: application/json" ${3:+--data "$3"} "$S$2"
}

jellyfin_start() {
  user=sample
  pass="ci-$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  mkdir -p "$work/config" "$work/cache"
  chmod -R a+rwX "$work"
  if [ "$kind" = jellyfin ]; then
    docker run -d --name "$container" -p "$port:8096" -v "$work/config:/config" -v "$work/cache:/cache" -v "$work/media:/media" "$image" > /dev/null
  else
    docker run -d --name "$container" -p "$port:8096" -e UID="$(id -u)" -e GID="$(id -g)" -v "$work/config:/config" -v "$work/media:/media" "$image" > /dev/null
  fi
}

jellyfin_wait() {
  for i in $(seq 1 120); do
    info="$(curl -s "$S/System/Info/Public" || true)"
    echo "$info" | grep -q '"Id"' && break
    [ "$i" = 120 ] && { echo "the $product server did not start"; docker logs "$container" 2>&1 | tail -n 40; exit 1; }
    sleep 2
  done
  echo "$product server: $info"
}

jellyfin_prepare() {
  # the first-run wizard, as the web page does it
  call GET /Startup/Configuration > /dev/null || true
  call POST /Startup/Configuration '{"UICulture":"en-US","MetadataCountryCode":"US","PreferredMetadataLanguage":"en"}' > /dev/null
  call GET /Startup/User > /dev/null || true
  call POST /Startup/User "{\"Name\":\"$user\",\"Password\":\"$pass\"}" > /dev/null
  call POST /Startup/RemoteAccess '{"EnableRemoteAccess":true,"EnableAutomaticPortMapping":false}' > /dev/null || true
  call POST /Startup/Complete > /dev/null
  sleep 3

  auth="$(call POST /Users/AuthenticateByName "{\"Username\":\"$user\",\"Pw\":\"$pass\"}")"
  token="$(echo "$auth" | jq -r '.AccessToken // empty')"
  uid="$(echo "$auth" | jq -r '.User.Id // empty')"
  [ -n "$token" ] && [ -n "$uid" ] || { echo "the stand-in player could not sign in: $auth"; exit 1; }
  echo "stand-in player signed in (user $uid)"

  jellyfin_library TV tvshows Episode
}

# jellyfin_library FOLDER LIBRARY-TYPE ITEM-TYPE: adds /media/FOLDER as a library, waits for its one video or song (item)
# until the server has read the file (it knows the length; a song's tags come with it), and starts playing it
jellyfin_library() {
  call POST "/Library/VirtualFolders?name=$1&collectionType=$2&paths=%2Fmedia%2F$1&refreshLibrary=true" \
    "{\"LibraryOptions\":{\"PathInfos\":[{\"Path\":\"/media/$1\"}]}}" "$token" > /dev/null || { echo "adding the library failed"; exit 1; }
  echo "libraries: $(call GET /Library/VirtualFolders "" "$token" | jq -c '[.[] | {Name, Locations}]' || true)"
  item=""
  for i in $(seq 1 90); do
    # the video or song itself (not the folders above it); Emby does not answer IncludeItemTypes=Episode here
    items="$(call GET "/Users/$uid/Items?Recursive=true&Fields=MediaType" "" "$token" || true)"
    item="$(echo "$items" | jq -r --arg t "$3" '[.Items[] | select(.Type == $t and .RunTimeTicks > 0)][0].Id // empty' 2> /dev/null || true)"
    [ -n "$item" ] && break
    if [ "$i" = 5 ] || [ "$i" = 45 ]; then
      # Emby only checks the folders when a library is added; its "Scan media library" task adds the videos
      scan="$(call GET /ScheduledTasks "" "$token" | jq -r '.[] | select(.Key == "RefreshLibrary") | .Id' | head -n 1 || true)"
      if [ -n "$scan" ]; then call POST "/ScheduledTasks/Running/$scan" "" "$token" > /dev/null || true; fi
    fi
    if [ "$i" = 90 ]; then
      echo "nothing was added from $1: $items"
      call GET "/Users/$uid/Items?Recursive=true" "" "$token" | jq -c '[.Items[] | {Name, Type, IsFolder, Id}]' || true
      ls -laR "$work/media"
      for p in $(call GET "/Users/$uid/Items?Recursive=true" "" "$token" | jq -r '.Items[] | select(.Type == "Season") | .Id'); do
        echo "season $p: $(call GET "/Users/$uid/Items?ParentId=$p" "" "$token" | head -c 800)"
      done
      docker logs "$container" 2>&1 | tail -n 20
      for l in "$work"/config/logs/*.txt; do echo "== $l"; grep -v -E "PRAGMA|SQLITE_DBCONFIG|Opening sqlite|journal_mode" "$l" | tail -n 120; done
      exit 1
    fi
    sleep 2
  done
  echo "from $1: $item"
  echo "$items" | head -c 600; echo

  # the stand-in player starts playing; jellyfin_report then reports its position
  call POST /Sessions/Playing "{\"ItemId\":\"$item\",\"MediaSourceId\":\"$item\",\"PlaySessionId\":\"ci-play-1\",\"PositionTicks\":0,\"IsPaused\":false,\"CanSeek\":true,\"PlayMethod\":\"DirectPlay\"}" "$token" || {
    echo "the server refused the start of playback"
    for l in "$work"/config/logs/*.txt; do grep -i -E -B2 -A12 "Sessions/Playing|Exception" "$l" | tail -n 60; done
    exit 1
  }
}

jellyfin_song() { jellyfin_library Music music Audio; }

# the stand-in player reports its position every 3 seconds, like a Jellyfin or Emby app
jellyfin_report() {
  t=0
  while :; do
    sleep 3; t=$((t + 30000000))
    call POST /Sessions/Playing/Progress "{\"ItemId\":\"$item\",\"MediaSourceId\":\"$item\",\"PlaySessionId\":\"ci-play-1\",\"PositionTicks\":$t,\"IsPaused\":false,\"EventName\":\"timeupdate\",\"CanSeek\":true,\"PlayMethod\":\"DirectPlay\"}" "$token" > /dev/null || true
  done
}

jellyfin_test() {
  sleep 4
  export MPRP_LIVE_JELLYFIN_ADDRESS="$S" MPRP_LIVE_JELLYFIN_USER="$user" MPRP_LIVE_JELLYFIN_PASSWORD="$pass"
  export MPRP_LIVE_JELLYFIN_PRODUCT="$product" MPRP_LIVE_TITLE="Example Show"
  live_test TestLiveJellyfin ./internal/jellyfin
  MPRP_LIVE_PLAYER="$product" live_test TestLivePlayer ./internal/engine
}

# ---- the same steps for every server
mkdir -p "$work/media/TV/$show/Season 01"
ci_video "$work/media/TV/$show/Season 01/$show - S01E02.mkv" 300
word="${show% Show}"
ci_song "$work/media/Music/$word Artist/$word Album/01 - Track.mp3" "$word"
"${api}_start"
"${api}_wait"
"${api}_prepare"
"${api}_report" &
feed=$!
"${api}_test"
# then a song, shown by what the server says about it
kill "$feed"
"${api}_song"
"${api}_report" &
feed=$!
MPRP_LIVE_PLAYER="$product" MPRP_LIVE_TITLE="$word Artist - $word Song" live_test TestLivePlayer ./internal/engine
