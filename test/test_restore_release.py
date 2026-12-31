#!/usr/bin/env python3
"""Offline 1.8.x/1.9.x -> 2.1.1 updater/restore and real bundle release gate.
Requires actual release assets; never synthesizes an EXE, checksum or bundle.
Published source is archived by commit. Only its new probe test is added.
"""
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
PUBLISHED = "acc906c1071297ac7358592feb85b19ea01af681"
BASE = "604ac85f1168257750114f80cca6977f269fbb21"  # Relax Raid 0.3.6 (death recap: avoidable list for rules 1.7.0)

def run(args, cwd=ROOT, env=None):
    print("+", " ".join(map(str, args)), flush=True)
    subprocess.run(args, cwd=cwd, env=env, check=True)

def archive(commit, *paths):
    return subprocess.check_output(["git", "archive", commit, *paths], cwd=ROOT)

def main():
    assets = Path(os.environ.get("RC_ASSETS", ROOT / "dist")).resolve()
    names = ["RelaxCoach.exe", "SHA256SUMS.txt", "RelaxCoach-RaidBundle-2.1.1.zip"]
    hashes = {name: hashlib.sha256((assets / name).read_bytes()).hexdigest() for name in names}
    sums = (assets / "SHA256SUMS.txt").read_text()
    for name in names:
        if name != "SHA256SUMS.txt":
            assert f"{hashes[name]}  {name}" in sums, f"actual checksum missing: {name}"
    with zipfile.ZipFile(assets / names[2]) as bundle:
        with tarfile.open(fileobj=io.BytesIO(archive(BASE, "addon/RelaxRaid"))) as baseline:
            expected = {"Interface/AddOns/RelaxRaid/"+m.name.removeprefix("addon/RelaxRaid/"): baseline.extractfile(m).read() for m in baseline if m.isfile()}
        actual = {n: bundle.read(n) for n in bundle.namelist() if n.startswith("Interface/AddOns/RelaxRaid/") and not n.endswith("/")}
        assert actual == expected, "RelaxRaid differs from the frozen base archive"
        assert b"## Version: 0.3.6" in actual["Interface/AddOns/RelaxRaid/RelaxRaid.toc"]
        print(f"RelaxRaid byte-identical to {BASE}: {len(actual)} files, TOC 0.3.6", flush=True)
    with tempfile.TemporaryDirectory(prefix="restore-release-", dir=os.environ.get("GOTMPDIR")) as tmp:
        tmp = Path(tmp)
        with tarfile.open(fileobj=io.BytesIO(archive(PUBLISHED, "desktop"))) as donor:
            donor.extractall(tmp, filter="data")
        shutil.copyfile(ROOT / "test/restore/published_190_probe_test.go", tmp / "desktop/zz_restore_published_probe_test.go")
        env = dict(os.environ, RC_ASSETS=str(assets), RC_PUBLISHED_GAME=str(tmp / "fixture/_forever_"))
        run(["go", "test", "-count=1", "-timeout", "3m", "-run", "^TestPublished190", "-v", "."], cwd=tmp / "desktop", env=env)
        run(["go", "test", "-count=1", "-timeout", "3m", "-run", "^TestRestore(Published190Fixture|ReleaseBundleAllowlist|Published190ThenApply211)$", "-v", "."], cwd=ROOT / "desktop", env=env)
    for tag in ["v1.8.0", "v1.8.1", "v1.8.2", "v1.9.1", "v1.9.2", "v1.9.3", "v1.9.4", "v1.9.5", "v1.9.6", "v1.9.7", "v1.9.8", "v1.9.9", "v1.9.10", "v1.9.11", "v1.9.12", "v1.9.13", "v1.9.14", "v1.9.15", "v1.9.16", "v1.9.17", "v1.9.18", "v1.9.19", "v1.9.20", "v2.0.0", "v2.1.0"]:
        with tempfile.TemporaryDirectory(prefix="published-app-", dir=os.environ.get("GOTMPDIR")) as tmp:
            tmp = Path(tmp)
            with tarfile.open(fileobj=io.BytesIO(archive(tag, "desktop"))) as donor:
                donor.extractall(tmp, filter="data")
            shutil.copyfile(ROOT / "test/restore/published_app_probe_test.go", tmp / "desktop/zz_published_app_probe_test.go")
            env = dict(os.environ, RC_ASSETS=str(assets), RC_OLD_VERSION=tag.removeprefix("v"))
            run(["go", "test", "-count=1", "-timeout", "3m", "-run", "^TestPublishedAppUpdatesToActual211$", "-v", "."], cwd=tmp / "desktop", env=env)
        run(["bash", "scripts/check_old_app_accepts_bundle.sh", tag, str(assets / names[2]), "2.1.1"])
    print(json.dumps(dict(published=PUBLISHED, base=BASE, asset_sha256=hashes, raid_files=len(actual), result="PASS"), indent=2))

if __name__ == "__main__":
    main()
