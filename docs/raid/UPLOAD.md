# Guild uploads (R15 / R15b / R16)

The uploader lives in `desktop/internal/raid/upload`, independent of the scorer
and night writer. It uses the standard library plus the desktop's existing
`golang.org/x/sys/windows` dependency for Windows credential protection.

## Defaults, admission and privacy

Every **linked member** defaults to raw uploads enabled. The site remains the
membership and permission authority. An ordinary member's night-publication
refusal does not block an allowed raw upload. Officer-only reading stays on the
site; the app adds no raw-download flow.

The persisted, once-only notice is exactly:

> Relax Coach uploads your raid combat log to the guild site so officers can review the night. Only officers can see it. Turn off in Settings.

Settings can link the app, switch uploads off/on, retry stopped work, or queue a
saved night JSON file with its source log. Accept **`night-*.json`** (the R10
writer's basename) and legacy **`raid-*.json`**, but only JSON **`kind: "raid"`**
is eligible. A filename alone does not classify a raid: dungeon/other kinds,
random JSON filenames, and inputs without a complete boss are refused locally.
Mixed inputs and restored queues keep only eligible raid nights. A raid night
over the site's night size limit is not eligible either; when it is the only
one, the refusal names its size and the limit ("Night file is X MB, over the
site's Y MB limit.") instead of the raid-only message.

Off cancels active uploads and prevents subsequent upload, identity and linking
requests. The sole exception is one best-effort abandon control for started raw
work; it sends no log bytes. An unlinked app has no background site requests.
Existing app/addon updating is unchanged.

The device credential stays in `ForeverCoach/guild-upload/device-token` under
the app's user configuration folder. **Windows encrypts it with current-user
DPAPI** (`CryptProtectData`/`CryptUnprotectData`, no machine-wide flag, no UI).
An existing plaintext token is atomically replaced with an encrypted envelope
on first read; migration failures fail closed. An unreadable protected token is
removed and Settings says **This PC needs to be linked again**; the unlinked
manager and linker remain available, retaining the upload setting and queue.
Other platforms retain the mode-0600 file. Credentials are separate from settings
exports and never appear in page status, browser-open URLs, provider-derived
errors or logs.
Storage uses a separate, cookie-free HTTP client with no app Authorization.

## Writer composition

After scoring successfully writes eligible night files beside the local HTML,
`nativeBridge.queueSavedRaidPages` submits their **original `night-*.json`
basenames and bytes**, plus the source log path, to the existing typed queue.
This is **queue wiring only, no extra files**: no `raid-*.json` copy is made.
Open, refresh, night selection and officer comparison share this boundary.

Automatic enqueue requires a linked app with uploads enabled and this action's
successful `SavedNight` marker. Boss-less, partial-only, dungeon and refused or
failed publications do not enqueue. Among the successfully written raid nights,
ones without an identified logger are skipped. The remaining nights are grouped
by their exact logger name: only the largest same-logger group enters the single
queue snapshot for this source. Ties go to the group containing the earliest
night (by its recorded start time, not the selected page). A refused or skipped
night does not block eligible nights in the chosen group, and every local save
is retained.

The site binds one logger and its night IDs to the whole file's raw hash; separate
uploads for other characters in that same file would collide. Each skipped night
has its own notice, using the page's existing night date format (`2 Jan 2006`):

- `Night <date> not queued: no logger identified`
- `Night <date> not queued: logged by a different character than the rest of this log`

These are per-night skips, not a claim that the nights came from different combat
logs. Queue errors and skip notices are added without replacing any save error.
Queue persistence stays ordered under the scoring lock. Membership checks,
quiet waiting, hashing, compression and HTTP remain in the asynchronous worker,
so a held server cannot hold the page. Queue refusal preserves the saved night,
local officer HTML and rendered page, with a visible notice. Settings can still
queue the same written file through `nativeBridge.queueRaidUpload` without
duplicating its snapshot. Same-raw re-scores update night bytes while retaining
the in-flight raw job; different-raw re-scores use the queue's supersession rules.

All night IDs for a source must be grouped before its first raw start. A
distinct ID added after raw start is not associated with that raw upload: the
site refuses manifest changes on resume and finish accepts only the raw hash.
The required site contract change is tracked in [FOLLOWUPS-R15.md](FOLLOWUPS-R15.md).

Each input describes one source hash/length and one logger. The source must be
regular, non-empty, at most 2 GiB, and quiet for **five minutes**. Preparation
checks the full byte hash and size; identity, mtime and size are rechecked before
each part and finish. This is a quiet-time heuristic, not a game-process lock.
A changed/missing source is paused with a notice so other jobs can proceed;
a new score supplies fresh metadata. A still-written source is deferred with a
persisted one-minute retry time, without retirement or a failure increment, so
ready jobs can run first. Source files are only opened for reading:
they are never rewritten, moved or deleted, including after upload completion.

A log that was scored while the game still wrote to it is quiet later but
longer. When it still begins with exactly the scored bytes, the worker scores it
again (`SetRescorer`, the same admission, save and rules as opening it) and the
new score replaces the job by the queue's supersession rules. A night the site
already accepted from the shorter log is not sent again, unless the user scores
the same log while that job is queued: the nights of that score are sent, each
before its pack. A saved browse pack that had not arrived for such a night is
still sent with the new job (`packsOwed`): it belongs to the night the site has,
not to the new score, so it is never rebuilt, and it is dropped when the user's
own score replaces that night. Skip notices of the automatic score, also for a boss night whose
night file was refused, go to the notice line under the upload status, with the
log's file name: they stay for seven days, across restarts, or until that log is
scored again. Opening the same log by hand while its raw upload is still pending
does not clear them. If scoring fails, or leaves no night to upload, the job is
paused with the reason and a recovery delay. Another log at that path, or a
shorter one, is a changed source as above. The scorer checks this once more on
the bytes it scored, and that they hold no rebuilt log, before it saves or queues
anything.

## Raw transfer and recovery

- Gzip members end on line boundaries, at most 4 MiB raw per member. Whole
  members form at most 60 parts, each at most **41,943,040 compressed bytes**.
  Staged bytes are re-inflated and checked against the whole source before start.
- Start includes format version, whole `rawHash`/`rawBytes`, part count, logger,
  night identities, and each part's compressed `sha256`/`bytes` plus decompressed
  `rawSha256`/`rawBytes`. Raw-part lengths sum to whole-file raw bytes.
  `partsDigest` is SHA-256 of lowercase ASCII raw-part hashes in order, joined
  by LF **without a trailing LF**. It is not a reconstruction of the whole hash.
- Every start response supplies all ordinals: `confirmed` skips PUT, `uploaded`
  confirms without a signed URL, and `missing` PUTs the returned immutable path
  using `application/gzip` and `x-upsert:false`. Confirm is `{rawHash,part}`;
  there is no invented `attemptId`. Rejected part keys are never PUT again.
  Start may return `status: "verifying"` with all parts confirmed: resume finish,
  not Storage PUT or confirm, and do not report it as complete.
- Controls have 90-second request ceilings, at most three idempotent attempts,
  and exponential backoff. A Storage PUT instead has a **60-second socket-stall
  timeout while writing** and a **30-minute whole-part ceiling**. Actual socket
  reads and writes refresh the write-phase stall budget; reading ahead into an
  HTTP buffer does not count. After the request is fully written, buffered bytes
  can still be draining to the server: response waiting uses the remaining
  whole-part ceiling, with caller cancellation still active. Slow, progressing
  transfers are allowed. Ambiguous PUTs return to start/confirm rather than
  blindly overwriting a capability.
- Same-path work supersedes raw work **only when the raw hash changes**. A
  re-score/second night for the same raw keeps the in-flight transfer and updates
  the night job. Once started, raw manifest inputs stay frozen across restart;
  later night snapshots do not mutate the site's immutable manifest or add new
  raw associations. On raw success, updated night publication continues without
  another PUT/start. Late old completion cannot remove a different-raw replacement.
- Completed receipts are never downgraded by a speculative or lost start reply.
  The server is still re-queried on resume; a local receipt does not invent a
  remote completion. Ordinary shutdown leaves work resumable.
- Off, different-raw supersession, vanished/changed sources, rejected attempts
  and exhausted retry batches can schedule abandon: exactly `{rawHash}`, one
  automatic control attempt with a fresh **10-second** cleanup context. It does
  not delete objects or refund daily capacity reservations. Failed cleanup can
  leave a remote pending row/open-upload slot; remote cleanup is not guaranteed.
- **Abandonment is not a permanent content ban.** Site PR #7 permits an owner
  restart with fresh attempt keys. Off-then-on, Settings retry, and a new score
  can resume/restart. The duplicate-abandon marker is per attempt and expires
  after one minute; legacy permanent markers migrate on the next attempt.
  Recoverable failures pause after three **consecutive** failed raw worker
  attempts (or an attempt-ending refusal). A confirmed part, advancing valid
  finish checkpoint, or completed start/finish resets the durable failure count;
  successful membership checks alone do not. Paused work restarts after
  persisted, growing cooldowns from one to 30 minutes. Ordinary wakes do not
  bypass cooldowns. Explicit owner action can resume sooner, but never bypasses
  the site quota pause.
- The queue admits at most twenty active night/raw jobs. Once both are accepted,
  optional pack-only retries do not consume admission capacity. The persisted
  snapshot list remains bounded to twenty: oldest stopped or pack-only snapshots
  are evicted when needed for new night/raw work. The original source remains
  untouched even when its optional retry snapshot is evicted.
- Startup cleans only app-owned `staging/raw-*` directories left by a crash,
  using root-relative operations. Unrelated entries and symlink targets survive.

## Quota and finish

The site counts both pending and verifying rows toward its **three-open-upload**
quota. Waiting for the whole-file worker does not release a slot.

Exact HTTP **429 `quota_exceeded`** has no immediate control retry. It pauses the
whole linked queue, including `/me`, for **six hours**, persisted across restart.
New enqueue, Settings retry and off/on do not bypass it. Explicit abandon cleanup
remains the exception. The exact notice is:

> The guild site's upload limit is reached for today; Relax Coach will try again later.

Pinned to site PR #7 round 2 at `3a560cbe2b759e22f35f902744b4b0ba99e4d589`.
Finish remains `POST /api/raid-logs/upload/finish` with `{rawHash}`. Resumable 503
`try_again` may include `retry:true` and `progress` containing numeric
`verifiedParts`, `totalParts`, `verifiedRawBytes`, plus `wholeFile: "pending"`.
Displayed counters must match the manifest's **exact verified part-prefix raw
length** and never regress. Rising part counts with zero/fake bytes are not
progress. Unknown optional fields/values are ignored, never treated as success.

Retry **finish only**. Ordinary part-verification/backend retries use 5, 10, 20,
then 30-second backoff, bounded by **eight consecutive non-advancing responses**,
**63 ordinary finish calls**, or **one hour**. Advancing checkpoints reset only
the stall count. Exhaustion enters recoverable cooldown, not a permanent refusal.

A verifying start, or valid `progress.wholeFile: "pending"` with **all parts
verified**, enters a distinct worker wait. Keep the queued upload durable and
show **Waiting for whole-file verification**; neither full counters nor pending
verification mean success. Poll finish with **one, two, four, eight, sixteen,
then thirty-minute backoff** (capped at thirty minutes). Persist each poll's
`RetryAfter` and capped poll count on the job, then yield the single worker so
later ready night/raw jobs can finish. Wakes and restart cannot poll early.
This wait does not exhaust the ordinary stall/call/hour limits, including if later lease/backend
replies omit progress. Caller cancellation, per-request timeouts, source checks
and nonretryable refusals still apply. Shutdown preserves the queue and its
validated whole-file phase; reopening polls finish when due, without start,
re-PUT or re-confirm. Ordinary incomplete transfers still reconcile through start.
No waiting 5xx causes abandon.

HTTP **400 `raw_hash_mismatch`** from finish maps through the central refusal map
to **this attempt rejected; the owner may re-upload**. It is neither success nor
a permanent tombstone. Retry uses the site's restart/replace flow with fresh keys.
The site owns whole-file verification; part hashes and `partsDigest` cannot
substitute for it. Optional worker index/pack production is out of scope.


### Uploading a combat log that was never scored

Only a scoring action writes night files and queues them. In Settings, **Upload
existing saved files** with the night file left empty and a combat log chosen
scores that log through the same route as Raids → **Open path** (`raidOpen`):
the night file is saved and its eligible raid nights are queued exactly as
after any scoring; the action adds no queue entry of its own. If scoring renders
an error page (the log can't be read or parsed, or has no nights), the action
says "Scoring failed: <error>. Nothing was queued." and what to do next: fix
or replace the log, or, when the raid rules themselves did not load, restart
the app (the rules load once per start) and update it if that persists. When the
scoring page is not shown (a newer Raids view replaced it, or the request was
refused or cancelled), the action does not guess the outcome: it says the result
wasn't shown and points to the Raids tab and the upload status. Without
the Raids tab it says "This combat log hasn't been scored yet. Score it first,
then upload." and queues nothing; that note goes away once a refreshed report
shows the Raids tab. A combat log typed into the night box is pointed at the
right box, and **Retry uploads** with nothing queued says so (only from a reply
at least as new as the shown status; an older reply still releases the upload
buttons at once). These results show on their own line,
which the five-second status refresh does not overwrite.

## Device night transport (site PR #8 / W6)

Pinned to site `42524674e20191c98b16b55dfa4ec04bfe84a852`:

1. POST `/api/raid-nights/upload-url` with Bearer device auth and an **empty body**.
   Response: `{path,signedUrl,maxBytes,maxDecompressedBytes,ticket}`. No browser
   session or receipt cookie is used.
2. PUT gzip of the original night bytes directly to Storage, without device
   credentials/cookies, Content-Encoding, or upsert.
3. POST `/api/raid-nights/confirm` with exactly **`{path,ticket}`**, using the same
   linked device. Tickets are opaque, bounded to 128 characters, local to this
   in-flight call, never persisted/logged, and discarded on relink/failure.

The site rechecks live member/blocked/officer-or-admin admission. Only a device
**401** in the site's decoded JSON error shape with `unauthorized` or `revoked`
clears the rejected link, without an automatic auth loop. The exact message is
**Link this PC again in Settings**. HTML, malformed JSON and foreign-shaped 401s
retain the token and retry with backoff.
Admission **403** (`forbidden`, `not_member`, `blocked`) suppresses repeated night
attempts until `/me` observes a changed role/identity or a relink occurs; the
permission memo survives restart and is scoped to the credential's hash, not
night content. Raw-member upload permissions are unchanged. Other refusals keep
safe codes/text; response JSON from the site requires `application/json`.
Wrong-MIME replies are not parsed, but retain their HTTP status: an HTML 5xx
remains transient, preserving backoff and unfinished night work.

Night confirmation's content-fixed 400/413 refusals (`invalid_utf8`,
`invalid_json`, `invalid_schema`, `noncanonical_json`, `content_hash_mismatch`,
`night_id_mismatch`, `no_boss_fight`, `file_too_large`, `decompressed_too_large`)
are remembered by SHA-256 of the **original night bytes**, not the filename.
The same refused bytes are not resent after rename or restart, but this memory
expires after **seven days** (`NightRefusalTTL`). Each entry stores refusal time,
app version and site-schema contract version alongside safe status/code; a
version mismatch clears it on read. The native factory supplies the actual app
version and the pinned night-schema version (`NightSchemaVersion`, currently 1).
Settings **Retry uploads** clears content refusal memory, without clearing site
permissions or the whole-queue quota deadline. Unreadable/damaged entries are
logged without private details and treated as absent; a fresh refusal replaces
them. Legacy entries without expiry/version metadata are absent too. Re-scoring
to different bytes permits another attempt. No night bytes, paths, tickets or
credentials are stored. Permissions, receipt failures, quota, 5xx and recoverable
raw hash mismatches are not content-memoized.

Night confirmation's **409 `server_scored`** means the site scores this night
itself (its server-scoring switch is on) and keeps its own night file and browse
pack. The status reads "Night file: This night is scored by the site; this PC's
night file is not needed." The raw upload is unaffected and the job finishes;
the night is not retried, and the refusal is remembered like the content
refusals above (same bytes, seven days, version check, **Retry uploads** clears
it), because the site refuses every app version of that night while the switch
is on. **Retry uploads** alone does not send such a night again: its job
finished and left the queue, and Retry only clears the memory and resumes jobs
still queued. After the switch is turned off, press **Retry uploads** to clear
the memory, then queue the night again before the seven days pass: open or
re-score its combat log in the app, or use **Upload existing saved files** →
**Queue saved raid night and log** with its night JSON file and combat log.
Officers get no "Browse pack not uploaded" notice for a server-scored night:
the app's pack is not wanted. The notice is decided per night, so another night
of the same job whose night file was refused and whose pack was therefore not
uploaded still shows it, citing that night's own refusal. The site's
server-scoring switch stays off until this handling ships in a released app and
a deployed worker ([WORKER.md](WORKER.md)).

## Browse packs after scoring

Opening, refreshing or selecting a saved raid night now captures the detailed
fights from the **same scoring parse**, before the streaming scorer discards
those events. A private temporary gzip/gob spool replays one fight at a time into
`internal/raid/browse`; it is removed when scoring returns, and is never sent to
the site. For a known officer, normal scoring does not add a raw-log parse.
Deferred admission or a content-refusal rebuild replays the source separately
and requires byte-for-byte equality with the accepted night before staging a
pack. Scoring and night-file bytes are unchanged. Optional providers register in `raidBrowseExtras`; from 1.9.4 the app
registers gear, positions and auras, never events. Streaming providers (`browse.StreamExtra`: gear, positions and auras)
receive the replay one fight at a time beside the base slices, so the read keeps
its one-fight memory bound with them registered (`TestRaidMemoryCeiling` builds
the packs with all three, as production registers them). A provider with only the
whole-night `Write` API makes the replay retain every detailed fight until the
end; such a provider needs a streaming form before it is registered.

Pack building and staging are skipped while unlinked, disabled, or known to be a
non-officer. The app uses the site's reported officer/admin role, not local raid
permissions. With an unknown role, the queue retains only a deferred-build marker:
no pack is built or staged until the site reports officer/admin and accepts that
night. Only this action's successfully saved raid night files enter the queue. Both
format-1 and format-2 writer outputs can be staged as private, content-addressed
snapshots, separately from the bounded queue JSON. Pack staging/build refusal
leaves the night and raw work intact. Superseded/unreferenced snapshots are
removed; referenced pending snapshots survive restart. Local source logs are
never modified or deleted.

### Format choice and the current deployment boundary

Automatic uploads try **format 2 first**, with the extras registered in this
build. A decoded `pack/start` refusal whose error code is exactly
`pack_format_unavailable` immediately retries **the same night as format 1 in
the same run**, regardless of HTTP status. The actual site boundaries are:

- A pre-#10 site (for example `edb9507`) rejects the format-2 manifest at schema
  parsing with **400 `invalid_pack`**, before reaching the store.
- Post-#10 site code (`8474251`) without migration 0029 returns
  **503 `pack_format_unavailable`** from its capability check.
- The store's legacy **409** mapping belongs to format-1-era store checks; it is
  not a reachable format-2 admission response on the pre-#10 site.

The queue persists a **per-site base-URL** format-1 memo for
**24 hours**, including across restarts. New pack attempts use format 1 directly
until that deadline; at the deadline they probe format 2 again. A cache hit does
not extend the deadline. Already-attempted manifests remain pinned per night
snapshot so retries cannot conflict with an allocated revision. A parent-version
job without a saved `packFormat` has not attempted a pack and selects format 2
when both snapshots exist. A parent job already pinned to format 1 retains that
choice. Legacy night acceptance is conservatively reconfirmed; accepted raw is
not resent. A format-1 start refused with `pack_format_unavailable` is terminal,
even if its HTTP status is 503: no retry, downgrade loop or new memo.

A format-2 **start** refused with HTTP **400 `invalid_pack`** also permits one
same-run format-1 probe for sites whose old schema rejects the format-2 envelope.
Only a successful format-1 upload records the same per-site 24-hour memo; a refused
format-1 probe terminates without a memo or loop. A format-1 `invalid_pack` refusal
never triggers fallback. The explicit `pack_format_unavailable` behavior above
is unchanged.

No other error code/status is a format signal: ordinary 503 failures retain the
retry/backoff behavior, with no downgrade or memo. Nor can a finish refusal
trigger a downgrade after allocation. Fallback itself adds no user-facing
notice; it writes only a fixed, path-free log line. Normal upload success/failure
notices remain unchanged.

Format 1 works with site main and needs no site #10 migration. Format 2 acceptance
requires the site #10 deployment and migration 0029's store capability; no device
capability field is assumed. Format 1 omits extras and retained spans; a tail
death that cannot be represented faithfully is refused rather than truncated.
If a queued snapshot only has a format-1 pack, it remains uploadable. Direct
format-2 writer callers and the registered extras are unchanged.

### Officer device protocol and recovery

- The night must first receive a successful night-file confirmation. Its exact
  `nightId` and `contentHash` bind the pack identity and `revision`; the store
  rechecks that revision on every pack operation. Night/raw acceptance is
  checkpointed independently, so a pack retry does not re-upload either.
- A currently linked `officer` or `admin` posts the writer's manifest unchanged
  to `/api/raid-nights/{nightId}/pack/start`. The site returns
  `{revision,status,confirmed,uploads}`; descriptors contain
  `{part,path,sha256,bytes,state,signedUrl?}` with UUID-suffixed attempt keys.
- `confirmed` objects are skipped, `uploaded` objects are confirmed without a
  PUT, and `missing` objects use their signed URL. Storage PUT uses
  `application/gzip`, `x-upsert: false`, and no device token or cookies. Paths,
  ordinals, hashes, sizes, revision and completion are checked before acceptance.
- Each `/api/raid-nights/{nightId}/pack/finish` request contains exactly
  `{revision,part}`. The last confirmed part completes the pack; there is **no**
  separate final request. Lost replies reconcile through start after restart.
- Transient pack failures use capped backoff and persisted retry deadlines, but
  stop after **24 hours** from the first failed attempt, including across restart.
  Content refusals (`invalid_gzip`, `part_hash_mismatch`, `object_size_mismatch`,
  `file_too_large`, `decompressed_too_large`) trigger **one rebuild** from the
  current source/night and one retry. A second content refusal, or inability to
  reproduce the accepted night, stops with a specific notice. Pack failures never
  retire or abandon raw work.
- Night checkpoints retain the **last accepted bytes per night identity**, not
  every historical revision. A night carried over from a shorter log is the
  exception: its checkpoint holds the new score's bytes, which the site does not
  have, and `nightsCarried` names it until the user scores it again. Version
  2.1.0 drops `nightsCarried` when it saves the queue: after a step back to it, a
  score by the user that joins such a job with the same night file doesn't send
  the night, also after updating again, and its pack is refused. Opening the log
  again once that job has left the queue sends both.
  A new scored snapshot immediately supersedes its old
  pack retry and deadline; its night is sent first and its new pack follows. Late
  results from an old pack cannot reinstate backoff on the replacement.
- Ordinary quiet waiting and member devices show no pack notice. A real night,
  build or pack failure reports its reason. Device-shaped JSON 401 retains the
  existing relink behavior; permanent pack refusals do not block raw work.
- Site main `8474251` returns the same `forbidden` for another uploader's pending
  and completed pack (`0028_raid_log_hardening.sql`, ownership check before status).
  That is not proof of completion. Stop the attempt with neutral ownership text,
  never a false success or an officer-permission accusation; a validated complete
  start response still counts as success.

Before any pack request, enforce the site's 1 MiB compressed-object and base
raw-object limits, 20 MiB aggregate base compressed/raw limits, and (format 2)
64 MiB total compressed, 4 MiB raw per extra, 3,000 extras and 3,400 total objects
(including browse). Format 2 has no invented aggregate extra raw-byte limit.
Local persistence/control/reply reads also have explicit bounds. A refusal
appears as an English notice in the raid page; build notices also survive in the
saved officer page. No live site or native Windows acceptance is implied by the
synthetic end-to-end tests.

## r1 fix — regression map

| Review item | Regression tests |
| --- | --- |
| Last accepted night wins, including A → B → A and restart | `TestPackQueueLatestAcceptedNightABA` |
| Pack-only backlog cannot block log 21 | `TestPackOnlyRetriesDoNotConsumeAdmission` |
| One content rebuild, terminal second refusal, durable 24-hour transient limit | `TestPackContentRefusalRebuildsOnceThenStops`, `TestPackTransientRetriesExpireAfter24Hours`, `TestRaidPackRebuildUsesExactCurrentNight` |
| Re-score immediately replaces old retry; late replies cannot restore its deadline | `TestPackRescoreSupersedesRetryImmediately`, `TestPackRescoreDuringAttemptDoesNotKeepOldBackoff`, `TestPackRescoreRetriesPreviouslyFailedRevision` |
| No member pack work or quiet-wait notice; defer unknown role until acceptance | `TestPackMemberDoesNotStageOrNotify`, `TestRaidPackMemberAndUnknownSkipBuild`, `TestPackUnknownRoleDefersBuildUntilNightAccepted`, `TestPackQuietWaitHasNoNotice` |
| Actual failure reasons; ambiguous foreign ownership is not permission failure or completion | `TestPackQueueWaitsForAcceptedNightAndYields`, `TestPackOfficerOwnershipRefusalIsNotPermissionOrSuccess` |
| Old-site 400 format-2 schema refusal probes format 1 once; memo only after success | `TestPackQueueLegacySchemaFallback` (accepted fallback, refused fallback, and refused format-1-only cases) |
| Preserved disk/manifest limits, digest and response bindings | `TestPackSnapshotSizeAndDigestBoundaries`, `TestPackCompressedSliceAndManifestBoundaries`, `TestPackResumeAndFinishReplyBoundaries` |
| Accepted pack checkpoint, raw-done quiet exemption, legacy/per-night format pins | `TestPackDoneCheckpointSurvivesRawRetry`, `TestPackOnlyRetryIgnoresChangedSourceQuietTime`, `TestPackPinnedLegacyAndNightFormats` |
| Durable pre-attempt format choice, quiet immediate fallback and fixed memo expiry | `TestPackFormatCheckpointPrecedesAttempt`, `TestPackFormatFallbackQuietAndLegacyTerminal`, `TestPackMemoHitsDoNotRenewExpiry` |
| Real parent-writer saved queues; terminal format-1 start refusal at 400/409/503 | `TestPackParentPersistedQueueFormats`, `TestPackFormatOneUnavailableIsTerminal` |

### Final ruled mutant gates

Each probe uses a passing unmutated control; compile failures do not count as
kills. The current DONE guard also checks terminal failures, so its mutation
removes only the DONE predicate and preserves the independent failure guard.

| Ruled invariant | Named regression |
| --- | --- |
| Pending after the last part is not complete | `TestPackResumeAndFinishReplyBoundaries/pending-last` |
| No source quiet wait for pack-only retry after raw completion | `TestPackOnlyRetryIgnoresChangedSourceQuietTime` |
| A DONE pack causes zero later pack HTTP requests | `TestPackDoneCheckpointMakesNoFurtherSiteRequests` |
| Same-length part hash mismatch is refused before HTTP | `TestPackSameLengthDigestMismatchMakesNoSiteRequest` |
| Start and finish revisions match the pack | `TestPackResumeAndFinishReplyBoundaries/start-revision`, `TestPackResumeAndFinishReplyBoundaries/finish-revision` |
| Finish confirms the part just finished | `TestPackResumeAndFinishReplyBoundaries/unconfirmed-finish` |
| Format-1 extras are refused before a permissive site's acceptance | `TestPackFormatOneExtrasMakesNoSiteRequest` |
| Non-officer device neither builds nor stages packs | `TestRaidPackMemberAndUnknownSkipBuild/member` |


## Dependencies and acceptance

**Merge site PR #7, apply 0026/0028 and deploy its verify-only worker before real
raw use.** Without that worker, even single-log uploads remain safely pending.
**Deploy site PR #8 for device night publication.** Automatic invocation composes
#80's merged writer with #81's uploader. This wiring depends on #81 and rebases
onto main after it lands. No site code, production database, installer, release,
or source log is changed by this branch.

Synthetic Go/HTTP/jsdom tests and a Windows cross-build are not native acceptance.
The Windows-tagged DPAPI round-trip/corruption test is included but cannot run on
Linux. No live desktop upload, Windows/WebView2 run, or real maximum-size network
upload is claimed. The slow-PUT regression transfers a real 40 MiB synthetic part
with time/rate scaled proportionally from 160 KiB/s; it also proves stall failure.
