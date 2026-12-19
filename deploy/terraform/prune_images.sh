#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C TZ=UTC

die() { echo "$*" >&2; exit 1; }
aws_text() { aws --region "$TARGET_REGION" --no-cli-pager --output text "$@"; }
check_digest() { [[ $1 =~ ^sha256:[0-9a-f]{64}$ ]] || die "Invalid digest: $1"; }

check_release() {
  local pattern caller
  pattern='^([0-9]{12})\.dkr\.ecr\.([a-z0-9-]+)\.amazonaws\.com/([a-z][a-z0-9-]+)@(sha256:[0-9a-f]{64})$'
  [[ $RELEASE_IMAGE =~ $pattern ]] || die "Unexpected Terraform image URI"
  account=${BASH_REMATCH[1]}
  TARGET_REGION=${BASH_REMATCH[2]}
  name=${BASH_REMATCH[3]}
  current=${BASH_REMATCH[4]}
  repository=${RELEASE_IMAGE%@*}
  target=(--registry-id "$account" --repository-name "$name")
  caller=$(aws_text sts get-caller-identity --query Account)
  [[ $caller == "$account" ]] || die "Wrong AWS account"
}

# Keep every published version as well as $LATEST. Use one line per
# function so AWS CLI auto-pagination works even for large inventories.
refresh_live() {
  local functions fn version package extra details uri status item web=no worker=no
  live=" $current "
  functions=$(aws_text lambda list-functions --function-version ALL \
    --query 'Functions[].[FunctionName,Version,PackageType]')
  while IFS=$'\t' read -r fn version package extra; do
    [[ $package == Zip ]] && continue
    [[ $package == Image && -n $fn && -z $extra && $version =~ ^(\$LATEST|[0-9]+)$ ]] ||
      die "Incomplete Lambda inventory"
    details=$(aws_text lambda get-function --function-name "$fn" --qualifier "$version" \
      --query '[Code.ResolvedImageUri,Configuration.LastUpdateStatus]')
    IFS=$'\t' read -r uri status extra <<< "$details"
    [[ $uri == *@* && -z $extra ]] || die "Missing resolved image for $fn"
    item=${uri##*@}
    check_digest "$item"
    live+="$item "
    if [[ $version == '$LATEST' ]]; then
      [[ $status == Successful ]] || die "Lambda update not settled: $fn"
      case "$fn" in
        "$name-web") web=yes ;;
        "$name-worker") worker=yes ;;
      esac
    fi
  done <<< "$functions"
  [[ $web == yes && $worker == yes ]] || die "Missing deployed Lambda functions"
}

delete_images() {
  local result
  result=$(aws_text ecr batch-delete-image "${target[@]}" --image-ids "$@" \
    --query '[length(failures),length(imageIds)]')
  [[ $result == "0"$'\t'"$#" ]] || die "Incomplete ECR deletion: $result"
  echo "Removed $# unused ECR image(s)"
}

check_release

# Sort the combined CLI pages, not each page separately. UTC ISO timestamps
# sort lexically after removing the zone suffix. Also accept epoch seconds.
images=$(aws_text ecr describe-images "${target[@]}" --filter tagStatus=TAGGED \
  --query 'imageDetails[].[imagePushedAt,imageDigest]')
seen=" "
format=
rows=$(while IFS=$'\t' read -r stamp item; do
  check_digest "$item"
  [[ $seen != *" $item "* ]] || die "Duplicate ECR digest"
  seen+="$item "
  if [[ $stamp =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]+)?(Z|[+]00:00)$ ]]; then
    kind=iso
    stamp=${stamp%Z}
    stamp=${stamp%+00:00}
  elif [[ $stamp =~ ^[0-9]{10}([.][0-9]+)?$ ]]; then
    kind=epoch
  else
    die "Invalid ECR timestamp: $stamp"
  fi
  [[ -z $format || $format == "$kind" ]] || die "Mixed ECR timestamps"
  format=$kind
  printf '%s\t%s\n' "$stamp" "$item"
done <<< "$images"
[[ $seen == *" $current "* ]] || die "Current release missing from ECR")
ordered=$(sort -r <<< "$rows")

# ECR accepts at most 100 digests per call. Refresh protected versions
# immediately before each batch, including any rollback to an older image.
prune_batch() {
  local item count=0
  local -a remove
  refresh_live
  for item in "$@"; do
    if [[ $live != *" $item "* ]]; then
      remove[count++]="imageDigest=$item"
    fi
  done
  if (( count )); then delete_images "${remove[@]}"; fi
}

rank=0
size=0
while IFS=$'\t' read -r stamp item; do
  rank=$((rank + 1))
  if (( rank <= 5 )) || [[ $item == "$current" ]]; then continue; fi
  batch[size++]=$item
  if (( size == 100 )); then
    prune_batch "${batch[@]}"
    batch=()
    size=0
  fi
done <<< "$ordered"
if (( size )); then prune_batch "${batch[@]}"; fi
