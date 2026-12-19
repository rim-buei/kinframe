#!/usr/bin/env bash
# Exercise the real scripts with isolated CLI responses. Never access AWS.
set -euo pipefail
cd "$(dirname "$0")/.."
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
export PATH="$sandbox:$PATH" TRACE="$sandbox/deleted" SCENARIO=normal
export ACCOUNT=123456789012
export REPO="$ACCOUNT.dkr.ecr.ap-northeast-1.amazonaws.com/kinframe"
export RELEASE_IMAGE="$REPO@sha256:$(printf '%064d' 1)"
cat > "$sandbox/aws" <<'MOCK'
#!/usr/bin/env bash
set -eu
[[ $1 == --region && $2 == ap-northeast-1 ]]
case "$*" in
  *get-caller-identity*) echo "$ACCOUNT" ;;
  *list-functions*)
    [[ $* == *"--function-version ALL"* ]]
    printf 'kinframe-web\t$LATEST\tImage\nkinframe-web\t7\tImage\nzip\t$LATEST\tZip\nother\t$LATEST\tImage\n'
    if [[ $SCENARIO != missing ]]; then printf 'kinframe-worker\t$LATEST\tImage\n'; fi
    ;;
  *get-function*--qualifier*)
    status=Successful
    case "$*" in
      *"--qualifier 7 "*) number=2 ;;
      *"other "*) number=3 ;;
      *worker*) number=8 ;;
      *) number=1 ;;
    esac
    if [[ $SCENARIO == updating ]]; then status=InProgress; fi
    printf '%s@sha256:%064d\t%s\n' "$REPO" "$number" "$status"
    if [[ $SCENARIO == denied ]]; then exit 1; fi ;;
  *describe-images*)
    cat "$TRACE.inventory" ;;
  *batch-delete-image*)
    count=0
    for arg in "$@"; do
      if [[ $arg == imageDigest=* ]]; then
        echo "${arg#*=}" >> "$TRACE"
        count=$((count+1))
      fi
    done
    [[ $count -gt 0 && $count -le 100 ]]
    if [[ $SCENARIO == partial ]]; then printf '1\t0\n'; else printf '0\t%d\n' "$count"; fi ;;
  *) exit 99 ;;
esac
MOCK
chmod +x "$sandbox/aws"

no_deletion() { [[ ! -s $TRACE ]] || { echo "Unexpected deletion" >&2; exit 1; }; }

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
