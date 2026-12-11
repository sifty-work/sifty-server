#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob
root=$(cd "${1:-$(dirname "$0")/..}" && pwd)
rules="${2:-$root/layers.txt}"
case "$rules" in /*) ;; *) rules="$PWD/$rules" ;; esac
cd "$root"
shown="${rules#"$root"/}"
module=$(go list -m)
modroot=$(go list -m -f '{{.Dir}}')
go list -f '{{.ImportPath}}|{{join .Imports " "}}|{{.Dir}}|{{join .GoFiles " "}}' ./... | awk -v module="$module" -v root="$modroot" -v rules="$rules" -v shown="$shown" '
function clean(s) { sub(/[ \t]+#.*$/, "", s); return s }
function argument(s, want,   i, c, depth, commas, q, n) {
  n = length(s)
  depth = 0
  commas = 0
  for (i = 1; i <= n; i++) {
    c = substr(s, i, 1)
    if (c == "\"" || c == "`") {
      q = c
      for (i++; i <= n && substr(s, i, 1) != q; i++) if (q == "\"" && substr(s, i, 1) == "\\") i++
      continue
    }
    if (c == "(" || c == "[" || c == "{") depth++
    else if (c == ")" || c == "]" || c == "}") { if (--depth < 0) return "" }
    else if (c == "," && depth == 0 && ++commas == want - 1) {
      s = substr(s, i + 1)
      sub(/^[ \t]+/, "", s)
      return s
    }
  }
  return ""
}
function writtenHere(h,   id, next1) {
  if (!match(h, /^[A-Za-z_][A-Za-z0-9_]*/)) return 0
  id = substr(h, 1, RLENGTH)
  next1 = substr(h, RLENGTH + 1, 1)
  if (id == "func") return next1 == "(" || next1 == " "
  return next1 != "."
}
function tableUse(text,   s, tok, pre, kw) {
  if (carry != "") { text = carry " " text; carry = "" }
  if (match(text, /(^|[^A-Za-z0-9_])(FROM|JOIN|INTO|UPDATE|TABLE)[ \t]*$/)) {
    kw = substr(text, RSTART, RLENGTH)
    gsub(/[^A-Z]/, "", kw)
    carry = kw
  }
  s = text
  while (match(s, /(FROM|JOIN|INTO|UPDATE|TABLE)[ \t]+[A-Za-z_][A-Za-z0-9_]*/)) {
    tok = substr(s, RSTART, RLENGTH)
    pre = RSTART > 1 ? substr(s, RSTART - 1, 1) : " "
    s = substr(s, RSTART + RLENGTH)
    if (pre ~ /[A-Za-z0-9_]/) continue
    sub(/^[A-Za-z]+[ \t]+/, "", tok)
    touched[tok] = 1
  }
}
FILENAME == rules {
  if ($0 ~ /^[ \t]*(#|$)/) next
  line = clean($0)
  if (index(line, " -> ") > 0) {
    split(line, p, " -> ")
    if ($0 !~ /^never / && $0 !~ /# until: [^ ]/) {
      print shown ": exception without \"# until: <change>\": " $0
      bad = 1
    }
    if (p[1] ~ /^never /) never[substr(p[1], 7) SUBSEP p[2]] = 1
    else allow[p[1] SUBSEP p[2]] = 1
    next
  }
  head = line
  sub(/:.*$/, "", head)
  rest = line
  sub(/^[^:]*:/, "", rest)
  n = split(head, h, " ")
  kind = h[1]
  owner = h[2]
  m = split(rest, a, " ")
  if (kind == "count") { limit[owner] = a[1] + 0; next }
  if (kind == "table") {
    if (m == 0) { print "table " owner ": has no owner (A-TABLES)"; bad = 1; next }
    if (m > 1 || (owner in tableOwner)) { print "table " owner ": has two owners (A-TABLES)"; bad = 1 }
    tableOwner[owner] = a[1]
    next
  }
  for (i = 1; i <= m; i++) {
    if (kind == "worker") { worker[a[i]] = 1; continue }
    if (kind == "sql") { sqlok[a[i]] = 1; continue }
    if (known[a[i]]) { print shown ": " a[i] " is listed twice"; bad = 1 }
    known[a[i]] = 1
    class[a[i]] = kind
    modof[a[i]] = owner
  }
  next
}
FILENAME ~ /\/internal\/db\/migrations\/[^\/]*\.sql$/ {
  text = $0
  sub(/--.*$/, "", text)
  up = toupper(text)
  if (match(up, /CREATE[ \t]+(VIRTUAL[ \t]+)?TABLE[ \t]+(IF[ \t]+NOT[ \t]+EXISTS[ \t]+)?[A-Z0-9_]+/)) {
    t = substr(text, RSTART, RLENGTH)
    sub(/^.*[ \t]/, "", t)
    migrated[t] = 1
  }
  if (match(up, /DROP[ \t]+TABLE[ \t]+(IF[ \t]+EXISTS[ \t]+)?[A-Z0-9_]+/)) {
    t = substr(text, RSTART, RLENGTH)
    sub(/^.*[ \t]/, "", t)
    delete migrated[t]
  }
  if (match(up, /ALTER[ \t]+TABLE[ \t]+[A-Z0-9_]+[ \t]+RENAME[ \t]+TO[ \t]+[A-Z0-9_]+/)) {
    t = substr(text, RSTART, RLENGTH)
    split(t, w, /[ \t]+/)
    delete migrated[w[3]]
    migrated[w[6]] = 1
  }
  next
}
{
  split($0, f, "|")
  pkg = f[1]
  sub("^" module "/?", "", pkg)
  if (pkg == "") pkg = "."
  seen++
  listed[pkg] = 1
  if (!(pkg in known)) {
    print pkg ": no entry in " shown
    bad = 1
    next
  }
  dir = substr(f[3], length(root) + 2)
  if (dir != "") dir = dir "/"
  nf = split(f[4], files, " ")
  store = 0
  for (i = 1; i <= nf; i++) if (files[i] ~ /^(repo|store)[^\/]*\.go$/) store = 1
  n = split(f[2], a, " ")
  for (i = 1; i <= n; i++) {
    imp = a[i]
    if (index(imp, module "/") == 1) imp = substr(imp, length(module) + 2)
    else if (imp != "database/sql") continue
    if ((pkg SUBSEP imp) in never) {
      print pkg " → " imp ": never allowed by " shown
      bad = 1
      continue
    }
    c = class[pkg]
    t = class[imp]
    why = ""
    if (imp == "database/sql") {
      if (!sqlok[pkg] && !store) why = "database/sql outside a store file or a package listed after sql"
    } else if (!(imp in known)) {
      why = imp " has no entry in " shown
    } else if (c == "outside" || c == "wiring" || t == "mechanism" && (c == "mechanism" || c == "module")) {
    } else if (c == "module" && t == "module" && modof[pkg] == modof[imp]) {
      if (worker[pkg] && worker[imp]) why = "a worker imports another worker"
    } else if (c == "mechanism") {
      why = "a mechanism imports a " t " (" modof[imp] ")"
    } else {
      why = "module " modof[pkg] " imports " (t == "module" ? "module " modof[imp] : t)
    }
    if (why == "") continue
    if ((pkg SUBSEP imp) in allow) used[pkg SUBSEP imp] = 1
    else {
      print pkg " → " imp ": " why
      bad = 1
    }
  }
  n = split(f[4], a, " ")
  delete touched
  for (i = 1; i <= n; i++) {
    path = dir a[i]
    hit = 0
    ln = 0
    carry = ""
    wacc = ""
    while ((getline text < (root "/" path)) > 0) {
      ln++
      if (!sqlok[pkg] && text ~ /\.(QueryContext|ExecContext|QueryRowContext|BeginTx|Exec|Query|QueryRow)\(([^)]|$)/) hit = 1
      if (pkg != "internal/db") tableUse(text)
      if (pkg == "cmd/sifty") {
        if (wacc == "" && match(text, /(server\.Handle(Admin|Raw)?|mux\.Handle(Func)?)\(/)) {
          widx = substr(text, RSTART, 6) == "server" ? 4 : 2
          wacc = substr(text, RSTART + RLENGTH)
          wat = path ":" ln
          wtries = 0
        } else if (wacc != "") wacc = wacc " " text
        if (wacc != "") {
          harg = argument(wacc, widx)
          if (harg != "" || ++wtries > 4) {
            if (harg != "" && writtenHere(harg)) occurrences[++routes] = wat
            wacc = ""
          }
        }
      }
    }
    close(root "/" path)
    if (!hit) continue
    if (a[i] ~ /^(repo|store)/) continue
    if ((path SUBSEP "sql") in allow) used[path SUBSEP "sql"] = 1
    else {
      print path ": SQL outside a store file"
      bad = 1
    }
  }
  for (t in touched) {
    if (!(t in tableOwner)) continue
    o = tableOwner[t]
    if (index(o, "/") > 0 ? pkg == o : (class[pkg] == "module" && modof[pkg] == o)) continue
    if ((pkg SUBSEP "table " t) in allow) used[pkg SUBSEP "table " t] = 1
    else {
      print pkg ": SQL names table " t ", owned by " o " (A-TABLES)"
      bad = 1
    }
  }
}
END {
  if (seen == 0) { print "no packages listed" > "/dev/stderr"; exit 1 }
  for (pkg in known)
    if (!(pkg in listed)) {
      print pkg ": listed in " shown " but not a package; remove it"
      bad = 1
    }
  for (t in migrated)
    if (!(t in tableOwner)) {
      print "table " t ": no \"table " t ": <owner>\" line in " shown " (A-TABLES)"
      bad = 1
    }
  for (t in tableOwner)
    if (!(t in migrated)) {
      print "table " t ": listed in " shown " but no migration leaves it; remove it (A-TABLES)"
      bad = 1
    }
  for (k in allow) {
    split(k, p, SUBSEP)
    if (!(k in used)) {
      print p[1] " → " p[2] ": allowed by " shown " but not used; remove it"
      bad = 1
    }
  }
  if (routes > limit["wiring-routes"]) {
    print "A-WIRING: " routes " routes with a handler written in cmd/sifty, above the count " limit["wiring-routes"] + 0 " in " shown ":"
    for (i = 1; i <= routes; i++) print "  " occurrences[i] ": route handler written in cmd/sifty (A-WIRING)"
    bad = 1
  }
  exit bad
}
' "$rules" "$root"/internal/db/migrations/*.sql -
