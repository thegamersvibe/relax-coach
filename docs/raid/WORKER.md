# Raid worker (one-shot, Linux)

`desktop/cmd/raid-worker` is a standalone, static-capable Go client for the site's
`/api/raid-logs/worker/*` contract. It shares the decoder, fight engine, scoring,
and canonical night writer; it does not import the desktop UI. No new dependency
or engine-package change is required.

## Scope and release gates

Whole-file verification is streaming and usable independently of merging. The
site owns inline-vs-worker eligibility: the current hybrid contract verifies one
or two parts inline and queues more than two parts. There is no worker-side size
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
all bytes outside replaced boss segments stay unchanged from the baseline.
Replacement timestamps interpolate between the source and baseline encounter
endpoints. Reparse the result and require each selected fight's decoded damage,
healing and death sequence to match; otherwise fall back to the baseline.

This is conservative whole-fight selection, **not** an event-level union of trash,
partial fights or unanchored events. No missing segment is invented. Overlapping
but nonidentical night identities are dropped. The site expands verified baseline
coverage to its old original hashes and unions verified new inputs transactionally;
the worker must report the baseline as verified, not as an extra original root.

Two gates prevent treating this base as a production-complete merge service:

* The baseline has no `internal/raid/browse` writer. By default merge jobs return
  `pack_writer_unavailable` **before start/upload**, rather than invent browse data.
  `PackProvider`/`DirectoryPacks` is an explicit integration seam; a trusted producer
  may supply revision-bound packs. The site currently validates the pack envelope,
  not its browser semantics. Do not use test envelope fixtures in production.
* The baseline fight engine retains detailed events. Semantic parsing fails closed
  above 32,768 decoded events or 16 MiB of decoded event bytes, before producing any
  partial result. Whole-file verification still supports the site's 2-GiB limit.
  PR #79's stream/finalized-run design was inspected, but its code is not imported.
  A reviewed bounded scoring adapter is needed for ordinary large raid merges.

## Build

From `desktop/`:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o raid-worker ./cmd/raid-worker
```

Install the binary and a matching copy of `rules/raid/`. Keep TLS CA certificates
on the host. Deployment, service provisioning, and production execution belong to
ops; this change does not perform them.

## Configuration

| Variable | Meaning/default |
|---|---|
| `RAID_WORKER_SITE_URL` | Required HTTPS site origin; HTTP is accepted only for literal loopback test addresses. No userinfo, query, or nonroot path. |
| `RAID_WORKER_TOKEN_FILE` | Required path to a regular, owner-private file containing the `raid_logs` service token and optional trailing newline. Symlinks and group/world permissions are refused. |
| `RAID_WORKER_STATE_DIR` | Required dedicated private state/scratch directory; created with mode 0700. One process per state directory. |
| `RAID_WORKER_RULES_DIR` | Matching `rules/raid` directory; required when a merge is offered. |
| `RAID_WORKER_PACK_DIR` | Optional trusted pack root; absent means fail-closed merge deferral. |
| `RAID_WORKER_BUDGET` | Overall run budget, Go duration, default `4m`. |
| `RAID_WORKER_REQUEST_TIMEOUT` | Per-request/per-part timeout, default `55s`. |
| `RAID_WORKER_MAX_JOBS` | Work limit per run, default `20`, range 1–1000. |

Create/revoke the token using the site's worker-token admin. Install its plaintext
in a new owner-readable file (`chmod 600`); never put the token itself in a cron
line, argument, URL, repository, or environment value. Environment configuration
contains **only the file path**. Logs contain counters and fixed error codes, not
identities, signed capabilities, provider errors, or credentials.

Example `/etc/raid-worker/env` (mode 0600, contains no token plaintext):

```sh
RAID_WORKER_SITE_URL=https://guild.example
RAID_WORKER_TOKEN_FILE=/etc/raid-worker/token
RAID_WORKER_STATE_DIR=/var/lib/raid-worker
RAID_WORKER_RULES_DIR=/usr/local/share/raid-worker/rules/raid
RAID_WORKER_BUDGET=4m
RAID_WORKER_REQUEST_TIMEOUT=55s
RAID_WORKER_MAX_JOBS=20
```

Example cron entry under a dedicated unprivileged account:

```cron
*/5 * * * * umask 077; set -a; . /etc/raid-worker/env; set +a; /usr/local/bin/raid-worker run-once >> /var/log/raid-worker.log 2>&1
```

Ops must create/own the state and log locations, rotate logs, keep time synchronized,
and ensure sufficient scratch space. Processing is serial. Budget for an active
raw spool, retained baseline, selected replacement segments, and composed output
(each independently capped at 2 GiB), plus at most 60 × 40 MiB of compressed parts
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
| 0 | Budgeted batch completed, empty queue, or dry-run. Check counters: successfully persisted mismatches count as handled jobs, not process failures. A max-jobs stop is also successful. |
| 2 | Usage/configuration/token-file error. |
| 3 | Site refused worker authentication/authorization. |
| 4 | Retry: timeout/cancellation, stale sources, transfer failure, local lock/state problem, or unsettled publication. |
| 5 | Integrity/protocol/membership/parse-budget refusal, or unavailable pack writer. Operator attention is required. |

## Retry and contract boundaries

* Authenticate through `ping`; page `verify_jobs`, then settle the private pending
  journal, then page `waiting` and fetch `originals`.
* There is **no HTTP worker claim/lease/renew route**. Confirm/finish own the site's
  internal 120-second leases. The local advisory lock only prevents overlapping
  cron invocations on this host; receipt fencing and immutable site keys handle
  remote concurrency.
* Verify compressed hash/size, every gzip member/CRC, each raw-part hash/size, and
  ONE SHA-256 over ordered decompressed bytes. Report actual length and hash.
  Transport failures never become content-mismatch reports.
* Refresh signed sources between parts only after checking all immutable attempt
  keys/descriptors. Changed attempts restart on the next invocation.
* Start reports every source. Nonmember inputs are `dropped`; a nonmember baseline
  refuses the whole job without publication. A whole-file mismatch is
  reported through the contract's mismatch branch and never published. If fewer
  than two matching sources remain, the contract has no drop-only report route:
  refuse locally rather than allocate an invalid merge.
* Keep `pending.json` private and atomically fsync/rename it before allocation. Never persist receipts or signed URLs.
  Resume using fresh start responses and `missing`/`uploaded`/`confirmed` states;
  uploads explicitly disable upsert. The worker never deletes Storage objects.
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
