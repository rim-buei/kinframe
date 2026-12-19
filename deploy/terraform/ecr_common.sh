# Shared by the two Bash entry points. Call directly under set -e, never
# inside a conditional that would suppress an AWS CLI failure.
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
