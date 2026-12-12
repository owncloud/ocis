#!/usr/bin/env bash
# Summarise which reva packages the acceptance suites exercised.
# Inputs: GOCOVERDIR (raw coverage + pkg_use.*.txt dumps). Output dir: $1 (default reva-usage).
set -euo pipefail

cov="${GOCOVERDIR:?GOCOVERDIR must point at the merged coverage data}"
out="${1:-reva-usage}"
mkdir -p "$out"

go tool covdata func -i="$cov" | grep 'owncloud/reva/v2/' > "$out/functions.txt"

awk -F'\t+' '
{
  split($1, a, ":"); p = a[1]
  sub(/^github.com\/owncloud\/reva\/v2\//, "", p); sub(/\/[^\/]*$/, "", p)
  pct = $NF; sub(/%/, "", pct)
  n[p]++
  if (pct + 0 > 0) { if ($2 != "init") u[p]++; else i[p]++ }
}
END {
  for (p in n) {
    c = (u[p] > 0) ? "real-use" : ((i[p] > 0) ? "init-only" : "zero")
    print p "," c "," n[p] "," u[p] + 0
  }
}' "$out/functions.txt" | sort > "$out/packages.body"
{ echo "package,class,funcs,non_init_covered"; cat "$out/packages.body"; } > "$out/packages.csv"
rm "$out/packages.body"

awk '$1 == "REVA_PKG_USE" && NF == 3 {c[$2] += $3} END {for (k in c) print k, c[k]}' "$cov"/pkg_use.*.txt | sort > "$out/pkguse.txt"

{
  echo "loader_file,package,class"
  grep -rn '_ "github.com/owncloud/reva/v2/' vendor/github.com/owncloud/reva/v2 --include=loader.go \
    | sed -E 's|^vendor/github.com/owncloud/reva/v2/([^:]+):[0-9]+:[[:space:]]*_ "github.com/owncloud/reva/v2/([^"]+)".*|\1 \2|' \
    | awk 'NR == FNR && FNR > 1 { split($0, f, ","); cls[f[1]] = f[2]; next } FNR >= 1 && NF == 2 { print $1 "," $2 "," (($2 in cls) ? cls[$2] : "not-in-coverage") }' "$out/packages.csv" - \
    | sort
} > "$out/loaders.csv"

{
  echo "## reva usage"
  echo
  echo "Packages by class (linked into the oCIS binary):"
  echo '```'
  tail -n +2 "$out/packages.csv" | cut -d, -f2 | sort | uniq -c
  echo '```'
  echo "Drivers constructed (pkguse):"
  echo '```'
  cat "$out/pkguse.txt"
  echo '```'
}
