#!/usr/bin/env bash
# Installs Ubuntu packages on a CI runner:   apt-install.sh PACKAGE...
# Hosted runners have hung here for the whole step (a slow package mirror, or a dpkg trigger that rebuilds the man-page
# index for minutes), and one hang failed the weekly canary. So: no man-page index, a time limit on each try, three
# tries 20 seconds apart, and an interrupted install repaired before the next try. An install takes under a minute when
# the mirror is well and has taken six; the limit allows that. apt's progress goes to a log, whose last lines (and any
# apt or dpkg still running) are shown after each failed try, so a log says where it stuck.
set -uo pipefail
log="${RUNNER_TEMP:-/tmp}/apt-install.log"
: > "$log"
echo 'man-db man-db/auto-update boolean false' | sudo debconf-set-selections
sudo rm -f /var/lib/man-db/auto-update
opts=(-q -o Acquire::Retries=3 -o Acquire::http::Timeout=30 -o Acquire::https::Timeout=30 -o DPkg::Lock::Timeout=120)
for try in 1 2 3; do
  start=$SECONDS
  if sudo timeout 120 apt-get "${opts[@]}" update >> "$log" 2>&1 &&
    sudo env DEBIAN_FRONTEND=noninteractive timeout 420 apt-get "${opts[@]}" install -y --no-install-recommends "$@" >> "$log" 2>&1; then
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
