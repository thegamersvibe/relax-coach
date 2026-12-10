# Raid worker (one-shot, Linux)

`desktop/cmd/raid-worker` is a standalone, static-capable Go client for the site's
`/api/raid-logs/worker/*` contract. It shares the decoder, fight engine, scoring,
and canonical night writer; it does not import the desktop UI. This branch is
based on main `7931528` (including #79 and #81) and uses `fights.Stream` and
`score.Night` directly. Site contract: PR #7 at `3ab6f54`. No additional engine
change or dependency is introduced by the worker.

## Scope and release gates

Whole-file verification is streaming and usable independently of merging. The
site owns inline-vs-worker eligibility: the current hybrid contract verifies one
or two current-manifest parts inline and queues more than two parts, plus legacy
stored manifests that lack raw-part proof. There is no worker-side size
threshold or attempt to steal the site's internal leases.

Initial merges select the reference by exact night identity, advanced logging,
most complete boss fights, highest mean coverage, then lowest raw SHA-256.
Growth replies additionally carry `role: "baseline"` and original-root `coverage`.
That baseline must verify and contain the night; it cannot be dropped. Its bytes
form the output frame. For each matching complete boss fight, strictly higher
mean per-fight coverage selects a replacement segment only if every prior decoded
damage/healing/death event (ignoring clock/offset fields) is still represented with
at least its old multiplicity. Changed logger-specific fields conservatively keep
the baseline rather than assume equivalence. Equal/weaker fights and
all bytes inside the retained night range but outside replaced boss segments
stay unchanged from the baseline.
Replacement timestamps interpolate between the source and baseline encounter
endpoints. Reparse the result and require each selected fight's decoded damage,
healing and death sequence to match; otherwise fall back to the baseline.

This is conservative whole-fight selection, **not** an event-level union of trash,
partial fights or unanchored events. No missing segment is invented. Overlapping
but nonidentical night identities are dropped. The site expands verified baseline
coverage to its old original hashes and unions verified new inputs transactionally;
the worker must report the baseline as verified, not as an extra original root.

Every publication writes only the selected night's segment, even when an
unchanged reference/baseline or a composition equals one input. Cut at engine
**night boundaries**: immediately after the previous run's last fight/tail line,
or byte zero for the first run, through this run's last fight/tail line. The entire
intervening gap belongs to the **later** night. Copy every byte in that range:
zone changes, summons, advanced pet-owner evidence, aura/combatant rows, other
pre-pull context, trash, partial fights, tails and between-fight bytes. Do not
select an event allowlist or use a calendar-day heuristic. For later segments,
prepend the latest governing `COMBAT_LOG_VERSION` header before the boundary,
recognized by the engine's decoder and copied verbatim. With one file header,
this is the original opening header. Headers already inside the gap also remain
verbatim. No engine changes or synthetic context lines are used.

Reparse and score the exact published bytes before selecting their pack. Require
exactly one matching night and compare the **whole canonical night** with the same
night scored from the whole reference/composed source. Ignore only top-level
`contentHash` and `sourceLog`. Any other difference refuses publication **before
allocation**, with reason `trimmed night differs from source` and the first
lexicographically differing field in `field`. Dictionary keys use sorted ordinal
positions, so diagnostics never include player names, fight IDs or field values.
Name, build, partial flags, ownership, coverage, scores, deaths and all other
fields are guarded, not a selected subset. The new byte identity still belongs
to the re-scored segment, never the whole source.

A changed night identity has its own reason, `night identity changes when trimmed`
(for example, a repeated boss identity numbered across earlier runs). No relabel
or whole-reference fallback is allowed. A summon outside the retained bounds or
a final trash pull whose partial state changes at EOF can still fail the full
comparison; this is an explicit fail-closed limitation, not score loss.

`rawHash` is SHA-256 of the output bytes, `rawBytes` is their length, and
`nightIds` contains only the published night. Deterministic gzip parts and their
raw/compressed digests are rebuilt from the same output file. Every issued input
still receives a verified/dropped result; at least two verified sources remain
mandatory. Output identity is not an extra original root. The pinned site accepts
new derived hashes (`0028_raid_log_hardening.sql:473–478`) while preserving those
provenance minimums (`381–383`, `0026_raid_log_store.sql:30–31`). No site change is
needed for trimming. A later improved composition gets a new output hash; the
site supersedes the current per-night log projection at `0028:739–742` rather than
changing the old hash's immutable manifest.

A 409 `upload_conflict` can mean an already-complete input has the exact output
bytes under different gzip/part descriptors. Refresh the complete-source snapshot
and require unchanged descriptors plus a locally verified matching output hash
and raw byte count. Matching bytes prove the log exists, not that this night was
published: the original's pack may have been built under other rules (an
app upload, or saved rules that differ from the built-in ones). So the worker
asks the public `finish` for the output hash. With a matching original of role
`input`, only `complete` (the worker's own row for that hash finished) counts;
a `baseline` match is handled below. Then it settles as already published:
clear the journal, count one handled merge, and perform no PUT, confirm or
manifest rewrite. `parts_pending` (the worker's own row is still unfinished,
for example an earlier run's start now rebuilt with another pack) is not
proof: the entry stays in `pending.json`, the night fails with
`upload_conflict`, and both show in the run's `failures` and `pending` until a
later run proves it (`overdue` after three runs). Any other finish error is the
night's failure, with the entry kept unless that error retires it. Other
conflicts remain failures. None of this rewrites existing provenance.

`not_found` (the site holds no worker row for the hash) with a matching
original of role `input` means that original is an uploader's own log, in
practice the app's upload of the night, and the site keeps it.

A matching original of any other role is a `baseline`: a worker's earlier
merged output, this worker token's or (before a rotation) another token's.
It is never this publication: start does not answer 409 for the row this
start created. Nor does the 409 imply another worker binary or format: the
same worker and the same raw manifest give a different pack revision under
the original rules than under the saved rules, so the version the site holds
can come from this same build.
The worker first records the collision in the journal entry,
`"conflictReason": "baseline_match"`, then asks `finish` for the hash.
`finish` answers `complete` only for this token's own row, so `complete`
here means this token's earlier version of the same bytes. That version
stays: the entry retires in that same run with the terminal reason
`worker_version_kept`, handled like `app_version_kept` below (reported in
`retired`, removed from `pending.json`, never counted merged, never a
failure, never makes the run nonzero, and the night is held for one day).
Rescoring that night under the current rules is the score-job path's work.
`forbidden` (another token's row), `not_found` or `parts_pending` keep the
entry pending with the night failing as `upload_conflict` under backoff, as
with `parts_pending`. Any other `finish` answer is the night's failure, with
the entry kept (and still flagged). On a later run, reconciliation's `finish`
for a flagged entry settles it the same way: `complete` retires it as
`worker_version_kept` without a rebuild (this also settles entries that
builds which never asked `finish` here kept pending),
`publication_forbidden` and `not_found` retire it as usual, and
`parts_pending` rebuilds it under backoff. A flagged entry is never counted
merged. Only `baseline_match` authorizes that retirement: an entry with any
other `conflictReason` (a later build's) is kept on `complete`, never retired
and never merged, and its night fails as `upload_conflict`. An entry with
neither key and no `startUnacked` (main's and earlier builds' entries) still
settles on `complete`. A 403 from `finish` whose error is exactly
`forbidden` (the site keeps that row for another worker token) concerns that
publication only and never stops the run: on this path the night is `upload_conflict`; on a pending entry's
reconciliation the entry retires as `publication_forbidden` and the night comes
back through `waiting`. Every other 401/403, on `finish` too (`wrong_scope`, an
empty or malformed body), is still `worker_auth_refused` and stops the run:
the entry it concerns stays in `pending.json` as it was, and no further work
is done (no night is started, no entry retired). Retirements already made
earlier in the same run (for example an entry retired on `not_found` before
the 403) are not undone. Pending ages are already counted for the run.

Unacknowledged start (`startUnacked`). The journal entry is saved with
`"startUnacked": true` before `start` is sent, and keeps it until the site
acknowledges that start: an accepted reply (`complete`, or `pending` with
upload keys, saved before any upload) or a 409 whose `originals` read
succeeded and classified the matching original (`input` or `baseline`,
above). A lost reply, a 409 whose reply was lost, a 409 whose `originals` read
failed, and any other start error leave it set. While it is set,
reconciliation does not take `finish`'s `complete` as proof of this
publication: `complete` answers for the raw hash, and that can be this
token's earlier version of the same bytes. The entry is not counted merged,
its night's failure is not cleared and the entry is not removed. Instead the
night is rebuilt as one job, under the same job-slot and backoff rules as
`parts_pending`, and `start` re-establishes the identity: the same manifest
and pack on a complete row answer `complete` (merged once, nothing
uploaded), the same manifest under another pack revision is a re-score
answered `pending` with upload keys (uploaded, finished, merged once), and a
409 is classified as above (`worker_version_kept`, `app_version_kept` or
`upload_conflict`). Other `finish` answers are handled as for any entry.
Entries written by main and earlier builds carry no key and settle on
`complete` as before.

With an input original and `not_found`, the app's version of the
night stays: the worker retires the journal entry in that same run with the
terminal reason `app_version_kept`. It is reported in the run summary's
`retired` (hash and reason), removed from `pending.json` before the run ends,
never counted merged, never retried as a failure, and it does not make the run
nonzero. `retired` cannot name the pack revision the site published for the
kept version: the site's sources reply carries no pack revision, so the worker
does not know it (a site follow-up). The worker has no site action that reports run outcomes, so the run
summary is the record. Rescoring that night under the current rules is the
score-job path's work (the site's score jobs), not this upload journal's.
`publication_stale` (a separate worker change) and the upload `restart` action
do not reach this case: the first fires only when a pending publication's
identity changes, the second releases only the worker's own row, and here
there is none.

The site keeps offering such a night in `waiting` (a 409 changes nothing the
waiting query reads), so the worker marks it in `failures.json`
with reason `app_version_kept` (or `worker_version_kept`) and a re-check
time one day ahead. Until then a run skips the night without a rebuild, a
job slot or a `failures` line, and it is not deferred. After that one
rebuild checks it again (new uploads may change the composition), with the
same outcome unless the site changed. The mark is removed like any failure
once `waiting` no longer offers the night.

A journal entry marked `conflict` by an earlier build (that build kept this
case pending) is rebuilt on its next `not_found`; the original cannot be
re-checked without the rebuild. The rebuild meets the same 409, original and
`not_found`, and retires as `app_version_kept`.

A reply that decides any of this must be unambiguous. A site error reply that
is a JSON object must have unique keys and a string `error`, and finish's
`complete` reply is read with unique, exactly named keys and has no `error`
key. Neither may name `status`, `rawHash` or `error` in another case
(`Status`, `ERROR`), whether beside the exact key or instead of it, and an
error reply may not carry `status` or `rawHash` in any case. Anything else
(duplicate or case-folded keys, an `error` next to `"status": "complete"` or
next to a `rawHash`, `"error": 5`, `"error": null`) is `site_protocol_invalid`,
never `complete` or `not_found`, and the journal entry stays pending, on the
409 path and on reconciliation. On a `finish` 403 such a body is not
`forbidden` either: it is `worker_auth_refused`, which retires nothing.
Unrelated extra fields on `complete` are ignored. This strict refusal
applies to 2xx and 4xx replies only: a 5xx or 429 is `retry_required` whatever
its body says or however long it is (its body is not read). A 2xx/4xx body
that is not a JSON object (a proxy's error page) names no error and keeps its
status class.

## Server-scored nights (409 `server_scored`)

When the site's server-scoring switch is on and a night is already scored by the
site's server, upload `finish` for that night answers 409 `server_scored` (the
same body the app's night confirm gets). The site keeps its version; the
worker's merged night is not wanted. The worker treats it as terminal, on the
merge path (including the `finish` asked after a start 409, above) and when
reconciling a `pending.json` entry alike, whatever the entry's `conflict`,
`conflictReason` or `startUnacked` marks:

* the journal entry is removed and reported in `retired` with reason
  `server_scored`; it is never counted in `merged`, and the run does not fail
  for it;
* `finish` is not sent again for that entry. A pre-r1 hash-only entry (the old
  boolean journal) names no night, so reconciliation cannot hold one; if
  `waiting` offers its night again in the same run and the rebuild yields the
  same output hash, the worker sends neither `start` nor `finish` again, holds
  the night then, and reports the hash in `retired` once;
* the night is held in `failures.json` (reason `server_scored`, attempts and
  `nextRetry` as for any entry) for one day. The site's `waiting` list does
  not look at who scored a night and the refused `finish` changes nothing, so
  the night stays on the list; while the hold lasts the waiting loop skips it
  quietly (no job slot, not counted in `deferred`, not listed in `failures`).
  After a day the night is rebuilt and checked once more, because the switch
  can be turned off again (the night then becomes the app's and an ordinary
  merge applies). Once `waiting` stops offering the night, the hold is dropped
  like any other entry.

Only the exact 409 reply settles a publication, and its body is read strictly:
exactly one JSON object with unique keys and nothing after it, one string
`error` equal to `server_scored`, no case-folded twin of `error`, `status` or
`rawHash`, and no `status` or `rawHash` beside it. Any other 409 body on
`finish` (a duplicate or wrong-typed `error`, trailing data, a decode error, for
example `{"error":"server_scored","error":42}`) is a protocol fault
(`site_protocol_invalid`) and keeps the entry. The same code with another
status keeps today's handling: 401/403 stop the run (`worker_auth_refused`),
5xx and 429 are retried, any other status is a protocol fault and keeps the
entry.

The site's server-scoring switch stays **off** until this handling ships in a
released app and a deployed worker. An older worker treats the 409 as a protocol
fault and re-sends `finish` on every run; an older app shows "unexpected
response" and asks again on every upload.

## Browse pack

Each merge publishes one browse pack with its night (`upload start` carries it
as `pack`): by default a format-2 pack with `extras: []`, with the override a
format-1 pack. The site's worker `start` accepts both (its `PackManifestSchema`
is the union of format 1 and format 2; format 2's extras list has no minimum).
Precedence:

1. `RAID_WORKER_PACK_DIR` set: an explicit operator override, used exactly as
   before (`DirectoryPacks`): the pack must sit at `<dir>/<revision>/` with
   `manifest.json`, `browse.json.gz` and `fight-<id>.json.gz`; a missing pack
   there is `pack_writer_unavailable`, a malformed one `site_protocol_invalid`
   or `part_integrity_failed`. The pipeline is not run. The override reads
   format 1 only, unchanged: its layout has no extras objects, and a manifest
   with `formatVersion` 2 or any `extras` key (even `[]` or `null`) is
   `site_protocol_invalid`. Do not use test envelope fixtures in production.
2. Unset (the default): the worker runs the app's own night and pack builder,
   `internal/raid/pipeline.Build`, on the exact trimmed night bytes it is about
   to publish (no prep report; the run's scoring config, see Scoring config). `pack_writer_unavailable` no longer occurs on this path.
   * The pipeline's night file must equal the worker's own night byte for byte
     (exactly one published night). Otherwise: `pipeline_night_mismatch`.
   * The worker asks the pipeline for format 2 only (`PackFormats: [2]`) with no
     extras registry, so the pack holds the browse object and the fight slices
     and its manifest says `"extras": []`.
   * Any pack error of the pipeline, a build error, no single format-2 pack, a
     pack with extras (a non-empty, missing or null `extras`), or a manifest
     outside the contract shape (unknown field, wrong revision/night, bad fight
     id, duplicate fight id, digest, path or total bytes): `pack_build_failed`.
     A run-budget or memory-ceiling stop during the build keeps its own reason
     (`budget_exhausted`, `memory_ceiling_exceeded`).
   * Contract limits, the app's format-2 limits for base objects
     (`internal/raid/upload/pack-limits.json` `slice` and `base`): each object at
     most 1 MiB gzip and 1 MiB decompressed; the whole pack (all base objects)
     at most 20 MiB gzip and 20 MiB decompressed. Format 2's 64 MiB total and
     4 MiB extra-object limits bind only extras, which this pack never has. A
     pipeline size refusal or any object/total over these: `pack_limit_exceeded`.
   * The pack's `engine` label is the worker build's version
     (`raidworker.Version`, see Build); an unstamped build says `raid-worker-dev`.

Every pack failure is decided before `upload start`: nothing is allocated or
uploaded, and a night is never published without its pack. The codes above are
durable night failures with exit 5; they are deterministic for the same source
bytes, so their backoff is capped at one day like a changed night identity
(see Retry and contract boundaries). Format 1 is not built for worker merges:
it refuses a whole night when a death lies after its fight's logged duration (a
tail death), which format 2 keeps, so such nights now publish. Pack extras
(gear, positions, auras) are not built either; worker nights show the log
browser without extras.

Pipeline temporary files (operator note): while the pack is built the pipeline
keeps each detailed fight in one temporary capture file (`relax-browse-*`, gzip
of the fight's events). It is created inside the merge attempt's own work
directory, `<RAID_WORKER_STATE_DIR>/work-*/`, never in `TMPDIR`: it counts
against the state volume, not a `/tmp` tmpfs or the container's memory. It is
removed when the build returns, the work directory is removed after every
attempt (success or failure), and the startup clean removes `work-*` left by a
killed process. No `TMPDIR` setting is needed for it.

The site validates the pack envelope, not its browser semantics.

The worker's old whole-log event/byte caps are
removed. PR #79 indexes final ownership first, then scores each detailed pull in
a second pass. The worker retains only canonical result projections, offsets,
coverage and per-fight safety hashes. Critical-event containment re-reads just the
two compared spans; no whole-night event multiset survives analysis.

`RAID_WORKER_MEMORY_MIB` defaults to 512 (range 64–8192). The worker sets Go's soft
GC limit to 75% and additionally checks runtime-committed memory (total less
released heap) against 87.5%, freeing reclaimable pages before refusal. It reserves
eight event-array sizes before synchronous detail/death/score work. PR #79's
`MaxFightBytes` is set to 1/32 of the configured bytes: 16 MiB **per pull** at the
default, not per night. Oversized pulls or memory pressure return
`memory_ceiling_exceeded`, no partial analysis and no publication. Source metadata
also stays bounded (100 runs, 400 fights/run, 100 roster members/run).

This is a Go-runtime allocation/admission ceiling, not an OS-enforced RSS/cgroup
limit. Native stacks, race instrumentation and the OS require extra host headroom.
Do not configure it to all available RAM. Production/VPS resource isolation is not
tested; ops should reserve headroom and configure a service/container hard limit.

The opt-in disk-backed scale test processed three 499,614,824-byte invented
40-player sources (baseline plus two inputs) into a 607,914,824-byte composition.
Worker wall time was 469.358 s, sampled peak heap 237,725,576 bytes, sampled peak
runtime-committed memory 286,398,792 bytes. Whole test-child peak RSS was
283,664 KiB (includes fixture preparation, excludes compilation). Raw output and
canonical night matched an independently generated complete source byte-for-byte.
Another lane started a race suite during this measurement; wall time is contended,
not a dedicated-host latency claim. The test supplied a synthetic transport pack,
not the built-in pipeline pack, which this scale test does not measure. Its measured duration exceeds the former four-minute
budget, so the default is now fifteen minutes. Production and the VPS are untested.

## Scoring config (`score_config`)

Every night a run scores uses one config: the officers' saved raid rules and
the hosted foreverlogs baseline, read from the site's worker action
`score_config` (`POST /api/raid-logs/worker/score/config`, the `raid_logs`
token), laid over the built-in files in `RAID_WORKER_RULES_DIR`. When the
site's documents are accepted, it is the same config the app scores with, so
a server night equals the app's night for the same bytes. On a refused
document the two differ (below): the app keeps its last accepted cached copy,
the worker uses the built-in rules or role baselines. It is used for the
night, its pack and every check against the night (merge publication now;
score jobs later).

* One call per run, made on the run's first eligible night (a resumed
  publication or a waiting night) once its sources are read, before anything
  is built or uploaded. The call is not tied to a publication: a run can make
  it and still merge no night (that night fails later, or the call fails). A
  run with no eligible night makes no call.
* The reply names the rules document (`revision`, `sha256`, `body`) and the
  baseline (`version`, `sha256`, `body`), each `null` when none is saved: the
  same rows `/api/companion/raid-rules` and `/api/companion/baseline` serve.
  `sha256` is over exactly the body bytes those routes serve; the worker
  recomputes it. Bodies are at most 256 KiB each (the app's limits).
* Cache: `<RAID_WORKER_STATE_DIR>/score-config/rules.json` and
  `baseline.json` (mode 0600, written by rename of a synced temp file) hold the
  last bodies the site sent. The request names them (`have`); for the same
  revision/version and sha256 the site answers `unchanged` and nothing is
  downloaded again, and `unchanged` is accepted only when it names exactly the
  cached revision/version and sha256. A `null` removes the cached file. A
  damaged cache file is ignored (not named in `have`; the site sends the body
  again). A cache file that cannot be written or removed does not stop the
  run: the night is scored with the documents just fetched, and the summary
  notes `cache_write_failed:rules` or `cache_write_failed:baseline`. A
  `score-config` that is a symlink (or anything but a directory) is refused,
  never followed: nothing is read, written or removed through it, the
  documents are downloaded on every run, and the summary carries both notes.
  The directory is only a cache: deleting it costs one download.
* The rules body goes through the app's hosted overlay from bytes
  (`cfg.LoadHostedFS` over the rules dir, never the app's cache folder); the
  baseline is served as `baseline-forever.json` over the rules dir and loaded
  by the app's loader (`cfg.LoadFS`). The rules dir's own
  `baseline-forever.json` is read only when the site sends no baseline (no
  `score_config`, or none saved): a hosted baseline, accepted or refused,
  replaces it unread, so a damaged local copy does not stop the run.
* A rules document the loader refuses, or whose own revision is not the one
  the site named: the built-in rules score. A baseline the loader refuses, or
  whose own version is not the one named: role baselines only (a
  `baseline-forever.json` in the rules dir is not used either). This is not
  what the app does: the app keeps its last accepted cached rules (and
  baseline) on a refused download and scores with them; the worker never
  falls back to an older document, it falls back to the built-in rules. Neither
  is a failure: the night publishes, and the run's summary says so (below).
* A site without the action (404 or 405, an older deploy): exactly the
  behaviour before it: `cfg.Load(RAID_WORKER_RULES_DIR)`, the built-in rules
  and whatever baseline that directory holds (the shipped `rules/raid` has
  none: role baselines).
* A 401/403 (`worker_auth_refused`) stops the whole run at once, as every
  other worker auth refusal does: no further night is tried, and it is not
  the per-night retry path below.
* Any other site error (5xx/429: `retry_required`; a malformed reply (a
  `body` that is not a JSON string, `null` included: `null` is valid only for
  a whole document), a body whose sha256 differs, or `unchanged` for a
  document the worker does not hold: `site_protocol_invalid`) is not a
  refusal: the night is not scored with a guess, it is deferred and retried
  like any other site failure. The error stands for the rest of the run, so
  later nights of that run are deferred with the same reason, without
  another call.

Known limit (fixed in the A3 change): a publication resumed from
`pending.json` (an earlier run started it and did not finish) is rebuilt with
the current run's config, not the config of the run that started it. If the
officers saved new rules or the site a new baseline between those runs, the
rebuilt pack differs from the one the earlier start reserved, and the site
answers 409 `upload_conflict`. The night is then not published and not counted
merged: it stays in `pending.json` and fails with `upload_conflict` on each run
(the `pending` report marks it `overdue` after three runs) until the site no
longer holds the unfinished row or the config is pinned. This change does not
pin a publication to its config.

The run summary (the one JSON line per run) carries `score_config`:

```json
"score_config": {"rules": "hosted:7", "baseline": "hosted:2026-01-02.1"}
```

`rules` is `hosted:<revision>` or `built_in`; `baseline` is
`hosted:<version>`, `role` (a refused snapshot) or `rules_dir` (the rules
dir's own, as before). `notes`, only when something fell back, holds fixed
codes: `score_config_unavailable`, `no_site_rules`, `no_site_baseline`,
`rules_refused:<revision>`, `baseline_refused:<version>`,
`cache_write_failed:rules`, `cache_write_failed:baseline`. The night file says
the same: its `configVersion` ends in `+rules.<revision>` under hosted rules,
and parts compared with the hosted baseline say
`external:forever-logs:<date>`.

Rollback (operator): this change adds two failure reasons, `app_version_kept`
and `worker_version_kept` (above), two optional `pending.json` fields,
`conflictReason` (written only for a baseline collision) and `startUnacked`
(written while a start is unacknowledged, above), and no `failures.json`
field. An older binary's state reader refuses `failures.json` entries with
either reason: remove them before the rollback (they hold only the one-day
skip). It ignores both `pending.json` fields and reads such an entry as an
ordinary pending one, which a `complete` for its hash would count as merged.
So do not roll back while `pending.json` holds an entry with `conflictReason`
or `startUnacked`: let the drain (Switching worker binaries, below) settle it
with this build, which retires it or rebuilds it under backoff, and never
edit `pending.json` by hand. The older binary reads the rest and
ignores the `score-config/` directory (remove it if you like; it is only a cache). The
older binary scores with the built-in rules and the rules dir's baseline
again. Nights already published under the hosted rules stay published. There
is no worker-side switch to ignore the site's documents: to score with the
built-in rules, roll back the binary (or the officers remove their saved
rules on the site, which the app follows too).

## Build

From `desktop/`:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-X github.com/thegamersvibe/relax-coach/desktop/internal/raidworker.Version=<version>" \
  -o raid-worker ./cmd/raid-worker
```

`<version>` is the worker's build version (e.g. the app release or commit it was
built from). It becomes the `engine` label of every pack the worker builds;
without `-X` the label is `raid-worker-dev`.

Rolling back to a worker build older than the built-in pack: its state reader
refuses `failures.json` entries with the new reasons (`pipeline_night_mismatch`,
`pack_build_failed`, `pack_limit_exceeded`). Remove those entries (they hold only
retry backoff) before starting the older binary. The same applies to a build
older than the server-scored handling: remove `server_scored` entries (each is
only a one-day hold) before starting it.

Rolling back from the format-2 pack to a format-1 worker (a build with the
built-in pack but before format 2): no state change is needed. The format-2
change adds no failure reason and no state field: `pending.json` holds night
identities only and `failures.json` keeps the same reasons, so the older binary
reads both. It then builds format 1 again, so a night with a tail death goes
back to `pack_build_failed` (one-day backoff) and is not published. Nights
already published with a format-2 pack stay published. Before the rollback,
drain `pending.json` as described below: an older binary would rebuild a
pending night's pack as format 1. To retry a tail-death night immediately after
rolling forward again, remove its `failures.json` entry.

Switching worker binaries (any version change, forward or back): drain
`pending.json` first.

1. Stop new scheduled runs: stop the timer (for example `systemctl stop` or
   `systemctl disable --now` on the timer unit; `disable` alone does not stop
   an active timer) or remove the cron entry.
2. Let any worker run already in progress finish. Its exit code does not
   matter: a night the old binary refuses (for example a tail death,
   `pack_build_failed`) makes every run exit nonzero, so "a run that exits 0"
   may never come.
3. Confirm `pending.json` is absent or an empty JSON object (`{}`). If it
   holds entries, start one more run by hand, let it finish, and check again.
   If a publication stays pending, do not switch binaries; report it. A night
   whose app version or earlier worker version was kept (`app_version_kept`
   or `worker_version_kept` in `retired`), or that the site scores itself
   (`server_scored` in `retired`), is not pending: its entry leaves
   `pending.json` in the run that meets it, so it never holds the drain. If the file can't be read, isn't valid JSON, or
   isn't a JSON object (for example `null` or `[]`), do not switch and do not
   edit it; report it.
4. Never edit `pending.json` by hand.
5. Install the new binary and its `rules/raid/`, then re-enable the schedule:
   `systemctl start` the timer unit if step 1 only stopped it, or
   `systemctl enable --now` it if step 1 disabled it (`enable` alone does not
   start it), or restore the cron entry.

Why: the worker version is the pack's `engine` label, so a publication whose
`start` already reached the site holds an incomplete pack row reserved with the
old manifest. A new binary sends a different manifest and gets
`upload_conflict`, so that night can stay unpublished across retries. A
rebuild whose output hash and byte count equal an already verified original is
no exception: the worker counts it merged only when `finish` answers
`complete` for it (above), so an unfinished one of its own stays in
`pending.json`; one with no worker row retires as `app_version_kept`.

Install the binary and a matching copy of `rules/raid/`. Keep TLS CA certificates
on the host. Deployment, service provisioning, and production execution belong to
ops; this change does not perform them.

## Configuration

| Variable | Meaning/default |
|---|---|
| `RAID_WORKER_SITE_URL` | Required HTTPS site origin; HTTP is accepted only for literal loopback test addresses. No userinfo, query, or nonroot path. |
| `RAID_WORKER_TOKEN_FILE` | Required path to a regular, owner-private file containing the `raid_logs` service token and optional trailing newline. Symlinks and group/world permissions are refused. |
| `RAID_WORKER_STATE_DIR` | Required dedicated private state/scratch directory; created with mode 0700. One process per state directory. |
| `RAID_WORKER_RULES_DIR` | Matching `rules/raid` directory (the built-in rules the site's saved rules and baseline are laid over, see Scoring config); required when a merge is offered. |
| `RAID_WORKER_PACK_DIR` | Optional operator override: a trusted pack root used instead of the built-in pipeline pack (see Browse pack). Unset by default: the worker builds the format-2 pack (no extras) itself. The override reads format 1. |
| `RAID_WORKER_BUDGET` | Overall run budget, Go duration, default `15m`. Large merges can outlast the five-minute cron interval; the state lock excludes overlaps. |
| `RAID_WORKER_REQUEST_TIMEOUT` | Per-request/per-part timeout, default `55s`. |
| `RAID_WORKER_MAX_JOBS` | Work limit per run, default `20`, range 1–1000. |
| `RAID_WORKER_MEMORY_MIB` | Go-runtime memory ceiling, default `512`, range 64–8192; see per-pull admission and host headroom above. |

Create/revoke the token using the site's worker-token admin. Install its plaintext
in a new owner-readable file (`chmod 600`); never put the token itself in a cron
line, argument, URL, repository, or environment value. Environment configuration
contains **only the file path**. Logs contain counters, fixed error codes,
content hashes/night IDs and retry deadlines, not player identities, signed
capabilities, provider errors, or credentials.

Rotating the worker token: drain `pending.json` first, with the same steps as
switching worker binaries (above), then install the new token file and
re-enable the schedule. The site keeps an unfinished publication for the
token that started it, so the new token cannot finish or replace it: that
night stays an `upload_conflict` under backoff until the site clears the old
row.

Example `/etc/raid-worker/env` (mode 0600, contains no token plaintext):

```sh
RAID_WORKER_SITE_URL=https://guild.example
RAID_WORKER_TOKEN_FILE=/etc/raid-worker/token
RAID_WORKER_STATE_DIR=/var/lib/raid-worker
RAID_WORKER_RULES_DIR=/usr/local/share/raid-worker/rules/raid
RAID_WORKER_BUDGET=15m
RAID_WORKER_REQUEST_TIMEOUT=55s
RAID_WORKER_MAX_JOBS=20
RAID_WORKER_MEMORY_MIB=512
```

Example cron entry under a dedicated unprivileged account:

```cron
*/5 * * * * umask 077; set -a; . /etc/raid-worker/env; set +a; /usr/local/bin/raid-worker run-once >> /var/log/raid-worker.log 2>&1
```

Ops must create/own the state and log locations, rotate logs, keep time synchronized,
and ensure sufficient scratch space. Processing is serial. Budget for an active
raw spool, retained reference or baseline, selected replacement segments,
composed output and trimmed night output (each independently capped at 2 GiB),
plus at most 60 × 40 MiB of compressed parts
and bounded pack/night outputs. No whole raw file is retained in memory. Do not
share the state directory with another service.

## Dry-run and status

```sh
raid-worker run-once --dry-run
# Also accepted: raid-worker --dry-run
```

Dry-run validates configuration and prints the unexecuted actions. It does not
read the token, create state, contact the site, list/claim work, or mutate anything.
It cannot predict actual queue contents.

| Exit | Meaning |
|---|---|
| 0 | Budgeted batch completed, empty queue, or dry-run. Check counters: successfully persisted mismatches count as handled jobs, not process failures. A max-jobs stop is successful only without an unresolved journal or reported failure. |
| 2 | Usage/configuration/token-file error. |
| 3 | Site refused worker authentication/authorization. |
| 4 | Retry: timeout/cancellation, stale sources, transfer failure, local lock/state problem, or unsettled publication. |
| 5 | Integrity/protocol/membership/parse-budget or memory-ceiling refusal, an override pack missing (`pack_writer_unavailable`), or a built pack refused (`pipeline_night_mismatch`, `pack_build_failed`, `pack_limit_exceeded`). Operator attention is required. |

## Retry and contract boundaries

* Authenticate through `ping`; reconcile the private pending journal first,
  then page `verify_jobs`, then page `waiting` and fetch `originals`. Waiting pages contain up to
  100 candidate nights before readiness filtering: follow `next` even for an
  empty `nights` page, stop at `next:null`, and restart at the first page on the
  next invocation. A cursor is not persisted between polls.
* Admit at most 201 byte sources, including the mandatory baseline (baseline +
  200 originals). A 409 `source_limit` is a terminal skip, counted in the
  `source_limit` summary field; continue to other nights without publication or
  leaving an allocation refusal in the retry journal. Never truncate a source set.
* There is **no HTTP worker claim/lease/renew route**. Confirm/finish own the site's
  internal 120-second leases. The local advisory lock only prevents overlapping
  cron invocations on this host; receipt fencing and immutable site keys handle
  remote concurrency.
* Verify compressed hash/size, every gzip member/CRC, each declared raw-part
  hash/size, and ONE SHA-256 over ordered decompressed bytes. Verify-only jobs
  and merge-source intake accept whole-verified stored legacy omissions without
  inventing `rawSha256`, `rawBytes` or `partsDigest`. Missing raw-part caps use the remaining declared whole-file
  budget (at most 2 GiB), plus one overflow byte. Fully populated current
  manifests still require the exact ordered parts digest and raw-byte sum.
  Report actual length and hash; transport failures and incomplete capped reads
  never become whole-file mismatch reports.
* A successful public verification reply must bind `rawHash`, `status:pending`
  and `wholeFile:verified`. The public finish request remains `{action,rawHash}`;
  `verifiedRawHash` is supplied by the site to its internal finish transaction,
  and `whole_verified` is persisted proof, not a client assertion. Require the
  matching raw identity and `status:complete` before clearing publication state.
  Source membership reports still use `dropped`; the site alone sets terminal
  status/`terminal_at` after every declared night has evaluated a source as
  unusable. The worker neither supplies nor resets that retention timestamp.
* Refresh signed sources between parts only after checking all immutable attempt
  keys/descriptors. Changed attempts restart on the next invocation.
* Start reports every source. Nonmember inputs are `dropped`; a nonmember baseline
  refuses the whole job without publication. A whole-file mismatch is
  reported through the contract's mismatch branch and never published. If fewer
  than two matching sources remain, the contract has no drop-only report route:
  refuse locally rather than allocate an invalid merge.
* Keep `pending.json` private and atomically fsync/rename the output hash, night
  ID and retry age before allocation. The pre-allocation intent is deliberate:
  it survives a lost start reply. The old boolean journal is readable. Never
  persist receipts or signed URLs. Reconcile using the existing public finish
  operation, not an invented status/lease route: validated `not_found`, terminal
  mismatch and invalidated source snapshots retire the local entry, except a
  `not_found` on an entry marked `conflict` by an earlier build, which is
  rebuilt (and retires as `app_version_kept`, above), a `complete` on an
  entry with `conflictReason` `baseline_match`, which retires as
  `worker_version_kept` (above) instead of counting merged, and a `complete`
  on an entry with `startUnacked`, which rebuilds the night instead (above);
  transport failures, malformed replies
  (including duplicate keys or a non-string `error`) and foreign 404/5xx
  replies keep it. `retired` reports the hash and fixed reason. A finish 409
  `server_scored` retires the entry too, whatever its `conflict`,
  `conflictReason` or `startUnacked` marks, but only on a strictly decoded
  reply (see Server-scored nights). Definitive `sources_changed`/`source_limit`
  start refusals clear the intent immediately.
  A live incomplete start rebuilds from its recorded night, independently of
  `waiting`, and obtains fresh `missing`/`uploaded`/`confirmed` descriptors.
  The rebuilt output must match the journal's hash. Resumed transfers consume
  one job, not a finish slot plus a separate merge slot. Reconciliation-only
  settlement and unknown/terminal removals do not consume the job budget.
  Every unresolved entry is reported in `pending`, including on budget exits,
  and makes the run nonzero; after three reconciliation runs it is explicitly
  `overdue:true`. Old entries without night metadata can settle or retire but
  cannot rebuild missing uploads; unresolved ones require operator attention.
  Uploads explicitly disable upsert. The worker never deletes Storage objects.
* Verify-job failures do not stop later verification jobs or independent nights.
  `verifyFailures` reports the failed raw hash/source and fixed reason; the run
  remains nonzero. Fatal authentication, local persistence failure and overall
  cancellation still stop it. Each attempted job uses one job-budget slot.
* Night failures do not stop independent nights. `failures.json` persists night
  ID, fixed reason, optional named difference `field`, attempts, dropped source
  hashes and `nextRetry` in UTC. Backoff starts at one minute and doubles, capped
  at **one day for changed trimmed identity and the pipeline pack refusals**
  (`pipeline_night_mismatch`, `pack_build_failed`, `pack_limit_exceeded`: the same
  source bytes give the same result), **one hour for every other reason**
  (including equivalence differences). Cooling nights spend no job slots; the
  summary repeats their failure/deadline. No reason waits more than a day, so a
  saved `nextRetry` more than two days ahead (a hand-edited file, a clock set
  back) counts as due now: the night is rebuilt and marked again. An `app_version_kept`,
  `worker_version_kept` or `server_scored` mark is no failure: its night is
  skipped quietly for one day, not deferred and not repeated in the summary
  (above). Successful publication, including an
  exact-byte no-op, clears the failure. After a complete successful waiting-page
  traversal, prune failures for absent nights unless a live publication journal
  still needs their retry deadline. Never infer absence from an incomplete page
  traversal or a job-budget exit. The first reconciliation may immediately recover
  an ambiguous start; repeated failed rebuilds honor the same backoff.
  Fatal authentication, local persistence failure or overall cancellation still
  stops the run. `droppedSources` reports nonmember source/night hashes even if
  too few matches remain for a site start; there is still no drop-only site API.
  Both private state files are bounded to 1 MiB and use fsync/rename. R1 reads
  old boolean journals, but an older binary cannot read the enriched records;
  preserve state and explicitly migrate it before a rollback, never silently
  delete unfinished publication intent.
* Control reply capacity is computed from the serialized maximum source shape:
  201 sources × (60 raw parts + optional index), both manifest and download
  descriptors, 100 night IDs, maximum escaped text fields, receipt/framing, and
  25% margin. The resulting budget is 52,117,176 bytes, with one overflow byte.
  Signed URLs and cumulative baseline coverage have no explicit site schema
  maximum; the sizing uses documented allowances of 2048 URL bytes, 256 path
  bytes and 201 coverage hashes per source, not fabricated server limits.
  The maximum-shape HTTP regression admits 37,065,460 bytes and checks exact
  budget/one-byte-overflow behavior. Larger unbounded capability/coverage replies
  can still fail closed and require a contract or paging change.
* The site owns `MERGED_NIGHT_GROWS_ONLY`: no offered work means no merge call.
  A new source is evaluated only when the site offers the grown set with its
  mandatory marked baseline. No local
  source-set subtraction can force a frozen night to rerun.

## External pack layout

```text
<pack-root>/<R10-contentHash>/manifest.json
<pack-root>/<R10-contentHash>/browse.json.gz
<pack-root>/<R10-contentHash>/fight-<fight-id>.json.gz
```

The manifest is the site's version-1 pack envelope (`revision`, `browse`, `fights`,
`totalBytes`). Every regular file must match its compressed hash and byte count;
per-slice compressed/decompressed limits and total 20-MiB limits are enforced.
A pack must be generated from exactly the selected R10 content revision. Missing,
wrong-revision, oversized, or mismatching files do not initiate publication.
