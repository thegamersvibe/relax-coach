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
  each compressed part's SHA-256/length, nonempty night identities and logger.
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
  next worker attempt. Background retries back off from one to 30 minutes.

## Current site boundary and acceptance

Raw transport is pinned to the fixed PR #4 contract at site commit `1539b85`.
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

A later W11 site change is planned for abandon, quota refusal and resumable
finish progress. It is not implemented here. Refusal decoding, safe-code
allowlisting and user-facing messages stay together in `upload/client.go`; adapt
that mapping when W11's final contract is available rather than guessing it now.
