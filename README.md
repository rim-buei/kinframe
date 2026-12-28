# <img src="internal/library/favicon.svg" width="32" height="32" alt=""> Kinframe

[![CI](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml/badge.svg)](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml)
[![Latest tag](https://img.shields.io/github/v/tag/rim-buei/kinframe?sort=semver&label=version)](https://github.com/rim-buei/kinframe/tags)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[日本語](README.ja.md)

**One family album, across phones and generations.**

Kinframe is an open-source photo and video library you host in your own AWS account.
Everyone can add their favorite shots from a browser. When someone changes phones,
switches photo apps or clears their camera roll, the family copy stays in S3.

[Deploy with Terraform](docs/terraform.md) · [Features](#features) · [Storage costs](#storage-costs) · [User guide](docs/library.md)

![Searchable family albums in light mode on desktop and an Alpine trip in dark mode on mobile](docs/images/hero.jpg)

## Keep years of originals within budget

Keep this summer’s videos ready to play. Let Kinframe move older albums to
S3 Glacier Deep Archive automatically. **Photo previews and video stills stay
online**, so you can browse every year and restore the originals you want by album.

<details>
<summary>See a family album in Glacier Deep Archive</summary>

![Camping with Dad in dark mode, with four photos and a video preview available before restoration](docs/images/archive.jpg)

</details>

Pay for the storage you use. Kinframe has no library size cap or per-user fee.
With 90% of originals archived, **100 GB costs about $0.43/month in S3 storage**
in Northern Virginia.

## Storage costs

Monthly US prices in USD. Compare Kinframe’s estimated **S3 storage only**
with Google One (Google Photos) and iCloud+ (iCloud Photos) subscriptions,
which include other services.

| Size | Kinframe · 90% archived | Kinframe · 100% archived | Google One | iCloud+ |
| --- | ---: | ---: | ---: | ---: |
| 50 GB | $0.22 | $0.11 | — | $0.99 |
| 100 GB | $0.43 | $0.21 | $1.99 | — |
| 200 GB | $0.87 | $0.43 | $2.99 | $2.99 |
| 2 TB | $8.68 | $4.28 | $9.99 | $9.99 |
| 5 TB | $21.71 | $10.70 | $19.99 | — |
| 6 TB | $26.05 | $12.84 | — | $29.99 |
| 12 TB | $52.09 | $25.68 | — | $59.99 |

Both estimates include 5% extra storage for previews. Restore Deep Archive
originals before downloading or playing them. Other AWS charges, including
requests, restores and data transfer, are extra. A dash marks an unlisted tier. [Calculation, Tokyo prices and all Glacier classes](docs/operations.md#storage-examples)

US prices · [Google One](https://one.google.com/about/plans?gl=US&hl=en-US) · [Google One 200 GB](https://apps.apple.com/us/app/google-one/id1451784328) · [iCloud+](https://support.apple.com/en-us/108047) · [Amazon S3](https://aws.amazon.com/s3/pricing/)

## Features

| Feature | What you can do |
| --- | --- |
| Import | Upload photos, videos and ZIPs together, including HEIC and panoramas. |
| Browse | Search albums as you type, scroll by capture date and inspect camera details. |
| Organize | Choose covers, select a day or up to 200 items, move files and correct timestamps in bulk. |
| Share | Invite members with Google sign-in, assign roles and share revocable short links to albums or 14-day selections. |
| Save | Save originals on mobile or download a ZIP on desktop. Recover trashed items for 30 days. |
| Archive | Track storage by space and album. Choose Glacier Instant, Flexible or Deep Archive. |
| Personalize | Set English or Japanese and light, dark or system appearance per account. |

## Architecture

Two Go functions run on ARM64 Lambda. The browser transfers files directly
to S3. A background worker builds previews and manages archives.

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

[Architecture](docs/serverless.md) · [Operations and backups](docs/operations.md) · [Contributing](CONTRIBUTING.md)

## Get started

Set up an [AWS account](deploy/iam/README.md) and [Google OAuth client](docs/serverless.md#login-secret),
then [deploy with Terraform](docs/terraform.md). Create a space and invite your family.

[MIT License](LICENSE) · [Screenshot credits](docs/images/README.md)
