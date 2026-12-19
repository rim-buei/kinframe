#!/usr/bin/env bash
source "$(dirname "$0")/ecr_fixture.sh"

inventory() {
  local i
  for ((i=0; i<$1; i++)); do
    printf '2026-12-01T00:00:01.%06d+00:00\tsha256:%064d\n' "$i" "$i"
  done > "$TRACE.inventory"
}

reject() {
  if SCENARIO="$1" bash prune_images.sh >/dev/null 2>&1; then
    echo "Unexpected success: $1" >&2
    exit 1
  fi
  no_deletion
}

inventory 5
bash prune_images.sh
no_deletion
inventory 10
for scenario in missing updating denied; do reject "$scenario"; done
ACCOUNT=000000000000 reject wrong_account
printf 'unexpected\n' >> "$TRACE.inventory"
reject malformed
inventory 10
bash prune_images.sh
# Keep 5..9 by age, 1..3 by deployment and published versions.
[[ $(cat "$TRACE") == "$(printf 'sha256:%064d\n' 4 0)" ]]
: > "$TRACE"
inventory 110
bash prune_images.sh
[[ $(wc -l < "$TRACE") -eq 101 ]]
inventory 10
if SCENARIO=partial bash prune_images.sh 2>/dev/null; then exit 1; fi
echo "ECR retention tests passed"
