# kinframe

Self-hosted family photo and video sharing with Google sign-in. Create a
Space, invite family members by link, and organize media into albums.

The default filesystem backend simulates archiving locally and needs no
cloud account. [Optional S3 storage](docs/s3.md) keeps thumbnails and
previews in Standard while the worker archives and retrieves originals.

## Quickstart (Docker Compose)

Use a **new, empty data volume** for this build. It will reject databases
from previous schemas. Keep your previous installation and backups intact.

```bash
[ -e .env ] || cp .env.example .env
# Set SESSION_SECRET in .env to the output of openssl rand -hex 32.
# Set DEV_FAKE_OIDC=1 for local login without Google.
# Or set GOOGLE_* client credentials.

docker compose up --build -d
curl -fsS http://localhost:8080/healthz
# Open http://localhost:8080/login
```

Services:

- caddy — reverse proxy on `127.0.0.1:8080`
- app — HTTP + login; initializes an empty database on first start
- worker — processes archive/restore jobs and reclaims jobs after five minutes without a lease renewal

## Guides

- [Deploy with HTTPS and Google sign-in](docs/deployment.md) · [Host under a path](docs/deployment.md#hosting-under-a-path)
- [Pin or update a release](docs/releases.md)
- [Manage albums, uploads and Trash](docs/library.md)
- [Back up and restore](docs/recovery.md) · [Check storage integrity](docs/maintenance.md)
- [Configure optional S3 and Glacier](docs/s3.md)
- [Develop and test locally](docs/development.md)

## License

License TBD.
