#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cfg="$root/deploy.local"
verb=Deploy

. "$(dirname "${BASH_SOURCE[0]}")/switch.sh"

run() { ssh -n -o BatchMode=yes "$host" "$1"; }

halt() { run "sudo systemctl stop sifty"; }

running() { false; }

launch() { run "sudo systemctl restart sifty"; }

config() { [ -f "$cfg" ] || die "deploy.local is missing; copy deploy.local.example to deploy.local and fill it in."; }

load() {
  config
  host=$(setting host)
  dir=$(setting dir)
  port=$(setting port)
  rel=$dir/releases
  data=$dir/data
  link=$dir/current
  url=http://127.0.0.1:$port
}

deploy() {
  local tag
  load
  cd "$root"
  [ -z "$(git status --porcelain)" ] || die "Deploy refused: the checkout has changes that are not committed."
  [ "$(git rev-parse --abbrev-ref HEAD)" = main ] || die "Deploy refused: the checkout is not on the main branch."
  tag=$(git describe --exact-match --tags --match 'v[0-9]*' HEAD 2>/dev/null || true)
  [ -n "$tag" ] || die "Deploy refused: HEAD is not at a release tag v<version>; run make release first."
  ver=${tag#v}
  run true || die "Deploy refused: $host did not accept the ssh connection (see the error above); nothing was changed there."
  if answers "\"version\":\"$ver\""; then
    echo "Version $ver already runs on $host; nothing to do."
    return 0
  fi
  run "test ! -e '$rel/$ver'" || die "Deploy refused: $rel/$ver exists on $host."
  out=$(mktemp -d)
  trap 'rm -rf "$out"' EXIT
  make build GOOS=linux GOARCH=amd64 CGO_ENABLED=0 VERSION="$ver" BINARY="$out/sifty" >/dev/null || die "Deploy refused: the build failed."
  echo "Built $ver for linux/amd64."
  run "mkdir -p '$rel/$ver'"
  if ! { scp -q "$out/sifty" "$host:$rel/$ver/sifty" && run "chmod +x '$rel/$ver/sifty'"; }; then
    run "rm -rf '$rel/$ver'"
    die "Deploy refused: the copy to $host failed."
  fi
  echo "Copied it to $host:$rel/$ver/sifty."
  switch
  echo "Builds kept on $host: $(run "ls '$rel'" | grep '^[0-9]' | tr '\n' ' ')"
}

render() {
  local text n v
  config
  [ -f "$1" ] || die "render: $1 is not a file."
  text=$(cat "$1")
  for n in $(grep -o '{{[a-z_]*}}' "$1" | sort -u | tr -d '{}'); do
    case $n in
      bare) v=$(setting site); v=${v#www.} ;;
      *) v=$(setting "$n") ;;
    esac
    text=${text//"{{$n}}"/$v}
  done
  printf '%s\n' "$text"
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  case "${1:-}" in
    render) render "${2:?usage: deploy.sh render <file>}" ;;
    *) deploy ;;
  esac
fi
