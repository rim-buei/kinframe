# Production checklist and recovery

Use the [deployment guide](terraform.md) first. Keep production closed to
family uploads until the following checks pass with disposable files.

## Before opening the library

- Verify the account, region, unique backend key, private versioned state
  bucket and lock file access. Check the plan for replacements. Never use
  force-unlock without confirming the writer has stopped.
- Enable DynamoDB coverage in AWS Backup in the deployment region. Check
  that the vault receives a completed recovery point for the correct table.
  The plan runs at 03:00 UTC daily and retains points for 35 days. PITR
  is also enabled. An alarm cannot prove that the first backup ran.
- Confirm the SNS email subscription and any billing confirmation emails.
  Publish a test message to the `operations_topic` output and verify delivery.
  Test a failed job and the alarm path in staging. Do not put private data,
  invitation URLs, OAuth codes or presigned URLs into notifications.
- Run the [acceptance checklist](serverless.md#acceptance-checklist) with
  two Google accounts, including sign-in from an invitation in a private
  window. Verify cross-space and revoked-member access is denied. Check
  that the web role cannot access recovery data and that the worker cannot
  read the login secret or delete backup versions. Test the real signed
  POST, CORS, EventBridge delivery and Glacier restore.
- Perform the recovery drill below. Record the recovery point, test results,
  elapsed recovery time and the operator. Repeat after schema changes.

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

The worker leases a revision for six minutes. The five-minute sweep
requeues up to 100 due jobs each time. A failed step is retried after at
least two minutes. Five consecutive failed or abandoned attempts end that
step. Successful pages and pending Glacier retrievals reset the counter.
SQS delivery failures have a separate five-receive limit. Never edit
`Rev`, usage counters or leases manually to force completion.

## Costs

The default USD 25 monthly budget covers the **whole AWS account**, including
unrelated workloads. Set `monthly_budget_usd` before applying. Notifications
trigger above 80% and 100% actual spend and 100% forecast. These are delayed
alerts, not spending limits. To receive daily anomaly emails for impact of
at least USD 5, provide an existing Cost Anomaly Detection monitor ARN via
`anomaly_monitor_arn`. Without it only budget thresholds are configured.

Allow for S3 copies, backup snapshots, requests, logs, billing features,
egress, and Glacier minimum duration and retrieval charges. Archiving the
primary original does **not** reduce the S3 Standard recovery copy. Space
usage excludes backups. ECR expires untagged images 14 days after push.
Release tags are immutable. Periodically compare tagged digests with both
deployed functions, other environments and rollback records. Remove only
confirmed unused releases. Never untag a live digest.

## Recovery drill

The worker saves the original, thumbnail and preview to a separate private,
versioned S3 bucket before marking the row ready. A permanent purge places
delete markers there. Noncurrent versions become eligible for removal after
45 days. This protects new imports only and does not backfill an existing
library. Both buckets and the vault share the account and region. Keep an
additional independent copy for account loss or a regional disaster.

1. Choose a known-good time before the incident. Pause uploads and background
   processing before any cutover. Restore DynamoDB using PITR or the backup
   vault to a **new isolated table**. Do not connect production queues or the
   public app to it. For a drill, take the snapshot after an upload completes
   and before purging the disposable photo.
2. From the repository root, use a dedicated read-only recovery identity
   with `dynamodb:GetItem` on the restored table, `s3:ListBucketVersions` on
   the recovery bucket and `s3:GetObjectVersion` for its media. Supply the
   album and media IDs from the restored row. Use a private local directory.

   ```sh
   python3 -m venv /tmp/kinframe-recovery
   . /tmp/kinframe-recovery/bin/activate
   python -m pip install boto3
   python scripts/recover_original.py --table "$RESTORED_TABLE" \
     --bucket "$RECOVERY_BUCKET" --album "$ALBUM_ID" --media "$MEDIA_ID" \
     ./verified-original
   ```

   The tool searches historical versions, checks size and SHA-256 and
   refuses to overwrite a file. A mismatch stops recovery. Compare the
   recovered bytes to the pre-upload test file. For one lost photo, reimport
   the verified file through the application after checking access.
3. For full recovery, reconcile every accounted row against its original
   and matching derivatives under `spaces/<space>/media/<media>/`. Restore
   to isolated storage, preserving keys and content types. Reconcile Glacier
   class and album status, pending tasks, trash deadlines, member revocations
   and totals. Do not replay stale deletions. Remove restored sessions and
   invitations before allowing sign-in.
4. Verify the DueWork index, TTL, PITR, backup plan, IAM, alarms and queue
   targets on the replacement resources. Review Terraform state and plan
   with the replacement identifiers before switching traffic. Keep the old
   resources and state until rollback is no longer needed. Full environment
   cutover is a manual operation, not part of the single-file tool.
