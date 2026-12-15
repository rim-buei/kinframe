# Architecture and operations

[Deploy with Terraform](terraform.md)

## Architecture

- CloudFront forwards requests to an HTTP API with caching disabled. The
  Go web Lambda serves HTML and JavaScript, handles Google sign-in and
  checks membership before issuing short-lived S3 URLs.
- DynamoDB stores the administrator, sessions, single-use invitations,
  memberships, albums, media and job state. One table uses on-demand
  capacity, point-in-time recovery and TTL. The application also checks
  expiry at read time.
- Browsers POST directly to private S3 staging keys. Each signed form is
  valid for 15 minutes and fixes the key and file length (maximum 100 MiB).
  S3 sends creation events through EventBridge to SQS. Only the incoming
  prefix matches. A worker Lambda decodes the uploaded file in temporary
  storage, records SHA-256, and stores originals, thumbnails and previews.
- SQS drives archive, restore, deletion and ZIP jobs. A five-minute
  EventBridge schedule queries the sparse DueWork index for missed and
  interrupted tasks. Revision-checked leases guard against duplicate
  delivery. Retrieval waits are rescheduled without a running Lambda.
- Both functions use execution roles.

## Login secret

Create a Google OAuth web client. In AWS Secrets Manager in the same
region, create a secret named `kinframe/login` with these JSON fields.
Use the real Google credentials and a fresh random session secret
(for example, the output of `openssl rand -hex 32`). Never commit the
values. Only the web function reads the secret.

```json
{
  "client_id": "REPLACE_WITH_GOOGLE_CLIENT_ID",
  "client_secret": "REPLACE_WITH_GOOGLE_CLIENT_SECRET",
  "session_secret": "REPLACE_WITH_RANDOM_SECRET"
}
```

## First login

Sign in as the configured administrator. The first qualifying login
binds the instance administrator to that Google subject. Changing the
email parameter later does not reassign an existing administrator.
Create a space and album. Use a single-use invitation for another Google
account. Invitations expire after seven days. Only space owners can
change or remove members. An instance administrator has no automatic
access to another user's space.

## Acceptance checklist

- Upload a disposable JPEG and short video. Refresh after processing.
  Confirm thumbnail display, preview, original bytes and playback. Verify
  repeated events do not increase the space totals. Totals include trash
  until object deletion succeeds and exclude staging, exports and failed
  imports. They are logical byte counts, not an AWS bill.
- Test a viewer and editor. Confirm only owners and admins can archive,
  restore and permanently purge. Remove a member and verify their next
  request is denied. Already signed reads can last up to ten minutes.
- Select up to 48 items on one page. Move to another hot album in the
  same space, or create a ZIP of up to 300 MiB. Refresh the export page.
  The export record lasts one hour. Signed ZIP links last five minutes.
  Staging and export objects are subject to one-day lifecycle expiry.
- As owner, archive originals to S3 Glacier Flexible Retrieval. Check
  previews and thumbnails stay hot. Request a restore. The worker checks
  outstanding retrievals on later passes, then copies originals back to
  Standard. A failed transition keeps originals locked. Correct the cause
  and select Restore originals. Retrieval and early deletion may cost money.
- Move a photo and album to trash and recover them. Trash expires after
  30 days. Album purge requires the exact title. Object cleanup runs in
  the background. Independently trashed media keep their own expiry dates.

## Operations

Check CloudWatch logs for the Web and Worker functions, Lambda errors and
throttling, SQS age of oldest message and the DeadLetters queue. Set alarms
and a spending budget before importing media. Inspect failed jobs before
redriving. The scheduler retries unfinished work, including missed uploads.
Do not apply storage-class rules to the whole bucket.

## Scope and verification

This runtime has its own HTML routes and uses upload-order pagination.
Legacy clients, custom host/path routing, resumable multipart uploads,
automatic video transcoding, EXIF ordering, full space administration and
filesystem backup tooling are not included. The move picker shows
up to 48 destination candidates. Google, IAM, CloudFront, browser CORS,
real event delivery, long Glacier retrievals and disaster recovery need
validation on a staging stack.

For an isolated test with no AWS account, run from the repository root:

```sh
python3 -m venv /tmp/kinframe-cloud
. /tmp/kinframe-cloud/bin/activate
python -m pip install -r scripts/cloud-requirements.txt
python scripts/test_cloud.py
go test -race ./...
docker build -f Dockerfile.lambda -t kinframe:lambda-local .
```

The integration test uses a loopback Moto server, a fake Google exchange
and simulated event delivery. It exercises the Go handler, DynamoDB
transactions, S3 form submission, queue handling, archive, restore,
authorization, ZIP, moves, trash, recovery and usage accounting.
