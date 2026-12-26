#!/usr/bin/env bash
# Build release artifacts only. Never commits, tags, pushes or publishes.
set -euo pipefail
set +a # bash -a would export every variable below, the client ID too
cd "$(dirname "$0")/.."
V=${1:-2.1.0}
[[ "$V" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { printf 'Invalid version\n' >&2; exit 1; }
# Reuse the builder's app-owned floor; a missing/unparseable floor is fatal.
RAID=$(python3 -B -c 'import runpy,sys; print("yes" if runpy.run_path("scripts/build_guild_bundle.py")["raid_release"](sys.argv[1]) else "no")' "$V")
BUNDLE="dist/RelaxCoach-Bundle-$V.zip"
if [[ "$RAID" == yes ]]; then
    [[ ! -e "$BUNDLE" && ! -L "$BUNDLE" ]] || { printf 'Refusing stale legacy bundle: %s\n' "$BUNDLE" >&2; exit 1; }
    BUNDLE="dist/RelaxCoach-RaidBundle-$V.zip"
fi
# The app build carries our shared Warcraft Logs client ID. It is not in this
# public source: the release reads it from a private file, and stops here, before
# the long tests, without a good one. No message or trace shows the ID, nor the
# file setting, which could hold the ID by mistake.
set +x
unset CLIENT_ID # an exported one would pass the ID on to every command below
CLIENT_ID=
client_id_error() { printf 'Warcraft Logs client ID: %s\n' "$1" >&2; exit 1; }
# The same form as wclog.ValidClientID; the app ignores any other ID. This reads
# the file's raw bytes, at most one line ending behind the ID: Bash drops zero
# bytes, so it would take a broken or UTF-16 file for a good one. The file is
# read once: what was checked is what gets built in.
read_client_id() {
    python3 -B -I -c 'import re, sys
m = re.fullmatch(rb"[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}(\r?\n)?", open(sys.argv[1], "rb").read(64))
sys.exit(1) if not m else sys.stdout.write(m[0].decode().strip())' "$1"
}
no_client_id_warning() { printf 'TEST PACKAGE, do not publish: built without the Warcraft Logs client ID (RELAX_NO_WCL_CLIENT_ID=1).\n'; }
if [[ "${RELAX_NO_WCL_CLIENT_ID:-}" == 1 ]]; then
    [[ -z "${RELAX_WCL_CLIENT_ID_FILE:-}" ]] || client_id_error 'RELAX_WCL_CLIENT_ID_FILE and RELAX_NO_WCL_CLIENT_ID=1 are both set; keep one'
    no_client_id_warning
else
    [[ -n "${RELAX_WCL_CLIENT_ID_FILE:-}" ]] || client_id_error 'set RELAX_WCL_CLIENT_ID_FILE to the file that holds it, or RELAX_NO_WCL_CLIENT_ID=1 for a test package without it'
    [[ -f "$RELAX_WCL_CLIENT_ID_FILE" ]] || client_id_error 'the file named in RELAX_WCL_CLIENT_ID_FILE does not exist'
    [[ -r "$RELAX_WCL_CLIENT_ID_FILE" ]] || client_id_error 'the file named in RELAX_WCL_CLIENT_ID_FILE cannot be read'
    CLIENT_ID=$(read_client_id "$RELAX_WCL_CLIENT_ID_FILE") || client_id_error 'the file named in RELAX_WCL_CLIENT_ID_FILE does not hold one well-formed client ID'
    printf 'Warcraft Logs client ID set.\n'
fi
mkdir -p dist
# Go tests drive the UI through jsdom, as CI does: install the locked UI test
# dependencies first (no lifecycle scripts), or stop with the command to run.
command -v npm >/dev/null 2>&1 || { printf 'npm not found: install Node.js, then run npm ci --prefix .github --ignore-scripts\n' >&2; exit 1; }
npm ci --prefix .github --ignore-scripts
# 1.9.8+: the app is built (and tested) with serverscoringlive, so upload-only
# is built in and still waits for the site's /me serverScoring. The tag is set
# here, never taken from the caller.
# No go command here or in the scripts below gets the caller's flags, neither
# inherited nor saved with `go env -w`: a saved -run or -skip can hide a failing
# test, and a saved -debug-actiongraph writes the client ID into a file. With an
# empty GOFLAGS go still reads the saved one, so GOENV=off is needed too. It
# also ignores saved proxy or cache settings; set those as environment variables.
export GOENV=off GOFLAGS=
# The tests run in two passes, as in CI: -timeout is per package and pass, and
# -skip and -run take the same pattern, so every test runs in exactly one pass.
# -count=1: no result is reused from an earlier run.
HALF='^Test(Raid|Night|Hosted)'
(cd desktop && go test -tags serverscoringlive -count=1 -timeout 20m -skip "$HALF" ./... && go test -tags serverscoringlive -count=1 -timeout 20m -run "$HALF" ./...)
# Only the app build gets the client ID. Its output is shown with the ID removed.
BUILD_RC=0
BUILD_OUT=$(cd desktop && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags serverscoringlive -trimpath -ldflags "-H windowsgui${CLIENT_ID:+ -X main.warcraftLogsClientID=$CLIENT_ID}" -o ../dist/RelaxCoach.exe . 2>&1) || BUILD_RC=$?
[[ -z "$BUILD_OUT" ]] || printf '%s\n' "${BUILD_OUT//"$CLIENT_ID"/[client ID]}" >&2
[[ "$BUILD_RC" == 0 ]] || exit "$BUILD_RC"
if [[ -n "$CLIENT_ID" ]]; then
    # The linker ignores -X for a variable that is gone, so look in the exe. This
    # needs -trimpath: without it Go also records the -ldflags text in the exe.
    LC_ALL=C grep -qaF -f <(printf '%s\n' "$CLIENT_ID") dist/RelaxCoach.exe || client_id_error 'the built app does not contain it; was main.warcraftLogsClientID renamed?'
    # The app takes a bad ID for none, so render the raid page with the exe's own.
    PAGE_RC=0
    PAGE_OUT=$(cd desktop && RELAX_RELEASE_EXE="$PWD/../dist/RelaxCoach.exe" go test -tags serverscoringlive -count=1 -v -run '^TestReleaseExeRaidPage$' . 2>&1) || PAGE_RC=$?
    if [[ "$PAGE_RC" != 0 ]] || ! grep -q '^--- PASS: TestReleaseExeRaidPage ' <<<"$PAGE_OUT"; then
        printf '%s\n' "${PAGE_OUT//"$CLIENT_ID"/[client ID]}" >&2
        client_id_error 'the raid page of the built app still asks for one, or could not be checked'
    fi
    printf 'Warcraft Logs client ID found in the built app; its raid page asks only for the report link.\n'
fi
python3 scripts/build_guild_bundle.py --exe dist/RelaxCoach.exe --version "$V"
if [[ "$RAID" == yes ]]; then
    [[ -f dist/SHA256SUMS.txt ]] || { printf 'Missing release checksums\n' >&2; exit 1; }
    if [[ -e "dist/RelaxCoach-Bundle-$V.zip" || -L "dist/RelaxCoach-Bundle-$V.zip" ]] || grep -qF -- "  RelaxCoach-Bundle-$V.zip" dist/SHA256SUMS.txt; then
        printf 'Refusing legacy bundle asset or checksum in a raid release\n' >&2; exit 1
    fi
fi
python3 test/test_guild_bundle.py
python3 -I -B test/test_release_gate.py
# Reviewed app-first exception: 1.8.0 adds RelaxRaid and renames the asset.
# Old apps see an app-only release; their installer also refuses the new root.
if [[ "$V" == "1.8.0" ]]; then
    # A rebuild after tagging must still check the previous published app.
    OLD_APP=$(git describe --tags --abbrev=0 --match 'v*' --exclude 'v1.8.0' HEAD)
    scripts/check_old_app_refuses_bundle.sh "$OLD_APP" "$BUNDLE" "$V"
else
    # Every other version keeps the existing acceptance check and override.
    OLD_APP=${OLD_APP:-$(git describe --tags --abbrev=0 --match 'v*' HEAD)}
    scripts/check_old_app_accepts_bundle.sh "$OLD_APP" "$BUNDLE" "$V"
fi
printf 'Local release assets built. Review dist/SHA256SUMS.txt before publishing.\n'
if [[ -z "$CLIENT_ID" ]]; then
    no_client_id_warning
fi
