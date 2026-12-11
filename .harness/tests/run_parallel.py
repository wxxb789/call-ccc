"""Parallel unittest runner for `.harness/tests` (stdlib-only, zero extra deps).

Shards discovered `test_*.py` modules across worker processes using
`ThreadPoolExecutor`, splitting heavy subprocess/nested-suite classes down to
method or class granularity so no single slow target dominates wall-clock time.
"""

from __future__ import annotations

import os
import sys
import time
import unittest
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

HARNESS_DIR = Path(os.path.realpath(__file__)).parents[1]
TESTS_DIR = Path(os.path.realpath(__file__)).parent
REPO_ROOT = HARNESS_DIR.parent

if str(HARNESS_DIR) not in sys.path:
    sys.path.insert(0, str(HARNESS_DIR))

from lib.proc import run_cmd, terminate_active_processes  # noqa: E402

#: Modules split to per-class granularity.
SPLIT_BY_CLASS = frozenset({
    "test_gate",
    "test_gate_host",
    "test_gate_probes",
    "test_upstream_parity",
    "test_upstream_parity_git",
    "test_obligation_citations",
    "test_portability",
})

#: Classes split to individual test methods (e.g. HostCase runs two nested full-suite children).
SPLIT_BY_METHOD_CLASSES = frozenset({
    "HostCase",
})


def _collect_targets(tests_dir: Path) -> list[str]:
    targets: list[str] = []
    loader = unittest.TestLoader()
    tests_str = str(tests_dir)
    added = False
    if tests_str not in sys.path:
        sys.path.insert(0, tests_str)
        added = True
    try:
        for path in sorted(tests_dir.glob("test_*.py")):
            mod = path.stem
            if mod in SPLIT_BY_CLASS:
                suite = loader.loadTestsFromName(mod)
                seen_classes: list[str] = []
                for group in suite:
                    for case in group:
                        if isinstance(case, unittest.loader._FailedTest):  # type: ignore[attr-defined]
                            raise RuntimeError(f"failed to load test module {mod}: {case.id()}")
                        case_id = case.id()
                        cls_id = case_id.rsplit(".", 1)[0]
                        cls_name = cls_id.rsplit(".", 1)[-1]
                        if cls_name in SPLIT_BY_METHOD_CLASSES:
                            targets.append(case_id)
                        elif cls_id not in seen_classes:
                            seen_classes.append(cls_id)
                targets.extend(seen_classes)
            else:
                targets.append(mod)
    finally:
        if added and tests_str in sys.path:
            sys.path.remove(tests_str)
    return targets


def _run_target(
    target: str, tests_dir: Path, cwd: Path, env: dict[str, str],
    *, verbosity: int = 1, descriptions: bool = True, windows_without_compiler: bool = False,
    timeout: float = 900.0,
) -> tuple[str, int, float, str, int]:
    start = time.perf_counter()
    prelude = [
        "import os, shutil, sys, unittest",
        f"sys.path.insert(0, {str(tests_dir)!r})",
    ]
    if windows_without_compiler:
        prelude.extend([
            "import gate_test_helpers",
            "sys.platform = 'win32'",
            "shutil.which = gate_test_helpers.windows_like_which",
        ])
    prelude.extend([
        f"suite = unittest.defaultTestLoader.loadTestsFromName({target!r})",
        f"res = unittest.TextTestRunner(verbosity={verbosity}, descriptions={descriptions!r}).run(suite)",
        "sys.exit(0 if res.wasSuccessful() else 1)",
    ])
    code = "; ".join(prelude)
    outcome = run_cmd(
        [sys.executable, "-c", code],
        cwd=cwd,
        env=env,
        timeout=timeout,
        max_output_bytes=None,
    )
    elapsed = time.perf_counter() - start
    rc = 126 if outcome.returncode is None else outcome.returncode
    output = (outcome.stdout or "") + (outcome.stderr or "")
    ran_count = 0
    for line in output.splitlines():
        if line.startswith("Ran "):
            parts = line.split()
            if len(parts) >= 2 and parts[1].isdigit():
                ran_count = int(parts[1])
    return target, rc, elapsed, output, ran_count


def main(argv: list[str] | None = None) -> int:
    tests_dir = TESTS_DIR
    cwd = REPO_ROOT
    verbosity = 1
    descriptions = True
    windows_without_compiler = False
    workers_override: int | None = None
    args = list(sys.argv[1:] if argv is None else argv)
    idx = 0
    while idx < len(args):
        arg = args[idx]
        if arg == "--tests-dir" and idx + 1 < len(args):
            tests_dir = Path(os.path.realpath(args[idx + 1]))
            cwd = tests_dir.parents[1] if tests_dir.parent.name == ".harness" else tests_dir.parent
            idx += 2
        elif arg == "-v":
            verbosity = 2
            idx += 1
        elif arg == "--no-descriptions":
            descriptions = False
            idx += 1
        elif arg == "--windows-without-compiler":
            windows_without_compiler = True
            idx += 1
        elif arg == "--workers" and idx + 1 < len(args):
            try:
                workers_override = int(args[idx + 1])
            except ValueError:
                print(f"invalid --workers value: {args[idx + 1]!r}", file=sys.stderr)
                return 2
            if workers_override < 1:
                print("--workers must be >= 1", file=sys.stderr)
                return 2
            idx += 2
        else:
            print(
                "usage: run_parallel.py [--tests-dir <dir>] [-v] [--no-descriptions] "
                "[--windows-without-compiler] [--workers <n>]",
                file=sys.stderr,
            )
            return 2

    try:
        targets = _collect_targets(tests_dir)
    except Exception as exc:
        print(f"discovery failed in {tests_dir}: {exc}", file=sys.stderr)
        return 1
    if not targets:
        print(f"Ran 0 tests in 0.000s (no test targets discovered in {tests_dir})\n\nFAILED",
              file=sys.stderr)
        return 1

    env = os.environ.copy()
    env["PYTHONDONTWRITEBYTECODE"] = "1"
    env.setdefault("PYTHONUTF8", "1")
    env.setdefault("PYTHONIOENCODING", "utf-8")
    nested = bool(env.get("CALLCCC_SUITE_SELFCHECK"))
    cpu = os.cpu_count() or 4
    # Cap workers in nested self-check children so two concurrent HostCase runs do not oversubscribe
    # Windows process creation.
    max_workers = max(2, min(4, cpu // 2)) if nested else max(2, min(6, cpu))
    if workers_override is not None:
        workers = min(len(targets), workers_override)
    else:
        workers = min(len(targets), max_workers)
    t0 = time.perf_counter()
    total_tests = 0
    failed: list[tuple[str, int, str]] = []
    outputs: list[tuple[str, str]] = []

    if workers == 1:
        for target in targets:
            try:
                _, rc, elapsed, out, count = _run_target(
                    target, tests_dir, cwd, env,
                    verbosity=verbosity, descriptions=descriptions,
                    windows_without_compiler=windows_without_compiler,
                )
            except KeyboardInterrupt:
                terminate_active_processes()
                raise
            total_tests += count
            outputs.append((target, out))
            if rc != 0:
                failed.append((target, rc, out))
                if verbosity < 2:
                    print(f"[FAIL rc={rc}] {target} ({elapsed:.2f}s)")
            elif verbosity < 2:
                print(f"[OK] {target} ({count} tests, {elapsed:.2f}s)")
    else:
        pool = ThreadPoolExecutor(max_workers=workers)
        futures = []
        interrupted = False
        try:
            futures = [
                pool.submit(
                    _run_target, target, tests_dir, cwd, env,
                    verbosity=verbosity, descriptions=descriptions,
                    windows_without_compiler=windows_without_compiler,
                )
                for target in targets
            ]
            for fut in as_completed(futures):
                target, rc, elapsed, out, count = fut.result()
                total_tests += count
                outputs.append((target, out))
                if rc != 0:
                    failed.append((target, rc, out))
                    if verbosity < 2:
                        print(f"[FAIL rc={rc}] {target} ({elapsed:.2f}s)")
                elif verbosity < 2:
                    print(f"[OK] {target} ({count} tests, {elapsed:.2f}s)")
        except KeyboardInterrupt:
            interrupted = True
            for fut in futures:
                fut.cancel()
            terminate_active_processes()
            raise
        finally:
            pool.shutdown(wait=not interrupted, cancel_futures=interrupted)

    if verbosity >= 2:
        for _, out in sorted(outputs):
            if out:
                sys.stderr.write(out if out.endswith("\n") else out + "\n")

    total = time.perf_counter() - t0
    if failed:
        if verbosity < 2:
            for target, _, out in sorted(failed):
                print(f"\n=== {target} ===\n{out}", file=sys.stderr)
        print(f"Ran {total_tests} tests in {total:.3f}s\n\nFAILED (targets={len(failed)})",
              file=sys.stderr)
        return 1

    if total_tests == 0:
        print(f"Ran 0 tests in {total:.3f}s (targets executed zero tests)\n\nFAILED",
              file=sys.stderr)
        return 1

    print(f"Ran {total_tests} tests in {total:.3f}s\n\nOK", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
