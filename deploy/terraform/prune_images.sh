#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/ecr_common.sh"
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
