#!/usr/bin/env bash
set -euo pipefail

cd "$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"

files() {
  git ls-files --cached --others --exclude-standard -- "$@"
}

count() {
  local n=0 f
  while IFS= read -r f; do
    [ -f "$f" ] || continue
    n=$((n + $(grep -cv '^[[:space:]]*$' "$f" || true)))
  done
  echo "$n"
}

fail=0
printf "%-40s %10s %10s\n" "Measure" "Actual" "Budget"
printf "%-40s %10s %10s\n" "-------" "------" "------"

backend() { files '*.go' | grep -v '_test\.go$' | grep -v -e '^internal/models/fake\.go$' -e '^internal/fetch/fetchtest/' -e '^internal/server/servertest/' -e '^cmd/uncomment/'; }
be=$(backend | count)
be_test=$(files '*_test.go' | count)

ext=$(files 'extension/*.js' | grep -v '\.test\.js$' | count)
ext_test=$(files 'extension/*.test.js' | count)

row() { printf "%-40s %10s %10s %s\n" "$1" "$2" "$3" "$4"; }
over() { if [ "$1" -gt "$2" ]; then echo "OVER"; fi; }

row "Backend code (lines)" "$be" "29469" "$(over "$be" 29469)"
row "Backend tests (lines)" "$be_test" "-" ""
row "Extension code (lines, JavaScript)" "$ext" "-" ""
row "Extension tests (lines, JavaScript)" "$ext_test" "-" ""
if [ "$be" -gt 29469 ]; then fail=1; fi

printf "\n%-40s %10s\n" "Backend by layers.txt (printed only)" "Actual"
assigned=0
while IFS=: read -r kind packages; do
  case "$kind" in
    mechanism | "module "* | wiring | outside)
      n=$(backend | awk -v p=" $packages " '{d=$0; sub("/[^/]*$", "", d); if (index(p, " " d " ")) print}' | count)
      assigned=$((assigned + n))
      printf "%-40s %10s\n" "  ${kind#module }" "$n"
      ;;
  esac
done < layers.txt
printf "%-40s %10s\n" "  not assigned" "$((be - assigned))"

printf "\n%-40s %10s %10s\n" "Speed measure (p95)" "Actual" "Budget"
printf "%-40s %10s %10s\n" "-------------------" "------" "------"
measure() { SIFTY_MEASURE=1 go test -v -run "$1" -count=1 ./internal/inbox/... 2>&1; }
measure_out=$(measure '^(TestListMeasure|TestVacancyViewMeasure)$')
millis() { echo "$1" | awk '/ms$/ {sub("ms","");print;next} /µs$/ {sub("µs","");print $0/1000;next} /s$/ {sub("s","");print $0*1000;next} {print 999999}'; }
over_ms() { awk -v a="$(millis "$1")" -v b="$2" 'BEGIN{exit !(a>b)}'; }
p95() {
  local v
  v=$(echo "$measure_out" | grep "$2" | awk '{print $NF}')
  if [ -z "$v" ]; then
    echo "  $1: the measure gave no output" >&2
    fail=1
    return
  fi
  if over_ms "$v" "$3"; then
    v=$(measure "^$4\$" | grep "$2" | awk '{print $NF}')
  fi
  if over_ms "${v:-x}" "$3"; then
    row "  $1" "$v" "${3}ms" "OVER twice, load $(sysctl -n vm.loadavg 2>/dev/null || cut -d' ' -f1-3 /proc/loadavg)"
    fail=1
  else
    row "  $1" "$v" "${3}ms" ""
  fi
}
p95 "list, no query" 'list p95 no-query:' 50 TestListMeasure
p95 "list, text query" 'list p95 text-query:' 50 TestListMeasure
p95 "list, Best fit with Fit filter" 'list p95 fit-filter:' 50 TestListMeasure
p95 "vacancy view" 'vacancy view p95:' 30 TestVacancyViewMeasure

if [ "$fail" -ne 0 ]; then
  echo "A budget is exceeded." >&2
  exit 1
fi
