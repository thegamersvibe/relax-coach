# Worker score publication (frozen contract, S2 S-C)

Written for the app slice A3 (the raid worker's score mode); the site slice S-C implements it.
Based on site main `a4a5d82`: the `score/*` worker routes (`handleScoreJob` in
`src/lib/companion/raidScoreJobs.ts`, migration 0035) and the merge path's `upload` start/confirm/finish.
The prep change in `feat/raw-prep-excerpt` `62a1a02` (`score/source` parts sliced to `partCount`,
optional `prep`) is assumed. Change this only when both lanes agree, then copy the fixtures again
into both repos' tests. The app copy is `desktop/internal/raidworker/testdata/score-publish/`, byte-identical.
The fake site in `score_mode_test.go` serves it.

## Amended after review (S-C, 2026-12-10)

Both lanes copy the fixtures again (`score-release-request.json`, `score-release-response.json` are new;
no existing fixture's bytes changed).

1. **`restart` deletes the stale pack reservation (B1).** The frozen text set the worker's pending pack row
   `abandoned` with `deleted_at`. That row keeps its key `(night_id, revision)` (0026:66) and `start`
   refuses any existing pack row whose `deleted_at` is set (0028:396-398), so restart then start
   conflicted until retention; and retention never claims an `abandoned` pack row (it selects `pending`
   or `complete` ones, `raidLogRetention.ts:111`), so the reservation and its objects would have stayed
   forever. Now restart **deletes** those pack rows and moves every one of their object keys (and the
   merged row's keys) to the merged row's `retired_keys`; retention removes retired keys by exact path
   (`raidLogRetention.ts:131-137`) and `start` keeps them when it re-admits the row (0028:402-407). The
   merged row stays (status `raw_hash_mismatch`, `terminal_at` set) as the audit trail, and the next
   `start` from the same worker is admitted as a first start. Its `bundle` is kept, not cleared as the
   frozen text said (a merged row must carry one, 0026:30-31); that `start` replaces it. The worker client
   does not change.
2. **New operation `score_release`** (see its section): hands back a lease the worker did not act on,
   without spending an attempt. `score/jobs` already takes `{"limit": 1..10}` (default 10); a worker that
   wants one job at a time sends `{"limit": 1}`.
3. **`score_finish` over an existing pack key**: see check 6 in `score_finish`.
4. **A server-scored night is never silently replaced** while the switch is on: the app confirm answers
   `409 server_scored` (as frozen) and so does the merge path's upload `finish` for that night. With the
   switch off (rollback), both replace it again and the night becomes `scored_by = 'app'`.
5. **`superseded` counts only jobs finished through `score_finish`** (`published` or `kept_app_night`),
   never a job a shadow worker settled `done` through `score/result`.
6. **Oversized publish**: `score_publish` answers `413 night_too_large` when `night.bytes` is over 8 MiB
   or `night.rawBytes` over 32 MiB (the existing fixture `response-413-night-too-large.json`).
7. **Fixture fight id**: `score-publish-request.json` used the fight id `"f1"`, which `PackManifestSchema`
   (the field rule above) refuses: a pack fight id is 64 lowercase hex, optionally `:<n>`, or `start:<n>`.
   The fixture now uses `"f1f1…f1"` (64 characters), and `score-publish-response.json` its fight path
   accordingly. The site answers `400 invalid_control` to the old bytes. No worker code changes (the worker
   sends real pack ids); the app copy of the two fixtures needs the same edit.
8. **`score_finish` repeats**: a repeat for an attempt that already finished answers the same 200 even after
   the switch was turned off or the lease ended (the job is `done`, so the fence cannot pass any more).
9. **`publish_disabled` is not settled**: the refusal table said the worker settles `failed publish_disabled`,
   while Admission says the job is not settled. Admission holds: the worker sends no `score/result`, leases no
   more jobs this run, and the job's lease runs out (it was started, so it is not released). `publish_disabled`
   is no longer in the list of codes the worker sends.
10. **`score_release` refuses a started job: `409 job_started`.** `score/source` records the start of the
    lease's attempt on the job; once the attempt read its source, or has a `score_publish` row, release answers
    `409 job_started` (fixture `response-409-job-started.json`). The lease stands and runs out as usual.
11. **At most three releases per job: `409 release_limit`.** A fourth release answers `409 release_limit`
    (fixture `response-409-release-limit.json`). The job is not failed: the lease stands, and its expiry
    spends the attempt as usual.
12. **The fence before the kill switch.** `score_publish` and `score_finish` check the fence (`stale_attempt`,
    then `lease_lost`) first and the switch second: a stale or foreign call answers its 409, only a live lease
    gets `403 publish_disabled`. A job with no `lease_until` fails the fence (`lease_lost`), release included.

Four worker operations plus one app-route refusal:

| Operation | Route | Kind | Part |
|---|---|---|---|
| `score_night` | `POST /api/raid-logs/worker/score/night` | read-only | **S-C.1**: no migration. Must be live before the worker runs in `shadow` on prod (G step 1). |
| `score_publish` | `POST /api/raid-logs/worker/score/publish` | issues upload capabilities | S-C |
| `score_finish` | `POST /api/raid-logs/worker/score/finish` | saves night + pack, settles the job | S-C |
| `restart` (upload action) | `POST /api/raid-logs/worker/upload` `{"action":"restart"}` | releases the worker's own incomplete merge reservation | **S-C.2** (the D1 fix needs it, see below) |
| `score_release` | `POST /api/raid-logs/worker/score/release` | hands back an unused lease; no attempt spent | **S-C.2** (amended) |
| app night confirm | `POST /api/raid-nights/confirm` | refusal `409 server_scored` | S-C |

## Admission (all worker operations)

The same rules as `handleScoreJob`:

- `Authorization: Bearer <raid_logs service token>` only. A session cookie or device token is never accepted.
- The body is a JSON control body parsed with a strict schema. An unknown key gives `400 invalid_control`.
  It is at most 16 KiB (`CONTROL_MAX_BYTES`), **except `score_publish`, which carries a pack manifest and
  allows 1 MiB, as `worker_upload` does** (`raidLogRoutes.ts:118`). The worker sends at most 256 KiB, as for `start`.
- Every answer carries `Cache-Control: no-store`.
- Errors are `{"error":"<code>"}`. `try_again` also carries `"retry":true,"message":"try again"`.
- `401 unauthorized` or `401 revoked` for a missing or bad token, exactly as today.
- Field formats:
  - `jobId`: a UUID.
  - `attempt`: an integer 1..3.
  - Hashes: 64 lowercase hex characters.
- **Fence on every call except `restart`** (`score_release` included): the job is `running`, its `lease_worker` is the caller, and its `lease_until` is later than now. Otherwise the answer is `409 lease_lost`. If the attempt is lower than the job's current attempt, the answer is `409 stale_attempt` (checked first).
- **Kill switch**: settings row `server_scoring_publish`, default false. While it is false, `score_publish` and `score_finish` answer `403 publish_disabled` to a call that passed the fence (amendment 12). Nothing is written, and the job is not settled. `score_night`, `score_release` and `restart` ignore the switch.

`publish_disabled` is the only 403 a worker must not treat as an auth failure. The worker reads the
body of every 403 and maps only `{"error":"publish_disabled"}` to it; any other 401/403 stays
`worker_auth_refused`.

## score_night (S-C.1, read-only)

Request: `{"jobId": uuid, "attempt": int}`. Fixture `score-night-request.json`.

Response 200, both keys always present:

```
{ "night": null | { "contentHash": hex64, "scoredBy": "app" | "server",
                    "bytes": int, "file": NightFile } }
```

- `night` is `null` when the job's `nightId` has no stored `raid_nights` row (kind `raid`, not
  deleted). Fixture: `score-night-response-none.json`.
- Otherwise, `file` is the stored night rebuilt in the night-file shape the strict reader accepts:
  - `night_data` with `players` set back to `{ log_name: player_data }` from `raid_night_players`;
  - `contentHash` is the row's `content_hash`;
  - `scoredBy` is `raid_nights.scored_by`; it is `app` until the S-C migration adds the column;
  - `bytes` is the UTF-8 length of `JSON.stringify(file)`;
  - fixture: `score-night-response-stored.json`.
- `bytes` is at most 32 MiB (`NIGHT_MAX_DECOMPRESSED_BYTES`). A larger stored night answers `413 night_too_large`.
- Use: the worker only diffs this field by field against its own night (shadow). It never republishes it and never trusts it for identity.

## score_publish (S-C)

Request (fixture `score-publish-request.json`):

```
{ "jobId": uuid, "attempt": int, "sourceSnapshot": hex64,
  "night":  { "sha256": hex64, "bytes": int, "rawBytes": int },
  "pack":   PackManifest,
  "scored": { "engine": string, "rulesRevision": int | null, "baselineVersion": string | null },
  "sourceResults": [ { "rawHash": hex64, "status": "verified" | "dropped" }, ... ] }
```

**Fields**

- `sourceSnapshot`: the value `score/source` returned for this lease. If the night's current
  `raid_log_merge_snapshot` (the 0035 `source` value) differs, the answer is `409 sources_changed`.
- `night`: the gzip night object.
  - `sha256` and `bytes` describe the compressed object; `bytes` ≤ 8 MiB (`NIGHT_MAX_BYTES`).
  - `rawBytes` is its decompressed size, ≤ 32 MiB.
- `pack`: the merge path's `PackManifestSchema`. The worker always sends format 2 with `extras: []`.
  - `revision` must equal the night file's `contentHash`; `score_finish` checks this after reading the night.
  - The fight object count and `totalBytes` limits are the merge path's.
- `scored`: provenance for the S-C migration columns.
  - `engine` is 1..64 printable ASCII characters, stored as `scored_engine`.
  - `rulesRevision` is stored as `scored_rules_revision`; `null` means built-in rules.
  - `baselineVersion` matches `^\d{4}-\d{2}-\d{2}\.[1-9][0-9]*$` or is `null`, and is stored as `scored_baseline`.
- `sourceResults` (**required**, amended 0043): one entry per source `score/source` issued for this
  lease, in issued order, 1..201 entries (`MERGE_SOURCE_MAX`). `verified`: the worker matched the source
  to the night and scored it; `dropped`: the worker evaluated it and it is another raid (a stray log).
  A raw hash mismatch is not a status: the worker fails the job before it publishes. The site refuses
  `409 sources_unverified`, before anything is written, when the reported hashes are not exactly the
  issued set (one missing, one extra, one repeated), when none is `verified`, when a merged input (the
  night's stored merged raw, a baseline) is reported `dropped`, or when a log the night already covers (its
  `source_hashes`) is reported `dropped`. The results are stored with the request;
  `score_finish` reads them from there.
  - A publish without `sourceResults` is `400 invalid_control`. `score_publish` is refused
    (`403 publish_disabled`) while `server_scoring_publish` is off, and a worker that sends
    `sourceResults` is deployed before it is switched on.

Response 200 (fixture `score-publish-response.json`):

```
{ "jobId": uuid, "attempt": int, "attemptKey": uuid,
  "nightUpload": { "path": string, "state": "missing" | "uploaded", "signedUrl"?: string, "maxBytes": int },
  "packUploads": [ { "sha256", "bytes", "part": int, "path": string,
                     "state": "missing" | "uploaded", "signedUrl"?: string } ],
  "expiresIn": int }
```

**Upload slots**

- Every object goes under a **fresh attempt key** per `(jobId, attempt)`:
  - the night: `score/<nightId>/<attemptKey>/night.json.gz`;
  - the pack: `nights/<nightId>/<revision>/<object>-<attemptKey>.gz`, or any other unique path.
  - A new attempt never reuses an earlier attempt's paths. This is why D1 cannot occur on this path.
- `packUploads` lists the browse object first (`part` 0), then each fight in manifest order. Each
  entry's `sha256` and `bytes` equal the manifest's object.
- `signedUrl` is present only when `state` is `missing`. It is a Storage signed upload URL, used with
  PUT, `Content-Type: application/gzip`, and no Authorization header.
- `expiresIn` is in seconds, as for `start`.

**Repeats and limits**

- A repeat call with the **same** attempt and a byte-equal request answers the same `attemptKey` and
  paths. Its states reflect what Storage holds.
- A different body for the same attempt answers `409 upload_conflict`.
- Nothing is published, and no `raid_night_packs` row is written, before `score_finish`.
  Reservations from an attempt that never finishes go to retention's `retired` inventory.
- `score_publish` counts toward no member quota.

## score_finish (S-C)

Request: `{"jobId": uuid, "attempt": int}`. Fixture `score-finish-request.json`.

**Checks, in this order** (the fences above come first):

1. Every object in the attempt is present with its declared `bytes` and `sha256`. Otherwise
   `409 parts_pending`; the job is not settled.
2. The night is read with the **same strict night reader** the app upload uses (`nightUpload.ts`
   confirm, size limits included). If it refuses, the answer is `422 night_invalid`.
3. The file's `nightId` must equal the job's `nightId`, otherwise `409 night_identity`. The pack
   `revision` must equal the file's `contentHash`, otherwise `422 night_invalid`.
4. A later job for the same night (created after this one) that already **finished through
   `score_finish`** gives `409 superseded`. A job settled `done` through `score/result` (shadow) does not
   count. The site settles this job `failed` with `superseded`, as 0035 `result` does.
5. `sourceSnapshot` is compared again. A difference gives `409 sources_changed`. The stored
   `sourceResults` are checked again against the issued set as at publish (amended, 0043); an attempt
   that fails, or was stored without them, gives `409 sources_unverified` and nothing is written.
6. A `raid_night_packs` row already holding `(nightId, revision)`: if it is `complete`, not deleted and
   its manifest equals the published one, it stays as it is (its objects are byte-equal by sha256) and
   the attempt's pack objects are retired; any other existing row (a pending merge reservation, a
   deleted row, another manifest) gives `409 upload_conflict`, nothing is written and the job is not
   settled (the worker settles `failed upload_conflict`).

**The no-regression rule.** The server night replaces a stored app night only if **either** the job's
reference raw carried a prep excerpt, **or** the stored app night has preparation's stock unmeasured.
Otherwise nothing is saved, and the job settles `done` with the note `kept_app_night`.

**On success, in one transaction:**

- the night is saved through the night-save function, with `scored_by = 'server'` and the `scored`
  columns from `score_publish`. Its provenance comes from the **verified** sources the worker reported
  (amended, 0043), expanded to original coverage as the merge path's `finish` does (a merged input
  contributes its `source_hashes`); `dropped` sources are recorded as evaluated, never covered:
  - two or more originals: a merged night, with the columns the merge path's `finish` writes:
    `source = 'merged'`, `source_log_count` and `source_hashes` from the originals,
    `evaluated_source_hashes`, and `uploaded_by` null. No merged raw is stored on this path, so the
    night's raw-log row is left as it is: while it holds the merge path's merged raw, that raw stays the
    night's baseline for the logs it covers (its own `source_hashes`), and the night's other logs are
    issued beside it;
  - one original: `source = 'single'`, `uploaded_by` set to **that verified original's** uploader
    (never the job raw's: the job raw can be the dropped one), with only the dropped sources in
    `evaluated_source_hashes` (never its own); a night the merge path saved as merged keeps its
    provenance and uploader;
  - a dropped single original is terminal (`dropped`, no longer issued) once every night it declares
    has evaluated it as nonmatching, as the merge path's `finish` does; a log that belongs to another
    night it declares stays issued there, and a log that is a night's verified source is never
    terminal (the night file's `sourceLog` is not consulted: score mode writes there the hash of the
    night's trimmed bytes, not of an issued source);
- the pack row is stored with `worker_id` set to the token and `status` `complete`;
- the job is settled `done`;
- then the attempt's Storage objects are retired, as confirm does.

Response 200:

```
{ "jobId": uuid, "status": "done", "outcome": "published" | "kept_app_night",
  "nightId": hex64, "contentHash": hex64 }
```

Fixtures: `score-finish-response-published.json` and `score-finish-response-kept-app-night.json`.
A repeat call for an attempt that already finished answers the same 200 (idempotent).

**After a successful `score_finish` the worker never calls `score/result`; the job is already settled.**
After `night_invalid`, `night_identity`, `parts_pending`, `sources_changed` or `sources_unverified`, the
worker settles the job itself with `score/result` `failed` and that code.

## Refusals (all fixtures in this folder)

| Status | Body | Operations | Worker reaction | Fixture |
|---|---|---|---|---|
| 400 | `invalid_control` | all | protocol error, settle `failed site_protocol_invalid` | `response-400-invalid-control.json` |
| 403 | `publish_disabled` | publish, finish | no settle (see Admission); lease no more jobs this run; the started job's lease runs out | `response-403-publish-disabled.json` |
| 404 | `not_found` | all | job gone; no settle | `response-404-not-found.json` |
| 409 | `lease_lost` | all except restart | publish nothing more, no settle (the lease expires and 0035 re-queues it) | `response-409-lease-lost.json` |
| 409 | `stale_attempt` | all except restart | same as `lease_lost` | `response-409-stale-attempt.json` |
| 409 | `job_started` | release | do not release; the lease stands and runs out (amendment 10) | `response-409-job-started.json` |
| 409 | `release_limit` | release | do not release; the lease stands and runs out (amendment 11) | `response-409-release-limit.json` |
| 409 | `sources_changed` | publish, finish | settle `failed sources_changed` | `response-409-sources-changed.json` |
| 409 | `sources_unverified` | publish, finish | settle `failed sources_unverified` (amended, 0043: the reported `sourceResults` are not the issued set, none is verified, a merged input is dropped, or a log the night covers is dropped) | `response-409-sources-unverified.json` |
| 409 | `upload_conflict` | publish, finish | settle `failed upload_conflict` | `response-409-upload-conflict.json` |
| 409 | `parts_pending` | finish | settle `failed transfer_incomplete` | `response-409-parts-pending.json` |
| 409 | `night_identity` | finish | settle `failed night_identity` | `response-409-night-identity.json` |
| 409 | `superseded` | finish | no settle (the site settled it) | `response-409-superseded.json` |
| 413 | `night_too_large` | night, publish | night: shadow writes its own night and pack and settles `failed night_too_large`; publish: settle `failed night_too_large` | `response-413-night-too-large.json` |
| 422 | `night_invalid` | finish | settle `failed night_invalid` | `response-422-night-invalid.json` |
| 503 | `try_again` / `unavailable` | all | retry later: no settle, the lease expires | `response-503-try-again.json` |
| 409 | `server_scored` | **app** `POST /api/raid-nights/confirm`; the merge path's upload `finish` | (the app, not the worker) an app night upload for a server-scored `nightId` while the switch is on. The merge path's `finish` answers the same body; the worker retires that publication (reason `server_scored`, reported in `retired`, never merged), sends no further `finish` for it, and holds the night for one day so `waiting` does not trigger a rebuild in the meantime. Only `finish` maps this code; any other worker call that answers it is a protocol error | `app-confirm-409-server-scored.json` |

`kept_app_night` is not a refusal. It is the 200 `outcome` above.

## score_release (amended after review)

Request: `{"jobId": uuid, "attempt": int}` (fixture `score-release-request.json`), the usual fence
(`stale_attempt`, then `lease_lost`; `not_found` for a missing job). It ignores the kill switch.

Response 200: `{"jobId": uuid, "status": "released"}` (fixture `score-release-response.json`).

- In one transaction the job goes back to `queued` with `attempts` one lower (the attempt this lease
  counted is handed back), `lease_until` null (leasable at once); `lease_worker` keeps the last holder.
- If the night already has a queued job meanwhile (an upload enqueued one), the released job is closed
  `failed` with `released_superseded` instead; the queued job covers the night. Still 200 `released`.
- A second call answers `409 lease_lost` (the job is no longer running); the worker takes that as released.
- After the fence: `409 job_started` once the lease's attempt called `score/source` or `score_publish`, then
  `409 release_limit` when the job was already released three times. Neither changes the job; the worker
  keeps no lease locally and the lease runs out (amendments 10, 11).
- **Worker obligation**: release only a lease it has not acted on, i.e. before any `score_publish`. A
  released job is leased again with the same attempt number, so a call left over from the released lease
  could pass the fence; the worker drops the lease locally before calling release. `score/source` starts the
  attempt (release then answers `job_started`); `score_night` before a release is harmless.

## score/result failure codes the worker sends

The site already accepts any code matching `^[a-z][a-z0-9_]{0,63}$` except `lease_expired`,
`expired_superseded` and `superseded` (0035:177). **S-C needs no new list.** These are the codes the
worker A3 sends, for the officer status line and the alert cron:

`pipeline_night_mismatch`, `pack_build_failed`, `pack_limit_exceeded`, `memory_ceiling_exceeded`,
`engine_input_budget_exceeded`, `night_identity`, `no_published_night`, `night_too_large`,
`raw_hash_mismatch`, `sources_changed`, `sources_unverified`, `no_sources`, `source_limit`, `part_integrity_failed`,
`transfer_incomplete`, `site_protocol_invalid`, `upload_conflict`,
`night_invalid`, `retry_required`, `stored_night_unavailable`.

## S-C.2: upload action `restart` (D1)

**Why.** The merge path's `start` keeps a worker's pending merged row with its first `bundle`.
- A different bundle for the same `rawHash` answers `409 upload_conflict` while the row is not
  `complete` (0028:458-459).
- A pack row with the same revision but a different manifest conflicts too (0028:396-398).
- No worker action can release that reservation; only retention frees it, after 7 days
  (`raidLogRetention.ts:111`).

A new worker build makes a different pack (its engine label is in the pack). So do officers' new rules
or a new baseline saved between runs (the rebuild uses the run's current `score_config`). Either way, an
in-flight merge started under the old build or config can never be finished or rebuilt by the new one.

Request: `{"action": "restart", "rawHash": hex64}` on the existing `upload` route (the
`raid_log_store` worker actions). Fixture `upload-restart-request.json`.

**Allowed** only for the caller's own `source = 'merged'` row whose `status` is `pending` (not
`verifying`, not `complete`). In one transaction:

- every object key moves to `retired_keys`, as the `raw_hash_mismatch` reset does (0028:396-405);
- `confirmed`, `raw_sizes`, `finish_state`, the lease and the attempt state are cleared; `bundle` stays
  (amended: a merged row must carry one, 0026:30-31) and the next `start` replaces it (0028:403);
- every `raid_night_packs` row with that `upload_raw_hash` and this `worker_id` whose status is not
  `complete` is **deleted** (amended: not set `abandoned`), and all its object keys (live and retired)
  move to the merged row's `retired_keys`, so retention removes the objects by exact path;
- the merged row is left `raw_hash_mismatch` with `terminal_at` set (the audit trail), which the next
  `start` from the same worker admits exactly as a first start (0028:402-409), with fresh keys and any
  valid bundle. A second `restart` before that `start` answers the same 200.
- `restart → start → score_publish/finish` therefore meets no reservation; the site's SQL replay proves it.

Response 200: `{"rawHash": hex64, "status": "restarted"}`. Fixture `upload-restart-response.json`.
It is idempotent: with no row left, the answer is `404 not_found`, which the worker also takes as
restarted.

**Refused:**

- `403 forbidden`: another worker's row, or not a merged row;
- `409 upload_conflict`: the row is `verifying` or `complete` (nothing to restart);
- today's site answers `400 invalid_action` (fixture `response-400-invalid-action.json`).

**Worker use (A3, D1).** It is called only on resume, when `finish` answers `parts_pending` for a
`pending.json` entry built by a different worker build or under a different score config. The entry
records `engine` (the worker version) and `config` (rules revision + sha256 and baseline version + sha256
as applied); an entry missing either is treated as different. The worker rebuilds the night, calls
`restart` after the rebuild and before `start`, then starts afresh. The route's semantics do not change
with this; only the worker's reasons to call it widened. If the site answers
`400 invalid_action` (S-C.2 not deployed), the worker drops the entry and lets the night return through
`waiting`. That start still meets the stale reservation and journals `upload_conflict` until retention
frees it. Until S-C.2 is live, WORKER.md's "drain pending.json before switching binaries" deploy rule
stays.
