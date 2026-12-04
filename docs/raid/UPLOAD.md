# Guild uploads (R15 / R15b)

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
Mixed inputs and restored queues keep only eligible raid nights.

Off cancels active uploads and prevents subsequent upload, identity and linking
requests. The sole exception is one best-effort abandon control for started raw
work; it sends no log bytes. An unlinked app has no background site requests.
Existing app/addon updating is unchanged.

The device credential stays in `ForeverCoach/guild-upload/device-token` under
the app's user configuration folder. **Windows encrypts it with current-user
DPAPI** (`CryptProtectData`/`CryptUnprotectData`, no machine-wide flag, no UI).
An existing plaintext token is atomically replaced with an encrypted envelope
on first read; migration/decryption failures fail closed. Other platforms retain
the mode-0600 file. Credentials are separate from settings exports and never
appear in page status, browser-open URLs, provider-derived errors or logs.
Storage uses a separate, cookie-free HTTP client with no app Authorization.

## Writer composition

After a composed app successfully writes eligible R10 night files beside its
local HTML, pass their **original bytes and basenames**, plus the source path,
to `nativeBridge.queueRaidUpload(upload.RawInput{...})` or `Manager.Enqueue`.
Do not queue failed writes, boss-less results, or dungeon-only inputs. Group
nights for a source where possible; separate Settings selections also work.
The saved-file action is implemented here. Automatic scoring-to-queue invocation
belongs to the separate writer composition lane; this branch does not add it.

Each input describes one source hash/length and one logger. The source must be
regular, non-empty, at most 2 GiB, and quiet for **five minutes**. Preparation
checks the full byte hash and size; identity, mtime and size are rechecked before
each part and finish. This is a quiet-time heuristic, not a game-process lock.
A changed/missing source is paused with a notice so other jobs can proceed;
a new score supplies fresh metadata. Source files are only opened for reading:
they are never rewritten, moved or deleted, including after upload completion.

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
- Controls have 90-second request ceilings, at most three idempotent attempts,
  and exponential backoff. A Storage PUT instead has a **60-second socket-stall
  timeout** and a generous **30-minute per-part ceiling**. Actual socket reads
  and writes refresh the stall budget; reading ahead into a send buffer does
  not count. Slow, progressing transfers are allowed. Ambiguous PUTs return to
  start/confirm rather than blindly overwriting a capability.
- Same-path work supersedes raw work **only when the raw hash changes**. A
  re-score/second night for the same raw keeps the in-flight transfer and updates
  the night job. Once started, raw manifest inputs stay frozen across restart;
  later night snapshots do not mutate the site's immutable manifest. On raw
  success, updated night work continues without another PUT/start. Late old
  completion cannot remove a different-raw replacement.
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
  Recoverable failures pause after three failed raw worker attempts (or an
  attempt-ending refusal), then restart after persisted, growing cooldowns from
  one to 30 minutes. Ordinary wakes do not bypass cooldowns. Explicit owner
  action can resume sooner, but never bypasses the site quota pause.
- The queue admits at most twenty active jobs. Old stopped snapshots are evicted
  when needed to admit new work; they cannot permanently fill capacity. The
  original source remains untouched even when its queue snapshot is evicted.
- Startup cleans only app-owned `staging/raw-*` directories left by a crash,
  using root-relative operations. Unrelated entries and symlink targets survive.

## Quota and finish

Exact HTTP **429 `quota_exceeded`** has no immediate control retry. It pauses the
whole linked queue, including `/me`, for **six hours**, persisted across restart.
New enqueue, Settings retry and off/on do not bypass it. Explicit abandon cleanup
remains the exception. The exact notice is:

> The guild site's upload limit is reached for today; Relax Coach will try again later.

Finish remains `POST /api/raid-logs/upload/finish` with `{rawHash}`. Resumable 503
`try_again` may include `retry:true` and numeric `verifiedParts`, `totalParts`,
`verifiedRawBytes`. Displayed counters must match the manifest's **exact verified
part-prefix raw length** and never regress. Rising part counts with zero/fake
bytes are not progress. A valid advancing checkpoint resets only the stall count.

Retry **finish only**, with 5, 10, 20, then 30-second backoff. Keep the durable
job and stop the attempt after **eight consecutive non-advancing responses**,
**63 total finish calls**, or **one hour**. Backend 5xx does not re-PUT confirmed
parts. Exhaustion enters the same bounded recovery/cooldown flow, not a permanent
refusal. Optional `wholeFilePending` displays the whole-file phase but cannot
reset the progress budget; absent/unknown optional fields are tolerated.

A persisted `status: "raw_hash_mismatch"` maps through the central refusal map
to an attempt rejection: **the owner may re-upload**. It is neither success nor
a permanent tombstone. The site owns whole-file verification; part hashes and
`partsDigest` cannot substitute for it. Final round-2 site integration must match
its confirmed wire names. Optional worker index/pack production is out of scope.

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

The site rechecks live member/blocked/officer-or-admin admission. A device **401**
clears the rejected link and requires relinking, without an automatic auth loop.
Admission **403** (`forbidden`, `not_member`, `blocked`) suppresses repeated night
attempts until `/me` observes a changed role/identity or a relink occurs; the
permission memo survives restart and is scoped to the credential's hash, not
night content. Raw-member upload permissions are unchanged. Other refusals keep
safe codes/text; response JSON from the site requires `application/json`.

## Dependencies and acceptance

**Merge site PR #7 and apply 0026/0028 before real raw use. Deploy site PR #8 for
device night publication.** R10's writer has no direct code dependency here;
automatic writer invocation needs the separate composition lane. No site code,
production database, installer, release, or source log is changed by this branch.

Synthetic Go/HTTP/jsdom tests and a Windows cross-build are not native acceptance.
The Windows-tagged DPAPI round-trip/corruption test is included but cannot run on
Linux. No live desktop upload, Windows/WebView2 run, or real maximum-size network
upload is claimed. The slow-PUT regression transfers a real 40 MiB synthetic part
with time/rate scaled proportionally from 160 KiB/s; it also proves stall failure.
