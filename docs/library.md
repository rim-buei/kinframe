# Using kinframe

A **space** groups albums and the people who can see them. Everyone in a
space can browse all its albums. Use separate spaces for different audiences.

## Language and appearance

Open the account menu, choose a language and select **Apply**. English
and Japanese follow your account across devices. **Browser default** uses
the browser’s preferred supported language, falling back to English. This
also applies before sign-in.

Under **Appearance**, choose **Light**, **Dark** or **System default** and
select **Apply**. This setting follows your account across devices. By default,
kinframe follows the current device’s color scheme, including before sign-in.

## Sign in and invite family

Sign in with Google. If someone sent you an invitation, open it with the
account you want to use and choose **Accept invitation**. Each link works
once and expires after seven days.

The home page remembers the last space you visited for up to 180 days per
account in that browser. Open the account menu and choose **Switch space**
to see your other spaces. A direct album link takes you to that album.

| Role | What you can do |
| --- | --- |
| Viewer | Browse albums, share member links and download available originals. |
| Editor | Everything a viewer can do, plus create and rename albums, upload, move and recover media, choose covers and manage active albums. |
| Admin | Everything an editor can do, plus invite viewers and editors, manage sharing links, archive, restore and permanently delete items. |
| Owner | Everything an admin can do, plus invite admins, change roles, remove members, rename the space and see space-wide storage usage. |

To invite someone, open **Members**, choose a role and select **Create invite link**.
Select **Copy link** and send it privately. Owners can expand a member’s row
to change their role or remove them from the space.

Owners can open **Settings** beside **New album** to rename the space or
check usage across all albums. Open **Settings** inside an album to see
its own counts and storage usage. Both counts and storage include items
and albums in trash until permanent deletion completes. Each photo or video
counts once. Storage includes originals, previews and thumbnails.

**General** groups the name, pin and cover controls available to your role.
**Storage** groups usage, storage class and auto-archive rules.
The settings dialog stays open when you save a name or an auto-archive
rule, pin an album or reset its cover. The message at the top confirms each
save. You can finish editing other fields before closing the dialog.
After a cover reset, closing the dialog refreshes the gallery and sharing preview.

## Organize an album

Owners and admins can open an album’s **Settings** and toggle **Pin album**
to keep it at the top of everyone’s list. Changes take effect immediately.
Only pinned albums show a pin on their cover. Search shows matching pinned albums first. Your chosen sort
order applies within each group.

Choose **New album**, enter a title and select **Create album**. Albums
default to **Date taken (newest first)**. Use **Sort by** to reverse the
order or sort by update time or name. The browser remembers your choice
for each account and space for up to 180 days.

Use **Search albums by name** to find active or archived albums in this space.
Results update as you type and include albums you have not scrolled to yet.
Matching ignores letter case. Clear the search field to show all albums.

Albums load in groups of 48 as you scroll. Choose **Load more** to fetch
the next group manually. Use the space name above an album to return to the list.
In the same tab, kinframe remembers your position in the album list and
inside each album. Returning to a long album can load several batches
of thumbnails. Start scrolling to stop automatic repositioning.

Each album card shows the first and last days represented by its photos
and videos. A single day appears once. **Date taken (newest first)** uses
the last day, and **Date taken (oldest first)** uses the first day.
Empty albums appear last in both orders. Moving items, correcting dates,
or sending items to the trash changes the range on the next visit.

The photo and video icons show how many items you can browse, including
archived media. These counts exclude trash, pending uploads and failed
imports. Empty albums show **0 items**.

Inside an album, photos and videos appear together, newest first. Day
headings appear only when the album spans multiple dates. kinframe uses
the camera’s local date and time when available. UTC video timestamps
stay in UTC. If capture metadata is missing, the upload time in UTC
determines the position. Shared selections keep their original order.

- Open **Filter** to choose a media type, camera and either or both capture
  dates. The camera list shows counts across the whole album, most common
  first. **Unknown** covers missing camera details. The list stays hidden
  when there is only one choice and no camera filter is active.
  Both dates are inclusive. Choose **Apply** to search the entire
  album or **Clear filters** to show everything again. Day selection and
  **Select all** apply to the matches. **Share album** still shares the full
  album. To share only the matches, select them and choose **Share selection**.
  Returning from **Trash** or **Sharing links** in the same tab
  restores your filters and scroll position.
- **Upload** accepts multiple photos and videos, up to the limit shown in the upload panel (about 104.9 MB by default). Oversized files are skipped and listed by name.
  For JPEG and HEIC/HEIF panoramas with a long side at least twice the short
  side, the limits are 80 megapixels and 32,768 pixels per side. Other photos
  are limited to 52 megapixels and 16,384 pixels per side. HEIC/HEIF conversion
  also depends on available decoder memory.
  Keep the page open while files transfer and previews are prepared.
  Successful uploads reopen the unfiltered album at the top. Use **Retry failed** for
  failed transfers. If processing takes over ten minutes, choose **View
  album** and check back later. Avoid uploading pending files again.
- Kinframe skips byte-for-byte duplicates anywhere in the same space,
  even if you rename the file or upload it to another album. Archived
  originals count. Items and albums in trash do not. The upload panel
  returns to the album and reports the number skipped when no items need
  attention. Existing copies are left untouched.
- Hover over a thumbnail and check its circle, long-press on a touch
  screen, choose **••• → Select**, or use Tab and Space. You can select up to 200 items as you scroll.
  **Select all** is disabled when more than 200 items match. Narrow the results to select them all.
  Select a date to include the whole day, even if some thumbnails still need
  to load. If the whole day won’t fit, the date shows how many items you
  can add from the start of that day. The toolbar shows your remaining allowance.
  For a partially selected day that cannot fit, the date control clears
  that day’s selection. Other days stay selected.
  On narrow screens, open **•••** in the selection bar for more actions.
  To move items, choose **Move to album** and type part of an album name to
  filter active destinations in this space. Each album shows the same capture
  dates as the album list when available. Select an album and confirm
  with **Move**. Cancel to keep your selection.
- Moves commit in groups of 48. Trash and capture date edits commit in groups
  of 98. If a later group fails, completed changes remain in effect and the
  remaining items stay selected. Clear the selection to refresh the album.
  If the connection drops, check the album before repeating the operation.
- Open the **•••** menu on a thumbnail and choose **Set as cover**.
  To return to automatic selection, choose **Reset cover** in album
  settings or in the cover thumbnail’s **•••** menu. Moving or deleting
  that item also returns the album to automatic selection. The automatic
  cover is the newest photo or video by capture time, including date edits.
  If the capture time is missing, Kinframe uses the upload time.

### Copy to another space

Editors, admins and owners with edit access in both spaces can copy media.

1. Choose **Settings → Copy album to another space** for the entire album,
   including items outside your filters. For up to 200 selected items, choose
   **Copy to space** in the selection bar or its **•••** menu.
2. Pick a space and create a new album or search for an existing active one.
3. Choose **Review copy** to see the number of duplicates and estimated
   additional storage including previews. Choose **Copy** and keep the page
   open until all batches are queued. Open **View album** to check progress.

The destination gets its own originals, thumbnails, previews and capture
metadata, including date edits. All destination members can see the copies.
Deleting the source or changing membership won't recall them. Album settings,
links and trash stay separate. New albums inherit the destination space's
auto-archive policy.

Repeat the copy into an existing album to add missing files. Kinframe skips
identical originals anywhere in the destination space except trash, including
files in archived albums. A deleted file can be copied again. If interrupted,
check the destination and repeat the operation into that album.

Glacier Instant Retrieval sources incur retrieval fees. Restore Flexible
Retrieval and Deep Archive originals before copying.

### View a photo or video

Use the arrows below the viewer to browse, or swipe across a photo or the video above its playback controls. Choose
the information icon at the top right to see the filename, capture and upload
times, format, original size, album and storage class. Upload times appear in
your local time zone. When the capture time is missing, the panel also shows
the UTC upload time used to group and sort the item. Edited dates include
the original camera time when available. Playable videos also show resolution
and duration once the browser loads their metadata.

In an active album, editors, admins and owners can choose **Move to trash**
at the bottom of the information panel. Confirm the filename to move just that item to trash.
You can restore it for 30 days.

### Import a ZIP

Open an album and choose **Upload**. Select one or more ZIP files, optionally
alongside individual photos and videos. Review the counts and combined size
before starting. Expand the skipped list to see exclusions.

The browser extracts and checks one file at a time. Only individual media
files go to S3. Keep the page open. **Retry failed** resends failed transfers
only. For damaged entries, repair the archive or upload those files separately.

- Each ZIP may contain up to 2,000 entries, including folders, with a maximum
  archive size of about 2.1 GB and a total expanded size of about 5.4 GB. The configured
  per-file limit applies to each extracted photo or video. Large entries may
  exceed browser memory, especially on phones.
- Use a single-volume ZIP32 archive with stored or Deflate entries. Deflate
  requires browser support for raw DEFLATE streams. Encrypted archives and
  ZIP64 are unsupported. Names are decoded as UTF-8 with a Shift_JIS fallback.
- JPEG, PNG, GIF, WebP, HEIC, HEIF, MP4, MOV, M4V, WebM, MKV, AVI and OGV
  files from every folder go into the current album. Folder structure is
  discarded. Nested ZIPs, metadata sidecars and macOS resource forks are skipped.
- The same duplicate check applies to ZIP entries. Files with the same
  name and different contents are imported separately.

### Correct capture dates

Owners, admins and editors can select up to 200 photos or
videos, then choose **Edit date & time**. Enter a date, time and seconds.
With multiple items, choose **Shift dates & times** to move the earliest
item to the new time and keep the intervals between items, or **Set the
same date & time** to assign one clock reading to all of them. Each item
keeps its original time zone when known.

Saving updates the album timeline for everyone. **Restore original dates**
clears corrections and falls back to the original capture date or UTC upload
time. Neither operation changes downloaded originals or restarts the
auto-archive countdown. Archived albums can be edited without restoring them.
The time shift is calculated across the entire selection before writing any
batches. If another edit conflicts, review the remaining items before retrying.

## Share a link or send files

Choose **Share album** to preview the cover without creating a link.
**Share link** creates or reuses a short URL such as
`https://example.com/s/7Kx9mQ2vNp4Rc8Tw`. If your browser needs a second
tap, choose **Open share sheet** or **Copy link**. Canceling the share
sheet does not revoke a link that has already been created.

For a selection, mark up to 200 items and choose **Share selection** to
create a 14-day link. Review the selection, then tap **Share link** to send
the existing URL. When originals are available, use **Save files** to download them.

After Google sign-in, members see only the selected items on that page.
Moved or deleted items disappear. The link does not change permissions.
Members can still browse the full space separately. Invite new members
separately.

Full album links have no expiry. Kinframe reuses the same link for the
same cover until you revoke it. Selection links expire 14 days after creation.
Sharing a selection again keeps its original deadline. The selection, Share
panel and link list show the expiry in your device’s time zone or UTC without
JavaScript.

Owners and admins can open **Sharing links** at the top of the album to
copy or revoke links without creating one. Each page groups full albums and
selections separately, newest first within each group. Check the public cover
and creation time, or expand **URL** to identify a specific link. Older album
links without a recorded creation time show the last six characters of the URL.
The count shown for each selection
is the number of items at creation. Open the selection to see what is still
available. Revoking a link also disables its public thumbnail.
After upgrading, share albums and selections again. Older preview URLs
and selection links are disabled. Normal member-only album addresses
continue to work.

**Share link** automatically includes a public thumbnail when available.
Anyone with the URL can see it without signing in. A manual album cover
takes priority, even outside the selection. Otherwise the first available
selected item or the full album’s automatic cover is used. Check the
thumbnail in the Share panel before sending. Later uploads do not change
the image on an existing link. Before setting or resetting the cover, Kinframe asks you to confirm.
Existing links keep working, but their public previews disappear.
Share the full album again or create a new selection to publish the new cover.
Messaging apps may retain cached copies.

| Goal | Action |
| --- | --- |
| Save an original on a computer | Choose **Save image** or **Save video** in the selection bar, viewer or thumbnail menu. The download starts immediately. |
| Save a photo or video on a phone | In the viewer or the thumbnail’s **•••** menu, choose **Save video** or **Save image**, then **Open share sheet**. Look for **Save Image** or **Save Video** on iPhone, or a compatible photo app on Android. |
| Keep a file in Downloads | Choose **Save individually → Save to Downloads**. |
| Send several originals on a phone | Select the items and choose **Save** (**Save files** on wide screens). Once ready, tap **Open share sheet** and choose an app or save option. |
| Save files individually | On a computer, choose **Save individually** even when ZIP is available. On a phone, open **Save individually** in **Save files**. Available destinations depend on your device. |
| Download a ZIP on a computer | Select two or more items totaling up to about 314.6 MB and choose **Download ZIP**. Above that limit, choose **Save individually** or select fewer items. Files keep their download names. Duplicates receive ` (1)`, ` (2)`, etc. before the extension, skipping names already in the selection. The download link appears automatically when ready. |

If a batch fails or you cancel sharing, choose **Next batch** to skip it. Skipped items are not saved.

If your device offers no save option, choose **Save individually → Open original**.
On iPhone, press and hold the full-size photo to see saving options. On Android,
look for downloaded files in Google Photos under **Collections → On this device**.
The browser cannot guarantee that a shared file was added to your photo library.

On mobile, **Save files** prepares up to 10 files and 50 MB per batch. A single video can use up to about 104.9 MB if supported by the device. Open larger
files individually. Originals can include location data. Anyone who
receives a copy can keep it after you revoke access to the space.

## Auto-archive

Auto-archive starts off. Space owners can turn it on in **Settings → Auto-archive**.
Albums inherit the space rule. Owners and admins can open the same section
in an album to customize its rule or opt out. A custom rule also works when
the space default is off.

Choose 30, 60, 90, 180, 365 or 730 days and one of the classes below.
The suggested rule uses 180 days and Instant Retrieval to keep videos playable.
Retrieval charges apply. With the other classes, shared viewers also lose
immediate access to originals and video playback until restoration.

The countdown starts when you enable or change the rule, even for old albums.
Returning to inheritance starts a fresh countdown. A completed upload, a move
(both albums), trashing or restoring media, or restoring the album restarts it.
Viewing, downloading, sharing, renaming and changing the cover have no effect.

Album settings show the planned date. Processing runs in the background
and may start later. Empty albums and albums with pending uploads are skipped.
Turning off a rule prevents future starts. It won't cancel a job already
in progress or restore archived originals.

## Archive, restore and delete

Open **Settings** at the top of the album to change its title. Owners
and admins can expand **Archive now** under **Storage** for active albums.
Choose a class, select **Archive originals** and confirm the class name.
Archived album cards show **Instant access** when originals are available and
**Preview only** when playback and downloads require a restore. Open the
album to see its storage class. Restore before adding, moving
or deleting media. Editors can rename archived albums, set or reset their
covers and edit capture dates. Members can share a selection in any Glacier
class. Until originals are available, recipients see photo previews and
video stills.

During archiving and restoration, editors can open **Settings** to check
storage usage. Owners and admins can also see the pin setting and the
storage classes involved. Changes are available again when processing ends.

| Glacier class | Original access | Minimum storage |
| --- | --- | --- |
| Instant Retrieval | Immediate playback, download and ZIP export with retrieval charges | 90 days |
| Flexible Retrieval (manual default) | Restore first, typically 3–5 hours | 90 days |
| Deep Archive | Restore first, typically within 12 hours | 180 days |

To return the whole album to S3 Standard, choose **Settings → Restore
originals**. The job runs in the background.
The times above are [S3 Standard retrieval estimates](https://docs.aws.amazon.com/AmazonS3/latest/userguide/restoring-objects-retrieval-options.html).
Allow extra time for processing and copying. Instant Retrieval skips the
retrieval wait but still needs to copy each file. To change classes,
restore first, then archive again. [Early deletion charges](operations.md#storage-examples)
can apply even when restoring.

- **Settings → Move album to trash** moves the entire album,
  including its contents, to trash.
- **Move to trash** removes items from the gallery. Open
  **Trash** at the top of the album page, then choose **••• → Recover** on
  a thumbnail. Restore archived originals
  before managing individual items in trash. After you recover an item,
  the trash stays open. Scroll to load the next 48 items or choose **Load more**.
- In an active album, owners and admins can choose **Trash → Empty trash →
  Delete all items forever**. This permanently deletes all items in
  that album’s trash, including those not yet displayed. Items moved to trash later are excluded. Deletion
  runs in the background. The list refreshes automatically once the items
  are queued for deletion. Counts and storage may take time to update.
- To recover a whole album, open **Trash** at the top of the space and
  choose **••• → Recover album** on its cover. The newest deletions appear
  first. Both trash views show the days left before permanent deletion.
  Items already in trash keep their own deadlines when the album returns.

A short notification confirms saved changes. Preview generation, ZIP
preparation, archiving, restoring originals and emptying trash update
automatically while the page is visible. Finish your selection or close
open dialogs to let the album refresh. If the connection fails, choose
**Refresh status** to try again.

Trash expires after 30 days. **Delete forever** is irreversible. Permanent
album deletion requires typing the exact title in the confirmation dialog. Keep independent copies of media
you cannot replace.

[Deployment](terraform.md) · [Operations and recovery](operations.md)
