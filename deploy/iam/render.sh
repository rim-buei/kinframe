#!/usr/bin/env bash
# Render the default stack's IAM templates using only Bash builtins.
set -euo pipefail
export LC_ALL=C

usage() {
  printf '%s\n' \
    'Usage: render.sh POLICY [OPTIONS]' \
    '  trust              --principal IAM_USER_OR_ROLE_ARN' \
    '  bootstrap          --account ACCOUNT_ID' \
    '  storage            --account ACCOUNT_ID --bucket STATE_BUCKET' \
    '  compute            --account ACCOUNT_ID' \
    '  edge-operations    --account ACCOUNT_ID [--api-id API_ID]' \
    '  optional-anomalies --account ACCOUNT_ID'
}

fail() {
  printf 'render.sh: %s\n' "$1" >&2
  exit 2
}

account='' bucket='' principal='' api_id='' policy=''
while (( $# )); do
  case $1 in
    -h|--help) usage; exit 0 ;;
    --account|--bucket|--principal|--api-id|--account=*|--bucket=*|--principal=*|--api-id=*)
      option=${1%%=*}
      if [[ $1 == *=* ]]; then
        value=${1#*=}
      else
        shift
        value=${1-}
      fi
      [[ -n $value && $value != -* ]] || fail "Missing value for $option"
      case $option in
        --account) account=$value ;;
        --bucket) bucket=$value ;;
        --principal) principal=$value ;;
        --api-id) api_id=$value ;;
      esac ;;
    bootstrap|storage|compute|edge-operations|optional-anomalies|trust)
      [[ -z $policy ]] || fail 'Specify exactly one policy'
      policy=$1 ;;
    *) fail "Unknown argument: $1" ;;
  esac
  shift
done
[[ -n $policy ]] || { usage >&2; exit 2; }

# Restrict inputs to JSON-safe characters before literal substitution.
dir=${BASH_SOURCE[0]%/*}
[[ $dir != "${BASH_SOURCE[0]}" ]] || dir=.
json=$(<"$dir/$policy.json")
if [[ $policy == trust ]]; then
  [[ $principal =~ ^arn:aws:iam::[0-9]{12}:(role|user)/[a-zA-Z0-9+=,.@_/-]+$ ]] ||
    fail 'Supply a valid --principal'
  json=${json//TRUSTED_PRINCIPAL_ARN/$principal}
else
  [[ $account =~ ^[0-9]{12}$ ]] || fail 'Supply a valid --account'
  json=${json//ACCOUNT_ID/$account}
fi
case $policy in
  storage)
    [[ $bucket =~ ^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$ && $bucket != *..* ]] ||
      fail 'Supply a valid --bucket'
    json=${json//STATE_BUCKET/$bucket} ;;
  edge-operations)
    if [[ -z $api_id ]]; then
      json=${json//\*API_ID\*/*}
      api_id='*'
    else
      [[ $api_id =~ ^[a-z0-9]+$ ]] || fail 'Supply a valid --api-id'
    fi
    json=${json//API_ID/$api_id} ;;
esac
compact=${json//[[:space:]]/}
(( ${#compact} <= 6144 )) || fail 'Policy exceeds the managed policy size limit'
printf '%s\n' "$json"
