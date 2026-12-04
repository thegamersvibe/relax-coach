# Guild uploads (R15 / R15b)

The uploader lives in `desktop/internal/raid/upload`. It uses only the Go
standard library and does not import the scorer or the night-file writer.

## Defaults and privacy

Every **linked member** defaults to uploads enabled. The site is the authority
for membership and officer permissions; the app reads `/api/companion/me` but
never treats a member role as a reason to skip a raw upload. A refused night
upload is shown alongside a successful raw upload.

The persisted, once-only notice is:

> Relax Coach uploads your raid combat log to the guild site so officers can review the night. Only officers can see it. Turn off in Settings.

The Guild uploads section in Settings can link the app, turn uploads off,
retry queued work, or queue an existing raid night JSON file with its source log.
Only files whose JSON `kind` is `raid` and whose basename is `raid-*.json` are
eligible. Dungeon night files are skipped locally, including restored queued
snapshots. Their raw logs are not uploaded unless an eligible raid night file
exists for the same source log; a mixed input sends only raid night identities.
Off cancels active work and prevents subsequent upload/identity/link requests.
The one exception is a best-effort abandon control for a raw upload that had
already started; no log bytes are sent by that control.
An unlinked app performs no background site requests; linking is an explicit
user action. Existing app/addon update behavior is unchanged.

The native host stores the device credential separately from settings at
`ForeverCoach/guild-upload/device-token`, inside the existing user configuration
folder. The file is created with mode `0600`; it is not exposed in page status,
exported settings, URLs opened by the app, or error messages. The native page
sees only the short approval code, status and preference. Signed Storage PUTs
use a separate HTTP client without app credentials or cookies.

## Writer composition

The scoring base for this branch has no night writer. Do not copy the R10
writer into the uploader. After the composed app successfully writes one or
more raid night files, submit their **original bytes and basenames** with the source
log path to `nativeBridge.queueRaidUpload(upload.RawInput{...})` (or to
`upload.Manager.Enqueue` outside the native adapter). Do not enqueue a failed
write or a boss-less result. The saved-file Settings action already uses this
same queue.

`RawInput.Nights` must describe the same single source log and logger. The app
refuses no night file, no complete boss, the empty-input night hash, a different
source hash/length, a symlink/non-regular log, and a log over 2 GiB. The site
still performs the authoritative full night-file validation. This branch does
not add automatic writer invocation; composition with R10 owns that call.

## Retention and transfer

- The source must have an unchanged modification time for **five minutes**.
  Size must match the written night metadata. Preparation hashes the complete
  source and verifies it against that metadata; identity, size and mtime are
  checked again before each raw part and finish. A scored-but-still-growing
  log is not exempt from the quiet rule.
- No code moves, deletes or opens the user's source for writing, even after
  success. Only app-owned staging and progress files are changed.
- Gzip members end on log-line boundaries, with a 4 MiB raw member budget and
  optional parser-provided fight offsets. Whole members are packed into at most
  60 gzip parts of at most **41,943,040 bytes** each. Concatenated decompressed
  parts are verified against the byte-exact whole raw log before any start call.
  No optional index or browse pack is produced here.
- Start sends the manifest first: format version, raw SHA-256/length, part count,
  each compressed part's `sha256`/`bytes` plus its decompressed `rawSha256`/
  `rawBytes`, nonempty night identities and logger. Raw part identity is hashed
  and counted while assigning complete gzip members to their 40 MiB parts.
  The raw part lengths must sum to the whole-file `rawBytes`.
- `partsDigest` is SHA-256 of the lowercase ASCII raw-part hashes in part order,
  joined by `\n` with **no trailing newline**. It is not the whole-file hash.
  The byte-exact `rawHash` stays the row key; the site merge worker must verify
  that whole-file identity later. Finish checks each part's raw hash and length
  before advancing its checkpoint. Neither digest replaces compressed hashes.
- The site start response is authoritative on every restart. All parts appear
  with `state`: `confirmed` is skipped; `uploaded` is confirmed without a PUT or
  URL; `missing` is PUT with `Content-Type: application/gzip`, then confirmed.
- The returned `path` contains the immutable attempt UUID. It is not a separate
  `attemptId` JSON field. Confirm remains `{rawHash, part}`. A mismatch requires
  another start and a new attempt path/URL. Confirmation never deletes an object.
- Completion is recorded only after a complete site summary. The persisted queue
  survives app restart; retries reconstruct the deterministic manifest, obtain
  fresh capabilities and resume from the first unconfirmed part. Re-scoring the
  same source replaces its stale queued snapshot and cancels superseded work;
  a late completion removes only its own job, never the replacement.
- Network requests have 90-second deadlines. Idempotent controls get at most
  three tries with exponential backoff; ambiguous PUTs return to start on the
  next worker attempt. Background retries back off from one to 30 minutes,
  with at most three failed raw attempts across wakes/restarts. Terminal raw
  refusals and a missing source stop immediately. Night-only transient failures
  do not count against that raw failure budget.

## Current site boundary and acceptance

Raw transport follows PR #4 plus PR #7 (W11), starting from site commit
`5c46811` and the approved subsequent per-part raw identity amendment. The
updated site PR must be merged before this amended manifest is used.
Night transport uses PR #2's empty `upload-url` POST, gzip PUT, receipt cookie
and `{path}` confirmation. **That site's night routes still require a browser
session, not a device token. W6 must add device admission before a linked app can
successfully publish a night file.** Tests separate the admitted-session
transport path from the actual device-only `401` boundary; they do not pretend
that W6 is implemented.

Local tests use synthetic bytes and `httptest` routes. Site PR #4 merged as
`b1b0ff7`, so live raw-upload proof can now run against the test project; migration
0026 is applied to the **test project only**, not production. No live desktop
upload is claimed here. Device night publication still needs W6. Native Windows
interaction and the composed R10 writer call need their own acceptance; Linux
race tests and jsdom are not that proof.

## W11 lifecycle and retry contract

- `POST /api/raid-logs/upload/abandon` sends exactly `{rawHash}` with the linked
  device credential; success is `{rawHash,status:"abandoned"}`. Opt-out,
  supersession and giving up on a pending raw upload schedule this control.
  Retirement is persisted before cancellation; a late old completion cannot
  remove its replacement. Normal app shutdown retains resumable work instead.
- Abandon is idempotent and best-effort: one automatic request, a **10-second**
  cleanup deadline, and safe failure logging without a retry loop. A local
  per-hash tombstone is written before sending. Repeated clicks/restarts cannot
  re-upload an abandoned hash. A locally confirmed complete raw is not abandoned.
  Failed cleanup can leave a pending row and an occupied open-upload slot.
  The site's six-hour stale-input readiness exclusion does not release that
  slot. Abandon does not delete objects or refund daily quota reservations.
- **Abandonment is terminal on W11.** An abandoned raw hash cannot be restarted,
  even after re-enabling uploads or re-scoring identical raw bytes. Stopped queue
  snapshots remain local but are not scheduled and do not block other ready
  jobs; re-scoring the source replaces its snapshot. Original log files remain
  untouched.
- HTTP **429 `{error:"quota_exceeded"}`** is not an upload capability and gets
  no immediate control retry. The linked member's entire local queue pauses for
  **six hours**. The deadline survives restart; explicit retry, new enqueue and
  toggling uploads do not bypass it. Only explicit abandon cleanup can still run.
  The exact notice is:

  > The guild site's upload limit is reached for today; Relax Coach will try again later.

  The site enforces three pending raw uploads per member and a 4 GiB/day
  capacity-reservation ceiling (50 MiB per unconfirmed attempt key). Abandon does
  not refund reservations; the next six-hour attempt may receive another quota
  refusal and wait another six hours.
- Finish remains `POST /api/raid-logs/upload/finish`, exactly `{rawHash}`. A
  budgeted **503** is `{error:"try_again",retry:true,message:"try again",progress:
  {verifiedParts,totalParts,verifiedRawBytes}}`; busy/backend replies can omit
  progress. Only bounded numeric progress is displayed, not provider text.
  Retry the same finish without another start, confirm or PUT. Backoff is
  **5, 10, 20, then 30 seconds** (30-second cap). Stop after **eight consecutive
  non-advancing responses**, **63 total finish calls**, or **one hour**, whichever
  comes first; advancing part checkpoints reset only the non-advancing counter.
  Exhaustion stops the job and schedules abandon. The queue remains durable
  during verification, and the site owns the durable part checkpoint.
- `invalid_checkpoint` and other backend 5xx errors remain retryable without
  discarding immutable attempt keys. Raw start/confirm/success response shapes
  are otherwise unchanged. Worker `sourceResults`, receipt signing and worker
  pack changes are deliberately not desktop features.

Refusal decoding, safe-code allowlisting, retry classification and user-facing
error text remain together in `upload/client.go`.

**Depends on site PR #7 being merged and 0026/0028 applied before real use.**
**Not tested: native Windows, a live upload to production.**
