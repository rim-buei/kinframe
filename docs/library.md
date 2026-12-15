# Using kinframe

## Try the album workflow

1. Choose **New space**, then **New album** in that space. To invite someone,
   open **Members** and create an invite. Copy the link when it appears or use
   **Share** on supported devices. Keep the link private.
2. Owners, admins and editors can open **Add media** and select multiple
   photos or videos in an active album. The form shows the per-file limit (100 MiB by default).
   A lower album limit takes precedence.
3. With JavaScript, review file sizes and local photo previews before
   uploading. On supported browsers, drop files onto the upload panel
   or choose more files to add to the list before starting or while
   paused. Use **Remove** to exclude a newly selected file
   from the selection. This leaves the original on your device.
   Uploads run one at a time. Follow the progress bar and
   file statuses, pause between files, resume, or retry failed files. Keep
   the page open to retain the queue. If the connection drops, use
   **Retry failed files** in the same queue. The server recognizes the
   retry even if it saved the original before the response was lost.
   Selecting a completed file again starts a separate upload.
   Select **Skip identical files** to compare SHA-256 hashes against active
   files in this album. API clients can use `?duplicates=skip` on POST or the
   final chunk PUT and receive HTTP 204 for a skipped duplicate.
4. Without JavaScript, submit the same selection in one form. The page
   reports the result and keeps successful uploads even if another file
   fails. API clients should send one multipart `file` per request to
   `POST /api/v1/albums/{id}/media`.
5. Open a photo to browse previews. Swipe or use the arrow keys to move
   between photos. **Home** and **End** jump to the first and last photos.
   Use **Download** to save the current original while the album is active.
6. As an owner or admin, open **Album storage** and select **Archive originals**. All members can
   follow job progress or refresh manually. Check that photo previews
   still open, then **Restore originals** to enable downloads and uploads.

Run the test suite without Google or AWS credentials with `go test ./...`.

## Photo viewer and HEIF

Swipe or use the arrow keys to move between photos, including across pages.
Pinch to zoom, drag to pan, or use the zoom button. **Info** shows available
dimensions, dates, camera, lens, focal length, aperture, exposure and ISO.
The app does not extract GPS coordinates. Downloaded originals can still
contain GPS data and other private metadata.

Native HEIC and HEIF imports require ImageMagick 7 with the HEIC delegate
(`magick -list format`). Docker includes the decoder. Kinframe uses the first
still image for JPEG previews and preserves the original bytes. Extra frames
and depth maps are not displayed. Metadata availability depends on the
decoder. Conversion has a 30-second timeout.

## Video playback and thumbnails

Select a video to play the original inline with native playback controls.
Use the viewer buttons to move between photos and videos across pages.
The filesystem backend supports byte ranges for seeking. Codec support depends
on the browser. If the browser cannot play the original, choose
**Play at 480p** to convert it on demand to H.264/AAC MP4, or download it.
The browser receives a temporary copy after conversion finishes. The server
limits conversion to 90 seconds, 64 MiB of output and one media processing
slot. Long videos may need to be downloaded. Original bytes are unchanged. A video-only album uses its newest video as its cover.

Uploads use FFmpeg to extract the first video frame as a thumbnail and still
preview. This requires temporary disk space for one original. Extraction has
a 20-second timeout and a 33,554,432-pixel decoder limit. A missing decoder,
invalid video or failure to extract a frame prevents that upload. MP4 and
WebM are covered by integration tests. Archived video thumbnails remain
visible while playback and original downloads require restoration.

## Manage an active album

Owners, admins and editors can change the title and description under
**Edit album**. Open the **•••** menu on a photo and choose **Set cover** to pin it. Choose **Use
automatic cover** on the pinned photo to switch back. Moving or deleting
the pinned photo also restores automatic selection.

Choose **Select**, then tap photos and videos to select items. With JavaScript,
**Select page** toggles only the visible page and the toolbar shows the
count. Single-page albums use **Select all**.
On small screens, select items and tap **Actions** to see the available
operations. Tap **Hide** to keep browsing with the selection intact.

- **Download ZIP** streams originals in gallery order to any album member,
  including viewers. Entries use a sequence number and the sanitized original
  filename, falling back to the media ID. Filenames are stored in SQLite and
  never used as storage keys. Unknown file types use the `.bin` extension.
- **Move** transfers the selection to another active album in the same
  Space. Editors, admins and owners can move items. The destination's
  file size and item count limits apply. Storage keys remain unchanged.
- **Move selected to trash** opens a confirmation step for editors, admins and
  owners. As with individual deletions, files are retained in storage.

Moves and deletions apply to the entire selection or leave it unchanged.
Restore archived albums before editing them or downloading originals.

## Browse large albums

The gallery shows 48 photos and videos per page. Use the links below
the grid or enter a page number and choose **Go**. Changing the sort
order starts at page 1. The viewer can cross page boundaries. Selections apply to
the current page. Complete any bulk operation before leaving the page.
After a move or deletion, an empty last page redirects to the last remaining
page. Archived galleries use the same navigation.

The media list API now returns a page by default. Clients that previously
expected all items in one response should request subsequent pages.

```http
GET /api/v1/albums/{id}/media?sort=newest&page=2&per_page=48
```

- `page` starts at 1. `per_page` defaults to 48 and accepts 1 through 100.
- Responses contain `media`, `page`, `per_page`, `total` and `total_pages`.
  Pages beyond the end have an empty array. An empty album has zero pages.
- Each response uses one database snapshot. Items can shift between requests
  when other members add, remove or move media.

## Photo dates and ordering

**Newest** and **Oldest** sort by capture time. The automatic cover is the
newest visible photo. **Recently uploaded** sorts by upload time instead.
The media list API accepts `?sort=newest` (default), `?sort=oldest` and
`?sort=uploaded`. The nullable `captured_at` field is separate from `created_at`.

New JPEG, PNG and WebP uploads use EXIF `DateTimeOriginal` when available.
The gallery displays the camera date and uses `OffsetTimeOriginal` to
compare instants. For missing or invalid offsets, the original camera time
stays unzoned. At upload, kinframe uses `TIMEZONE` to calculate a separate UTC
sort timestamp. Changing the setting does not reorder earlier uploads. Videos and
photos without a valid capture date use their upload date, labeled **Uploaded**.
Original files are unchanged.

### Photo dimensions and orientation

Before decoding, kinframe checks the image header for a maximum of 52,000,000
pixels and 16,384 pixels on either axis. The per-file byte limit still applies.
The app processes one photo decode at a time per media store and scales large
images in stages. These limits reduce peak memory usage but do not cap total
process memory. Allow space for temporary files and decoded pixels.

For new JPEG, PNG and WebP photos, thumbnails and previews follow all eight
EXIF Orientation values, including mirrored images. Missing or invalid
orientation defaults to the encoded order. Original downloads, checksums and
original dimensions remain unchanged.

## Upload timeouts and retries

The app allows 30 minutes per upload request. With JavaScript this applies
to each request, including each chunk. Without JavaScript it applies to
the whole form. A reverse proxy may impose a shorter timeout.

The browser sends supported files larger than 4 MiB in 4 MiB chunks.
**Pause** stops after the current chunk. **Resume** or **Retry failed files**
continues from the last acknowledged offset. On HTTPS or localhost with
Web Crypto and session storage, reselecting the same unfinished file in
the same tab after a reload also resumes it. This checks the entire file
in small pieces. No filenames or file bytes are stored in session storage.

A single app instance checkpoints partial transfers in a private directory
under `DATA_DIR/uploads`. Keep this directory on
persistent storage to resume after an app restart. Incomplete files expire
after one idle hour and are excluded from backups. Pause and choose **Cancel
upload** to discard a partial transfer. API clients can send DELETE to the
same chunk URL. Cancellation never removes completed media. Limits are four pending
transfers per account and sixteen per instance. A lost final response may
require retransmission, with the original upload key preventing duplicates.
Smaller files and other formats use multipart retries. The configured file
limit (100 MiB by default) still applies. Two uploads per app can process
originals at once. Multipart requests use temporary disk and chunked uploads
reuse their staging file. Image readers use file-backed mappings. Budget
memory for decoded pixels and HEIF conversion as well as disk for staging.

For chunked API uploads use a fresh UUID at
`/api/v1/albums/{id}/media/chunks/{uuid}`. GET returns the next byte offset.
Include the optional percent-encoded UTF-8 basename in `Upload-Filename` on
the final PUT to preserve it for downloads.
PUT one raw chunk with Content-Type, Upload-Length (whole file size) and
Upload-Offset (start byte). The response is HTTP 200 with the next offset,
or HTTP 201 with the saved media on completion. Query the offset after a
connection failure. Use a new UUID for different content.

API clients can send an optional UUID in the `Idempotency-Key` header.
Reuse it for retries of the same bytes by the same account in the same
album. A successful replay returns the existing media with HTTP 201.
Reusing a key for different bytes, moved media or deleted media returns HTTP 409.
Use a fresh key for each intentional copy. The HTML form without JavaScript
does not send keys, so check the album before resubmitting it.

## Delete or restore a space

Only the owner can delete a space. Open **Members** and expand **Delete space**.
Members lose access immediately. Existing invite links are revoked.
The owner can restore it from **Your spaces → Deleted spaces**. Memberships,
album states and Trash are retained. Restoring reopens access to members.
Original Trash timestamps still apply, so older items may expire immediately
when the worker sees the restored space.

Deleted spaces are retained indefinitely, independent of
`TRASH_RETENTION_DAYS`. For permanent removal, wait for queued and running
archive or restore jobs to finish. Type the exact space name and confirm deletion
under **Deleted spaces**. This removes all albums (including archived ones),
Trash, job history, invites, settings and memberships in that space. Account
records remain. The worker removes the files using the same cleanup queue
as permanent deletion from Trash.

## Recover deleted albums and media

Owners, admins and editors can open **Trash** from a space or album.
Restore an album to bring back its contents and cover as they were at
deletion. Photos and videos removed earlier stay in Trash. Select individual
items or a page of up to 48 items and choose **Restore selected**.
The entire selection must fit in its original albums. If an album is
archived, an owner or admin must first restore it from archive storage.

### Permanent deletion and retention

Owners and admins can expand the permanent deletion action and confirm it
for a selection or an entire trashed album. Deleting an album permanently
also deletes separately trashed items still in it and its completed job
history. Moving items to Trash alone does not free disk space.

Automatic deletion is **off by default**. Set `TRASH_RETENTION_DAYS=30`
in the environment of both app and worker for a 30-day retention period.
Restart both processes after changing it (recreate both services in Compose).
Use an integer from 1 to 36500, or 0 to disable expiry. Review existing
Trash first. The worker uses the original deletion time in UTC, so older
items may be permanently deleted as soon as the worker starts.

Items in a trashed album wait until the album and its contents have all
expired. Archived albums must become available again before their trashed
items can expire. Restoring an album does not reset the age of separately
trashed items. Automatic deletion skips deleted spaces.

Permanent deletion immediately removes recovery metadata. Keep the worker
running even with expiry disabled. It removes originals, previews and
thumbnails from storage in the background and retries failures after five
minutes. Disabling expiry does not cancel queued cleanup. Existing backups
and historical S3 object versions have separate retention policies.

## Archive progress and recovery

The job API reports `total`, `completed`, `failed` and `partial`. Pending
originals include items still waiting for retrieval. Counts describe forward
operations before any rollback. A failed job stops at the first error.
Check worker logs and correct storage access. If the album is available,
retry archiving. If it remains locked in archive storage, choose **Restore
originals** to reconcile every original before retrying. Previews stay available.
