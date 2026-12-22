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

untested_files() {
  local tested file dir
  tested=$(go_packages | while read -r dir; do
    if compgen -G "$dir/*_test.go" >/dev/null; then echo "$dir"; fi
  done)
  while read -r file; do
    case "$file" in
      '' | *.md | extension/*) continue ;;
    esac
    dir=$(dirname "$file")
    while [ "$dir" != . ] && { [[ "/$dir/" == */testdata/* ]] || ! compgen -G "$dir/*.go" >/dev/null; }; do
      dir=$(dirname "$dir")
    done
    if ! grep -qxF "./$dir" <<<"$tested"; then echo "$file"; fi
  done <<<"$changed" | sort -u | paste -sd ' ' -
}

case "${1:-}" in
  go) go_packages ;;
  extension) extension_files ;;
  untested) untested_files ;;
  *)
    echo "usage: changed-packages.sh go|extension|untested" >&2
    exit 2
    ;;
esac
