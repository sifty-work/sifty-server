#!/usr/bin/env bash
set -euo pipefail

cfg="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/release.local"
verb=Release

. "$(dirname "${BASH_SOURCE[0]}")/switch.sh"

run() { bash -c "$1"; }

load() {
  [ -f "$cfg" ] || die "release.local is missing; copy release.local.example to release.local and fill it in."
  data=$(setting data_dir)
  rel=$(setting releases_dir)
  repo=$(setting repo_dir)
  [ -d "$data" ] || die "data_dir $data is not a folder."
  git -C "$repo" rev-parse --git-dir >/dev/null 2>&1 || die "repo_dir $repo is not a git checkout."
  port=$(sed -n 's/^port:[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$data/sifty.yaml" 2>/dev/null || true)
  url=http://127.0.0.1:${port:-7373}
  link=$rel/current
  mkdir -p "$rel"
}

holder() { lsof -t "$data/sifty.lock" 2>/dev/null || true; }

halt() {
  local pid
  pid=$(holder)
  [ -z "$pid" ] || kill "$pid"
}

running() { [ -n "$(holder)" ]; }

launch() { nohup "$link/sifty" serve --data-dir "$data" </dev/null >>"$rel/serve.log" 2>&1 & }

check_package() {
  local zip=$1 ver=$2 names
  names=$(unzip -Z1 "$zip") || { echo "Release refused: $zip cannot be read." >&2; return 1; }
  grep -qx 'manifest.json' <<<"$names" || { echo "Release refused: $zip holds no manifest.json at its root." >&2; return 1; }
  if grep -Eq '\.(test\.js|go)$' <<<"$names"; then
    echo "Release refused: $zip holds a test or Go file." >&2
    return 1
  fi
  unzip -p "$zip" manifest.json | python3 -I -c '
import json, sys
m = json.load(sys.stdin)
if "key" in m:
    sys.exit("the manifest holds a key")
if m.get("version") != sys.argv[1]:
    sys.exit("the manifest version is " + str(m.get("version")))
' "$ver" || { echo "Release refused: the manifest in $zip is wrong." >&2; return 1; }
}

package_store() {
  local ver=$1 out=$2 stage zip
  zip="$out/sifty-extension-$ver.zip"
  stage=$(mktemp -d) || return 1
  cp -R "$out/extension" "$stage/extension" || { rm -rf "$stage"; return 1; }
  python3 -I - "$stage/extension/manifest.json" "$ver" <<'PY' || { rm -rf "$stage"; return 1; }
import json, sys
path, version = sys.argv[1:]
with open(path) as f:
    m = json.load(f)
m.pop("key", None)
m["version"] = version
with open(path, "w") as f:
    json.dump(m, f, indent=2)
    f.write("\n")
PY
  rm -f "$zip"
  (cd "$stage/extension" && zip -qrXD "$zip" .) || { rm -rf "$stage"; return 1; }
  rm -rf "$stage"
  rm -rf "$out/store"
  cp -R scripts/store "$out/store" || return 1
  cp extension/icons/icon-128.png "$out/store/icon-128.png" || return 1
  check_package "$zip" "$ver"
}

news() { git log --diff-filter=A --format= --name-only HEAD -- changes | awk 'NF && !s[$0]++' | while read -r f; do git show "HEAD:$f" 2>/dev/null && echo || true; done; }
entries() { news | grep -c '^- ' || true; }

next_version() {
  local last a b c
  last=$(git tag --list 'v[0-9]*' | sort -V | tail -n 1)
  [ -n "$last" ] || { echo 0.1.0; return; }
  IFS=. read -r a b c <<<"${last#v}"
  if [ "$(entries)" -gt 0 ]; then echo "$a.$((b+1)).0"; else echo "$a.$b.$((c+1))"; fi
}

release() {
  load
  cd "$repo"
  [ -z "$(git status --porcelain)" ] || die "Release refused: the checkout has changes that are not committed."
  [ "$(git rev-parse --abbrev-ref HEAD)" = main ] || die "Release refused: the checkout is not on the main branch."
  ! grep -q '^## Unreleased' CHANGELOG.md || die "Release refused: CHANGELOG.md has an Unreleased section; move its lines into files in changes/."
  ver=$(next_version)
  [ ! -e "$rel/$ver" ] || die "Release refused: $rel/$ver exists; to finish that release run: bash scripts/release.sh publish $ver"
  mkdir -p "$rel/$ver"
  make build VERSION="$ver" BINARY="$rel/$ver/sifty" || { rm -rf "$rel/$ver"; die "Release refused: the build failed."; }
  cp -R extension "$rel/$ver/extension"
  find "$rel/$ver/extension" \( -name '*.test.js' -o -name '*.go' -o -name '.DS_Store' \) -delete
  package_store "$ver" "$rel/$ver" || { rm -rf "$rel/$ver"; die "Release refused: the extension package for the store failed."; }
  switch
  bash "${BASH_SOURCE[0]}" publish "$ver" || die "Release $ver is running, but publishing it failed; repeat with: bash scripts/release.sh publish $ver"
}

publish() {
  if ! git grep -q -e "^## $1\$" HEAD -- CHANGELOG.md; then
    B="## $1"$'\n\n'"$(news | grep . || echo 'No notable changes')"$'\n' && export B
    git show HEAD:CHANGELOG.md | awk '!d && /^## /{print ENVIRON["B"]; d=1} {print}' > CHANGELOG.md
    git rm -rq --ignore-unmatch changes
    git add CHANGELOG.md && git commit -qm "chore(release): $1"
  fi
  git rev-parse -q --verify "refs/tags/v$1" >/dev/null || git tag "v$1"
  git push -q origin main "v$1"
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  case "${1:-}" in
    publish) load; cd "$repo"; publish "${2:?usage: release.sh publish <version>}" ;;
    *) release ;;
  esac
fi
