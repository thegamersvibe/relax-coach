"""Exercise the real release entrypoint without building or publishing assets."""
import os
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock
import zipfile

ROOT = Path(__file__).resolve().parents[1]
RAID_RELEASE = runpy.run_path(str(ROOT / "scripts/build_guild_bundle.py"))["raid_release"]
CLIENT_ID = "01234567-89ab-cdef-0123-456789ABCDEF"  # made up; the real one is never in this repository
CLIENT_SOURCE = "desktop/raid_report_import.go"

# Stands in for go. Like the real linker, a build writes an -X value into the exe
# only when the source declares that variable, and says nothing when it does not.
GO_STUB = r'''printf "go|%s\n" "$*" >> "$ORDER_LOG"
printf "GOFLAGS=%s GOENV=%s\n" "${GOFLAGS-unset}" "${GOENV-unset}" >> "$ORDER_LOG.env"
[[ -z "${CLIENT_ID+set}" ]] || { echo 'the client ID variable is exported' >&2; exit 9; }
if [[ "$1" == build ]]; then
  [[ "$STUB_BUILD_RC" == 0 ]] || { printf 'link failed: %s\n' "$*" >&2; exit "$STUB_BUILD_RC"; }
  exe=MZ
  if [[ "$*" =~ -X\ main\.([A-Za-z]+)=([^ ]+) ]] && grep -q "^var ${BASH_REMATCH[1]} string$" raid_report_import.go; then
    exe+=${BASH_REMATCH[2]}
  fi
  printf '%s' "$exe" > ../dist/RelaxCoach.exe
elif [[ "$*" == *TestReleaseExeRaidPage* ]]; then
  [[ -f "$RELAX_RELEASE_EXE" ]] || exit 1
  case "$STUB_PAGE_RC" in
    0) printf -- '--- PASS: TestReleaseExeRaidPage (0.01s)\n' ;;
    late) printf -- '--- PASS: TestReleaseExeRaidPage (0.01s)\nFAIL\n'; exit 1 ;;
    none) printf 'testing: warning: no tests to run\nPASS\n' ;;
    *) printf -- '--- FAIL: TestReleaseExeRaidPage (0.01s) %s\n' "$(<"$RELAX_RELEASE_EXE")"; exit 1 ;;
  esac
fi
'''


# The old-app check runs go as well, so it needs the same settings.
GATE_ENV = r'''printf "GOFLAGS=%s GOENV=%s\n" "${GOFLAGS-unset}" "${GOENV-unset}" >> "$ORDER_LOG.env"
exit "$GATE_RC"
'''


class ReleaseGateTests(unittest.TestCase):
    def run_release(self, version, *, old_app=None, gate_rc=0, stale_asset=False, stale_sum=False,
                    npm="exit 0\n", bare_path=False, goflags=None, client_file=CLIENT_ID + "\n",
                    settings=None, source=None, page_rc=0, build_rc=0, trace=False, allexport=False, empty_after_read=False,
                    script=None):
        """client_file is the private file's text (None: no such file); settings
        are extra environment variables, None removing one. allexport starts it
        with bash -a; empty_after_read empties the private file after one read."""
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "scripts").mkdir()
            (root / "desktop").mkdir()
            (root / "bin").mkdir()
            (root / "scripts/release.sh").write_text(script or (ROOT / "scripts/release.sh").read_text())
            shutil.copyfile(ROOT / "scripts/build_guild_bundle.py", root / "scripts/build_guild_bundle.py")
            shutil.copyfile(ROOT / "desktop/addon_update.go", root / "desktop/addon_update.go")
            (root / CLIENT_SOURCE).write_text(source or (ROOT / CLIENT_SOURCE).read_text())
            (root / "dist").mkdir()
            legacy = f"RelaxCoach-Bundle-{version}.zip"
            if stale_asset:
                (root / "dist" / legacy).write_bytes(b"stale legacy asset")
            (root / "dist/SHA256SUMS.txt").write_text(
                "0" * 64 + "  " + (legacy if stale_sum else f"RelaxCoach-RaidBundle-{version}.zip") + "\n")
            # Only expensive build commands and the two probe endpoints are
            # replaced. Routing, version comparison and failure propagation
            # execute unchanged from release.sh, including inherited variables.
            stubs = {
                "bin/go": GO_STUB,
                "bin/npm": 'printf "npm|%s\\n" "$*" >> "$ORDER_LOG"\n' +(npm or ""),
                "bin/python3": 'if [[ "$1" == "-B" ]]; then exec "$REAL_PYTHON" "$@"; fi\nexit 0\n',
                "bin/git": "printf 'v1.7.1\\n'\n",
                "scripts/check_old_app_accepts_bundle.sh":
                    'printf "accept|%s|%s|%s\\n" "$1" "$2" "$3" >> "$GATE_LOG"\n' + GATE_ENV,
                "scripts/check_old_app_refuses_bundle.sh":
                    'printf "refuse|%s|%s|%s\\n" "$1" "$2" "$3" >> "$GATE_LOG"\n' + GATE_ENV,
            }
            if empty_after_read:
                stubs["bin/python3"] = ('if [[ "$1 $2" == "-B -I" ]]; then rc=0; "$REAL_PYTHON" "$@" || rc=$?\n'
                                        ': > "$RELAX_WCL_CLIENT_ID_FILE"; exit "$rc"; fi\n' + stubs["bin/python3"])
            if npm is None:
                del stubs["bin/npm"]
            for name, body in stubs.items():
                path = root / name
                path.write_text("#!/usr/bin/env bash\n" + body)
                path.chmod(0o755)
            path = str(root / "bin") + os.pathsep + os.environ["PATH"]
            if bare_path:
                # Only the tools release.sh needs before npm: no real npm reachable.
                (root / "sys").mkdir()
                for tool in ("bash", "env", "dirname", "mkdir", "grep"):
                    (root / "sys" / tool).symlink_to(shutil.which(tool))
                path = str(root / "bin") + os.pathsep + str(root / "sys")
            env = dict(os.environ, PATH=path, ORDER_LOG=str(root / "order.log"),
                       GATE_LOG=str(root / "gate.log"), GATE_RC=str(gate_rc), REAL_PYTHON=sys.executable)
            env.pop("OLD_APP", None)
            # No inherited mode/skip setting may turn the pinned refusal into
            # an acceptance check (or suppress either check).
            env.update(APP_FIRST_VERSIONS="1.8.0", SKIP_OLD_APP="1", OLD_APP_MODE="accept")
            if old_app is not None:
                env["OLD_APP"] = old_app
            env.pop("GOFLAGS", None)
            if goflags is not None:
                env["GOFLAGS"] = goflags
            env.pop("RELAX_NO_WCL_CLIENT_ID", None)
            private = root / "client-id.txt"
            if client_file is not None:
                private.write_bytes(client_file if isinstance(client_file, bytes) else client_file.encode())
            env.update(RELAX_WCL_CLIENT_ID_FILE=str(private), CLIENT_ID="exported by the caller",
                       STUB_PAGE_RC=str(page_rc), STUB_BUILD_RC=str(build_rc))
            for name, value in (settings or {}).items():
                env.pop(name, None)
                if value is not None:
                    env[name] = value.replace("{root}", str(root))
            if env.get("RELAX_WCL_CLIENT_ID_FILE") == "unreadable":
                private.chmod(0)
                env["RELAX_WCL_CLIENT_ID_FILE"] = str(private)
            result = subprocess.run(["bash", *(["-x"] if trace else []), *(["-a"] if allexport else []),
                                     "scripts/release.sh", version], cwd=root, env=env, text=True, capture_output=True)
            # Whatever a test is about, the ID stays out of the output.
            self.assertNotIn(CLIENT_ID.lower(), (result.stdout + result.stderr).lower())
            log = (root / "gate.log").read_text().splitlines() if (root / "gate.log").exists() else []
            self.order = (root / "order.log").read_text().splitlines() if (root / "order.log").exists() else []
            envlog = root / "order.log.env"
            self.go_env = envlog.read_text().splitlines() if envlog.exists() else []
            return result, log

    def test_ui_test_dependencies_install_before_go_tests(self):
        result, _ = self.run_release("1.8.2")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.order[0], "npm|ci --prefix .github --ignore-scripts")
        self.assertTrue(self.order[1].startswith("go|test "), self.order)

    def test_release_builds_and_tests_with_server_scoring_tag(self):
        # 1.9.8 ruling: release app builds carry serverscoringlive (upload-only
        # still waits for the site's /me serverScoring). The tag is explicit in
        # release.sh, never taken from the caller's GOFLAGS.
        for goflags in (None, "", "-tags=other", "-tags=serverscoringlive", "-mod=mod -tags=a,b"):
            with self.subTest(goflags=goflags):
                result, _ = self.run_release("1.9.8", goflags=goflags)
                self.assertEqual(result.returncode, 0, result.stderr)
                go = [line for line in self.order if line.startswith("go|")]
                self.assertEqual([line.split()[0] for line in go], ["go|test", "go|test", "go|build", "go|test"], go)
                for line in go:
                    self.assertIn(" -tags serverscoringlive ", line + " ", line)
                # four go commands and the old-app check
                self.assertEqual(self.go_env, ["GOFLAGS= GOENV=off"] * 5, "the caller's Go settings reached go")

    @unittest.skipUnless(shutil.which("go"), "go not found")
    def test_saved_go_settings_cannot_hide_a_failing_test(self):
        # A real go and the script's own lines up to the build, with flags the
        # caller once saved with `go env -w GOFLAGS=...`.
        script = (ROOT / "scripts/release.sh").read_text()
        exports = re.findall(r"(?m)^export GO.*$", script)
        passes = re.search(r"(?m)^HALF=.*\n\(cd desktop .*$", script)
        assert passes is not None, "test passes not found"
        for red, flags in ((None, "-run=^TestNothing"), ("TestOrdinary", "-run=^TestRaid"), ("TestRaidCanary", "-skip=^TestRaid")):
            with self.subTest(red=red, flags=flags), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                (root / "desktop").mkdir()
                (root / "desktop/go.mod").write_text("module fixture.local/canary\n\ngo 1.23\n")
                (root / "desktop/canary_test.go").write_text("package canary\n\nimport \"testing\"\n" + "".join(
                    f"\nfunc {name}(t *testing.T) {{\n\tif {str(name == red).lower()} {{\n\t\tt.Fatal(\"red\")\n\t}}\n}}\n"
                    for name in ("TestOrdinary", "TestRaidCanary")))
                (root / "goenv").write_text(f"GOFLAGS={flags}\n")
                env = dict(os.environ, GOENV=str(root / "goenv"), GOTOOLCHAIN="local", GOPROXY="off")
                env.pop("GOFLAGS", None)
                result = subprocess.run(["bash", "-euo", "pipefail", "-c", "\n".join([*exports, passes[0], "echo BUILD"])],
                                        cwd=root, env=env, text=True, capture_output=True)
                self.assertEqual("BUILD" in result.stdout, red is None, result.stdout + result.stderr)
                self.assertEqual(f"--- FAIL: {red} " in result.stdout, red is not None, result.stdout + result.stderr)

    def check_test_passes(self, script, workflow):
        result, _ = self.run_release("1.9.8", script=script)
        self.assertEqual(result.returncode, 0, result.stderr)
        # Whole commands, so an extra -run or -skip, an added -short or a
        # dropped -race can't hide tests, and a dropped -count=1 can't reuse
        # old results. The exe's raid page test comes after the build and is
        # not a pass.
        step = re.search(r"(?m)^ +half='(\S+)'\n((?: +go test .*\n)+)", workflow)
        self.assertIsNotNone(step)
        self.assertEqual([line.strip() for line in step[2].splitlines()],
                         [f'go test -race -count=1 -timeout 20m {flag} "$half" ./...' for flag in ("-skip", "-run")],
                         "ci.yml: test passes changed")
        tests = [line for line in self.order if line.startswith("go|test ")]
        self.assertEqual(tests, [f"go|test -tags serverscoringlive -count=1 -timeout 20m {flag} {step[1]} ./..." for flag in ("-skip", "-run")]
                         + ["go|test -tags serverscoringlive -count=1 -v -run ^TestReleaseExeRaidPage$ ."],
                         "release.sh: test passes changed")

    def test_both_test_passes_split_on_one_pattern(self):
        # Different patterns in the two passes would silently drop tests.
        self.check_test_passes((ROOT / "scripts/release.sh").read_text(),
                               (ROOT / ".github/workflows/ci.yml").read_text())

    def test_weakened_test_passes_are_refused(self):
        texts = {"release.sh": (ROOT / "scripts/release.sh").read_text(),
                 "ci.yml": (ROOT / ".github/workflows/ci.yml").read_text()}
        changes = [(file, f'{flag} "${half}"', f'{extra} {flag} "${half}"')
                   for file, half in (("ci.yml", "half"), ("release.sh", "HALF")) for flag in ("-skip", "-run")
                   for extra in ("-run ^TestOnlyThis", "-skip=^TestNotThis", "-short")]
        changes += [("ci.yml", f'-race -count=1 -timeout 20m {flag} "$half"', f'-count=1 -timeout 20m {flag} "$half"')
                    for flag in ("-skip", "-run")]
        changes += [("release.sh", f'-count=1 -timeout 20m {flag} "$HALF"', f'-timeout 20m {flag} "$HALF"')
                    for flag in ("-skip", "-run")]
        for file, old, new in changes:
            with self.subTest(file=file, new=new):
                self.assertEqual(texts[file].count(old), 1)
                changed = dict(texts, **{file: texts[file].replace(old, new)})
                with self.assertRaisesRegex(AssertionError, "test passes changed"):
                    self.check_test_passes(changed["release.sh"], changed["ci.yml"])

    def test_server_scoring_constant_follows_the_release_tag(self):
        live = (ROOT / "desktop/internal/raid/upload/server_scoring_live.go").read_text()
        off = (ROOT / "desktop/internal/raid/upload/server_scoring_off.go").read_text()
        self.assertTrue(live.startswith("//go:build serverscoringlive\n"), live[:40])
        self.assertTrue(off.startswith("//go:build !serverscoringlive\n"), off[:40])
        self.assertRegex(live, r"(?m)^const ServerScoringLive = true$")
        self.assertRegex(off, r"(?m)^const ServerScoringLive = false$")
        tagged = re.findall(r"(?<![-\w])-tags (\S+)", (ROOT / "scripts/release.sh").read_text())
        self.assertEqual(tagged, ["serverscoringlive"] * 4, tagged)
        # CI's private Windows build is the same binary the release builds.
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        builds = re.findall(r"(?m)^\s*go build .*RelaxCoach\.exe.*$", workflow)
        self.assertTrue(builds and all("-tags serverscoringlive " in b for b in builds), builds)

    def test_client_id_goes_into_the_app_build_only(self):
        for text in (CLIENT_ID + "\n", CLIENT_ID, CLIENT_ID + "\r\n"):
            with self.subTest(text=text):
                result, log = self.run_release("1.9.8", client_file=text)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(len(log), 1)
                build = [line for line in self.order if line.startswith("go|build ")]
                self.assertEqual(len(build), 1)
                self.assertIn(f" -ldflags -H windowsgui -X main.warcraftLogsClientID={CLIENT_ID} -o ", build[0])
                # Without -trimpath Go records -ldflags in the exe, and the
                # search for the ID there would pass for a renamed variable.
                self.assertIn(" -trimpath ", build[0])
                self.assertEqual([line for line in self.order if CLIENT_ID in line], build)
                self.assertIn("client ID set.", result.stdout)
                self.assertNotIn("TEST PACKAGE", result.stdout)

    def test_no_good_client_id_stops_before_the_tests(self):
        file, opt_out = "RELAX_WCL_CLIENT_ID_FILE", "RELAX_NO_WCL_CLIENT_ID"
        malformed = "does not hold one well-formed client ID"
        cases = {
            "not set": ({"settings": {file: None}}, "set RELAX_WCL_CLIENT_ID_FILE"),
            "set empty": ({"settings": {file: ""}}, "set RELAX_WCL_CLIENT_ID_FILE"),
            "opt-out is not 1": ({"settings": {file: None, opt_out: "0"}}, "set RELAX_WCL_CLIENT_ID_FILE"),
            "both settings": ({"settings": {opt_out: "1"}}, "both set"),
            "no such file": ({"client_file": None}, "does not exist"),
            "a folder": ({"settings": {file: "{root}/dist"}}, "does not exist"),
            "the ID itself instead of a file": ({"settings": {file: CLIENT_ID}}, "does not exist"),
            "empty file": ({"client_file": ""}, malformed),
            "one digit short": ({"client_file": CLIENT_ID[:-1]}, malformed),
            "one digit more": ({"client_file": CLIENT_ID + "0"}, malformed),
            "not hexadecimal": ({"client_file": CLIENT_ID.replace("a", "g")}, malformed),
            "no dashes": ({"client_file": CLIENT_ID.replace("-", "")}, malformed),
            "quoted": ({"client_file": f'"{CLIENT_ID}"'}, malformed),
            "another -X behind it": ({"client_file": CLIENT_ID + " -X main.Version=0"}, malformed),
            "a second line": ({"client_file": f"{CLIENT_ID}\n{CLIENT_ID}\n"}, malformed),
            "a zero byte inside": ({"client_file": CLIENT_ID[:9].encode() + b"\0" + CLIENT_ID[9:].encode()}, malformed),
            "a zero byte at the end": ({"client_file": CLIENT_ID.encode() + b"\0"}, malformed),
            "UTF-16": ({"client_file": CLIENT_ID.encode("utf-16-le")}, malformed),
            "UTF-16 with a byte order mark": ({"client_file": CLIENT_ID.encode("utf-16")}, malformed),
            "two line endings": ({"client_file": CLIENT_ID + "\n\n"}, malformed),
            "a bare carriage return": ({"client_file": CLIENT_ID + "\r"}, malformed),
            "a Windows byte order mark": ({"client_file": b"\xef\xbb\xbf" + CLIENT_ID.encode()}, malformed),
        }
        if os.geteuid() != 0:  # root reads any file
            cases["unreadable"] = ({"settings": {file: "unreadable"}}, "cannot be read")
        for name, (kwargs, message) in cases.items():
            with self.subTest(name):
                result, log = self.run_release("1.9.8", **kwargs)
                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(message, result.stderr)
                self.assertEqual(len(result.stderr.splitlines()), 1, result.stderr)
                self.assertEqual((self.order, log), ([], []), "a long step ran")

    def test_package_without_client_id_says_so_first_and_last(self):
        result, _ = self.run_release("1.9.8", settings={"RELAX_WCL_CLIENT_ID_FILE": None, "RELAX_NO_WCL_CLIENT_ID": "1"})
        self.assertEqual(result.returncode, 0, result.stderr)
        last = result.stdout.splitlines()[-1]
        self.assertIn("TEST PACKAGE, do not publish", last)
        self.assertIn("without the Warcraft Logs client ID", last)
        # A release that stops half way has said it too, before any long step.
        for stop in ({"npm": "exit 3\n"}, {"gate_rc": 23}):
            stopped, _ = self.run_release("1.9.8", settings={"RELAX_WCL_CLIENT_ID_FILE": None, "RELAX_NO_WCL_CLIENT_ID": "1"}, **stop)
            self.assertNotEqual(stopped.returncode, 0)
            self.assertEqual(stopped.stdout.count("TEST PACKAGE, do not publish"), 1, stopped.stdout)
        result, _ = self.run_release("1.9.8", settings={"RELAX_WCL_CLIENT_ID_FILE": None, "RELAX_NO_WCL_CLIENT_ID": "1"})
        self.assertEqual([line.split()[0] for line in self.order], ["npm|ci", "go|test", "go|test", "go|build"])
        self.assertNotIn("-X", self.order[-1])

    def test_exe_without_the_client_id_stops_the_release(self):
        source = (ROOT / CLIENT_SOURCE).read_text()
        self.assertEqual(source.count("\nvar warcraftLogsClientID string\n"), 1)
        result, log = self.run_release("1.9.8", source=source.replace("warcraftLogsClientID", "reportClientID"))
        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn("the built app does not contain it", result.stderr)
        self.assertEqual(log, [])

    def test_raid_page_that_asks_for_an_id_stops_the_release(self):
        # "none": the test is gone, and go test exits 0; "late": it passed, and go test still failed
        for page_rc in (1, "none", "late"):
            with self.subTest(page_rc=page_rc):
                result, log = self.run_release("1.9.8", page_rc=page_rc)
                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn("the raid page of the built app", result.stderr)
                self.assertEqual(log, [])
        self.assertIn("\nfunc TestReleaseExeRaidPage(", (ROOT / "desktop/raid_release_exe_test.go").read_text())

    def test_client_id_stays_out_of_build_errors_and_traces(self):
        # run_release looks for the ID in all output.
        result, log = self.run_release("1.9.8", build_rc=7)
        self.assertEqual(result.returncode, 7)
        self.assertIn("link failed:", result.stderr)
        self.assertIn("[client ID]", result.stderr)
        self.assertEqual(log, [])
        result, _ = self.run_release("1.9.8", trace=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("+ RAID=yes", result.stderr, "the trace was not on")

    def test_client_id_file_is_read_once(self):
        # A file emptied after the check gave a finished build without the ID.
        result, _ = self.run_release("1.9.8", empty_after_read=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        build = [line for line in self.order if line.startswith("go|build ")]
        self.assertEqual(len(build), 1)
        self.assertIn(f" -X main.warcraftLogsClientID={CLIENT_ID} ", build[0])

    def test_client_id_is_not_exported_by_bash_a(self):
        # The go stub refuses to run with CLIENT_ID in its environment.
        result, log = self.run_release("1.9.8", allexport=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(log), 1)

    def test_client_id_form_is_the_one_the_app_accepts(self):
        client = (ROOT / "desktop/internal/raid/wclog/client.go").read_text()
        match = re.search(r"clientID\s+= regexp\.MustCompile\(`([^`]+)`\)", client)
        assert match is not None, "wclog's client ID pattern not found"
        form = match.group(1)
        self.assertEqual((form[0], form[-1]), ("^", "$"))
        self.assertIn(f'rb"{form[1:-1]}(\\r?\\n)?"', (ROOT / "scripts/release.sh").read_text())

    def test_failed_npm_install_stops_before_go(self):
        result, log = self.run_release("1.8.2", npm="exit 3\n")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.order, ["npm|ci --prefix .github --ignore-scripts"])
        self.assertEqual(log, [])

    def test_missing_npm_fails_early_with_the_command(self):
        result, log = self.run_release("1.8.2", npm=None, bare_path=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("run npm ci --prefix .github --ignore-scripts", result.stderr)
        self.assertEqual((self.order, log), ([], []))

    def test_refuse_only_exact_1_8_0(self):
        for version in ("1.8.0", "1.7.0", "1.7.1", "1.7.10", "1.8.1", "2.0.0", "1.8.00"):
            with self.subTest(version=version):
                result, log = self.run_release(version)
                self.assertEqual(result.returncode, 0, result.stderr)
                mode = "refuse" if version == "1.8.0" else "accept"
                kind = "RaidBundle" if tuple(map(int,version.split('.'))) >= (1,8,0) else "Bundle"
                self.assertEqual(log, [f"{mode}|v1.7.1|dist/RelaxCoach-{kind}-{version}.zip|{version}"])

    def test_invalid_release_version_never_reaches_a_gate(self):
        for version in ("1.8", "v1.8.0", "1.8.0-test", "1.8.0 "):
            with self.subTest(version=version):
                result, log = self.run_release(version)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(log, [])

    def test_raid_release_refuses_legacy_asset_or_checksum(self):
        for kwargs in ({"stale_asset": True}, {"stale_sum": True}):
            with self.subTest(kwargs=kwargs):
                result, log = self.run_release("1.8.0", **kwargs)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(log, [])
                self.assertIn("legacy bundle", result.stderr)

    def test_pinned_release_uses_last_tag_not_override(self):
        result, log = self.run_release("1.8.0", old_app="HEAD")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(log, ["refuse|v1.7.1|dist/RelaxCoach-RaidBundle-1.8.0.zip|1.8.0"])

    def test_other_versions_keep_old_app_override(self):
        result, log = self.run_release("1.7.1", old_app="v1.5.6")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(log, ["accept|v1.5.6|dist/RelaxCoach-Bundle-1.7.1.zip|1.7.1"])

    def test_refusal_probe_rejects_unpinned_versions(self):
        for version in ("1.7.0", "1.7.1", "1.8.1", "1.8", "v1.8.0", "1.8.0-test"):
            with self.subTest(version=version):
                result = subprocess.run(
                    ["bash", str(ROOT / "scripts/check_old_app_refuses_bundle.sh"),
                     "v1.7.1", "unused.zip", version],
                    cwd=ROOT, text=True, capture_output=True)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stderr, "Refusal gate is pinned to 1.8.0 only.\n")

    def test_refusal_probe_pins_complete_real_raid_inventory(self):
        source=(ROOT/'scripts/old_app_refusal_test.go').read_text()
        self.assertIn('const oldAppVersion = "1.8.0"',source)
        match=re.search(r'var oldAppRaidFiles = \[\]string\{([^}]+)\}',source)
        assert match is not None,'reviewed raid path inventory missing'
        paths=re.findall(r'"([^"]+)"',match.group(1))
        actual=sorted('Interface/AddOns/RelaxRaid/'+p.relative_to(ROOT/'addon/RelaxRaid').as_posix()
                      for p in (ROOT/'addon/RelaxRaid').rglob('*') if p.is_file())
        self.assertEqual(sorted(paths),actual)
        self.assertIn('No compatible new addon update is available. This is an app-only release for this updater;',source)
        self.assertIn('delete(m, "raidVersion")',source)

    def test_refusal_probe_first_file_matches_bundle_order(self):
        source=(ROOT/'scripts/old_app_refusal_test.go').read_text()
        first=min('Interface/AddOns/RelaxRaid/'+p.relative_to(ROOT/'addon/RelaxRaid').as_posix()
                  for p in (ROOT/'addon/RelaxRaid').rglob('*') if p.is_file())
        self.assertIn('const oldAppUnknownFile = "archive path is outside the fixed guild allowlist: '+first+'"',source)
        self.assertIn('strings.ReplaceAll(oldAppFallbackError, "'+first.removeprefix('Interface/AddOns/')+'",',source)

    def test_refusal_script_requires_every_named_pass(self):
        # Exercise the real shell wrapper with MOCKED Go output, not a 1.8.0
        # compatibility run. Archive the local published tag only for staging.
        names=['TestOldAppRefusalAssertions','TestOldAppRefusalReplacementExecutable',
               'TestOldAppRefusalStrippedBundleInstalls','TestOldAppRefusesRealBundle']
        names += ['TestOldAppRefusesRealBundle/prior-backup='+prior+'/'+route
                  for prior in ('true','false') for route in ('app-first','installer-fallback')]
        gitdir=subprocess.check_output(['git','rev-parse','--absolute-git-dir'],cwd=ROOT,text=True).strip()
        with tempfile.TemporaryDirectory() as temp:
            root=Path(temp)
            for folder in ('scripts','dist','bin'):(root/folder).mkdir()
            for name in ('check_old_app_refuses_bundle.sh','old_app_refusal_test.go'):
                shutil.copy2(ROOT/'scripts'/name,root/'scripts'/name)
            (root/'dist/RelaxCoach.exe').write_bytes(b'MZmock; never validated by Go')
            (root/'dist/bundle.zip').write_bytes(b'mock; never opened by Go')
            stub=root/'bin/go'
            stub.write_text('#!/usr/bin/env bash\n[[ "$RC_VERSION" == "1.8.0" ]] || exit 41\n'
                            'while IFS= read -r name; do\n'
                            '  [[ "$name" == "$MOCK_SKIP" ]] || printf -- "--- PASS: %s (0.00s)\\n" "$name"\n'
                            'done < "$MOCK_NAMES"\nexit 0\n')
            stub.chmod(0o755)
            (root/'names').write_text('\n'.join(names)+'\n')
            for skip in ('',*names):
                with self.subTest(skipped=skip):
                    env=dict(os.environ,GIT_DIR=gitdir,PATH=str(root/'bin')+os.pathsep+os.environ['PATH'],
                             MOCK_SKIP=skip,MOCK_NAMES=str(root/'names'))
                    result=subprocess.run(['bash','scripts/check_old_app_refuses_bundle.sh','v1.7.1',
                                           'dist/bundle.zip','1.8.0'],cwd=root,env=env,capture_output=True,text=True)
                    if skip:
                        self.assertNotEqual(result.returncode,0)
                        self.assertIn('missing PASS for '+skip,result.stderr)
                    else:self.assertEqual(result.returncode,0,result.stdout+result.stderr)

    def test_bundle_ci_fetches_tags_for_real_old_app_probe(self):
        workflow = (ROOT / '.github/workflows/ci.yml').read_text()
        bundle_job = workflow.split('  bundle-contract:', 1)[1].split('  required-ci:', 1)[0]
        self.assertIn('fetch-depth: 0', bundle_job, 'the real old-app gate needs published tag history in CI')

    def test_both_gates_fail_closed(self):
        for version in ("1.8.0", "1.7.1"):
            with self.subTest(version=version):
                result, log = self.run_release(version, gate_rc=23)
                self.assertEqual(result.returncode, 23)
                self.assertEqual(len(log), 1)
                self.assertNotIn("Local release assets built.", result.stdout)


class RealGateSetupTests(unittest.TestCase):
    def test_real_gate_selects_raid_asset_at_and_above_floor(self):
        for version in ('1.8.0','1.8.1'):
            with self.subTest(version=version), tempfile.TemporaryDirectory() as temp:
                root=Path(temp)
                (root/'addon/ForeverCoach').mkdir(parents=True)
                (root/'addon/ForeverCoach/ForeverCoach.toc').write_text(f'## Version: {version}\n')
                (root/'dist').mkdir()
                (root/'dist/RelaxCoach.exe').touch()
                bundle=root/f'dist/RelaxCoach-RaidBundle-{version}.zip'
                bundle.touch()
                case=RealRefusalGateTests if version=='1.8.0' else RealAcceptanceGateTests
                with mock.patch.object(sys.modules[__name__],'ROOT',root), \
                        mock.patch.dict(os.environ,{'CI':'true'}), \
                        mock.patch.object(subprocess,'check_output',return_value='mock-git-result\n'):
                    case.setUpClass()
                    self.assertEqual(case.bundle,bundle)

    def test_discovery_runs_the_current_release_gate_not_a_stale_bundle(self):
        def test_ids(suite):
            for test in suite:
                if isinstance(test, unittest.TestSuite):
                    yield from test_ids(test)
                else:
                    yield test.id()

        for version in ('1.8.0', '1.8.1', '1.9.0'):
            with self.subTest(version=version), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                (root / 'addon/ForeverCoach').mkdir(parents=True)
                (root / 'addon/ForeverCoach/ForeverCoach.toc').write_text(f'## Version: {version}\n')
                with mock.patch.object(sys.modules[__name__], 'ROOT', root):
                    suite = unittest.defaultTestLoader.loadTestsFromModule(sys.modules[__name__])
                real_ids = [name for name in test_ids(suite)
                            if '.RealRefusalGateTests.' in name or '.RealAcceptanceGateTests.' in name]
                selected = 'RealRefusalGateTests' if version == '1.8.0' else 'RealAcceptanceGateTests'
                self.assertTrue(real_ids, 'CI must collect a real gate')
                self.assertTrue(all(f'.{selected}.' in name for name in real_ids), real_ids)

    def test_missing_release_assets_fail_in_ci(self):
        for marker, version in ((m, v) for m in ('CI', 'GITHUB_ACTIONS')
                                for v in ('1.8.0', '1.7.1')):
            for missing in ('exe', 'bundle', 'both'):
                with self.subTest(marker=marker, version=version, missing=missing), tempfile.TemporaryDirectory() as temp:
                    root = Path(temp)
                    (root / 'dist').mkdir()
                    (root / 'addon/ForeverCoach').mkdir(parents=True)
                    (root / 'addon/ForeverCoach/ForeverCoach.toc').write_text(f'## Version: {version}\n')
                    if missing == 'exe':
                        kind = 'RaidBundle' if RAID_RELEASE(version) else 'Bundle'
                        (root / f'dist/RelaxCoach-{kind}-{version}.zip').touch()
                    if missing == 'bundle':
                        (root / 'dist/RelaxCoach.exe').touch()
                    with mock.patch.dict(os.environ, {marker: 'true'}, clear=True), \
                            mock.patch.object(sys.modules[__name__], 'ROOT', root):
                        try:
                            with self.assertRaisesRegex(AssertionError, 'release assets missing'):
                                case = RealRefusalGateTests if version == '1.8.0' else RealAcceptanceGateTests
                                case.setUpClass()
                        except unittest.SkipTest as exc:
                            self.fail(f'CI must fail, not skip: {exc}')

    def test_missing_release_assets_may_skip_outside_ci(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / 'addon/ForeverCoach').mkdir(parents=True)
            for version in ('1.8.0', '1.7.1'):
                (root / 'addon/ForeverCoach/ForeverCoach.toc').write_text(f'## Version: {version}\n')
                with (self.subTest(version=version),
                      mock.patch.dict(os.environ, {}, clear=True),
                      mock.patch.object(sys.modules[__name__], 'ROOT', root)):
                    with self.assertRaisesRegex(unittest.SkipTest, 'release assets missing'):
                        case = RealRefusalGateTests if version == '1.8.0' else RealAcceptanceGateTests
                        case.setUpClass()


def release_version():
    # The bundle contract also asserts that both build/release defaults match.
    toc = (ROOT / 'addon/ForeverCoach/ForeverCoach.toc').read_text()
    match = re.search(r'^## Version: (\d+\.\d+\.\d+)$', toc, re.M)
    if match is None:
        raise AssertionError('Coach release version missing or malformed')
    return match.group(1)


class RealGateAssets:
    @classmethod
    def setUpClass(cls):
        cls.version = release_version()
        cls.exe = ROOT / 'dist/RelaxCoach.exe'
        kind = 'RaidBundle' if RAID_RELEASE(cls.version) else 'Bundle'
        cls.bundle = ROOT / f'dist/RelaxCoach-{kind}-{cls.version}.zip'
        missing = [p.name for p in (cls.exe, cls.bundle) if not p.is_file()]
        if missing:
            message = 'release assets missing: ' + ', '.join(missing) + '; build before running the real old-app gate'
            if os.environ.get('CI') or os.environ.get('GITHUB_ACTIONS'):
                raise AssertionError(message)
            raise unittest.SkipTest(message)
        # Match release.sh: only 1.8.0 excludes its own published tag.
        describe = ['git', 'describe', '--tags', '--abbrev=0', '--match', 'v*']
        if cls.version == '1.8.0':
            describe += ['--exclude', 'v1.8.0']
        cls.old = subprocess.check_output(describe + ['HEAD'], cwd=ROOT, text=True).strip()
        cls.gitdir = subprocess.check_output(['git', 'rev-parse', '--absolute-git-dir'], cwd=ROOT, text=True).strip()


class RealRefusalGateTests(RealGateAssets, unittest.TestCase):
    """Only 1.8.0 is app-first; preserve its real old-code negative controls."""

    def run_gate(self, *, corrupt_exe=False, extra_path=False):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / 'scripts').mkdir()
            (root / 'dist').mkdir()
            for name in ('check_old_app_refuses_bundle.sh', 'old_app_refusal_test.go'):
                shutil.copy2(ROOT / 'scripts' / name, root / 'scripts' / name)
            exe = bytearray(self.exe.read_bytes())
            if corrupt_exe:
                exe[:2] = b'ZZ'  # preserve size, but not a Windows PE
            (root / 'dist/RelaxCoach.exe').write_bytes(exe)
            bundle = self.bundle
            if extra_path:
                bundle = root / 'dist/second-unknown.zip'
                shutil.copy2(self.bundle, bundle)
                with zipfile.ZipFile(bundle, 'a') as z:
                    z.writestr('Interface/AddOns/ForeverCoach/unexpected.lua', '-- not shipped')
            # The script archives the real tag from this repository, not mocked
            # installer code. All script writes and game fixtures stay isolated.
            env = dict(os.environ, GIT_DIR=self.gitdir)
            return subprocess.run(['bash', 'scripts/check_old_app_refuses_bundle.sh',
                                   self.old, str(bundle), '1.8.0'], cwd=root, env=env,
                                  text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)

    def test_real_gate_covers_backup_states_and_accepts_executable(self):
        result = self.run_gate()
        self.assertEqual(result.returncode, 0, result.stdout)
        for prior in ('true', 'false'):
            for route in ('app-first', 'installer-fallback'):
                self.assertIn('--- PASS: TestOldAppRefusesRealBundle/prior-backup=' + prior + '/' + route, result.stdout)
        self.assertIn('old app accepted replacement executable sha256=', result.stdout)

    def test_real_gate_rejects_invalid_replacement_executable(self):
        result = self.run_gate(corrupt_exe=True)
        self.assertNotEqual(result.returncode, 0, 'gate skipped old-app executable validation')
        self.assertIn('old app rejected replacement executable', result.stdout)

    def test_real_gate_rejects_a_second_unknown_archive_path(self):
        result = self.run_gate(extra_path=True)
        self.assertNotEqual(result.returncode, 0, 'first-error match hid a second unknown path')
        self.assertIn('unexpected old-app unknown path set', result.stdout)


class RealAcceptanceGateTests(RealGateAssets, unittest.TestCase):
    def test_real_old_app_accepts_current_bundle(self):
        result = subprocess.run(
            ['bash', str(ROOT / 'scripts/check_old_app_accepts_bundle.sh'),
             self.old, str(self.bundle), self.version],
            cwd=ROOT, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        self.assertEqual(result.returncode, 0, result.stdout)
        # go test exits zero even if GOFLAGS filtered out every test.
        self.assertIn('--- PASS: TestOldAppAcceptsRealBundle ', result.stdout)
        self.assertIn(f'Old app {self.old} accepts {self.bundle.name}.', result.stdout)
        print(result.stdout, end='')


def load_tests(loader, tests, pattern):
    # Explicit selection, not SkipTest: CI must run the real gate for the bundle
    # it just built, without requiring the historical 1.8.0 assets forever.
    real = RealRefusalGateTests if release_version() == '1.8.0' else RealAcceptanceGateTests
    return unittest.TestSuite(loader.loadTestsFromTestCase(case) for case in
                              (ReleaseGateTests, RealGateSetupTests, real))


if __name__ == "__main__":
    unittest.main(verbosity=2)
