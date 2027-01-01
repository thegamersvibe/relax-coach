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
**night boundaries**: immediately after the previous run's last consumed line,
or byte zero for the first run, through this run's last consumed line. The entire
intervening gap belongs to the **later** night. Copy every byte in that range:
zone changes, summons, advanced pet-owner evidence, aura/combatant rows, other
pre-pull context, trash, partial fights, tails and between-fight bytes. Do not
select an event allowlist or use a calendar-day heuristic. For later segments,
prepend the latest governing `COMBAT_LOG_VERSION` header before the boundary,
recognized by the engine's decoder and copied verbatim. With one file header,
this is the original opening header. Headers already inside the gap also remain
verbatim. Trimming changes no scoring, and no synthetic context lines are used.
For a later run whose gap starts outside (after a zone exit), the copy also
prepends the zone context line(s) that put the engine outside. The prefix
scanner makes the engine's inside/outside call for each zone line (ruling
R9d): inside a known zone, a line naming the entered instance again stays
inside whatever its difficulty, so the context is the real exit after it.
Such a
copy does not hold the whole gap. It starts at the first gap line the engine
reads again (a header, a zone line into an instance, or the night's first
fight line). When the previous run's instance was inferred from its first boss
pull (no zone line after the header) and the group left it by an open-world map
line, no source line can put the copy's parser outside again (that pull would
open a boss fight in the copy), so that copy has no zone context.

Preparation buffs that were open when the run began count for it (scoring
1.13.0): a flask drunk in town after the previous raid, or during an outdoor
run. The engine records the lines that opened them (`Run.PrepSeed`). The copy
puts those that lie before its span, and no other skipped line, after the zone
context, verbatim. A flask drunk inside the previous raid, or before a header
that ended it, is not among them. When another map's pull ended the previous
run with no zone line between them, every open buff that a player put on
himself is, one drunk during that run included.

The engine read the other skipped gap lines outside every run. The copy stays
the header, the zone context, those buff lines and one contiguous span of
source bytes; the checks
below still refuse any copy whose night differs from the source's.

Three kinds of buff lines are never put before the span: those of a player who
is in none of the run's pulls, those read after the previous raid when a log
header follows before the run's first line, and those that don't
name the player himself as the caster, when they were read after leaving the
previous raid or another map's pull ended the previous run.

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

A source whose run for the night has an ambiguous clock, or deaths that don't
add up (`NIGHT-FILE.md`; the app pipeline refuses that run too), fails the merge or score job with reason
`ambiguous_run_clock`. The source is never reported dropped and the night is
never published from the other loggers without it; like a changed identity,
the merge retries wait up to a day.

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
failed, and any other start error leave it set. So does a 200 reply that
is neither `complete` nor `pending` with valid upload descriptors (raw and
pack parts matching the proposed manifests, a usable night upload): it is
`site_protocol_invalid`, checked before the acknowledgement is saved.
The 200 start reply is read as strictly as `finish`'s `complete` (below), so
duplicate keys, `status`, `rawHash`, `error`, `uploads`, `packUploads` or
`nightUpload` in another case, or any `error` key beside the status make it
`site_protocol_invalid` too.
While it is set, reconciliation does not take `finish`'s `complete` as
proof of this publication: `complete` answers for the raw hash, and that
can be this token's earlier version of the same bytes. The entry is not
counted merged, its night's failure is not cleared and the entry is not
removed. Instead the night is rebuilt as one job, under the same
job-slot and backoff rules as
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
`not_found`, and retires as `app_version_kept`. Such an entry also predates the
`engine`/`config` identity fields, but `not_found` is no evidence of a row of
ours, so that rebuild never asks `restart` (below).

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
  like any other entry. The hold is one record per night: two pending entries
  for the same night that both get the refusal are both retired (two lines in
  `retired`) and share that record. Each retirement adds one to its attempts
  (capped at 1,000,000), and a hold the night already had keeps its count even
  when its reason was another one, so with no earlier hold that is `retired` 2,
  one hold, attempts 2.

Only the exact 409 reply settles a publication, and its body is read strictly:
exactly one JSON object with unique keys and nothing after it, one string
`error` equal to `server_scored`, no case-folded twin of `error`, `status` or
`rawHash`, and no `status` or `rawHash` beside it. Other keys beside `error`
(a `message`, say) are ignored, as in every error reply: they cannot name a
second code or an outcome. A malformed or unrecognised 409 body on `finish` (a
duplicate or wrong-typed `error`, trailing data, a decode error, for example
`{"error":"server_scored","error":42}`) is a protocol fault
(`site_protocol_invalid`) and keeps the entry; a valid 409 with another known
code, such as `parts_pending` or `sources_changed`, keeps its own handling.
`server_scored` with another status keeps today's handling: 401/403 stop the
run (`worker_auth_refused`), 5xx and 429 are retried, any other status is a
protocol fault and keeps the entry.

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
     (`budget_exhausted`, `memory_ceiling_exceeded`). The run summary's
     `packNotes` gives the refusal's text (`refused`) per night, on the merge
     and the score path. Only the pack writer's fixed texts are shown (a schema
     violation without its field path); any other says `text withheld`.
     Log only: never a state-file field or a site call.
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

### Dated baselines (`eras/`)

A raid night is only comparable with public kills from the same game version.
The rules dir may therefore hold a private folder `eras/`: `index.json` and
the snapshots it names. Each row gives the UTC start times one snapshot covers:

```json
{"schema": 1, "eras": [
  {"from": "", "until": "2026-02-03T20:00:00Z", "file": "a.json",
   "version": "2026-02-01.1", "sha256": "<64 hex>", "kills_through": "2026-02-01T00:00:00Z"},
  {"from": "2026-02-03T20:00:00Z", "until": "", "file": "b.json",
   "version": "2026-02-09.1", "sha256": "<64 hex>", "kills_through": "2026-02-09T00:00:00Z"}
]}
```

* The start of the night's first complete boss pull picks one row for the whole
  night: the log's local time minus the UTC offset on that line, never the
  server's zone, and never what a logger recorded before the pull. `from`
  counts, `until` does not. A night past midnight, or across a change, keeps
  the snapshot that pull picked. Worker and page builder pick alike.
* If the checked logs of one night still land on different rows (two clocks on
  two sides of a change), the earliest of their first pulls decides for all.
  Upload order and the reference log do not matter, the trimmed copy keeps the
  row, and the night is not refused.
* The picked snapshot is used whatever baseline the site sends (another file,
  a refused one or none); the officers' saved rules still apply. A boss the
  picked snapshot does not list is compared with our own raid, as before.
  Output on a wipe is never compared with public kills. Activity on a raid boss
  wipe is, when the snapshot holds activity shares: the public number of the
  player's spec is used with the pull's own level taken out. With too few
  players to find that level, he is compared with his role as before.
* `score_publish` sends the picked version as `scored.baselineVersion`. The
  summary's `score_config.baseline` still names the site's document.
* The sha256 of `index.json` is part of the config identity, so a publication
  started under another table is restarted, never resumed.
* No `eras` folder: no table, and nothing changes. That is every app and this
  repository; the folder is git-ignored and never embedded.
* A folder without a readable `index.json` (missing, or a broken link to the
  file or to the folder) stops the run with `configuration_invalid`. To remove
  the table, remove the whole folder.
* With a valid table `baseline-forever.json` in the rules dir is not read, so a
  broken one stops nothing.
* A present table is checked whole at load: rows touch with no gap or overlap,
  only the first `from` and the last `until` are empty, every file exists with
  its sha256 and version and passes the normal loader. Anything else stops the
  run with `configuration_invalid`. No other numbers are used instead.
* Never edit a shipped snapshot or move a closed row: a re-score must find the
  same file. For a new game version close the open row and add one.
* `kills_through` is the last kill in the file. It is a note for the operator
  and changes no score.
* Install and roll back the folder together with the binary. An older binary
  ignores it.

**Do not upload a Warcraft Logs file to the site.** Nights the table covers
would not change, but every app downloads the site's file: an app up to 1.9.18
refuses it and a newer one would change its comparison.

**Re-score covered nights one at a time, never with the site's re-score-all.**
That job counts a night as done only when its stored version equals the site's
newest file. A night scored from the table stores the table's version, so
every run would queue it again.

A publication resumed from `pending.json` is rebuilt with the current run's
config; the entry's `config` identity (below, "Switching worker binaries")
lets the worker see that the config changed and restart the publication. The
identity is derived from the documents applied in this run (revision or
version and the sha256 of the fetched or reused bytes), never read back from
the cache, so a `cache_write_failed` note changes neither the night nor the
identity (`TestConfigIdentityFromAppliedDocumentsNotCache`).

The run summary (the one JSON line per run) carries `score_config`:

```json
"score_config": {"rules": "hosted:7", "baseline": "hosted:2026-01-02.1"}
```

`rules` is `hosted:<revision>` or `built_in`; `baseline` is
`hosted:<version>`, `role` (a refused snapshot) or `rules_dir` (the rules
dir's own, as before). `notes`, only when something fell back, holds fixed
codes: `score_config_unavailable`, `no_site_rules`, `no_site_baseline`,
`rules_refused:<revision>`, `baseline_refused:<version>`,
`cache_write_failed:rules`, `cache_write_failed:baseline`, and
`avoidable_dropped:<n>` (hosted rules applied, `n` officer avoidable entries
not applied: an entry counts once however many problems it has, and a section
dropped whole counts each entry it carried, at least 1; see
`docs/raid/OFFICER-AVOIDABLE.md`). The night file says
the same: its `configVersion` ends in `+rules.<revision>` under hosted rules,
and parts compared with the hosted baseline say
`external:forever-logs:<date>` (or `external:warcraft-logs:<date>` for a boss
the snapshot attributes to warcraftlogs; `score.WarcraftLogsReaderReady` is on
from scoring 1.11.0, before that such a cell is not applied).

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

## Score jobs (`RAID_WORKER_SCORE_MODE`)

The site keeps a score-job queue (migration 0035; routes `score/jobs`,
`score/source`, `score/result`). `RAID_WORKER_SCORE_MODE` chooses what the worker
does with that queue:

| Mode | Behaviour |
|---|---|
| `off` (default, also unset or empty) | No score route is called and no job is leased. Verify and merge are unchanged (`TestScoreModeOffIsTodaysWorker`: with jobs queued, `off` and an unset mode make the same requests, summary and output as a run against a site with no score queue, and lease nothing). |
| `shadow` | Scores each leased job, writes the results to the state dir, and settles the job. It never calls `score/publish` or `score/finish`. **Do not enable it before S-C.1 (`score/night`) is live on the site** (see "Run-level stops"). |
| `publish` | Scores each leased job and publishes it through S-C's `score/publish`, the signed uploads, and `score/finish`. `score/finish` settles the job. |

Any other value is `configuration_invalid`.

**Order in a run.** Pending publications, then verify jobs, then merges from
`waiting`, then score jobs. Score jobs use the run's remaining
`RAID_WORKER_MAX_JOBS` slots. A run whose slots are used up leases none.

**Leasing.** Every lease counts an attempt on the site (0035:117-135), and
after three the job fails `lease_expired` even if no worker touched it. So
the worker leases **one job at a time** (`score/jobs` `limit: 1`) and only
while the run has at least the **start floor** left: 5 minutes
(`scoreStartFloor`, a third of the default 15-minute budget), or
`4 × RAID_WORKER_REQUEST_TIMEOUT` when that is longer. The floor covers the
lease, `score/source`, the parts of an ordinary night, its build and the
settling calls. With less left it leases nothing. The floor is checked again
just before the job starts (its first `score/source` call); below it, the
job is released unstarted and the score step ends for the run.

**Release only before a job starts.** A job counts as started at its first
`score/source` call. Before that, a lease the worker cannot use (run budget
spent, the start floor, a run-level stop below, or a lease already too short
when it arrives) is handed back with `score/release` (amended S-C.2), which
re-queues the job without spending the attempt; it is never settled. A site
without `score/release` (404/405/400) leaves that lease to expire, which is
harmless. A site may refuse a release with `409 job_started` (the attempt
already called `score/source` or `score_publish`) or `409 release_limit`
(three releases already): the lease stands and runs out, and the worker does
nothing more with that job this run (no settle, no second release). A job
this run already handled that comes back (its lease was lost) is released
and the score step stops. A lease counts as acted on from the moment
`score_publish` is sent (not when its reply arrives) and is never released
after that.

A **started** job that runs out of the run budget is never released (a
released job keeps its place at the head of the queue, so a night too large
for the budget would be leased first, rebuilt and released on every run,
holding every job behind it). It settles `failed budget_exhausted`, which
spends the attempt: 0035 queues it again behind its lease end while it has
attempts left, and the third ends it `failed budget_exhausted`, visible to
officers. **If a night ends `budget_exhausted`, raise `RAID_WORKER_BUDGET`**
(then an officer re-score queues it again).

**Per job:**

1. `score/source` returns the night's sources (at most 201, the site's cap:
   200 inputs and a baseline; more, or the site's `409 source_limit`, is
   `source_limit`). Only the first `partCount` parts of each source are read.
   The prep excerpt follows the merged-night rule: the composition's
   reference input's, else the first input by `rawHash` that has one. It is
   checked against that manifest's `prep` descriptor (size and SHA-256; at
   most 1 MiB both compressed and raw).
2. The night is built as a merge builds it:
   - one source is its own night;
   - two or more sources are composed by the merge rules (baseline kept, only
     strictly more complete fights replaced);
   - the result is trimmed to the night, re-read, and checked to be the same
     night.

   With 2+ sources, the score job *is* the merge. It publishes the composition,
   and the merge discovery through `waiting` stays as it was.
3. `pipeline.Build(trimmed log, prep, rules)` runs with the run's
   `score_config` rules. It builds the night and its format-2 pack (no extras).
   - Without prep, the pipeline's night must equal the worker's own night byte
     for byte, else `pipeline_night_mismatch`.
   - With prep, it must be the same night (one published night, same
     `nightId`), else `night_identity`. Its pack then describes the pipeline's
     own revision.
4. The job then goes to shadow (`<state>/shadow/<nightId>/`) or publish.

**Lease.** Each call is made only while the lease has at least 30 s left. The
lease ends at the earlier of the lease length (`leaseSeconds`) counted on the
worker's own clock from the lease request and the site's `leaseUntil` plus
2 minutes of clock-skew tolerance. A site clock ahead of the worker's cannot
lengthen the lease; one up to 2 minutes behind does not shorten it. A refused call, or `409 lease_lost` /
`stale_attempt` from the site, stops the job: nothing more is uploaded or
published, the job is not settled, and its lease runs out. 0035 then queues it
again, and after the third attempt the job is `failed`.

**Shadow output.** For each night, `<state>/shadow/<nightId>/` holds the latest
attempt, overwritten on the next one:

- `night.json.gz`: the night the worker built.
- `pack/manifest.json` and `pack/*.json.gz`: its pack.
- `diff.json`: the comparison with the stored night (S-C.1 `score/night`).
  - Fields: `jobId`, `attempt`, `nightId`, `engine`, `sources`, `prep`,
    `stored` (`present`, `none`, `unavailable` or `too_large`),
    `storedScoredBy`, both content hashes, `equal`, `differences`, and
    `paths: [{path, kind, count}]`. `kind` is `changed`, `added` (built only)
    or `removed` (stored only).
  - Paths hold field names only. Every key under `players`, every logger name,
    and every key that is not a lower-camel field name is written as `*`;
    array indices are written as `[]`. Values are never written, so the file
    names no player, boss or zone.

The shadow job then settles: `done` when a stored night was compared, `done`
with the summary code `no_published_night` when the site has none to compare,
and `failed night_too_large` when the stored night is too large. A site
without `score/night` (S-C.1 not deployed) is a run-level stop (below).

**Failure codes** sent to `score/result` as `failed`:

- `pipeline_night_mismatch`, `pack_build_failed`, `pack_limit_exceeded`
- `memory_ceiling_exceeded`, `engine_input_budget_exceeded`
- `budget_exhausted` (a started job ran out of the run budget)
- `night_identity` (also for the trim checks), `night_too_large`
- `ambiguous_run_clock` (a source's run for the night has an ambiguous clock,
  or deaths that don't add up)
- `raw_hash_mismatch`, `part_integrity_failed`, `insufficient_matching_sources`,
  `sources_changed`, `no_sources`, `source_limit`
- `sources_unverified` (score_publish or score_finish refused the reported
  `sourceResults`, 0043: deterministic, settled at once, not left for a retry)
- `transfer_incomplete` (S-C `parts_pending`), `upload_conflict`, `night_invalid`
- `site_protocol_invalid`, `retry_required` (any other cause)

The site accepts any `^[a-z][a-z0-9_]{0,63}$` code except its own
`lease_expired`, `expired_superseded` and `superseded` (0035:177), so S-C needs
no new code list.

These are not settled, and the lease runs out instead:
- a lost lease;
- `superseded` (the site settled the job);
- a gone job (`404` with the contract's `{"error":"not_found"}` body): that
  job is dropped and the next one is leased;
- a transient `try_again` or transfer error;
- `publish_disabled` at `score/finish` (after uploads).

**Run-level stops.** These would meet every job the same way, so the score
step stops for the run at the first one: the job is not settled and no other
job is leased. Its lease is released if the job has not started (or, on a
site without `score/release`, runs out); a started job's lease runs out
(an attempt). At most the one lease is spent per run.
- `score/night` answers 405, or a 404 without the contract's
  `{"error":"not_found"}` body (S-C.1 is not live): summary code
  `stored_night_unavailable`, run exit `site_protocol_invalid`. **Shadow must
  not run before S-C.1 is live**; set the mode only after it is.
- `403 publish_disabled` at `score/publish` (the site's kill switch, not an
  auth failure): summary code `publish_disabled`, run exit 0.
- the run's `score_config` failing (site error or unreadable documents): the
  run's error.
- a lease too short to use when it arrives: `retry_required`.
- the memory ceiling (`memory_ceiling_exceeded`): it stays met for the run,
  so the job that met it is settled `failed memory_ceiling_exceeded` and no
  later job is leased; run exit as for a memory-ceiling refusal.

`kept_app_night` is a `done` outcome: the site kept a better app night.

**Summary.** The run summary's `score` object appears only when the mode is not
`off`. It holds `mode`, `leased`, `done`, `failed`, `published`,
`kept_app_night`, `shadowed`, `lease_lost`, `released` and per-job lines
(`jobId`, `nightId`, `attempt`, `outcome`, `code`). `outcome` is also
`released` (handed back) or `left` (lease left to run out).

**Rollback (for ساري).** Set `RAID_WORKER_SCORE_MODE=off` (or unset it) and the
next run leases nothing; nothing else changes. Leased jobs from the last run
expire within 15 minutes and wait queued for a worker that leases them. Rolling
the binary back also works: an older binary reads `pending.json` (it ignores
`engine`) and ignores `shadow/`. Delete `shadow/` whenever you like; it is
output only.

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

Switching worker binaries, or officers saving new rules or a new baseline,
while a publication is pending. Every `pending.json` entry records what built
it:
- `engine`: the worker version.
- `config`: the score config identity. This is the applied rules
  (`hosted:<revision>@<sha256>` or `built_in`) and the applied baseline
  (`hosted:<version>@<sha256>`, `rules_dir` or `role`), as in the run's
  `score_config` note.

An entry without either field predates it and is treated as different. When a
resumed entry's `finish` still answers `parts_pending`, the worker rebuilds the
night with its own build and this run's score config. If either differs from
the entry, the bytes may differ. The site still keeps the old pending merged
row and its pack, so a plain new `start` would get `upload_conflict` on every
run (0028:458-459, 396-398) until retention frees it seven days later.

Instead, after the rebuild and before `start`, the worker asks the site to
release its own reservation with upload action `restart` (S-C.2,
`score-publish/CONTRACT.md` in the S2 handoff; as amended after review,
restart deletes the stale pack rows and the next start is a first start). It
then starts afresh in the same run and counts the publication in the
summary's `restarted`. A site without `restart` answers `400 invalid_action`.
The worker then drops the entry, reports it under `retired` with reason
`publication_stale`, and records no failure backoff. The night comes back
through `waiting`, but its new start still meets the old reservation until
retention. A site that answers `restart` but still refuses the fresh start
(it kept the row as abandoned, the semantics before the amendment) is
handled the same way: `publication_stale`, no backoff, no second restart
(`TestRestartThenStartUnderEachSiteSemantics`). A `restart` reply is read as
strictly as `finish`'s `complete`: unique keys, no `status`, `rawHash` or
`error` in another case and no `error` beside `status: "restarted"`; anything
else is `site_protocol_invalid`, the entry is kept and no `start` is sent
(`TestRestartReplyStrictDecode`). `restart` is sent only on that
`parts_pending` evidence of an incomplete row of ours. A `409 object_missing`
from `finish` counts as the same evidence: the client maps it to the same
internal parts-pending error as `parts_pending`, so it also restarts an entry
with a changed identity. An entry whose start was
never acknowledged and whose `finish` answers `complete`, or a legacy `conflict`
entry whose `finish` answers `not_found`, goes straight to `start`, which
re-establishes the identity and whose reply or 409 is classified as on a first
try (`TestQAUnackedOldSite`, `TestQALegacyAppOwnedRow`). A `restart` that
answers `upload_conflict` means the site holds no pending row of ours to
release: nothing is restarted, and the `start` that follows is classified as
usual (`TestRestartConflictFallsThroughToStart`). Entries from the same build
and config resume as before. Any entry whose `finish` succeeds or answers
`not_found` settles as before.

A rebuild from `waiting` of a night whose entry another build or config
journaled keeps the entry's `engine` and `config` until its `start` succeeds
(or `restart` released the row), so a start that conflicts with the old
reservation leaves the next resume able to see the difference and restart
(`TestWaitingRebuildKeepsPendingIdentity`). "Succeeds" means the full start
acceptance: a start reply the strict decode refuses, or one that is not an
acceptance, keeps the old `engine` and `config` and `startUnacked`
(`TestContradictoryStartKeepsPendingIdentity`).

Deploy rule: **until S-C.2 is live on the site**, keep draining before you
switch binaries, following the drain steps below. Once the site serves `restart`, the drain
is no longer needed: a stale entry is released and rebuilt on the first run of
the new binary, or under the new rules. Until then, a rules or baseline save
during a pending publication retires that publication (see above). Rolling back past this change: an older binary ignores the
`engine` field and the `shadow/` directory, so the same drain rule applies to
it.

Drain steps. Until S-C.2 is live, switching worker binaries (any version
change, forward or back) needs `pending.json` drained first:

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
| `RAID_WORKER_SCORE_MODE` | `off` (default), `shadow` or `publish`; see Score jobs. |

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
