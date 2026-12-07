#!/usr/bin/env bash
# Runs a command up to TRIES times, PAUSE seconds apart, until it succeeds:   retry.sh TRIES PAUSE command args...
# For the downloads a CI job makes before it tests anything (packages, server images, tools), which fail now and then
# for a minute. Its own messages go to stderr. Give a command that can hang a time limit of its own (timeout 600 ...;
# macOS has no timeout command). macOS has bash 3.2: nothing newer than that in here.
tries="$1" pause="$2"; shift 2
try=1
while :; do
  "$@" && exit 0
  code=$?
  [ "$try" -lt "$tries" ] || { echo "failed $tries times (exit $code): $*" >&2; exit "$code"; }
  echo "failed (exit $code), try $try of $tries; again in ${pause}s: $*" >&2
  sleep "$pause"
  try=$((try + 1))
done
