#!/usr/bin/env bash
# Substitute local executables. Never contact a registry or AWS in this test.
set -euo pipefail
cd "$(dirname "$0")/.."
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
export PATH="$sandbox:$PATH" TRACE="$sandbox/trace"
export REPOSITORY=123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/kinframe
export PLATFORM=linux/arm64 TAG=test TARGET_REGION=ap-northeast-1
cat > "$sandbox/aws" <<'MOCK'
#!/usr/bin/env bash
case "$*" in
  *get-caller-identity*) echo "$ACCOUNT";;
  *describe-images*) echo "$STATUS" >&2; test "$STATUS" = existing;;
  *get-login-password*) echo dummy;;
  *) exit 99;;
esac
MOCK
cat > "$sandbox/docker" <<'MOCK'
#!/usr/bin/env bash
echo "$*" >>"$TRACE"
if [[ "$*" == *password-stdin* ]]; then read -r password; test "$password" = dummy; fi
MOCK
chmod +x "$sandbox"/{aws,docker}
export ACCOUNT=123456789012 STATUS=existing
bash publish.sh
if ACCOUNT=999999999999 bash publish.sh 2>/dev/null; then exit 1; fi
if STATUS=AccessDenied bash publish.sh 2>/dev/null; then exit 1; fi
test ! -e "$TRACE"
STATUS=ImageNotFoundException bash publish.sh
grep -q '^build --platform linux/arm64' "$TRACE"
grep -q ' login --username AWS --password-stdin' "$TRACE"
grep -q " push $REPOSITORY:$TAG" "$TRACE"
