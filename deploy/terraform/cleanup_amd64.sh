#!/usr/bin/env bash
# Run from the initialized Terraform directory. No changes without --delete.
set -euo pipefail
source "$(dirname "$0")/ecr_common.sh"
mode="DRY RUN"
case "$#:${1:-}" in
  0:) ;;
  1:--delete) mode=DELETE ;;
  1:--help) echo "Usage: bash cleanup_amd64.sh [--delete]"; exit 0 ;;
  *) die "Usage: bash cleanup_amd64.sh [--delete]" ;;
esac

RELEASE_IMAGE=$(terraform output -raw image)
check_release
echo "$repository $mode"
for fn in "$name-web" "$name-worker"; do
  details=$(aws_text lambda get-function --function-name "$fn" \
    --query '[Configuration.Architectures[0],Code.ResolvedImageUri,Configuration.State,Configuration.LastUpdateStatus]')
  IFS=$'\t' read -r arch uri state status <<< "$details"
  echo "$fn $arch $uri $state $status"
  [[ $arch == arm64 && $uri == "$RELEASE_IMAGE" && $status == Successful &&
    ( $state == Active || $state == Inactive ) ]] || die "Lambda does not match the ARM64 release"
done
refresh_live
config=$(mktemp -d)
trap 'rm -rf -- "$config"' EXIT
aws --region "$TARGET_REGION" ecr get-login-password |
  docker --config "$config" login --username AWS --password-stdin "${repository%%/*}"

images=$(aws_text ecr describe-images "${target[@]}" \
  --query "imageDetails[].[imageDigest,imageManifestMediaType,join(',',imageTags || \`[]\`)]")
count=0
while IFS=$'\t' read -r item media tags; do
  [[ -n $item ]] || continue
  check_digest "$item"
  case "$media" in
    application/vnd.docker.distribution.manifest.v2+json|application/vnd.oci.image.manifest.v1+json) ;;
    *) echo "keep index or artifact $item"; continue ;;
  esac
  arch=$(docker --config "$config" buildx imagetools inspect "$repository@$item" \
    --format '{{.Image.OS}}/{{.Image.Architecture}}')
  if [[ $arch == linux/amd64 && $live != *" $item "* && $tags =~ ^[0-9a-f]{64}(,[0-9a-f]{64})*$ ]]; then
    echo "candidate $arch $item $tags"
    candidates[count++]=$item
  else
    echo "keep $arch $item $tags"
  fi
done <<< "$images"
echo "Unused AMD64 releases: $count"
if [[ $mode == DELETE && $count -gt 0 ]]; then
  for item in "${candidates[@]}"; do
    refresh_live
    if [[ $live == *" $item "* ]]; then
      echo "Now in use, skipping $item"
    else
      delete_images "imageDigest=$item"
    fi
  done
fi
