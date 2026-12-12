#!/usr/bin/env bash
# Summarise which reva packages the acceptance jobs exercised, per config profile.
# Inputs: GOCOVERDIR holding one subdirectory per downloaded artifact (raw coverage + pkg_use.*.txt).
# Artifacts named api-coverage-p__<profile>__<job> belong to <profile>, all others to "default".
# Output dir: $1 (default reva-usage).
set -euo pipefail

cov="${GOCOVERDIR:?GOCOVERDIR must point at the downloaded coverage artifacts}"
out="${1:-reva-usage}"
mkdir -p "$out"

profile_of() {
  local name
  name="$(basename "$1")"
  if [[ "$name" =~ ^api-coverage-p__([a-z0-9-]+)__ ]]; then
    echo "${BASH_REMATCH[1]}"
  else
    echo default
  fi
}

declare -A dirs
for d in "$cov"/*/; do
  d="${d%/}"
  p="$(profile_of "$d")"
  dirs[$p]="${dirs[$p]:+${dirs[$p]},}$d"
done
mapfile -t profiles < <(printf '%s\n' "${!dirs[@]}" | sort | awk '$0 == "default" {print; next} {rest = rest $0 "\n"} END {printf "%s", rest}')

# package classes per profile: real-use (a non-init function ran), init-only, zero
for p in "${profiles[@]}"; do
  go tool covdata func -i="${dirs[$p]}" | grep 'owncloud/reva/v2/' > "$out/functions.$p.txt"
  awk -F'\t+' -v prof="$p" '
  {
    split($1, a, ":"); pkg = a[1]
    sub(/^github.com\/owncloud\/reva\/v2\//, "", pkg); sub(/\/[^\/]*$/, "", pkg)
    pct = $NF; sub(/%/, "", pct)
    n[pkg]++
    if (pct + 0 > 0) { if ($2 != "init") u[pkg]++; else i[pkg]++ }
  }
  END { for (pkg in n) print pkg "\t" prof "\t" ((u[pkg] > 0) ? "real-use" : ((i[pkg] > 0) ? "init-only" : "zero")) }' "$out/functions.$p.txt"
done > "$out/classes.tsv"

header="package,class"
for p in "${profiles[@]}"; do header="$header,$p"; done
{
  echo "$header"
  awk -F'\t' -v plist="${profiles[*]}" '
  BEGIN { np = split(plist, ps, " ") }
  { c[$1, $2] = $3; pk[$1] = 1 }
  END {
    for (pkg in pk) {
      best = "zero"; row = ""
      for (k = 1; k <= np; k++) {
        v = ((pkg, ps[k]) in c) ? c[pkg, ps[k]] : "absent"
        if (v == "real-use") best = "real-use"; else if (v == "init-only" && best == "zero") best = "init-only"
        row = row "," v
      }
      print pkg "," best row
    }
  }' "$out/classes.tsv" | sort
} > "$out/packages.csv"

{
  echo "package,profiles"
  awk -F'\t' '
  $3 == "real-use" { if ($2 == "default") d[$1] = 1; else o[$1] = o[$1] (o[$1] ? " " : "") $2 }
  END { for (pkg in o) if (!(pkg in d)) print pkg "," o[pkg] }' "$out/classes.tsv" | sort
} > "$out/profile-delta.csv"

# driver constructions per profile
for p in "${profiles[@]}"; do
  IFS=, read -r -a ds <<< "${dirs[$p]}"
  for d in "${ds[@]}"; do
    find "$d" -name 'pkg_use.*' -type f -exec cat {} + 2>/dev/null
  done | awk -v prof="$p" '$1 == "REVA_PKG_USE" && NF == 3 {c[$2] += $3} END {for (k in c) print k "\t" prof "\t" c[k]}'
done > "$out/pkguse.tsv"
{
  echo "driver${header#package,class}"
  awk -F'\t' -v plist="${profiles[*]}" '
  BEGIN { np = split(plist, ps, " ") }
  { c[$1, $2] = $3; dr[$1] = 1 }
  END { for (x in dr) { row = x; for (k = 1; k <= np; k++) row = row "," (((x, ps[k]) in c) ? c[x, ps[k]] : 0); print row } }' "$out/pkguse.tsv" | sort
} > "$out/pkguse.csv"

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
  echo "Profiles: ${profiles[*]}"
  echo
  echo "Packages by class, union of all profiles (linked into the oCIS binary):"
  echo '```'
  tail -n +2 "$out/packages.csv" | cut -d, -f2 | sort | uniq -c
  echo '```'
  echo "Packages real-use only outside the default profile:"
  echo '```'
  tail -n +2 "$out/profile-delta.csv"
  echo '```'
  echo "Drivers constructed per profile (pkguse.csv):"
  echo '```'
  cat "$out/pkguse.csv"
  echo '```'
}
