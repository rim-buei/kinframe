# kinframe

A private family photo and video library with Google sign-in, invitation
links and album-level Glacier archiving. Keep thumbnails and previews
available while originals are in cold storage.

Select photos or videos and choose **Save / Share** to prepare originals
in batches of up to 10 files and 50 MB. Tap **Share** to open the device
share sheet or save files individually. Larger files open directly.
**Download ZIP** remains available for selections up to 300 MiB.

Use **Set as cover** in the gallery menu. Link previews are off by default.
An owner or admin can enable **Shared link preview** for that cover, then
use **Share** to generate a link. Anyone with the link can fetch the cover
thumbnail. The album still requires membership. Changing or removing the
cover disables previews. Messaging apps may retain cached copies.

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

The web Lambda checks permissions and signs S3 requests. Media travels
directly between the browser and S3. The worker archives only originals
to S3 Glacier Flexible Retrieval, so families can still browse previews.

## Deployment

**First deployment?** [Use your AWS administrator profile](deploy/iam/README.md).

[Deploy with Terraform](docs/terraform.md) · [Architecture and operations](docs/serverless.md)

Start with a fresh stack and disposable photos.
Real AWS deployment and recovery testing are still pending.

Follow the [setup guide](docs/terraform.md) to configure Google sign-in,
bootstrap the private Terraform state bucket and preview the deployment. Complete the [production checklist](docs/operations.md)
before importing originals.
