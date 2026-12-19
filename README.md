# kinframe

kinframe is a private photo and video library for families, hosted in your
own AWS account. Archive an entire album to S3 Glacier Flexible Retrieval
and keep browsing thumbnails and previews. Restore the originals when you
need full-resolution downloads or video playback.

- Sign in with Google and invite family members to a space by link.
- Choose Japanese, English or Browser default in the account menu. The
  setting follows your account across devices. By default, kinframe uses
  the browser’s preferred supported language, falling back to English.
- Upload from a phone, choose album covers and share albums with members.
- Save originals individually, share a selection or download a ZIP.

[Use kinframe](docs/library.md) · [Deploy with Terraform](docs/terraform.md) · [Operate and recover](docs/operations.md)

## Architecture

```mermaid
flowchart TD
    Browser --> CloudFront --> API["API Gateway"] --> Web["Web Lambda"]
    Web <-->|Sign-in| Google["Google OIDC"]
    Web <-->|Sessions and library| DB[(DynamoDB)]
    Browser <-->|Signed uploads and downloads| S3[("Private S3 bucket")]
    Web -->|Album and media jobs| Queue["SQS"]
    DB -->|Daily metadata snapshots| Vault["AWS Backup"]
    S3 -->|New uploads| Events["EventBridge"] --> Queue
    Queue --> Worker["Worker Lambda"]
    Schedule["EventBridge schedule"] -->|Every 5 minutes| Worker
    Worker -->|Retry due jobs| Queue
    Worker <-->|Media processing and archiving| S3
    Worker <-->|Metadata and job state| DB
```

The web Lambda checks access and issues short-lived S3 URLs. Browsers
transfer originals directly to and from S3. A worker Lambda processes
uploads, creates previews and handles archive and restore jobs.

[Explore the architecture](docs/serverless.md) · [Run local checks](docs/serverless.md#local-checks)

## First deployment

Start with the [AWS account setup](deploy/iam/README.md), then follow the
[Terraform guide](docs/terraform.md). Test with disposable files before
[opening the library to your family](docs/operations.md#before-opening-the-library).

**Keep a separate copy of your originals.** The stack backs up DynamoDB
metadata. Archiving changes the storage class of your media and creates
no additional copy. The default USD 5 monthly budget sends account-wide
alerts. AWS charges can exceed that amount.
