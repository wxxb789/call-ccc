#!/usr/bin/env python3
"""Native acceptance for a selected Claude Code → Codex conversion (goals 0009d–0013).

Drives Codex's app-server against a selected/compacted/summarized/redacted/reasoning-transformed
session converted from committed Claude fixtures. Pure report-audit checks live in
``codex_selected_checks.py``.
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

from codex_selected_checks import (  # noqa: E402
    COMPACTION_LOSSES as COMPACTION_LOSSES,
    REASONING_ACTIONS as REASONING_ACTIONS,
    REDACTION_LOSSES as REDACTION_LOSSES,
    REDACTION_SECRETS,
    SUMMARY_DISPOSITIONS as SUMMARY_DISPOSITIONS,
    SUMMARY_MAX_BYTES,
    SUMMARY_MODES,
    SUMMARY_STYLES,
    compaction_checks,
    reasoning_checks,
    redaction_checks,
    region_count as region_count,
    selection_checks,
    summary_checks,
    summary_file_style,
)
from native_check_common import (  # noqa: E402
    RESULTS,
    jsonl_parse_error,
    record,
    run,
    sha256,
    tree_digest,
)


def _load_codex_native_check():
    spec = importlib.util.spec_from_file_location("ccc_codex_native_check", HERE / "codex-native-check.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


CODEX_NATIVE = _load_codex_native_check()

SOURCE_PROVIDER = CODEX_NATIVE.SOURCE_PROVIDER
SOURCE_SESSION = CODEX_NATIVE.SOURCE_SESSION
FIXTURE_ROOT = CODEX_NATIVE.FIXTURE_ROOT
COPY_ROOT = CODEX_NATIVE.COPY_ROOT
GO_TAGS = CODEX_NATIVE.GO_TAGS
BINARY = CODEX_NATIVE.BINARY

DEFAULT_SELECTION = "0-3"
DEFAULT_EXPECTED = ("Summarize the retry policy in internal/retry/policy.go.",
                    "I will read the retry policy first.")
DEFAULT_EXCLUDED = ("Four attempts with exponential backoff",)

COMPACTION_SESSION = "d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58"
COMPACTION_PROMPT = ("Summarize the retry policy for the 重试预算 🚀, then read "
                     "internal/retry/policy.go.")
COMPACTION_SELECTION = "0-"
COMPACTION_PROTECT = "0-1"

REDACTION_SESSION = "1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46"
REDACTION_PATTERN = r"CCC-CUSTOM-[0-9a-f]{6}"
REDACTION_SELECTION = "0-"
REDACTION_EXPECTED = ("Check the redaction fixture:", "The fixture values were recorded")

REASONING_SESSION = "3d7f2a91-5c4e-4b16-9f82-6a1d0e4c7b53"
REASONING_SELECTION = "0-"
REASONING_NOTED = ("[ccc:reasoning mode=note", "I will read the persisted trace first.")
REASONING_INTACT = ("I will read the persisted trace first.",)
REASONING_TRACES = (
    "Reading the fixture's own bytes before answering",
    "The trace exists only as persisted reasoning text",
    "A user row's trace is not assistant reasoning",
)


def last_meaningful_line(text: str) -> str:
    lines = [line.strip() for line in (text or "").splitlines() if line.strip()]
    return lines[-1] if lines else ""


def same_session_path(reported: str, installed: Path) -> bool:
    r"""Whether the loader's path names the installed file (strips Windows ``\\?\`` prefix)."""
    def normalized(path) -> str:
        text = str(path)
        if text.startswith("\\\\?\\"):
            text = text[4:]
        return os.path.normcase(os.path.normpath(text))

    return normalized(reported) == normalized(installed)


def seed_home(home: Path, config: Path, provider: str, model: str) -> str:
    overrides = {}
    if provider:
        overrides["model_provider"] = provider
    if model:
        overrides["model"] = model
    seeding = CODEX_NATIVE.seed_configuration(
        config.read_text(encoding="utf-8") if config.is_file() else "", overrides)
    if seeding.text:
        (home / "config.toml").write_text(seeding.text, encoding="utf-8")
    if config.is_file():
        return f"seeded from: {config} — {seeding.report()}"
    if seeding.text:
        return f"seeded from: the command line (no configuration at {config}) — {seeding.report()}"
    return "seeded from: nothing (no host configuration and no command-line provider)"


def load_codex_view(codex: str, home: Path, thread_id: str, installed: Path
                    ) -> tuple[bool, list[str], list[str], str]:
    """Ask the harness's own app server to load one session and answer its view of it."""
    server = CODEX_NATIVE.AppServer(codex, home)
    try:
        server.handshake()
        loaded = server.call("thread/resume", {"threadId": thread_id})
        loaded_thread = loaded.get("thread") or {}
        opened = (loaded_thread.get("id") == thread_id
                  and same_session_path(str(loaded_thread.get("path") or ""), installed))
        detail = (f"thread/resume -> {loaded_thread.get('id')} "
                  f"[{loaded_thread.get('historyMode')}] path={loaded_thread.get('path')}")
        view, kinds = CODEX_NATIVE.thread_view(server, thread_id)
        return opened, view, kinds, detail
    except RuntimeError as failure:
        return False, [], [], str(failure)
    finally:
        server.close()


def _build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", type=Path, default=HERE.parent)
    parser.add_argument("--codex", default="codex", help="the Codex binary to verify against")
    parser.add_argument("--session", default=None,
                        help=f"the Claude fixture session id to convert (default: {SOURCE_SESSION}, or "
                             f"{COMPACTION_SESSION} with --compaction)")
    parser.add_argument("--selection", default=None,
                        help=f"the ordinal specification the conversion carries (default: "
                             f"{DEFAULT_SELECTION}, or {COMPACTION_SELECTION} with --compaction)")
    parser.add_argument("--compaction", choices=("light", "dense"),
                        help="also compact the selected stream with this policy (goal 0010)")
    parser.add_argument("--compaction-protect", default=COMPACTION_PROTECT,
                        help=f"the ordinals the compaction arm protects (default: {COMPACTION_PROTECT})")
    parser.add_argument("--compaction-protect-recent", type=int, default=0,
                        help="the recent-tail count the compaction arm protects (default: 0)")
    parser.add_argument("--summary", choices=SUMMARY_STYLES,
                        help="also carry a deterministic handoff summary (goal 0011)")
    parser.add_argument("--summary-mode", choices=SUMMARY_MODES, default=None,
                        help="summary placement (default: prepend)")
    parser.add_argument("--summary-file", type=Path, default=None,
                        help="carry this ccc-summary/v1 artifact or plain text summary instead")
    parser.add_argument("--summary-regions", default=None,
                        help="ordinal regions the summary covers")
    parser.add_argument("--summary-keep-recent", type=int, default=2,
                        help="trailing carried records kept verbatim under replace (default: 2)")
    parser.add_argument("--summary-max-bytes", type=int, default=None,
                        help=f"summary body byte budget (default: {SUMMARY_MAX_BYTES} for a file)")
    parser.add_argument("--redact", default=None,
                        help="also redact built-in categories (secrets, pii or all; goal 0012)")
    parser.add_argument("--redact-pattern", action="append", default=None, dest="redact_patterns",
                        help=f"also redact this RE2 expression (repeatable; the redaction arm supplies "
                             f"{REDACTION_PATTERN})")
    parser.add_argument("--reasoning", choices=("drop", "note"),
                        help="handle persisted reasoning traces this way (goal 0013)")
    parser.add_argument("--reasoning-max-bytes", type=int, default=None,
                        help="trace byte budget for --reasoning note")
    parser.add_argument("--expect", action="append", default=None,
                        help="a text the target's own view must show (repeatable)")
    parser.add_argument("--exclude", action="append", default=None,
                        help="a text the target's own view must not show (repeatable)")
    parser.add_argument("--model-provider", help="provider the throw-away Codex config should name")
    parser.add_argument("--model", help="model the throw-away Codex config should name")
    parser.add_argument("--keep", action="store_true", help="keep the scratch directory and say where it is")
    parser.add_argument("--json", action="store_true", help="also print a machine-readable summary")
    return parser


def _resolve_arm_config(parser: argparse.ArgumentParser, args: argparse.Namespace) -> dict:
    summary_enabled = bool(args.summary or args.summary_file)
    if args.summary and args.summary_file:
        parser.error("--summary and --summary-file name two different summaries; supply one")
    if (args.summary_mode or args.summary_regions or args.summary_max_bytes is not None) and not summary_enabled:
        parser.error("--summary-mode, --summary-regions and --summary-max-bytes need --summary or --summary-file")
    if args.summary_keep_recent < 0:
        parser.error("--summary-keep-recent is a count of carried records at or above 0")
    summary_mode = args.summary_mode or "prepend"
    redaction_enabled = bool(args.redact or args.redact_patterns)
    reasoning_enabled = args.reasoning is not None
    if args.reasoning_max_bytes is not None and args.reasoning != "note":
        parser.error("--reasoning-max-bytes is a setting of --reasoning note")
    if reasoning_enabled and (args.compaction or summary_enabled or redaction_enabled):
        parser.error("--reasoning cannot be combined with --compaction, --summary/--summary-file or "
                     "--redact in this harness: every arm re-derives its own committed fixture, and "
                     "the composition is pinned by the Go tests")
    if redaction_enabled and (args.compaction or summary_enabled):
        parser.error("--redact cannot be combined with --compaction or --summary/--summary-file in "
                     "this harness: every arm re-derives its own committed fixture, and the composition "
                     "is pinned by the Go tests")
    if redaction_enabled:
        args.redact_patterns = [REDACTION_PATTERN] + [
            pattern for pattern in args.redact_patterns or [] if pattern != REDACTION_PATTERN]
    session = args.session or (
        REASONING_SESSION if reasoning_enabled else
        REDACTION_SESSION if redaction_enabled else
        COMPACTION_SESSION if (args.compaction or summary_enabled) else SOURCE_SESSION)
    selection = args.selection or (
        REASONING_SELECTION if reasoning_enabled else
        REDACTION_SELECTION if redaction_enabled else
        COMPACTION_SELECTION if (args.compaction or summary_enabled) else DEFAULT_SELECTION)
    if summary_enabled:
        expected = tuple(args.expect or (COMPACTION_PROMPT,))
        excluded = tuple(args.exclude or ())
        if summary_mode == "replace" and (args.summary == "brief" or args.summary_file):
            excluded = tuple(args.exclude or ("I will read the policy and the budget first.",))
    elif args.compaction:
        expected = tuple(args.expect or (COMPACTION_PROMPT,))
        excluded = tuple(args.exclude or ())
    elif reasoning_enabled:
        if args.reasoning == "note":
            expected = tuple(args.expect or REASONING_NOTED)
            excluded = tuple(args.exclude or ())
        else:
            expected = tuple(args.expect or REASONING_INTACT)
            excluded = tuple(args.exclude or REASONING_TRACES)
    elif redaction_enabled:
        expected = tuple(args.expect or REDACTION_EXPECTED)
        excluded = tuple(args.exclude or REDACTION_SECRETS)
    else:
        expected = tuple(args.expect or DEFAULT_EXPECTED)
        excluded = tuple(args.exclude or DEFAULT_EXCLUDED)
    return {
        "summary_enabled": summary_enabled,
        "summary_mode": summary_mode,
        "redaction_enabled": redaction_enabled,
        "reasoning_enabled": reasoning_enabled,
        "session": session,
        "selection": selection,
        "expected": expected,
        "excluded": excluded,
    }


def _run_summary_artifact_roundtrip(
    args: argparse.Namespace, repo: Path, scratch: Path, source_root: Path,
    host_config: Path, codex: str, session: str, selection: str,
    summary_mode: str, expected: tuple[str, ...], excluded: tuple[str, ...],
) -> bool | None:
    artifact_path = scratch / "summary-artifact.json"
    summarize = run([
        str(repo / BINARY), "summarize", f"{SOURCE_PROVIDER}:{session}",
        "--style", args.summary, "--json", "--select", selection,
        "--summary-max-bytes", str(SUMMARY_MAX_BYTES),
    ], cwd=repo, env={
        "CLAUDE_PROJECTS_DIR": str(source_root),
        "AGENTSVIEW_DATA_DIR": str(scratch / "data"),
    })
    try:
        artifact = json.loads(summarize.stdout)
    except json.JSONDecodeError:
        artifact = {}
    artifact_ok = summarize.returncode == 0 and artifact.get("schema") == "ccc-summary/v1"
    record("ccc summarize produces a ccc-summary/v1 artifact", artifact_ok,
           f"rc={summarize.returncode}, schema={artifact.get('schema')!r}")
    if not artifact_ok:
        return None
    artifact_path.write_text(summarize.stdout, encoding="utf-8", newline="")

    second_home = scratch / "codex-home-artifact"
    second_home.mkdir(parents=True, exist_ok=True)
    seed_home(second_home, host_config, args.model_provider, args.model)
    second_args = [
        str(repo / BINARY), "continue", f"{SOURCE_PROVIDER}:{session}", "--to", "codex",
        "--select", selection, "--target-home", str(second_home), "--target-binary", codex,
        "--verify", "none", "--json", "--summary-file", str(artifact_path),
        "--summary-mode", summary_mode, "--summary-max-bytes", str(SUMMARY_MAX_BYTES),
    ]
    if summary_mode == "replace":
        second_args += ["--summary-keep-recent", str(args.summary_keep_recent)]
    if args.summary_regions:
        second_args += ["--summary-regions", args.summary_regions]
    second = run(second_args, cwd=repo, env={
        "CLAUDE_PROJECTS_DIR": str(source_root),
        "AGENTSVIEW_DATA_DIR": str(scratch / "data"),
    })
    try:
        second_document = json.loads(second.stdout)
    except json.JSONDecodeError:
        second_document = {}
    record("ccc continue carries the artifact as an external summary",
           second.returncode == 0 and bool(second_document),
           last_meaningful_line(second.stderr) if second.returncode != 0 else "reported")
    if second.returncode != 0 or not second_document:
        return None
    second_ok = summary_checks(
        second_document, origin="external-file", style=args.summary, mode=summary_mode,
        keep_recent=args.summary_keep_recent)
    second_structure = (second_document.get("verification") or {}).get("structure") or {}
    record("the artifact round trip verifies its own structural read-back",
           second_structure.get("state") == "verified",
           f"state={second_structure.get('state')}")
    second_target = second_document.get("target_session") or {}
    second_installed = Path(second_target.get("path", ""))
    record("the artifact round trip is installed under the sessions tree",
           second_installed.is_file(), str(second_installed))
    if second_installed.is_file():
        second_thread = second_target.get("session_id", "")
        opened, artifact_view, artifact_kinds, load_detail = load_codex_view(
            codex, second_home, second_thread, second_installed)
        record("the target harness's own loader opens the artifact round trip", opened, load_detail)
        artifact_history = "\n".join(artifact_view)
        record("the artifact round trip's own view lists its turns",
               "userMessage" in artifact_kinds and "agentMessage" in artifact_kinds,
               f"{len(artifact_kinds)} item(s)")
        record("the artifact round trip's view carries the summary marker",
               "[ccc:summary schema=ccc-summary/v1" in artifact_history,
               f"{len(artifact_history)} characters of view")
        for marker in expected:
            record(f"the artifact round trip's view shows the handoff: {marker!r}",
                   marker in artifact_history, f"{len(artifact_history)} characters of view")
        for marker in excluded:
            record(f"the artifact round trip's view omits the replaced marker: {marker!r}",
                   marker not in artifact_history, f"{len(artifact_history)} characters of view")
    return second_ok and second_structure.get("state") == "verified"


def main(argv: list[str] | None = None) -> int:
    parser = _build_parser()
    args = parser.parse_args(argv)
    cfg = _resolve_arm_config(parser, args)
    summary_enabled = cfg["summary_enabled"]
    summary_mode = cfg["summary_mode"]
    redaction_enabled = cfg["redaction_enabled"]
    reasoning_enabled = cfg["reasoning_enabled"]
    session = cfg["session"]
    selection = cfg["selection"]
    expected = cfg["expected"]
    excluded = cfg["excluded"]

    repo = args.repo.resolve()
    fixture_root = repo / FIXTURE_ROOT
    candidates = sorted((fixture_root / SOURCE_PROVIDER).glob(f"*/{session}.jsonl"))
    if len(candidates) != 1:
        print(f"expected exactly one {SOURCE_PROVIDER} fixture named {session}.jsonl below "
              f"{fixture_root / SOURCE_PROVIDER}, found {len(candidates)}", file=sys.stderr)
        return 2
    source = candidates[0]
    codex = shutil.which(args.codex)
    if codex is None:
        print(f"{args.codex} is not on PATH: this harness verifies native behaviour, which needs the "
              f"target harness installed", file=sys.stderr)
        return 2
    go = shutil.which("go")
    if go is None:
        print("go is not on PATH: this harness builds ccc with the Go toolchain", file=sys.stderr)
        return 2

    scratch = Path(tempfile.mkdtemp(prefix="ccc-selected-native-check-"))
    source_root = scratch / COPY_ROOT
    copy = CODEX_NATIVE.copy_of_fixture(source, source_root)
    home = scratch / "codex-home"
    home.mkdir(parents=True, exist_ok=True)
    host_config = Path(os.environ.get("CODEX_HOME") or (Path.home() / ".codex")) / "config.toml"
    seeded = seed_home(home, host_config, args.model_provider, args.model)

    print(f"repo:        {repo}")
    print(f"codex:       {codex}")
    print(f"codex home:  {home}")
    print(seeded)
    print(f"source:      {source.relative_to(repo)}")
    print(f"copy:        {copy.relative_to(scratch)}")
    print(f"selection:   {selection}")
    if args.compaction:
        print(f"compaction:  {args.compaction} (protect {args.compaction_protect!r}, "
              f"recent {args.compaction_protect_recent})")
    if redaction_enabled:
        print(f"redaction:   categories {args.redact or 'none'}, "
              f"patterns {len(args.redact_patterns or [])}")
    if reasoning_enabled:
        budget = args.reasoning_max_bytes if args.reasoning_max_bytes is not None else "unlimited"
        print(f"reasoning:   {args.reasoning}, max bytes {budget}")
    print(f"scratch:     {scratch}\n")

    fixture_before = tree_digest(fixture_root)
    copy_before = sha256(copy)
    try:
        build = run([go, "build", f"-tags={GO_TAGS}", "-o", str(repo / BINARY), "./cmd/ccc"],
                    cwd=repo / "ccc")
        if build.returncode != 0:
            record("ccc builds with the flags upstream ships", False, build.stderr.strip()[:400])
            return 2
        record("ccc builds with the flags upstream ships", True)

        convert_args = [
            str(repo / BINARY), "continue", f"{SOURCE_PROVIDER}:{session}", "--to", "codex",
            "--select", selection, "--target-home", str(home), "--target-binary", codex,
            "--verify", "none", "--json",
        ]
        if args.redact:
            convert_args += ["--redact", args.redact]
        for pattern in args.redact_patterns or []:
            convert_args += ["--redact-pattern", pattern]
        if args.reasoning:
            convert_args += ["--reasoning", args.reasoning]
            if args.reasoning_max_bytes is not None:
                convert_args += ["--reasoning-max-bytes", str(args.reasoning_max_bytes)]
        if args.compaction:
            convert_args += ["--compact", args.compaction,
                             "--protect", args.compaction_protect,
                             "--protect-recent", str(args.compaction_protect_recent)]
        if args.summary:
            convert_args += ["--summary", args.summary, "--summary-mode", summary_mode]
            if summary_mode == "replace":
                convert_args += ["--summary-keep-recent", str(args.summary_keep_recent)]
            if args.summary_regions:
                convert_args += ["--summary-regions", args.summary_regions]
            if args.summary_max_bytes is not None:
                convert_args += ["--summary-max-bytes", str(args.summary_max_bytes)]
        elif args.summary_file:
            budget = args.summary_max_bytes if args.summary_max_bytes is not None else SUMMARY_MAX_BYTES
            convert_args += ["--summary-file", str(args.summary_file),
                             "--summary-mode", summary_mode,
                             "--summary-max-bytes", str(budget)]
            if summary_mode == "replace":
                convert_args += ["--summary-keep-recent", str(args.summary_keep_recent)]
            if args.summary_regions:
                convert_args += ["--summary-regions", args.summary_regions]
        convert = run(convert_args, cwd=repo, env={
            "CLAUDE_PROJECTS_DIR": str(source_root),
            "AGENTSVIEW_DATA_DIR": str(scratch / "data"),
        })
        try:
            document = json.loads(convert.stdout)
        except json.JSONDecodeError:
            document = {}
        if convert.returncode != 0 or not document:
            detail = (json.dumps(document.get("verification", {}))[:500] if document
                      else last_meaningful_line(convert.stderr))
            record("ccc continue converts and installs the selection", False, detail)
            return 1
        record("ccc continue converts and installs the selection", True)

        target = document.get("target_session") or {}
        thread_id = target.get("session_id", "")
        installed = Path(target.get("path", ""))
        conversion = document.get("conversion") or {}
        carried = conversion.get("carried") or {}
        structure = (document.get("verification") or {}).get("structure") or {}

        selection_ok = selection_checks(document, selection)
        if args.compaction:
            selection_ok = selection_ok and compaction_checks(document, args.compaction)
        if args.summary:
            selection_ok = selection_ok and summary_checks(
                document, origin="generated", style=args.summary, mode=summary_mode,
                keep_recent=args.summary_keep_recent)
        elif args.summary_file:
            selection_ok = selection_ok and summary_checks(
                document, origin="external-file", style=summary_file_style(args.summary_file),
                mode=summary_mode, keep_recent=args.summary_keep_recent)
        if redaction_enabled:
            selection_ok = selection_ok and redaction_checks(document, list(args.redact_patterns or []))
        if reasoning_enabled:
            selection_ok = selection_ok and reasoning_checks(document, args.reasoning, args.reasoning_max_bytes)
        structure_ok = structure.get("state") == "verified" and (
            summary_enabled or (structure.get("selection") or {}).get("records")
            == len(conversion.get("record_dispositions") or []))
        record("the offline read-back verified the selected artifact against its plan", structure_ok,
               f"state={structure.get('state')}, plan={json.dumps(structure.get('selection'))}")
        selection_ok = selection_ok and structure_ok

        installed_ok = installed.is_file()
        record("the selected session is installed under the target's own sessions tree", installed_ok,
               str(installed))
        if not installed_ok:
            return 1
        record("the installed file is one JSON object per line",
               not jsonl_parse_error(installed.read_text(encoding="utf-8")))

        readback = run([str(repo / BINARY), "inspect", f"codex:{thread_id}", "--json"], cwd=repo,
                       env={"CODEX_HOME": str(home),
                            "CODEX_SESSIONS_DIR": str(home / "sessions"),
                            "AGENTSVIEW_DATA_DIR": str(scratch / "data")})
        try:
            read_back = json.loads(readback.stdout).get("source", {}).get("counts", {})
        except json.JSONDecodeError:
            read_back = {}
        agreed, detail = CODEX_NATIVE.readback_verdict(thread_id, read_back, carried)
        if readback.returncode != 0:
            detail += f"; inspect rc={readback.returncode}: {last_meaningful_line(readback.stderr)}"
        record("the inherited reader reads the selected file back as what was written", agreed, detail)

        invocation_ok = CODEX_NATIVE.reported_invocation(
            target.get("resume_command", ""), home, list(target.get("resume_arguments") or []))
        record("the reported resume invocation names the installed data directory and the session",
               invocation_ok, f"resume: {target.get('resume_command', '')}")

        opened, view, kinds, load_detail = load_codex_view(codex, home, thread_id, installed)
        record("the target harness's own loader opens the selected session", opened, load_detail)

        history = "\n".join(view)
        if view:
            print("\nthe target harness's own view of the selected session:")
            for line in view:
                print("   ", line)
        record("the target's own view lists the selected turns",
               "userMessage" in kinds and "agentMessage" in kinds,
               f"{len(kinds)} item(s) in the reply's own turn list")
        for marker in expected:
            record(f"the target's own view shows the selected history: {marker!r}", marker in history,
                   f"{len(history)} characters of view")
        for marker in excluded:
            record(f"the target's own view omits the excluded marker: {marker!r}", marker not in history,
                   f"{len(history)} characters of view")
        if summary_enabled:
            record("the target's own view carries the summary provenance marker",
                   "[ccc:summary schema=ccc-summary/v1" in history, f"{len(history)} characters of view")
        if args.compaction:
            provenance = f"[ccc:compacted policy={args.compaction}"
            record("the target's own view carries the compaction provenance marker",
                   provenance in history, f"{len(history)} characters of view")
            for text in expected:
                record(f"the target's own view shows the protected text verbatim: {text[:48]!r}",
                       text in history, f"{len(history)} characters of view")
        if redaction_enabled:
            record("the target's own view carries the redaction provenance marker",
                   "[ccc:redacted category=" in history, f"{len(history)} characters of view")
        if reasoning_enabled:
            if args.reasoning == "note":
                record("the target's own view carries the reasoning note envelope",
                       "[ccc:reasoning mode=note" in history, f"{len(history)} characters of view")
                if args.reasoning_max_bytes is None:
                    for text in REASONING_TRACES[:2]:
                        record(f"the target's own view shows the demoted trace: {text[:48]!r}",
                               text in history, f"{len(history)} characters of view")
            else:
                record("the target's own view holds no reasoning marker after drop",
                       "[ccc:reasoning" not in history, f"{len(history)} characters of view")

        if args.summary:
            roundtrip = _run_summary_artifact_roundtrip(
                args, repo, scratch, source_root, host_config, codex,
                session, selection, summary_mode, expected, excluded)
            if roundtrip is None:
                return 1
            selection_ok = selection_ok and roundtrip

        fixture_after = tree_digest(fixture_root)
        moved = sorted([name for name, digest in fixture_before.items()
                        if fixture_after.get(name) != digest]
                       + [name for name in fixture_after if name not in fixture_before])
        copy_ok = copy.is_file() and sha256(copy) == copy_before
        record("the committed fixture tree is unchanged", not moved,
               "identical" if not moved else f"changed: {', '.join(moved)}")
        record("the converted source copy is unchanged", copy_ok,
               f"sha256 {copy_before[:16]}…")

        failures = [name for name, state, _ in RESULTS if state == "FAIL"]
        print(f"\n{len([r for r in RESULTS if r[1] == 'PASS'])} check(s) passed, "
              f"{len([r for r in RESULTS if r[1] == 'FAIL'])} failed, "
              f"{len([r for r in RESULTS if r[1] == 'SKIP'])} skipped")
        if args.json:
            print(json.dumps({
                "results": [{"check": n, "state": s, "detail": d} for n, s, d in RESULTS],
                "target_session": thread_id,
                "installed": str(installed),
                "selection": selection,
                "compaction": args.compaction,
                "redaction": args.redact,
                "redaction_patterns": list(args.redact_patterns or []),
                "reasoning": args.reasoning,
                "reasoning_max_bytes": args.reasoning_max_bytes,
                "summary": args.summary,
                "summary_mode": summary_mode if summary_enabled else None,
                "summary_file": str(args.summary_file) if args.summary_file else None,
                "codex": codex,
                "codex_home": str(home),
            }, indent=2))
        return 1 if failures or not selection_ok else 0
    finally:
        if args.keep:
            print(f"kept {scratch}")
        else:
            shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
