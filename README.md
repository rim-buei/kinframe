# kinframe

[![CI](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml/badge.svg)](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml)
[![Latest tag](https://img.shields.io/github/v/tag/rim-buei/kinframe?sort=semver&label=version)](https://github.com/rim-buei/kinframe/tags)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[日本語](README.ja.md)

**Keep your favorite photo app. Give your family a shared archive.**
Keep using Google Photos or iCloud Photos for your personal library.
With kinframe, the photos and videos your family chooses to keep together
live in your own AWS account.

[Deploy with Terraform](docs/terraform.md) · [Storage costs](#storage-costs) · [Architecture](#architecture) · [User guide](docs/library.md)

![The Parkers’ albums on desktop and a week in the Alps on mobile](docs/images/hero.jpg)

## Why keep a separate family library?

After a trip, everyone can add their favorite shots to one album from a
browser. Once the uploads finish, changing phones, switching photo services
or deleting a shot from a personal library leaves the family’s copy intact.

You decide where the originals live. Choose an AWS region, keep recent
videos ready to play and move older albums to lower-cost S3 Glacier storage.
The whole family can still browse the previews.

kinframe uses Google for sign-in and stores originals in your own S3 bucket.
You choose what to upload. There’s no automatic sync with Google Photos or iCloud.

## One library for the family

- **Collect photos together.** Invite relatives with Google sign-in. Give each person permission to browse, upload or manage albums.
- **Share the highlights.** Send members a link to the whole trip or just a few favorites. Selection links expire after 14 days.
- **[Import a ZIP](docs/library.md#import-a-zip).** Add photos and videos from nested folders to one album. Your browser unpacks them locally.
- **Take originals with you.** Save a video through your phone’s share sheet or download a ZIP on desktop.
- **Choose English or Japanese.** Start with your browser’s language or save a preference across devices.

Everyone in a space can browse all its albums. A shared link can show a
**public cover thumbnail** before sign-in. [How sharing works](docs/library.md#share-a-link-or-send-files)

## Archive the originals, keep the gallery

[Auto-archive](docs/library.md#auto-archive) albums after 180 days without
media changes, or choose your own interval and Glacier class. Thumbnails and photo previews
stay online in every class. **Instant Retrieval** keeps videos playable
and originals downloadable for a retrieval fee. **Flexible Retrieval**
and **Deep Archive** show video stills until you restore the album.

![An archived camping album showing photo previews, a video still and the Settings button](docs/images/archive.jpg)

## Storage costs

Estimated monthly **S3 storage only** in Tokyo, by total size of originals.
The Standard row keeps all originals active. Each Glacier row archives 90%
of originals. All rows include an extra 5% in Standard for previews and thumbnails.

| Storage class | 100 GB | 500 GB | 1,000 GB |
| --- | ---: | ---: | ---: |
| S3 Standard | $2.63 | $13.13 | $26.25 |
| Glacier Instant Retrieval | $0.83 | $4.13 | $8.25 |
| **Glacier Flexible Retrieval** | **$0.78** | **$3.90** | **$7.80** |
| Glacier Deep Archive | $0.56 | $2.78 | $5.55 |

[Choose a class](docs/library.md#archive-restore-and-delete) when archiving.
Manual archiving defaults to **Flexible Retrieval**. Auto-archive is opt-in
and defaults to **Instant Retrieval**. Minimum storage periods are 90 days
for Instant and Flexible Retrieval and 180 days for Deep Archive.
[Calculation and AWS rates](docs/operations.md#storage-examples) exclude
retrievals, transfers, requests and other services.

## Architecture

Terraform deploys two Go functions on ARM64 Lambda. The web function
checks membership and signs short-lived S3 requests. Media travels directly
between the browser and S3. A worker generates previews and handles
archive and restore jobs.

```mermaid
flowchart LR
    Browser --> Edge["CloudFront + API Gateway"] --> Web["Web Lambda"]
    Browser <-->|Signed transfers| S3[("Private S3")]
    Web <--> DB[("DynamoDB")]
    Web --> Queue["SQS"]
    S3 -->|Upload via EventBridge| Queue
    Queue --> Worker["Worker Lambda"]
    Worker <--> S3
    Worker <--> DB
```

[Full architecture and job lifecycle](docs/serverless.md)

## Get started

1. [Prepare an AWS account](deploy/iam/README.md) and a [Google OAuth client](docs/serverless.md#login-secret).
2. [Deploy with Terraform](docs/terraform.md) using AWS CLI v2, Bash and Docker Buildx with ARM64 support.
3. [Test a private space](docs/operations.md#before-opening-the-library) with disposable files before inviting your family. The [per-file upload limit](docs/terraform.md#upload-limit) defaults to 100 MiB and can be raised to 4 GiB.

**Keep an independent backup of your originals.** AWS Backup protects
DynamoDB metadata. Archiving changes the storage class of your existing files.
The default $5 account-wide budget sends alerts and does not cap spending.

[Operations and recovery](docs/operations.md) · [Contributing](CONTRIBUTING.md) · [Screenshot credits](docs/images/README.md)

## License

kinframe’s code and documentation are available under the [MIT License](LICENSE).
Third-party dependencies and the [photos in the screenshots](docs/images/README.md)
remain subject to their own licenses.
