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
  that the web role cannot delete media and that the worker cannot
  read the login secret. Test the real signed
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

Allow for media storage, metadata snapshots, requests, logs, billing features,
egress, and Glacier minimum duration and retrieval charges.
ECR expires untagged images 14 days after push.
Release tags are immutable. Periodically compare tagged digests with both
deployed functions, other environments and rollback records. Remove only
confirmed unused releases. Never untag a live digest.

## Recovery drill

Only DynamoDB metadata and Terraform state have recovery protection.
Glacier changes the storage class of the original. It does not create a
second copy. Once media is purged, restoring metadata cannot recover it.

1. Upload a disposable photo, wait for processing and record the album ID,
   media ID, size and SHA-256. Keep the object in the library during the drill.
2. Restore DynamoDB to a **new isolated table** using PITR or a recovery
   point taken after the upload. Do not connect queues or the public app.
   Compare the restored row with the recorded values and confirm that the
   primary S3 original and derivatives still exist. Verify the checksum of
   the test original.
3. Before a real cutover, pause writes and workers. Reconcile restored rows
   against current S3 objects, storage classes and usage. Flag missing media.
   Review pending jobs, trash deadlines and access revocations. Remove
   restored sessions and invitations before allowing sign-in.
4. Verify the DueWork index, TTL, PITR, backup plan, IAM, alarms and queue
   targets on the replacement resources. Review Terraform state and plan
   with the replacement identifiers before switching traffic. Keep the old
   resources and state until rollback is no longer needed. Full environment
   cutover is a manual operation.
