#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
account=123456789012
principal="arn:aws:iam::$account:role/Operator"

reject() {
  local output
  if output=$(bash render.sh "$@" 2>/dev/null) || [[ -n $output ]]; then
    printf 'Unexpected output or success: %s\n' "$*" >&2
    exit 1
  fi
}

for policy in bootstrap storage compute edge-operations optional-anomalies trust; do
  json=$(bash render.sh "$policy" --account "$account" --bucket kinframe-state-example --principal "$principal")
  for marker in ACCOUNT_ID STATE_BUCKET TRUSTED_PRINCIPAL_ARN API_ID; do
    [[ $json != *"$marker"* ]]
  done
  if [[ $policy == trust ]]; then
    [[ $json == *"$principal"* ]]
    continue
  fi
  [[ $json != *'"Principal"'* && $json != *secretsmanager:GetSecretValue* ]]
  [[ ! $json =~ \"[a-z0-9-]+:[A-Za-z]*\*\" ]]
  compact=${json//[[:space:]]/}
  case $policy in
    storage)
      lock='"s3:DeleteObject"],"Resource":"arn:aws:s3:::kinframe-state-example/kinframe/prod.tfstate.tflock"'
      [[ $compact == *"$lock"* && ${compact/"$lock"/} != *s3:DeleteObject* ]] ;;
    compute)
      for service in lambda backup; do
        part=${compact#*'"iam:PassRole"'}
        [[ $part != "$compact" ]]
        grant=${part%%\}\}\}*}
        [[ $grant != *'*'* && $grant == *'"iam:PassedToService":"'"$service".amazonaws.com* ]]
        compact=${part#*\}\}\}}
      done
      [[ $compact != *iam:PassRole* ]] ;;
    edge-operations)
      [[ $json == *'/apis/*/stages/$default'* && $json != *'**'* ]] ;;
  esac
done

edge=$(bash render.sh edge-operations --account="$account" --api-id abc123)
[[ $edge == *'/apis/abc123/routes'* && $edge != *'/apis/*'* ]]
reject compute --account '*'
reject storage --account "$account" --bucket 'a..b'
reject storage --account "$account" --bucket '*'
reject trust --principal "arn:aws:iam::$account:role/*"
reject edge-operations --account "$account" --api-id '*'
reject edge-operations --account "$account" --api-id ''
reject compute --account
reject ../trust
echo 'IAM rendering tests passed'
