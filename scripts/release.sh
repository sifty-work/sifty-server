#!/usr/bin/env bash
set -euo pipefail

cfg="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/release.local"
. "$(dirname "${BASH_SOURCE[0]}")/switch.sh"

load() {
  [ -f "$cfg" ] || die "release.local is missing; copy release.local.example to release.local and fill it in."
  rel=$(setting releases_dir)
  ext="$HOME/Library/Application Support/Sifty Extension"
  repo=$(setting repo_dir)
  git -C "$repo" rev-parse --git-dir >/dev/null 2>&1 || die "repo_dir $repo is not a git checkout."
  mkdir -p "$rel"
}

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

manifest() {
  python3 -I - "$@" <<'PY'
import json, sys
path, version = sys.argv[1:3]
with open(path) as f:
    m = json.load(f)
if sys.argv[3:]:
    m.pop("key", None)
m["version"] = version
with open(path, "w") as f:
    json.dump(m, f, indent=2)
    f.write("\n")
PY
}

package_store() {
  local ver=$1 out=$2 stage zip
  zip="$out/sifty-extension-$ver.zip"
  stage=$(mktemp -d) || return 1
  cp -R "$out/extension" "$stage/extension" || { rm -rf "$stage"; return 1; }
  manifest "$stage/extension/manifest.json" "$ver" nokey || { rm -rf "$stage"; return 1; }
  rm -f "$zip"
  (cd "$stage/extension" && zip -qrXD "$zip" .) || { rm -rf "$stage"; return 1; }
  rm -rf "$stage"
  rm -rf "$out/store"
  cp -R scripts/store "$out/store" || return 1
  cp extension/icons/icon-128.png "$out/store/icon-128.png" || return 1
  check_package "$zip" "$ver"
}

news() { git log --diff-filter=A --format= --name-only HEAD -- changes | awk 'NF && !s[$0]++' | while read -r f; do git show "HEAD:$f" 2>/dev/null && echo || true; done; }
features() { news | grep -c '^- New: ' || true; }

next_version() {
  local last a b c
  last=$(git tag --list 'v[0-9]*' | sort -V | tail -n 1)
  [ -n "$last" ] || { echo 0.1.0; return; }
  IFS=. read -r a b c <<<"${last#v}"
  if [ "$(features)" -gt 0 ]; then echo "$a.$((b+1)).0"; else echo "$a.$b.$((c+1))"; fi
}

release() {
  load
  cd "$repo"
  [ -z "$(git status --porcelain)" ] || die "Release refused: the checkout has changes that are not committed."
  [ "$(git rev-parse --abbrev-ref HEAD)" = main ] || die "Release refused: the checkout is not on the main branch."
  ! grep -q '^## Unreleased' CHANGELOG.md || die "Release refused: CHANGELOG.md has an Unreleased section; move its lines into files in changes/."
  ver=$(next_version)
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /dev/null ./cmd/sifty || die "Release refused: the build for the server machine failed."
  [ ! -e "$rel/$ver" ] || die "Release refused: $rel/$ver exists; to finish that release run: bash scripts/release.sh publish $ver"
  mkdir -p "$rel/$ver"
  cp -R extension "$rel/$ver/extension"
  find "$rel/$ver/extension" \( -name '*.test.js' -o -name '*.go' -o -name '.DS_Store' \) -delete
  manifest "$rel/$ver/extension/manifest.json" "$ver" && package_store "$ver" "$rel/$ver" || { rm -rf "$rel/$ver"; die "Release refused: the extension package for the store failed."; }
  ls -d "$rel"/[0-9]* | sort -rV | tail -n +6 | while read -r d; do [ "$d" -ef "$rel/current" ] || rm -rf "$d"; done
  finish "$ver"
}

finish() {
  publish "$1" || die "Release $1 is built, but publishing it failed; repeat with: bash scripts/release.sh publish $1"
  bash scripts/deploy.sh || die "Release $1 is published, but the deploy failed; repeat with: bash scripts/release.sh publish $1"
  mkdir -p "$ext" && rsync -a --delete "$rel/$1/extension/" "$ext/" || die "Release $1 is deployed, but $ext was not refreshed; copy $rel/$1/extension into it."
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
    publish) load; cd "$repo"; finish "${2:?usage: release.sh publish <version>}" ;;
    *) release ;;
  esac
fi
