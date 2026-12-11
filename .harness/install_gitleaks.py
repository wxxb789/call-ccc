#!/usr/bin/env python3
"""Cross-platform pinned gitleaks installer (stdlib only, SHA-256 verified).

Downloads the pinned release archive for the running OS/architecture, verifies
its SHA-256 digest before extracting via stdlib ``tarfile``/``zipfile`` (never
shelling out to ``unzip``/``tar``), installs the ``gitleaks`` binary into
``--dest`` (or ``~/.local/bin``), and appends that directory to ``GITHUB_PATH``
when running under GitHub Actions.
"""

from __future__ import annotations

import hashlib
import os
import platform
import shutil
import stat
import sys
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

GITLEAKS_VERSION = "8.30.1"
RELEASE_BASE = f"https://github.com/gitleaks/gitleaks/releases/download/v{GITLEAKS_VERSION}"

#: Pinned (os_tag, arch_tag) -> (asset_name, sha256_hex) from v8.30.1 checksums.txt.
ASSETS: dict[tuple[str, str], tuple[str, str]] = {
    ("linux", "x64"): (
        f"gitleaks_{GITLEAKS_VERSION}_linux_x64.tar.gz",
        "551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb",
    ),
    ("linux", "arm64"): (
        f"gitleaks_{GITLEAKS_VERSION}_linux_arm64.tar.gz",
        "e4a487ee7ccd7d3a7f7ec08657610aa3606637dab924210b3aee62570fb4b080",
    ),
    ("darwin", "x64"): (
        f"gitleaks_{GITLEAKS_VERSION}_darwin_x64.tar.gz",
        "dfe101a4db2255fc85120ac7f3d25e4342c3c20cf749f2c20a18081af1952709",
    ),
    ("darwin", "arm64"): (
        f"gitleaks_{GITLEAKS_VERSION}_darwin_arm64.tar.gz",
        "b40ab0ae55c505963e365f271a8d3846efbc170aa17f2607f13df610a9aeb6a5",
    ),
    ("windows", "x64"): (
        f"gitleaks_{GITLEAKS_VERSION}_windows_x64.zip",
        "d29144deff3a68aa93ced33dddf84b7fdc26070add4aa0f4513094c8332afc4e",
    ),
    ("windows", "arm64"): (
        f"gitleaks_{GITLEAKS_VERSION}_windows_arm64.zip",
        "b95f5e4f5c425cedca7ee203d9afd29597e692c4924a12ed42f970537c72cc0f",
    ),
}


def detect_target(system: str | None = None, machine: str | None = None) -> tuple[str, str]:
    raw_os = (system or platform.system()).strip().lower()
    raw_arch = (machine or platform.machine()).strip().lower()
    if raw_os.startswith("linux"):
        os_tag = "linux"
    elif raw_os == "darwin":
        os_tag = "darwin"
    elif raw_os.startswith("win"):
        os_tag = "windows"
    else:
        raise RuntimeError(f"unsupported OS for gitleaks install: {raw_os!r}")
    if raw_arch in ("x86_64", "amd64", "x64"):
        arch_tag = "x64"
    elif raw_arch in ("arm64", "aarch64"):
        arch_tag = "arm64"
    else:
        raise RuntimeError(f"unsupported CPU architecture for gitleaks install: {raw_arch!r}")
    return os_tag, arch_tag


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(65536), b""):
            digest.update(chunk)
    return digest.hexdigest()


def extract_binary(archive: Path, binary_name: str, dest_dir: Path) -> Path:
    """Extract the single ``binary_name`` member safely into ``dest_dir``."""
    dest_dir.mkdir(parents=True, exist_ok=True)
    target = dest_dir / binary_name
    if archive.name.endswith(".zip"):
        with zipfile.ZipFile(archive) as zf:
            matches = [info for info in zf.infolist() if Path(info.filename).name == binary_name]
            if len(matches) != 1:
                raise RuntimeError(f"expected 1 {binary_name} in {archive.name}, found {len(matches)}")
            with zf.open(matches[0], "r") as src, target.open("wb") as dst:
                shutil.copyfileobj(src, dst)
    elif archive.name.endswith(".tar.gz"):
        with tarfile.open(archive, "r:gz") as tf:
            matches = [
                member for member in tf.getmembers()
                if member.isfile() and Path(member.name).name == binary_name
            ]
            if len(matches) != 1:
                raise RuntimeError(f"expected 1 {binary_name} in {archive.name}, found {len(matches)}")
            extracted = tf.extractfile(matches[0])
            if extracted is None:
                raise RuntimeError(f"could not read {binary_name} from {archive.name}")
            with extracted, target.open("wb") as dst:
                shutil.copyfileobj(extracted, dst)
    else:
        raise RuntimeError(f"unsupported archive format: {archive.name}")
    if os.name != "nt":
        target.chmod(target.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
    return target


def install(dest_dir: Path, *, os_tag: str | None = None, arch_tag: str | None = None) -> Path:
    target_key = (os_tag, arch_tag) if os_tag and arch_tag else detect_target()
    if target_key not in ASSETS:
        raise RuntimeError(f"no pinned gitleaks v{GITLEAKS_VERSION} asset for {target_key}")
    asset_name, expected_sha = ASSETS[target_key]
    binary_name = "gitleaks.exe" if target_key[0] == "windows" else "gitleaks"
    url = f"{RELEASE_BASE}/{asset_name}"
    with tempfile.TemporaryDirectory(prefix="ccc-gitleaks-") as tmpdir:
        archive = Path(tmpdir) / asset_name
        req = urllib.request.Request(url, headers={"User-Agent": "call-ccc-harness"})
        with urllib.request.urlopen(req, timeout=120) as resp, archive.open("wb") as out:
            shutil.copyfileobj(resp, out)
        actual_sha = sha256_file(archive)
        if actual_sha != expected_sha:
            raise RuntimeError(
                f"SHA-256 mismatch for {asset_name}: expected {expected_sha}, got {actual_sha}"
            )
        installed = extract_binary(archive, binary_name, dest_dir)
    github_path = os.environ.get("GITHUB_PATH")
    if github_path:
        with Path(github_path).open("a", encoding="utf-8") as handle:
            handle.write(f"{dest_dir}\n")
    return installed


def main(argv: list[str] | None = None) -> int:
    args = list(sys.argv[1:] if argv is None else argv)
    dest = Path(os.environ.get("RUNNER_TEMP") or tempfile.gettempdir()) / "ccc-tools" / "bin"
    idx = 0
    while idx < len(args):
        if args[idx] == "--dest" and idx + 1 < len(args):
            dest = Path(args[idx + 1]).expanduser().resolve()
            idx += 2
        else:
            print("usage: install_gitleaks.py [--dest <dir>]", file=sys.stderr)
            return 2
    installed = install(dest)
    print(f"installed gitleaks v{GITLEAKS_VERSION} to {installed}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
