# Serverless architecture

[Deployment guide](terraform.md) · [Library guide](library.md) · [Operations](operations.md)

## Architecture

Terraform deploys two ARM64 Lambda functions from one container image.
Each has its own execution role. Browsers transfer media directly to S3.
The web function authorizes requests and the worker processes queued jobs.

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
    Schedule["EventBridge schedule"] -->|Every 5 minutes| Sweep["Worker Lambda scheduled sweep"]
    Sweep -->|Read due jobs| DB
    Sweep -->|Dispatch due jobs| Queue
    Worker <-->|Media processing and archiving| S3
    Worker <-->|Metadata and job state| DB
```

| Component | Responsibility |
| --- | --- |
| CloudFront and API Gateway | Forward requests to the web function with CloudFront caching disabled. |
| Web Lambda | Serve HTML and assets, handle Google sign-in, authorize actions and sign S3 requests. |
| DynamoDB | Store sessions, invitations, memberships, space settings, albums, media and job state in one on-demand table. |
| S3 | Store staged uploads, originals, thumbnails, previews and ZIP exports in a private bucket. |
| EventBridge and SQS | Deliver upload events and queued jobs. A scheduled sweep finds overdue work. |
| Worker Lambda | Process uploads and execute moves to cold storage, restores, exports and permanent deletion. |

### Cross-space copies

The web function queries OriginalSize to estimate duplicates. Each batch
registers up to 48 pending imports in a single transaction that checks both
memberships, both albums and every source item. SQS delivers the jobs to the
worker. The DueWork sweep recovers missed notifications.

The worker rechecks access and duplicates, then uses S3 CopyObject for
the original and both JPEGs. It publishes with the same usage counter and
hash claim as uploads, checking source revisions, both memberships and the
destination album state atomically. The worker needs ConditionCheckItem on
the library table. Failed jobs use the upload cleanup path.

### From upload to gallery

1. The web function checks album access and issues a signed S3 POST
   for one staging key and an exact file size. The form expires after
   15 minutes. The web and worker functions enforce the same [per-file limit](terraform.md#upload-limit).
2. The browser uploads directly to S3. A creation event under `incoming/`
   travels through EventBridge and SQS to the worker.
3. The worker computes SHA-256 while downloading the staged object. It
   queries the OriginalSize index for matching hashes in the same space
   and checks the current media and album states before skipping a copy.
   For new files, it writes the original and JPEG derivatives. The final
   transaction updates media and usage together with a 24-hour claim
   on the hash. This prevents concurrent imports from both succeeding
   while the index catches up. Skipped uploads use the same cleanup
   procedure as failed imports, without adding to usage.
4. The browser checks the uploader’s pending items and reopens the
   album when previews are ready. The timeline queries the album’s media
   metadata in upload key order and retains the 48 newest matches by capture
   time plus one lookahead. Each page reads the entire album partition’s media
   records, so DynamoDB reads grow with album size. A timestamp and media ID
   form the pagination cursor.
   Album pages sort the space's album records before pagination.

### Reads and sharing

The web function checks membership and media state before signing a read.
Original downloads and playback require an active album or a completed
Instant Retrieval archive. The browser
fetches originals directly from S3. The bucket allows browser GET and POST
requests from the configured site origin.

Shared URLs use a random 16-character code under `/s/`. DynamoDB maps
the code to a link in the album partition. The web function checks the
album and link on each request. Before serving a public JPEG thumbnail,
it also checks the cover revision and media state. Signing in returns to
the short URL for a fresh access check. See [sharing](library.md#share-a-link-or-send-files).

| Resource | Lifetime |
| --- | --- |
| Single-use invitation | Seven days |
| Session | 30 days |
| Signed media read | Ten minutes |
| Full album link | Until revoked or the album is permanently deleted |
| Selection link | 14 days |
| ZIP export record | One hour |
| Signed ZIP download | Five minutes |
| Staging and export objects | Eligible for lifecycle expiry after one day |

The application checks expiry on reads because DynamoDB TTL cleanup is
asynchronous. Revoking membership blocks new requests. A previously
issued signed URL can still work until it expires.

### Auto-archive

One `auto-archive` row per configured space stores the default rule and
worker cursor. Album rows hold overrides and the last media change time.
The existing DueWork sweep queues a pass at least daily while rules are
enabled, or sooner for an upcoming deadline. Saving a changed rule restarts
the pass. With no enabled rules left, the row leaves the index.

Each step queries one page of albums in that space and at most eight
media pages to check for ready items and outstanding uploads. A continuation
resumes the media check only if the album revision still matches. A transaction
advances the cursor and schedules eligible albums using the same state as
manual archiving. The scheduled sweep dispatches these albums independently.
A concurrent policy or album edit invalidates the transaction,
leaving the last checkpoint due for retry.

### Archive and restore

An owner or admin chooses a Glacier class for each album. The archive
request records the S3 class in the album’s `ArchiveClass` attribute in
the same transaction that schedules the job. Missing values on older
archives and queued jobs mean Flexible Retrieval (`GLACIER`).

The worker changes the storage class of ready originals. Derivatives
stay in Standard. Instant Retrieval (`GLACIER_IR`) allows original reads
after the job completes. Flexible Retrieval and Deep Archive (`DEEP_ARCHIVE`)
require a Standard-tier retrieval before the worker can copy originals
back to Standard. The worker reschedules pending retrievals and clears
the class after the entire restore succeeds. A failed transition keeps
originals locked until recovery.

### Worker checkpoints

An SQS invocation never sends messages back to the queue. It processes up
to 32 steps locally and stops starting new steps with less than a minute
remaining. Trash and album deletion persist each file's cleanup task before
removing its objects inline. Deletion, archiving and restoration can save
a cursor partway through a page when time runs low.

The five-minute sweep queries the sparse `DueWork` index for continuations,
missed jobs and interrupted work. Revision checks and job leases protect against duplicate
delivery. See [Alerts and response](operations.md#alerts-and-response)
for retry limits and terminal failures.

## Login secret

Create a Google OAuth web client. In AWS Secrets Manager, create a secret
named `kinframe/login` in the deployment region using the default Secrets
Manager key. Replace all three placeholders. Generate at least 32 bytes
of random session key material, for example with `openssl rand -hex 32`.

```json
{
  "client_id": "REPLACE_WITH_GOOGLE_CLIENT_ID",
  "client_secret": "REPLACE_WITH_GOOGLE_CLIENT_SECRET",
  "session_secret": "REPLACE_WITH_RANDOM_SECRET"
}
```

Only the web function reads the value at cold start. Give Terraform the
secret name. Keep the JSON out of the repository, plans and logs.
Return to [First deployment](terraform.md#first-deployment).

## First login

The first verified Gmail or Google Workspace account matching
`admin_email` becomes the instance administrator. The binding uses the
Google account identifier. Changing `admin_email` later does not transfer
that role and can change the default alert mailbox.

Choose **New space**, enter a name and select **Create space**. Only the
instance administrator can create spaces. The creator owns the new space.
Membership controls access independently of the instance role.

## Acceptance checklist

Use a test space, a second Google account and disposable media. Run these
checks at the public URL that family members will use.

- [ ] Sign in, create a space and invite a viewer in a private window.
      Check that the invitation cannot be reused and that only the owner
      sees the space settings. Check that another space stays private.
- [ ] Promote a member to editor and upload a JPEG and a short video.
      Check automatic refresh, thumbnail display, playback and original
      downloads. Compare the original bytes and the owner's storage totals.
- [ ] Set a cover and open a new selection link while signed out. Verify
      that the thumbnail is public and the album requires sign-in. Revoke
      the selection and check that its preview URL stops working.
- [ ] Change the album order, open an album from a later page and use
      the space name to return. Check the sort order, page and scroll position.
      In a long album, set a cover beyond the first 48 items and verify that
      the same row comes back into view. Check that manual scrolling takes priority.
- [ ] Select a day spanning multiple 48-item pages. Check that it includes the entire day,
      that a failed load leaves the selection intact, and that selecting more than
      200 items is blocked. Verify that clearing a partial day preserves other dates.
- [ ] Test **Save image** and **Save video** from both the thumbnail menu and viewer on a phone.
      On desktop, check one direct download, a multi-item ZIP, and **Save individually** above 300 MiB.
      Cancel **Move to album** and verify the selection stays intact. Then move an item
      to a second active album. Recover an item and an album from trash.
      Remove the member and verify access is revoked.
- [ ] As owner or admin, archive a test album. Verify previews remain
      available. Originals should be readable only for Instant Retrieval.
      Check that uploads and moves stay blocked. Restore and check the
      downloaded original again. Retrieval and early deletion can incur
      charges.

## Local checks

From the repository root, use Go, FFmpeg, Node.js, Docker, Bash, curl 7.75+ and jq.
No live AWS account or Google client is required for these checks.

```sh
go test -race ./...
for file in internal/library/*.js; do node --check "$file" || exit 1; done
node --test scripts/test_zip.mjs
bash scripts/test_cloud.sh
docker build -f Dockerfile.lambda -t kinframe:lambda-local .
```

The integration test uses a temporary Moto container on loopback, a fake Google exchange
and simulated events. Validate IAM, browser CORS, event delivery, device
sharing, Glacier timing and disaster recovery on a deployed test stack.
See also [Terraform checks](terraform.md#local-checks).
