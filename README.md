# kinframe

A private family photo and video library with Google sign-in, invitation
links and album-level Glacier archiving. Keep thumbnails and previews
available while originals are in cold storage.

## AWS serverless

[Deployment and verification guide](docs/serverless.md) · [SAM template](template.yaml)

The new runtime uses CloudFront, API Gateway, Go Lambda, DynamoDB, S3,
EventBridge and SQS. Start with a fresh stack and disposable photos.
Real AWS deployment and recovery testing are still pending.

```sh
sam validate --lint
sam build
```

Follow the guide to configure Google and Secrets Manager before deploying.

## Existing installations

The [legacy VPS and Compose guide](docs/legacy.md) applies to the previous
runtime. Keep existing volumes, buckets and backups intact. The serverless
runtime uses a separate data model and has no automatic importer.
