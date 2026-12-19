#!/usr/bin/env bash
set -euo pipefail
: "${TARGET_REGION:?}" "${REPOSITORY:?}" "${TAG:?}"
registry=${REPOSITORY%%/*}
account=${registry%%.*}
repository_name=${REPOSITORY#*/}
aws_ecr() { aws --region "$TARGET_REGION" ecr "$@"; }
if [[ $(aws --region "$TARGET_REGION" sts get-caller-identity --query Account --output text) != "$account" ]]; then
  echo "The AWS CLI and Terraform provider must use the same account." >&2
  exit 1
fi
# Reuse the exact immutable image on rollback or retry.
if result=$(aws_ecr describe-images --repository-name "$repository_name" --image-ids "imageTag=$TAG" 2>&1); then
  exit 0
elif [[ "$result" != *ImageNotFoundException* ]]; then
  printf '%s\n' "$result" >&2
  exit 1
fi
image="$REPOSITORY:$TAG"
docker build --platform "${PLATFORM:?}" --provenance=false -f Dockerfile.lambda -t "$image" .
config=$(mktemp -d)
trap 'rm -rf -- "$config"' EXIT
aws_ecr get-login-password | docker --config "$config" login --username AWS --password-stdin "$registry"
docker --config "$config" push "$image"
