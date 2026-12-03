#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cfg="$root/deploy.local"

. "$(dirname "${BASH_SOURCE[0]}")/switch.sh"

run() { ssh -n -o BatchMode=yes "$host" "$1"; }

load() {
  [ -f "$cfg" ] || die "deploy.local is missing; copy deploy.local.example to deploy.local and fill it in."
  host=$(setting host)
  dir=$(setting dir)
  site=$(setting staging_site)
  port=$(setting staging_port)
  stage=$dir/staging
  data=$stage/data
  url=http://127.0.0.1:$port
}

wipe() {
  case $data in
    ""|/|"$dir/data"|"$dir/data/") die "Staging refused: $data is not a staging folder." ;;
    */staging/data) ;;
    *) die "Staging refused: $data does not end in /staging/data." ;;
  esac
  run "real=\$(realpath '$data') && live=\$(realpath '$dir/data') && [ \"\$real\" != \"\$live\" ] && case \$real in */staging/data) ;; *) exit 1 ;; esac && sudo -u sifty find \"\$real\" -mindepth 1 -delete" || die "Staging stopped: $data was not emptied; it resolves to the live data or outside a staging folder."
}

missing_on_machine() {
  run "systemctl cat sifty-staging >/dev/null 2>&1" || echo "the unit sifty-staging is not installed (deploy/sifty-staging.service)"
  run "sudo -n -l /usr/bin/systemctl start sifty-staging >/dev/null 2>&1 && sudo -n -l /usr/bin/systemctl stop sifty-staging >/dev/null 2>&1" || echo "sudoers does not let this user start and stop sifty-staging (deploy/sudoers-sifty)"
  run "test -d '$stage' -a -w '$stage' && sudo -u sifty test -d '$data' -a -w '$data'" || echo "the folders $stage (writable by this user) and $data (writable by sifty) do not exist"
}

missing_outside() {
  local code
  python3 -I -c 'import socket, sys; socket.gethostbyname(sys.argv[1])' "$site" 2>/dev/null || { echo "DNS: $site does not resolve"; return; }
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "https://$site/api/version" || true)
  case $code in
    000) echo "HTTPS: $site answers no HTTPS with a valid certificate (certbot)" ;;
    401) ;;
    502|503|504) echo "nginx answers for $site, but the staging server does not" ;;
    *) echo "nginx: $site answers $code instead of asking for a password (deploy/nginx-staging.conf with basic auth)" ;;
  esac
}

report() {
  [ -n "$1" ] || return 0
  echo "Missing on $host, see deploy/owner-steps.md:" >&2
  printf '  - %s\n' "$1" >&2
}

staging() {
  local ref=${REF:-origin/main} ver out tree gaps
  load
  cd "$root"
  run true || die "Staging refused: $host did not accept the ssh connection; nothing was changed there."
  gaps=$(missing_on_machine)
  [ -z "$gaps" ] || { report "$gaps"; die "Staging refused: nothing was changed on $host."; }
  git fetch -q origin
  ver="$(git describe --tags --always "$ref")-staging"
  out=$(mktemp -d)
  tree="$out/tree"
  trap 'git -C "$root" worktree remove --force "$tree" >/dev/null 2>&1 || true; rm -rf "$out"' EXIT
  git worktree add -q --detach "$tree" "$ref"
  make -C "$tree" build GOOS=linux GOARCH=amd64 CGO_ENABLED=0 VERSION="$ver" BINARY="$out/sifty" >/dev/null || die "Staging refused: the build of $ref failed."
  echo "Built $ver for linux/amd64."
  run "sudo systemctl stop sifty-staging"
  scp -q "$out/sifty" "$host:$stage/sifty" && run "chmod 755 '$stage/sifty'" || die "The copy to $host failed; the staging stand stays stopped."
  wipe
  run "cd / && sudo -u sifty '$dir/current/sifty' backup --data-dir '$dir/data' --out '$data/live.tar.gz' >/dev/null" || { wipe; die "The backup of the live data failed; the staging stand stays stopped and empty."; }
  run "cd / && sudo -u sifty tar -xzf '$data/live.tar.gz' -C '$data' && sudo -u sifty rm -f '$data/live.tar.gz'" || { wipe; die "Unpacking the backup failed; the staging stand stays stopped and empty."; }
  echo "Copied the live data into $data."
  run "cd / && sudo -u sifty '$stage/sifty' migrate --data-dir '$data'" || { wipe; die "Updating the staging copy of the data failed; the staging stand stays stopped and empty."; }
  run "sudo systemctl start sifty-staging"
  wait_for answers "\"version\":\"$ver\"" || { run "sudo systemctl stop sifty-staging"; die "$ver did not answer on port $port; the staging stand is stopped and its copy of the data removed. See journalctl -u sifty-staging on $host."; }
  echo "Staging $ver runs on $host:$port. It stops by itself after 24 hours, and stopping removes its copy of the data."
  gaps=$(missing_outside)
  if [ -n "$gaps" ]; then
    report "$gaps"
    echo "Meanwhile open it through ssh: ssh -L $port:127.0.0.1:$port $host, then http://127.0.0.1:$port"
  else
    echo "Open https://$site"
  fi
}

remove() {
  load
  run "sudo systemctl stop sifty-staging"
  wipe
  echo "Staging on $host is stopped and its copy of the data removed."
}

case "${1:-}" in
  stop) remove ;;
  *) staging ;;
esac
