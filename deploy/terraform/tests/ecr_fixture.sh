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
  *get-login-password*) echo fake ;;
  *list-functions*)
    [[ $* == *"--function-version ALL"* ]]
    printf 'kinframe-web\t$LATEST\tImage\nkinframe-web\t7\tImage\nzip\t$LATEST\tZip\nother\t$LATEST\tImage\n'
    if [[ $SCENARIO != missing ]]; then printf 'kinframe-worker\t$LATEST\tImage\n'; fi
    if [[ $SCENARIO == rollback ]]; then
      if [[ -f $TRACE.checked ]]; then printf 'other\t9\tImage\n'; fi
      touch "$TRACE.checked"
    fi ;;
  *get-function*--qualifier*)
    status=Successful
    case "$*" in
      *"--qualifier 7 "*) number=2 ;;
      *"--qualifier 9 "*) number=4 ;;
      *"other "*) number=3 ;;
      *worker*) number=8 ;;
      *) number=1 ;;
    esac
    if [[ $SCENARIO == updating ]]; then status=InProgress; fi
    printf '%s@sha256:%064d\t%s\n' "$REPO" "$number" "$status"
    if [[ $SCENARIO == denied ]]; then exit 1; fi ;;
  *get-function*)
    arch=arm64
    if [[ $SCENARIO == incomplete ]]; then arch=x86_64; fi
    printf '%s\t%s\tActive\tSuccessful\n' "$arch" "$RELEASE_IMAGE" ;;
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
