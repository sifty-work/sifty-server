#!/usr/bin/env bash

die() { echo "$*" >&2; exit 1; }

setting() {
  local v
  v=$(grep "^$1=" "$cfg" | cut -d= -f2- || true)
  [ -n "$v" ] || die "${cfg##*/} does not set $1; see ${cfg##*/}.example."
  printf '%s' "$v"
}

answers() { run "curl -fs --max-time 2 '$url/api/version' 2>/dev/null" | grep -qF "$1"; }

wait_for() {
  local i
  for i in $(seq 180); do
    "$@" && return 0
    sleep 1
  done
  return 1
}

wait_idle() {
  while run "curl -fs --max-time 5 '$url/api/version'" | grep -qF '"collecting":true'; do
    echo "A collection is in progress; waiting for it to finish."
    sleep 10
  done
}

stop() {
  local i
  halt || return 1
  for i in $(seq 60); do
    running || return 0
    sleep 1
  done
  return 1
}

start() {
  run "ln -sfn '$rel/$1' '$link'"
  launch
}

snapshot() {
  run "cd / && sudo -u sifty find '$data' -maxdepth 2 -path '$data/backups/sifty-*.db'" | sort
}

new_backup() { comm -13 <(printf '%s\n' "$before") <(snapshot) | tail -n 1; }

made_at() {
  local t=${1##*/sifty-}
  t=${t%%-v*}
  echo "${t:0:4}-${t:4:2}-${t:6:2} ${t:9:2}:${t:11:2}:${t:13:2} UTC"
}

restore() {
  run "sudo -u sifty rm -f '$data/sifty.db-wal' '$data/sifty.db-shm'" || die "restore: failed to remove wal/shm files"
  run "sudo -u sifty cp '$1' '$data/sifty.db'" || die "restore: failed to copy $1 to $data/sifty.db"
  echo "Restored the database copy $1, made at $(made_at "$1")."
}

revert() {
  local made why=${1:-the new build did not answer}
  stop || die "$verb $ver failed: $why, and the new build still holds the data folder. Nothing was restored and nothing was started: the database is untouched and the application is down."
  made=$(new_backup)
  [ -z "$made" ] || restore "$made"
  run "rm -rf '$rel/$ver'"
  if [ -z "$prev" ]; then
    run "rm -f '$link'"
    die "$verb $ver failed: $why, and no previous build is known; start the application by hand."
  fi
  start "$prev"
  wait_for answers "\"version\":\"$prev\"" || die "$verb $ver failed: $why, and the previous build $prev does not answer either."
  die "$verb $ver failed: $why; the previous build $prev runs again."
}

switch() {
  local made sha
  sha=$(shasum -a 256 api/openapi.yaml | awk '{print $1}')
  prev=$(run "readlink '$link' 2>/dev/null || true")
  prev=${prev##*/}
  wait_idle
  before=$(snapshot)
  stop || { run "rm -rf '$rel/$ver'"; die "$verb stopped: the running application did not exit."; }
  run "cd / && sudo -u sifty '$rel/$ver/sifty' migrate --data-dir '$data'" || revert "the new build could not update the database"
  start "$ver"
  wait_for answers "\"version\":\"$ver\",\"api\":\"$sha\"" || revert
  made=$(new_backup)
  [ -z "$made" ] || run "echo '$made' > '$rel/$ver/restore'"
  run "echo '$prev' > '$rel/$ver/from'"
  echo "$verb $ver is running."
  run "ls -d '$rel'/[0-9]* | sort -rV | tail -n +6 | while read -r d; do [ \"\${d##*/}\" = '$prev' ] || rm -rf \"\$d\"; done"
}
