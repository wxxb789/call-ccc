#!/usr/bin/env python3
"""call/ccc project gate — one command, real exit codes, no network for its required steps (the
disclosed ``portability`` step fetches the pin).

Steps, in order: gofmt, build, vet, test, portability, selftest, parity, oraclelock, citations,
secrets, hygiene, loc, eol, ruff.
Exit 0 only when every required step passed. A step that could not run prints SKIP/BOUNDARY with its
reason, and neither is counted as a pass: the verdict line names every one of them, so a run that
never checked something cannot read as a full ``GATE: PASS`` -- it says
``GATE: PASS (partial: ...)``. A step named in ``.harness/gate-required.txt`` must be PASS: any
other status -- FAIL, SKIP or BOUNDARY -- is rewritten to FAIL before the verdict, so it exits 1.

CLI contract:
    python .harness/gate.py [--group <name>] [--list] [--json]
Unknown flags or groups print usage to stderr and exit 2 without running any step.

Knobs (in-repo, auditable):
  .harness/gate-targets.txt   Go package patterns for build/vet/test; absent = ./...
  .harness/gate-goflags.txt   extra Go flags for build/vet/test (e.g. -tags fts5)
  .harness/upstream-manifest.txt  the carry manifest, which also says which files the secrets step
                              scans (this repository's own; the carried tree is the parity step's)
  .harness/gate-required.txt  steps that MUST be PASS; a listed step that is
                              skipped or a platform boundary fails
  .gitleaks.toml              committed gitleaks configuration (fail-closed if absent)
  .harness/upstream-parity.py source-side parity check, run when present
  .harness/portability.py     this module against a pristine pinned carry, run when present
  .harness/obligation-citations.py  the obligation manifests under docs/evidence/, run when present
  .harness/tests/             stdlib-unittest regression tests for this gate,
                              run by the selftest step
  CALLCCC_GATE_ROOT           run against another tree (used by
                              .harness/tests/test_gate.py); defaults to this repo
  CCC_UPSTREAM_DIR / CCC_UPSTREAM_CACHE  where the portability step takes its pinned checkout from
                              (read by .harness/portability.py; see docs/harness.md)
"""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import tomllib
from collections.abc import Sequence
from pathlib import Path

HARNESS_DIR = Path(os.path.realpath(__file__)).parent
if str(HARNESS_DIR) not in sys.path:
    sys.path.insert(0, str(HARNESS_DIR))

from lib.proc import canonical_path, run_cmd  # noqa: E402  (path set up above)
from hygiene_checks import check_eol_hygiene, check_ruff, check_source_loc  # noqa: E402
from upstream_manifest import (  # noqa: E402
    ManifestError,
    detect_layout,
    load_manifest,
)

ROOT = Path(canonical_path(os.environ.get("CALLCCC_GATE_ROOT") or HARNESS_DIR.parent))
PASS, FAIL, SKIP, BOUNDARY = "PASS", "FAIL", "SKIP", "BOUNDARY"
KNOWN_STEPS = ("gofmt", "build", "vet", "test", "portability", "selftest", "parity", "oraclelock",
               "citations", "secrets", "hygiene", "loc", "eol", "ruff")
SCHEMA_VERSION = 1

STEP_GROUPS: dict[str, tuple[str, ...]] = {
    "all": KNOWN_STEPS,
    "ci": KNOWN_STEPS,
    "go": ("gofmt", "build", "vet", "test"),
    "static": ("gofmt", "parity", "oraclelock", "secrets", "hygiene", "loc", "eol", "ruff"),
    "fast": ("gofmt", "selftest", "parity", "oraclelock", "secrets", "hygiene", "loc", "eol", "ruff"),
}

#: How many characters of ``*.go`` paths one ``gofmt`` invocation may carry. Windows caps a process
#: command line at 32 767 characters, and the carried tree's file list is far past that, so the step
#: runs bounded batches that stay well inside the cap on every platform -- see ``gofmt_batches``.
GOFMT_BATCH_CHARS = 8000

CITATIONS_TIMEOUT = 3600 + 300
PORTABILITY_TIMEOUT = 3600

#: Corporate package-feed host patterns and legacy npm SHA-1 integrity hashes rejected in owned files.
_CORP_FEED_RE = re.compile(
    rb"""
    (?<![a-z0-9_.-])
    (?:[a-z0-9_-]+\.)*
    (?:
        pkgs\.(?:visualstudio|dev\.azure)\.com
        | artifacts\.dev\.azure\.com
        | microsoft\.io
        | [a-z0-9_-]*ms-feed[a-z0-9_-]*(?:\.[a-z0-9_-]+)*
        | [a-z0-9_-]*packagefeedproxy[a-z0-9_-]*(?:\.[a-z0-9_-]+)*
        | (?:visualstudio\.com|dev\.azure\.com)
          (?=(?::[0-9]+)?/(?:[^\s"'<>?#]*/)?_packaging(?:[/\s"'<>?#]|$))
    )
    (?![a-z0-9_-]|\.[a-z0-9_-])
    """,
    re.IGNORECASE | re.VERBOSE,
)
_SHA1_INTEGRITY_RE = re.compile(rb'"integrity"\s*:\s*"(sha1-[^"\s]+)"|\bintegrity:\s*(sha1-\S+)')
_PUBLIC_PYPI = "https://pypi.org/simple"
_PUBLIC_NPM_HOSTS = frozenset({"registry.npmjs.org"})
_RESOLVED_URL_RE = re.compile(rb'"resolved"\s*:\s*"(https?://[^"\s]+)"')
_LOCKFILE_NAMES = frozenset({
    "package-lock.json",
    "pnpm-lock.yaml",
    "yarn.lock",
    "bun.lock",
    "bun.lockb",
    "uv.lock",
    "packages.lock.json",
    "Cargo.lock",
    "go.sum",
})
_GITLEAKS_CONFIG = ".gitleaks.toml"


def _is_ci() -> bool:
    return os.environ.get("CI", "").strip().lower() in {"1", "true", "yes"}


def read_list(name: str) -> list[str]:
    path = ROOT / ".harness" / name
    if not path.exists():
        return []
    items = []
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.split("#", 1)[0].strip()
        if line:
            items.append(line)
    return items


def run(cmd: list[str], env: dict[str, str] | None = None, timeout: int = 1800,
        cwd: Path | None = None,
        max_output_bytes: int | None = None) -> subprocess.CompletedProcess:
    """Execute one argv command via ``lib.proc.run_cmd`` (UTF-8, temp-file stdio, tree-kill).

    Returns a ``CompletedProcess`` so existing callers and test mocks keep one contract.
    Raises ``subprocess.TimeoutExpired`` when the hard deadline expires so callers that distinguish
    backstop timeouts (``step_citations``, ``step_portability``) handle them explicitly.
    """
    merged = os.environ.copy()
    merged["PYTHONUTF8"] = "1"
    merged["PYTHONIOENCODING"] = "utf-8"
    merged.update(env or {})
    kwargs: dict[str, object] = {"cwd": cwd or ROOT, "env": merged, "timeout": float(timeout)}
    if max_output_bytes is not None:
        kwargs["max_output_bytes"] = max_output_bytes
    elif cmd[:2] == ["git", "ls-files"]:
        kwargs["max_output_bytes"] = None
    outcome = run_cmd(cmd, **kwargs)  # type: ignore[arg-type]
    if outcome.timed_out:
        raise subprocess.TimeoutExpired(cmd, timeout, output=outcome.stdout, stderr=outcome.stderr)
    rc = 126 if outcome.returncode is None else outcome.returncode
    return subprocess.CompletedProcess(cmd, rc, outcome.stdout, outcome.stderr)


def tail(text: str, limit: int = 2500) -> str:
    text = (text or "").strip()
    return text if len(text) <= limit else "…\n" + text[-limit:]


def tracked_go_files() -> list[str]:
    """The ``*.go`` files gofmt looks at: the tracked ones, minus a top-level ``vendor/``."""
    proc = run(["git", "ls-files", "*.go"])
    if proc.returncode != 0:
        files = []
        for path in ROOT.rglob("*.go"):
            relative = path.relative_to(ROOT)
            if ".git" not in relative.parts and relative.parts[0] != "vendor":
                files.append(relative.as_posix())
        return sorted(files)
    return [line for line in proc.stdout.splitlines() if line and not line.startswith("vendor/")]


def _working_tree_files() -> list[str] | None:
    """Tracked plus untracked non-ignored files from git, or ``None`` if git cannot enumerate."""
    proc = run(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"])
    if proc.returncode != 0:
        return None
    return [entry for entry in proc.stdout.split("\0") if entry]


def _is_within_root(path: Path, real_root: str) -> bool:
    """True iff ``os.path.realpath(path)`` stays inside ``real_root`` (symlink escape guard)."""
    real_path = os.path.realpath(path)
    try:
        return os.path.commonpath([real_root, real_path]) == real_root
    except ValueError:
        return False


def go_targets() -> list[str]:
    return read_list("gate-targets.txt") or ["./..."]


def module_dir() -> Path:
    return ROOT / detect_layout(ROOT).module


def module_spelling(directory: Path) -> str:
    if directory == ROOT:
        return "."
    return directory.relative_to(ROOT).as_posix()


def go_flags() -> list[str]:
    flags: list[str] = []
    for line in read_list("gate-goflags.txt"):
        flags.extend(line.split())
    return flags


def go_env() -> tuple[dict[str, str], str | None]:
    """Return (environment, boundary_reason). boundary_reason means 'cannot build here'."""
    env = {"GOFLAGS": "-mod=mod", "CGO_ENABLED": "1"}
    if sys.platform.startswith("win") and not shutil.which("gcc"):
        return env, "no C compiler on PATH (CGO/SQLite steps cannot run on this host)"
    return env, None


def gofmt_batches(files: list[str], limit: int = GOFMT_BATCH_CHARS) -> list[list[str]]:
    batches: list[list[str]] = []
    batch: list[str] = []
    used = 0
    for path in files:
        cost = len(path) + 1
        if batch and used + cost > limit:
            batches.append(batch)
            batch, used = [], 0
        batch.append(path)
        used += cost
    if batch:
        batches.append(batch)
    return batches


def step_gofmt(go_files: list[str]) -> tuple[str, str]:
    if not shutil.which("gofmt"):
        return FAIL, "gofmt not found (Go toolchain is required)"
    if not go_files:
        return SKIP, "no Go sources in the tree yet"
    batches = gofmt_batches(go_files)
    unformatted: list[str] = []
    failed: list[str] = []
    for batch in batches:
        proc = run(["gofmt", "-l", *batch])
        if proc.returncode != 0:
            failed.append(tail(proc.stderr, 1200))
            continue
        unformatted.extend(line for line in proc.stdout.splitlines() if line.strip())
    if failed:
        return FAIL, (f"gofmt could not check {len(failed)} of {len(batches)} batch(es): "
                      + " | ".join(failed))
    if unformatted:
        more = f"\n… and {len(unformatted) - 40} more" if len(unformatted) > 40 else ""
        return FAIL, "not gofmt-clean:\n" + "\n".join(unformatted[:40]) + more
    return PASS, f"{len(go_files)} file(s) gofmt-clean"


def step_go(
    sub: str, go_files: list[str], boundary: str | None, targets: list[str], flags: list[str],
    module: Path,
) -> tuple[str, str]:
    name = {"build": "go build", "vet": "go vet", "test": "go test -count=1"}[sub]
    if not (module / "go.mod").exists():
        return SKIP, f"no go.mod in {module_spelling(module)} yet"
    if not go_files:
        return SKIP, "no Go sources in the tree yet"
    if boundary:
        return BOUNDARY, boundary
    if not shutil.which("go"):
        return FAIL, "go not found on PATH"
    env, _ = go_env()
    if sub == "test":
        cmd = ["go", "test", "-count=1", *flags, *targets]
    else:
        cmd = ["go", sub, *flags, *targets]
    proc = run(cmd, env=env, cwd=module)
    detail = tail((proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else ""))
    where = "" if module == ROOT else f" (in {module_spelling(module)})"
    if proc.returncode != 0:
        return FAIL, f"{name} {' '.join(targets)}{where} -> rc={proc.returncode}\n{detail}"
    if sub == "test":
        passed = sum(1 for line in (proc.stdout or "").splitlines() if line.startswith("ok "))
        return PASS, f"{passed} package(s) ok{where}"
    return PASS, f"{name} {' '.join(targets)}{where} -> rc=0"


def failing_tests(output: str) -> list[str]:
    """Every test the run named as a failure or an error, in the order it printed them."""
    named = []
    for line in output.splitlines():
        if not line.startswith(("FAIL: ", "ERROR: ")):
            continue
        _, sep, rest = line.partition(" (")
        qualifier, close, _ = rest.partition(")")
        if sep and close and "." in qualifier:
            named.append(line.strip())
    return named


def step_selftest() -> tuple[str, str]:
    """The harness's own tests: runs sharded in parallel when ``run_parallel.py`` is present."""
    tests = ROOT / ".harness" / "tests"
    if not tests.is_dir() or not any(tests.rglob("test_*.py")):
        return SKIP, "no .harness/tests/test_*.py in this tree yet"
    runner = tests / "run_parallel.py"
    if runner.is_file():
        cmd = [sys.executable, str(runner), "--tests-dir", str(tests)]
    else:
        cmd = [sys.executable, "-m", "unittest", "discover", "-s", ".harness/tests", "-p", "test_*.py"]
    proc = run(cmd, env={"PYTHONDONTWRITEBYTECODE": "1"}, timeout=900)
    output = (proc.stdout or "") + (proc.stderr or "")
    detail = tail(output, 1200)
    if proc.returncode != 0:
        named = failing_tests(output)
        listing = (f"\n{len(named)} failing test(s):\n" + "\n".join(named)) if named else ""
        return FAIL, f".harness/tests -> rc={proc.returncode}{listing}\n{detail}"
    ran = [line for line in (proc.stderr or "").splitlines() if line.startswith("Ran ")]
    return PASS, (ran[-1] if ran else "ok") + f" (rc={proc.returncode})"


def step_parity() -> tuple[str, str]:
    script = ROOT / ".harness" / "upstream-parity.py"
    if not script.exists():
        return SKIP, "no .harness/upstream-parity.py in this tree yet"
    proc = run([sys.executable, str(script)])
    if proc.returncode != 0:
        return FAIL, f"upstream-parity.py -> rc={proc.returncode}\n{tail((proc.stdout or '') + (proc.stderr or ''))}"
    return PASS, tail(proc.stdout, 800).replace("\n", " | ") or "rc=0"


def step_oraclelock() -> tuple[str, str]:
    """The frozen 0009a oracle against .harness/oracle-lock.txt (docs/harness.md)."""
    script = ROOT / ".harness" / "oracle-lock.py"
    if not script.exists():
        return SKIP, "no .harness/oracle-lock.py in this tree yet"
    proc = run([sys.executable, str(script), "--root", str(ROOT)], timeout=120)
    text = (proc.stdout or "") + (proc.stderr or "")
    if proc.returncode != 0:
        return FAIL, f"oracle-lock.py -> rc={proc.returncode}\n{tail(text, 2000)}"
    return PASS, tail(proc.stdout, 800).replace("\n", " | ") or "rc=0"


def step_citations() -> tuple[str, str]:
    """The obligation manifests: every cited test runs and passes."""
    script = ROOT / ".harness" / "obligation-citations.py"
    if not script.exists():
        return SKIP, "no .harness/obligation-citations.py in this tree yet"
    try:
        proc = run([sys.executable, str(script)], timeout=CITATIONS_TIMEOUT)
    except subprocess.TimeoutExpired as expired:
        out = expired.stdout if isinstance(expired.stdout, str) else ""
        return FAIL, (
            f"obligation-citations.py -> no verdict within {CITATIONS_TIMEOUT} s: the checker's own "
            f"total bound fires first, so this backstop budget was reached by a run that could not "
            f"report at all\n" + tail(out, 400)
        )
    text = (proc.stdout or "") + (proc.stderr or "")
    verdicts = [
        line for line in (proc.stdout or "").splitlines()
        if re.match(r"^citations: (PASS|FAIL|SKIP|BOUNDARY)(?: — .*)?$", line)
    ]
    if len(verdicts) != 1:
        return FAIL, (
            f"obligation-citations.py -> rc={proc.returncode}, {len(verdicts)} verdict line(s)\n"
            + tail(text, 1500)
        )
    status = verdicts[0].split(":", 1)[1].split(" — ", 1)[0].strip()
    if status == PASS and proc.returncode != 0:
        return FAIL, f"obligation-citations.py answered PASS with rc={proc.returncode}\n" + tail(text, 1500)
    if status == PASS:
        lines = [line for line in (proc.stdout or "").splitlines() if not line.startswith("citations: ")]
        return PASS, " | ".join(lines) or "rc=0"
    if status in (SKIP, BOUNDARY):
        return status, verdicts[0].split(" — ", 1)[-1]
    return FAIL, tail(text, 1500)


def secrets_scope() -> tuple[Path | None, int, str]:
    """Stage this repository's own tracked + non-ignored working-tree files for the leak scan.

    The carried AgentsView tree is not scanned here: it is upstream's content, byte-verified against
    the pinned revision by the parity step. Uses ``git ls-files -z --cached --others --exclude-standard``
    when git is available so gitignored local artifacts are excluded while untracked additions are
    scanned; falls back to a tree walk when running on a gitless throw-away tree.
    """
    manifest_path = ROOT / ".harness" / "upstream-manifest.txt"
    try:
        manifest = load_manifest(manifest_path)
    except (OSError, ManifestError) as broken:
        manifest = None
        manifest_note = f"no readable carry manifest ({broken}), so the whole tree was scanned"
    else:
        manifest_note = ""
    git_files = _working_tree_files()
    stage_root: str | None = None
    real_root = os.path.realpath(ROOT)
    try:
        stage_root = tempfile.mkdtemp(prefix="ccc-secrets-")
        staged = Path(stage_root)
        copied = 0
        if git_files is not None:
            candidates = (
                (rel, ROOT / rel) for rel in git_files
                if manifest is None or manifest.is_owned(rel)
            )
            scope_kind = "tracked + non-ignored working-tree"
        else:
            candidates = (
                (p.relative_to(ROOT).as_posix(), p)
                for p in ROOT.rglob("*")
                if (p.is_file() or p.is_symlink()) and ".git" not in p.relative_to(ROOT).parts
                and (manifest is None or manifest.is_owned(p.relative_to(ROOT).as_posix()))
            )
            scope_kind = "working-tree"
        for relative, path in candidates:
            if path.is_symlink() and not _is_within_root(path, real_root):
                raise OSError(
                    f"refusing symlink escaping repository root: {relative} -> {os.path.realpath(path)}"
                )
            if not path.is_file():
                continue
            if not _is_within_root(path, real_root):
                raise OSError(
                    f"refusing path escaping repository root: {relative} -> {os.path.realpath(path)}"
                )
            target = staged / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(path, target)
            copied += 1
    except OSError as failed:
        if stage_root is not None:
            shutil.rmtree(stage_root, ignore_errors=True)
        return None, 0, f"could not stage this repository's own files for the leak scan ({failed})"
    if copied == 0:
        shutil.rmtree(stage_root, ignore_errors=True)
        return None, 0, "staged 0 files for secret scan (fail-closed)"
    note = manifest_note or (
        f"{copied} {scope_kind} file(s) this repository owns (the carried upstream tree is covered "
        f"by the parity step, not by this scan)")
    return staged, copied, note


def step_secrets() -> tuple[str, str]:
    """Scan this repository's own files for credentials using committed ``.gitleaks.toml``."""
    config = ROOT / _GITLEAKS_CONFIG
    if not config.is_file():
        return FAIL, f"missing committed gitleaks config: {_GITLEAKS_CONFIG}"
    if not shutil.which("gitleaks"):
        if _is_ci():
            return FAIL, "gitleaks not installed on CI host (CI=true requires secret scan)"
        return SKIP, "gitleaks not installed on this host (CI installs it)"
    scope, copied, note = secrets_scope()
    if scope is None or copied <= 0:
        return FAIL, note
    try:
        proc = run(
            [
                "gitleaks", "dir", ".",
                "--config", str(config), "-v", "--redact=100", "--no-banner", "--exit-code", "7",
            ],
            cwd=scope,
            timeout=600,
        )
    finally:
        if scope != ROOT:
            shutil.rmtree(scope, ignore_errors=True)
    if proc.returncode == 0:
        return PASS, f"no leaks found in {note}"
    if proc.returncode == 7:
        details = ((proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else "")).strip()
        return FAIL, f"gitleaks reported leaks (redacted) in {note}:\n" + tail(details, 1200)
    details = ((proc.stderr or "") + ("\n" + proc.stdout if proc.stdout else "")).strip()
    return FAIL, f"gitleaks did not complete (rc={proc.returncode}): " + tail(details, 600)


def _lockfile_registry_findings(rel: str, name: str, raw: bytes) -> list[str]:
    """Verify lockfiles resolve packages from public registries only."""
    findings: list[str] = []
    if name == "uv.lock":
        try:
            data = tomllib.loads(raw.decode("utf-8", errors="replace"))
        except tomllib.TOMLDecodeError as exc:
            return [f"{rel}: unreadable TOML ({exc})"]
        for pkg in data.get("package", []):
            if not isinstance(pkg, dict):
                continue
            source = pkg.get("source")
            if isinstance(source, dict):
                registry = source.get("registry")
                if isinstance(registry, str) and registry.rstrip("/") != _PUBLIC_PYPI:
                    findings.append(
                        f"{rel}: package {pkg.get('name')} resolves from non-public registry {registry}"
                    )
    elif name == "package-lock.json":
        for lineno, line in enumerate(raw.splitlines(), 1):
            for m in _RESOLVED_URL_RE.finditer(line):
                url = m.group(1).decode("ascii", "replace")
                host = url.split("://", 1)[1].split("/", 1)[0].split(":", 1)[0].lower()
                if host not in _PUBLIC_NPM_HOSTS:
                    findings.append(f"{rel}:{lineno}: non-public npm registry URL ({url})")
    return findings


def step_hygiene() -> tuple[str, str]:
    """Reject corporate package mirrors in project-owned tracked files and sha1- in lockfiles."""
    manifest_path = ROOT / ".harness" / "upstream-manifest.txt"
    try:
        manifest = load_manifest(manifest_path)
    except (OSError, ManifestError):
        manifest = None
    git_files = _working_tree_files()
    if git_files is not None:
        rel_paths = [rel for rel in git_files if (ROOT / rel).is_file()]
    else:
        rel_paths = sorted(
            p.relative_to(ROOT).as_posix()
            for p in ROOT.rglob("*")
            if p.is_file() and ".git" not in p.relative_to(ROOT).parts
        )
    owned = [rel for rel in rel_paths if manifest is None or manifest.is_owned(rel)]
    if not owned:
        return SKIP, "no project-owned files in this tree"
    findings: list[str] = []
    for rel in owned:
        if rel in (".harness/gate.py", ".harness/tests/test_gate.py",
                   ".harness/tests/test_gate_probes.py", ".harness/tests/test_gate_host.py",
                   ".harness/tests/test_hygiene_checks.py"):
            continue
        path = ROOT / rel
        try:
            raw = path.read_bytes()
        except OSError:
            continue
        if b"\x00" in raw[:8192]:
            continue
        is_lock = path.name in _LOCKFILE_NAMES
        for lineno, line in enumerate(raw.splitlines(), 1):
            m = _CORP_FEED_RE.search(line)
            if m:
                findings.append(f"{rel}:{lineno}: corporate mirror URL ({m.group(0).decode('ascii', 'replace')})")
            if is_lock:
                s = _SHA1_INTEGRITY_RE.search(line)
                if s:
                    token = (s.group(1) or s.group(2) or b"sha1-").decode("ascii", "replace")
                    findings.append(f"{rel}:{lineno}: legacy sha1 integrity hash ({token})")
        if is_lock:
            findings.extend(_lockfile_registry_findings(rel, path.name, raw))
    if findings:
        shown = "\n".join(findings[:25])
        more = f"\n… and {len(findings) - 25} more" if len(findings) > 25 else ""
        return FAIL, f"{len(findings)} hygiene finding(s):\n{shown}{more}"
    return PASS, f"{len(owned)} owned file(s) free of corporate mirrors and sha1- lockfile entries"


def step_loc() -> tuple[str, str]:
    """Enforce <= 1,000 LOC on tracked owned hand-written source files."""
    return check_source_loc(ROOT, run)


def step_eol() -> tuple[str, str]:
    """Enforce LF-only line endings on tracked owned text files."""
    return check_eol_hygiene(ROOT, run)


def step_ruff() -> tuple[str, str]:
    """Run ruff static lint on `.harness/*.py` and `.harness/lib/*.py`."""
    return check_ruff(ROOT, run)


def step_portability() -> tuple[str, str]:
    """This module, built and tested against a pristine checkout of the pin."""
    script = ROOT / ".harness" / "portability.py"
    if not script.exists():
        return SKIP, "no .harness/portability.py in this tree yet"
    try:
        proc = run([sys.executable, str(script)], timeout=PORTABILITY_TIMEOUT)
    except subprocess.TimeoutExpired as expired:
        out = expired.stdout if isinstance(expired.stdout, str) else ""
        return FAIL, (
            f"portability.py -> no verdict within {PORTABILITY_TIMEOUT} s\n" + tail(out, 400)
        )
    text = (proc.stdout or "") + (proc.stderr or "")
    if proc.returncode == 0:
        return PASS, tail(proc.stdout, 800).replace("\n", " | ") or "rc=0"
    if proc.returncode == 2:
        verdicts = [
            line for line in (proc.stdout or "").splitlines()
            if line.startswith("portability: INCOMPLETE")
        ]
        reason = verdicts[-1] if verdicts else "portability.py could not run here"
        return SKIP, reason + " — " + tail(
            "\n".join(line for line in (proc.stdout or "").splitlines()
                      if line.startswith("  not checked:")), 300)
    return FAIL, tail(text, 1500)


def _known_selectors() -> tuple[str, ...]:
    return tuple(dict.fromkeys((*STEP_GROUPS.keys(), *KNOWN_STEPS)))


def _selected_steps(group: str | None) -> tuple[str, ...]:
    if group is None:
        return KNOWN_STEPS
    if group in STEP_GROUPS:
        return STEP_GROUPS[group]
    return (group,)


def _usage() -> str:
    return "usage: gate.py [--group <name>] [--list] [--json]"


def parse_args(argv: Sequence[str]) -> tuple[str | None, bool, bool, str | None]:
    """Parse CLI arguments. Returns ``(group, list_only, as_json, error_or_help)``."""
    group: str | None = None
    group_seen = False
    list_only = False
    as_json = False
    idx = 0
    while idx < len(argv):
        arg = argv[idx]
        if arg == "--list":
            list_only = True
        elif arg == "--json":
            as_json = True
        elif arg == "--group":
            if group_seen:
                return None, False, False, "duplicate --group"
            group_seen = True
            if idx + 1 >= len(argv):
                return None, False, False, "missing value for --group"
            group = argv[idx + 1]
            idx += 1
        elif arg.startswith("--group="):
            if group_seen:
                return None, False, False, "duplicate --group"
            group_seen = True
            group = arg.split("=", 1)[1]
        elif arg in ("-h", "--help"):
            return None, False, False, "__HELP__"
        else:
            return None, False, False, f"unknown argument: {arg}"
        idx += 1
    if list_only and (as_json or group is not None):
        return None, False, False, "--list cannot be combined with --group or --json"
    selectors = _known_selectors()
    if group is not None and group not in selectors:
        return None, False, False, f"unknown group {group!r}; valid: {', '.join(selectors)}"
    return group, list_only, as_json, None


def build_steps_timed(selected: Sequence[str] | None = None) -> list[tuple[str, str, str, int]]:
    wanted = set(KNOWN_STEPS if selected is None else selected)
    needs_go = bool(wanted & {"gofmt", "build", "vet", "test"})
    go_files = tracked_go_files() if needs_go else []
    targets = go_targets() if needs_go else []
    flags = go_flags() if needs_go else []
    module = module_dir() if needs_go else ROOT
    _, boundary = go_env() if needs_go else ({}, None)

    runners = {
        "gofmt": lambda: step_gofmt(go_files),
        "build": lambda: step_go("build", go_files, boundary, targets, flags, module),
        "vet": lambda: step_go("vet", go_files, boundary, targets, flags, module),
        "test": lambda: step_go("test", go_files, boundary, targets, flags, module),
        "portability": step_portability,
        "selftest": step_selftest,
        "parity": step_parity,
        "oraclelock": step_oraclelock,
        "citations": step_citations,
        "secrets": step_secrets,
        "hygiene": step_hygiene,
        "loc": step_loc,
        "eol": step_eol,
        "ruff": step_ruff,
    }
    steps: list[tuple[str, str, str, int]] = []
    for name in KNOWN_STEPS:
        if name not in wanted:
            continue
        started = time.perf_counter()
        status, detail = runners[name]()
        elapsed_ms = int(round((time.perf_counter() - started) * 1000))
        steps.append((name, status, detail, elapsed_ms))
    return steps


def build_steps() -> list[tuple[str, str, str]]:
    return [(name, status, detail) for name, status, detail, _ in build_steps_timed()]


def apply_required(
    steps: list[tuple[str, str, str]], required: set[str]
) -> list[tuple[str, str, str]]:
    """A required step that did not PASS is a failure of the gate, not a footnote."""
    out: list[tuple[str, str, str]] = []
    for name, status, detail in steps:
        if name in required and status != PASS:
            out.append((name, FAIL, f"REQUIRED but was {status}: {detail}"))
        else:
            out.append((name, status, detail))
    return out


def _render_list() -> None:
    print("Steps:")
    for name in KNOWN_STEPS:
        print(f"  {name}")
    print("Groups:")
    for group_name, members in STEP_GROUPS.items():
        print(f"  {group_name:<10} {', '.join(members)}")


def main(argv: Sequence[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        reconfigure = getattr(stream, "reconfigure", None)
        if callable(reconfigure):
            try:
                reconfigure(encoding="utf-8", errors="replace")
            except (OSError, ValueError):
                pass
    raw_argv = list(sys.argv[1:] if argv is None else argv)
    group, list_only, as_json, error = parse_args(raw_argv)
    if error == "__HELP__":
        print(_usage())
        return 0
    if error is not None:
        print(f"gate: {error}\n{_usage()}", file=sys.stderr)
        return 2
    if list_only:
        _render_list()
        return 0

    selected = _selected_steps(group)
    required = set(read_list("gate-required.txt"))
    timed = build_steps_timed(selected)
    checked = apply_required([(n, s, d) for n, s, d, _ in timed], required)
    ms_by_name = {n: ms for n, _, _, ms in timed}
    steps: list[tuple[str, str, str, int]] = [
        (n, s, d, ms_by_name[n]) for n, s, d in checked
    ]
    for name in sorted(required - set(KNOWN_STEPS)):
        steps.append((f"required:{name}", FAIL, f"gate-required.txt names an unknown step: {name}", 0))

    failed = [s[0] for s in steps if s[1] == FAIL]
    partial = [s[0] for s in steps if s[1] in (SKIP, BOUNDARY)]
    ok = not failed and bool(steps)

    if as_json:
        payload = {
            "schema_version": SCHEMA_VERSION,
            "ok": ok,
            "partial": partial,
            "checks": [
                {"id": name, "status": status, "detail": detail, "ms": ms}
                for name, status, detail, ms in steps
            ],
        }
        print(json.dumps(payload, indent=2))
        return 0 if ok else 1

    print(f"gate: {ROOT}")
    print(f"gate: go={shutil.which('go') or 'missing'} module={module_spelling(module_dir())} "
          f"targets={' '.join(go_targets())}")
    for name, status, detail, ms in steps:
        print(f"  {status:<8} {name:<11} {detail} [{ms / 1000:.2f}s]")

    print("\nTiming (slowest first):")
    for name, _, _, ms in sorted(steps, key=lambda item: (-item[3], item[0])):
        print(f"  {ms / 1000:6.2f}s  {name}")

    passed_count = sum(1 for _, st, _, _ in steps if st == PASS)
    failed_count = len(failed)
    skipped_count = len(partial)
    print(f"{passed_count} passed, {failed_count} failed, {skipped_count} skipped")

    if failed:
        print("GATE: FAIL — " + ", ".join(failed))
        return 1
    if not steps:
        print("GATE: FAIL — zero steps executed")
        return 1
    if partial:
        print("GATE: PASS (partial: " + ", ".join(partial) + " did not run — see reasons above)")
    else:
        print("GATE: PASS")
    return 0


if __name__ == "__main__":
    sys.exit(main())
