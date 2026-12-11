#!/usr/bin/env bash
set -euo pipefail

cd "$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"

fail=0

row() { printf "%-40s %10s %10s %s\n" "$1" "$2" "$3" "$4"; }

printf "%-40s %10s %10s\n" "Speed measure (p95)" "Actual" "Budget"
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
