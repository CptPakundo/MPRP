#!/usr/bin/env bash
# Installs Ubuntu packages on a CI runner:   apt-install.sh PACKAGE...
# Hosted runners have hung here for the whole step (a slow package mirror, or a dpkg trigger that rebuilds the man-page
# index for minutes), and one hang failed the weekly canary. So: no man-page index, a time limit on each try, three
# tries 20 seconds apart, and an interrupted install repaired before the next try. The output goes to a log; its tail
# is shown only when every try failed.
set -uo pipefail
log="${RUNNER_TEMP:-/tmp}/apt-install.log"
: > "$log"
echo 'man-db man-db/auto-update boolean false' | sudo debconf-set-selections
sudo rm -f /var/lib/man-db/auto-update
opts=(-o Acquire::Retries=3 -o Acquire::http::Timeout=30 -o Acquire::https::Timeout=30 -o DPkg::Lock::Timeout=120)
for try in 1 2 3; do
  if sudo timeout 120 apt-get "${opts[@]}" update -qq >> "$log" 2>&1 &&
    sudo env DEBIAN_FRONTEND=noninteractive timeout 300 apt-get "${opts[@]}" install -y -qq --no-install-recommends "$@" >> "$log" 2>&1; then
    echo "installed $* (try $try)"
    exit 0
  fi
  echo "apt-get failed or took too long (try $try of 3)"
  sudo dpkg --configure -a >> "$log" 2>&1 || true
  [ "$try" = 3 ] || sleep 20
done
echo "--- the last lines of the apt log:"
tail -n 40 "$log"
exit 1
