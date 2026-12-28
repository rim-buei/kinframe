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

## Storage costs

**What happens when your library grows from 200 to 250 GB?** Google One and
iCloud+ both jump from $2.99 to $9.99 a month. With Kinframe, the extra 50 GB
adds about **$0.26 with Glacier Instant Retrieval** or **$0.11 with Deep Archive**.

![Monthly US prices by library size. At 250 GB, Instant Retrieval costs $1.29 and Deep Archive $0.54, compared with $9.99 for either subscription.](docs/images/storage-costs.svg)

The charts compare **S3 storage only** in Northern Virginia with the smallest
listed US plan that fits your originals. Orange dashes over purple mean the
plans cost the same. Both S3 estimates archive all originals and keep an
extra 5% in S3 Standard for previews. Instant Retrieval allows immediate
access. Deep Archive requires a restore. Requests, retrievals, transfers
and other AWS services cost extra.

<details>
<summary>Monthly prices from 50 GB to 12 TB (USD)</summary>

| Originals | Instant Retrieval | Deep Archive | Google One | iCloud+ |
| --- | ---: | ---: | ---: | ---: |
| 50 GB | $0.26 | $0.11 | $1.99 | $0.99 |
| 100 GB | $0.52 | $0.21 | $1.99 | $2.99 |
| 200 GB | $1.03 | $0.43 | $2.99 | $2.99 |
| 250 GB | $1.29 | $0.54 | $9.99 | $9.99 |
| 500 GB | $2.58 | $1.07 | $9.99 | $9.99 |
| 1 TB | $5.15 | $2.14 | $9.99 | $9.99 |
| 2 TB | $10.30 | $4.28 | $9.99 | $9.99 |
| 3 TB | $15.45 | $6.42 | $19.99 | $29.99 |
| 5 TB | $25.75 | $10.70 | $19.99 | $29.99 |
| 6 TB | $30.90 | $12.84 | — | $29.99 |
| 12 TB | $61.80 | $25.68 | — | $59.99 |

Subscriptions include other services. The Google One comparison covers plans
up to 5 TB. A dash means the size falls outside that comparison.

</details>

[Calculation, Tokyo prices and all Glacier classes](docs/operations.md#storage-examples)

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
