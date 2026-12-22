#!/usr/bin/env bash
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

changed=$(git diff --no-renames --name-only origin/main...HEAD &&
  git diff --no-renames --name-only HEAD &&
  git ls-files --others --exclude-standard)

go_packages() {
  local file dir
  while read -r file; do
    case "$file" in
      testdata/* | */testdata/*) ;;
      *.go)
        dir=$(dirname "$file")
        if compgen -G "$dir/*.go" >/dev/null; then echo "./$dir"; fi
        ;;
    esac
  done <<<"$changed" | sort -u
}

extension_files() {
  local file
  while read -r file; do
    case "$file" in
      extension/*) echo "$file" ;;
    esac
  done <<<"$changed"
}

case "${1:-}" in
  go) go_packages ;;
  extension) extension_files ;;
  *)
    echo "usage: changed-packages.sh go|extension" >&2
    exit 2
    ;;
esac
