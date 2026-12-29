# Production checklist and recovery

[Deploy](terraform.md) · [Verify the application](serverless.md#acceptance-checklist) · [Recover metadata](#recovery-drill)

**Keep independent copies of family photos and videos.** The backup plan
protects DynamoDB metadata. Glacier changes where originals are stored.
Neither can recover a permanently deleted S3 object.

## Before opening the library

Use disposable files until you have verified these items.

- [ ] Confirm the AWS account, region, state bucket and backend key.
      Verify bucket versioning and lock file access. Investigate unexpected
      replacements. Only force-unlock after confirming the writer has stopped.
- [ ] Enable DynamoDB coverage in AWS Backup in the deployment region.
      Confirm the vault contains a completed recovery point for the correct
      table. The daily plan runs at 03:00 UTC and retains points for 35 days.
      DynamoDB point-in-time recovery (PITR) is also enabled.
- [ ] Confirm the SNS subscription and any billing confirmation emails.
      Send a test message and verify delivery. Test the alarm path with a
      failed job in staging.
- [ ] Run the [acceptance checklist](serverless.md#acceptance-checklist).
      Verify that the web role cannot delete media and the worker cannot
      read the login secret.
- [ ] Complete the [recovery drill](#recovery-drill). Record the recovery
      point, results, elapsed time and operator. Repeat after schema changes.

Run these checks from `deploy/terraform` with the deployment profile and
region active. The health endpoint checks the web route. Test a real
upload separately to verify storage and worker processing.

```sh
aws sts get-caller-identity
curl -sS -o /dev/null -w '%{http_code}\n' "$(terraform output -raw site)/healthz"
terraform output -raw operations_topic
echo
```

Expect HTTP 204. After verifying the destination topic, send a test
notification to its subscribers.

```sh
aws sns publish --topic-arn "$(terraform output -raw operations_topic)" \
  --message "kinframe operations delivery test"
```

Keep private data, invitation and preview links, OAuth codes and signed
URLs out of notifications and incident reports.

## Alerts and response

The operations mailbox defaults to `admin_email`. Set `alert_email` to
override it. CloudWatch evaluates five-minute periods. Check the regional
Lambda logs (30 days), the table and the queue before retrying.

| Signal | Response |
| --- | --- |
| Lambda error or throttle, API 5xx | Check the failing function, memory, IAM, concurrency, secret and deployment digest. Roll back a bad release. |
| Oldest queued message reaches 15 minutes | Compare worker duration and concurrency with arrival rate. Check SQS event mapping and permissions. |
| Visible dead-letter message | Inspect the key and current row. Fix the cause before redriving a small batch. Investigate malformed messages separately. |
| Worker logs `task_exhausted` | Find the item ID in the log. Verify state and storage before retrying via the UI. Redrive alone cannot restart terminal rows. |
| AWS Backup job fails, expires or aborts | Inspect the job and service role. Take an on-demand backup after correcting the cause and verify completion. |

Concurrent uploads update the same space counters and album. If DynamoDB
cancels a usage transaction solely due to contention, the worker retries
the write up to seven times with randomized backoff. These retries reuse
the processed media and count as one task attempt. Look for
`usage_commit_recovered` on success or `usage_commit_conflict` when all
retries fail. A failed revision check requires a fresh read.

The worker leases a revision for six minutes. The five-minute sweep
requeues up to 100 due jobs each time. A transient processing error schedules
another attempt after at least two minutes. If the final write fails, the
original lease remains in place and the entire step can run again after
it expires. Five consecutive failed or abandoned attempts end that
step. Successful pages and pending Glacier retrievals reset the counter.
SQS delivery failures have a separate five-receive limit. Never edit
`Rev`, usage counters or leases manually to force completion.

When a browser leaves before completing an upload, the first sweep after
16 minutes checks for the staged file. Confirmed absence clears the item
from the gallery without a failed entry or further polling. An invisible
`interrupted` row expires after 24 hours so a late S3 creation event can
still resume the upload if the album remains active. The worker can list
only the `incoming/` prefix to distinguish a missing object from denied
access. Storage errors still follow the normal retry policy.

Invalid media and exports with missing items or lost access fail immediately.
A terminal import failure queues immediate deletion of the staged copy,
original and derivatives. The failed entry remains visible to editors after
cleanup. If deletion exhausts its own retry budget, use **Trash → Retry
deletion**. Older failed entries still require **Remove failed item**.

To check an affected album, set `album` to the `A-...` value in its URL.
Run from `deploy/terraform` with the deployment credentials. This reads
the album's media rows without returning filenames.

```sh
table=$(terraform output -raw table)
aws dynamodb query --consistent-read --table-name "$table" \
  --key-condition-expression 'PK = :album AND begins_with(SK, :prefix)' \
  --expression-attribute-values "{\":album\":{\"S\":\"$album\"},\":prefix\":{\"S\":\"M-\"}}" \
  --query 'Items[].[SK.S,State.S,Attempts.N,Due.N]' --output text
```

Match the affected media IDs against the output. A completed upload is
`ready`. An `uploading` row may be waiting for its next attempt (`Due` is
Unix time in seconds). Check `failed` and `purge-failed` rows separately.

## Short sharing links

Deploy the updated Terraform roles along with the application. Web writes
use DynamoDB condition checks. The worker also needs permission to remove
failed staging objects and delete sharing records.

Short links use the existing table. A record under PK `short` maps each code
to an album and its link record. Both records are written together. Selection
lookups share the selection's TTL. Full album links use SK `H-album.…`
and have no TTL. Permanent album deletion drains both kinds of links and
their lookups in batches of 48. Treat short URLs as private in proxy logs.

The web app rejects old preview URLs and selection IDs immediately.
The scheduled worker scans up to 99 table rows per sweep and
deletes only legacy selection records (SK starting with `L-` under an album).
The transaction checkpoints progress at PK `migration`, SK
`retire-long-links`. Once `Done` is true the scan stops. The
migration code and worker Scan permission can be retired after checking
completion in all environments. New selections use DynamoDB TTL.

## Costs

The default USD 5 monthly budget covers the **whole AWS account**, including
unrelated workloads. Set `monthly_budget_usd` before applying. Notifications
trigger above 80% and 100% actual spend and 100% forecast. These are delayed
alerts, not spending limits. To receive daily anomaly emails for impact of
at least USD 5, provide an existing Cost Anomaly Detection monitor ARN via
`anomaly_monitor_arn`. Without it only budget thresholds are configured.

Allow for media storage, metadata snapshots, requests, logs, billing features,
egress, and Glacier minimum duration and retrieval charges.
ECR expires untagged images 14 days after push. Keep deployed images tagged.
After a release, Terraform runs `prune_images.sh` under the state lock.
It retains the five most recently pushed tagged digests, the target digest
and any older images referenced by regional Lambda functions in this account,
including published versions. Multiple tags on a digest count as one image.
Deleting a digest removes all its tags. Rollbacks beyond this window may
require a rebuild. Keep a separate copy for long-term rollback.

Use a dedicated repository. Do not share it across accounts or change Lambda
references outside Terraform during cleanup. Reference checks and deletion
are separate AWS calls. If inventory fails, resolve permissions and reapply.
The cleanup can also be rerun with `-replace=terraform_data.prune_images`
when planning.

The owner's **Storage usage** panel counts original and derivative bytes
including trash until deletion succeeds. It excludes staging objects,
exports and failed imports. Use AWS billing data to reconcile charges.
Keep lifecycle expiration scoped to `incoming/` and `exports/`.

### Storage examples

#### US East (N. Virginia)

The [README chart](../README.md#storage-costs) uses US monthly prices in USD
and 1 TB = 1,000 GB. Multiply the size of the originals in GB by the rate
below. Both chart lines include 5% extra in S3 Standard for previews and
thumbnails. The last row illustrates a mixed library with 10% of originals
still in Standard.

| Storage for originals | USD per GB of originals per month | Minimum archive duration |
| --- | ---: | ---: |
| 100% Glacier Instant Retrieval | 0.05 × 0.023 + 0.004 = 0.005150 | 90 days |
| 100% Glacier Deep Archive | 0.05 × 0.023 + 0.00099 = 0.002140 | 180 days |
| 90% Glacier Deep Archive | 0.15 × 0.023 + 0.90 × 0.00099 = 0.004341 | 180 days |

[Standard and Instant Retrieval rates](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonS3/current/us-east-1/index.json) ·
[Deep Archive rates](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonS3GlacierDeepArchive/current/us-east-1/index.json).
The exclusions below apply to both regions.

The steps show the lowest monthly fee among the listed plans with enough
capacity, assuming no other usage, discounts or annual billing. The price
changes **above** each limit. The two panels use different scales.

- [Google One](https://one.google.com/about/plans?gl=US&hl=en-US) includes
  15 GB free, 100 GB for $1.99, [200 GB for $2.99](https://apps.apple.com/us/app/google-one/id1451784328),
  2 TB for $9.99 and 5 TB for $19.99.
- [iCloud+](https://support.apple.com/en-us/108047) includes 5 GB free,
  50 GB for $0.99, 200 GB for $2.99, 2 TB for $9.99, 6 TB for $29.99
  and 12 TB for $59.99.

#### Tokyo

Tokyo rates in USD per GB-month from the AWS price lists for
[S3](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonS3/current/ap-northeast-1/index.json)
and [Glacier Deep Archive](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonS3GlacierDeepArchive/current/ap-northeast-1/index.json)
(December 2026). Check [S3 pricing](https://aws.amazon.com/s3/pricing/) for your region.

For 1,000 GB of originals, assume 50 GB of previews and thumbnails stay
in Standard. Each archive scenario keeps 100 GB of originals active.
Manual archiving defaults to Flexible Retrieval. Optional [auto-archive](library.md#auto-archive)
defaults to Instant Retrieval. Owners and admins can select a different
class when archiving each album.

| Storage class | Monthly calculation | Minimum duration |
| --- | ---: | ---: |
| S3 Standard | 1,050 × 0.025 = 26.25 | None |
| Glacier Instant Retrieval | 150 × 0.025 + 900 × 0.005 = 8.25 | 90 days |
| Glacier Flexible Retrieval | 150 × 0.025 + 900 × 0.0045 = 7.80 | 90 days |
| Glacier Deep Archive | 150 × 0.025 + 900 × 0.002 = 5.55 | 180 days |

These estimates assume stable storage for a full month and exclude
per-object archive metadata, temporary copies, requests, retrievals,
transfers, tax, other services and credits. Instant Retrieval bills at
least 128 KB per object. Moving or deleting archived files early can
incur charges for the remaining minimum storage period.

## Troubleshooting

| Symptom | First checks |
| --- | --- |
| Sign-in fails | Compare [the exact callback](terraform.md#google-reports-redirect_uri_mismatch) and Google client. Confirm the account is invited or eligible for first login. |
| Forms return 403 | Use the URL from `terraform output -raw site`. Verify membership, role and the browser Origin forwarded by the proxy. |
| Sign-in works but styles or uploads fail | Check the [public path](terraform.md#custom-url), proxy routing and S3 CORS origin. Inspect GET and POST separately. |
| Uploads stay pending | Check for an incoming object, the EventBridge rule, queue age and worker errors. Confirm the original transfer completed before retrying. |
| Originals remain unavailable | Check the album state and worker logs. Retrievals are asynchronous. For a failed transition, correct the cause and choose **Restore originals**. |

## Recovery drill

1. Upload a disposable photo. Wait for processing and record its album ID,
   media ID, byte size and SHA-256. Keep the object for the entire drill.
2. Choose a point after the upload. Restore DynamoDB with PITR or AWS
   Backup to a **new isolated table**. Leave the app and queues disconnected.
3. Verify the restored row against the recorded values. Confirm the S3
   original and derivatives still exist and the original's checksum matches.
4. Record the result and the time needed to recover. If the restored
   metadata points to missing objects, identify a separate source for
   those files before attempting a cutover.

### Before a real cutover

Pause writes and workers. Reconcile restored rows with current S3 objects,
storage classes, usage totals, pending jobs and trash deadlines. Restoring
older metadata may bring back revoked access. Review the administrator,
memberships and shared cover tokens. Invalidate restored sessions and
invitations before allowing sign-in.

Verify the `DueWork` and `OriginalSize` indexes, TTL, PITR, backup plan, IAM, alarms and queue
targets on the replacement resources. Review the Terraform plan against
the replacement identifiers. Keep the old resources and state available
until the new environment passes the acceptance checks and rollback is
no longer needed. Cutover is manual.
