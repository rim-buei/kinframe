# Pinned releases

Use the [production settings](deployment.md#production-https) and the same
Compose project name and directory across upgrades. Run commands at the
repository root. The first release candidate requires empty storage.

## Build and verify

Check out the intended tag in a clean checkout. Keep the private `.env`
outside Git. Build from tracked files so local data never enters the context.

```sh
set -eu
git describe --exact-match --tags HEAD
export KINFRAME_RELEASE=$(git rev-parse HEAD)
export COMPOSE_FILE=docker-compose.yml:docker-compose.production.yml:docker-compose.release.yml
docker compose config --quiet
git archive HEAD | docker build --build-arg REVISION="$KINFRAME_RELEASE" -t "kinframe:$KINFRAME_RELEASE" -
docker run --rm --network none "kinframe:$KINFRAME_RELEASE" version
```

Verify the displayed version, revision and schema. Keep the exact image
with your release records using `docker image save`. Rebuilding later can
resolve different base images or packages. Keep the exports above for all
production commands. The release override pins app and worker only.

## Deploy or update

Before updating, stop writes and take a [verified backup](recovery.md)
using the previous release. For S3, follow the [bucket procedure](s3.md#backup-and-recovery).
Keep the previous image, configuration and snapshot together.

```sh
docker compose up -d --no-build --wait
docker compose ps
docker compose exec app /kinframe version
docker compose exec worker /kinframe version
```

Check HTTPS, Google sign-in, a small upload and original download. If the
release fails, stop all services. Use the previous checkout and image with
its matching snapshot in a fresh volume. Preserve the failed volume and
account for writes since the snapshot before switching traffic.

## Maintainer checklist

Update `cmd/kinframe/VERSION` before tagging. Run CI and the recovery drill.
Create an annotated tag with `git tag -a "v$(cat cmd/kinframe/VERSION)" -m "kinframe release"`.
Publish explicitly after review. CI does not publish images or tags.
