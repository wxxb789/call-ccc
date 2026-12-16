#!/usr/bin/env python3
"""Verify the OpenCode routes natively, against the installed OpenCode binary.

Covers both directions (not a gate step: requires ``opencode`` — and ``codex`` for the source
direction — plus Go):

- ``--direction claude-to-opencode`` (goals 0007 and 0020): copies a Claude fixture, plants an
  unrelated session through ``opencode session import``, converts via ``ccc continue --verify load``
  (optionally ``--select``), reads the installed session back via ``opencode session export`` and
  ``session list``, validates printed invocations, optionally runs one real turn, verifies
  immutability, and deletes the planted session.
- ``--direction opencode-to-codex`` (goal 0008): plants the committed OpenCode fixture document
  through ``opencode session import``, converts to Codex, compares the installed rollout against the
  fixture document's own bytes, validates Codex invocations, optionally runs one real turn, and
  deletes the planted session.

Every command runs through ``deadline_run`` so timeouts record a failure instead of bypassing cleanup.
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from native_check_common import (  # noqa: E402
    PROMPT_PLACEHOLDER as PROMPT_PLACEHOLDER,
    RESULTS,
    TURN_OUTPUT_MARKER,
    bounded,
    check_selection_report,
    print_answer,
    record,
    report,
    rewrite_source_cwd,
    run,
    session_records,
    shell_words as shell_words,
    tree_digest,
)
# Re-exported alongside local use for .harness/tests/test_opencode_native_check.py.
from opencode_source_evidence import (  # noqa: E402
    CALL_RESULT_UNOWNED as CALL_RESULT_UNOWNED,
    canonical_json_value as canonical_json_value,
    evidence_differences,
    fixture_document,
    go_json_string as go_json_string,
    opencode_document_evidence,
    opencode_go_json as opencode_go_json,
    opencode_reader_text as opencode_reader_text,
    opencode_tool_call_input as opencode_tool_call_input,
    opencode_tool_state_text as opencode_tool_state_text,
    opencode_trimmed as opencode_trimmed,
    opencode_user_text as opencode_user_text,
    opencode_written_evidence,
    rollout_evidence,
)
from opencode_target_checks import (  # noqa: E402
    CODEX_HOME_ENV,
    OPENCODE_DATA_DIR,
    OPENCODE_DATA_ROOT_ENV as OPENCODE_DATA_ROOT_ENV,
    OPENCODE_DB_ENV as OPENCODE_DB_ENV,
    OPENCODE_STORE,
    UNRELATED_DIRECTORY,
    UNRELATED_SESSION,
    _check_invocation,
    check_excluded_in_source,
    check_exported_records_unchanged,
    check_selected_native_view,
    conversion_target_home,
    document_compactions,
    document_texts,
    document_tool_evidence,
    harness_line_names,
    opencode_arguments,
    opencode_data_root_of,
    opencode_environment,
    read_codex_resume_vector as read_codex_resume_vector,
    read_codex_turn_vector,
    reads_as_a_codex_invocation as reads_as_a_codex_invocation,
    record_codex_invocation,
    record_model_binding,
    recorded_tool_evidence,
    reported_turn,
    selected_tool_evidence_differences as selected_tool_evidence_differences,
    source_record_content_strings as source_record_content_strings,
    source_tool_evidence,
    tool_evidence_differences,
    turn_environment,
    unrelated_document,
    unrelated_is_this_checks,
)

FIXTURE_ROOT = Path("ccc/internal/ccc/testdata/fixtures")
SOURCE_PROVIDER = "claude"
SOURCE_SESSION = "9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10"
TARGET_PROVIDER = "opencode"

TARGET_DIRECTION = f"{SOURCE_PROVIDER}-to-{TARGET_PROVIDER}"
CODEX_TARGET_PROVIDER = "codex"
SOURCE_DIRECTION = f"{TARGET_PROVIDER}-to-{CODEX_TARGET_PROVIDER}"
DIRECTIONS = (TARGET_DIRECTION, SOURCE_DIRECTION)

GO_TAGS = "fts5"
BINARY = Path("bin", "ccc-native-check-opencode")
SOURCE_ROOT_ENV = {"claude": "CLAUDE_PROJECTS_DIR", "opencode": "OPENCODE_DIR"}

OPENCODE_SOURCE_FIXTURE = Path("opencode", "ses_0008opencodefixture00000001.json")
OPENCODE_SOURCE_SESSION = "ses_0008opencodefixture00000001"

UNKNOWN_SESSION = "ses_unknown_control_0000000000"
IMPORT_ACKNOWLEDGMENT = "Imported session:"
SESSION_NOT_FOUND = "Session not found:"

HARNESS_TIMEOUT = 300
TURN_TIMEOUT = 600
DEFAULT_COMMAND_TIMEOUT = 600

DEFAULT_SELECTION = "0-1,4-7"
DEFAULT_SELECTION_MARKERS = (
    "Summarize the retry policy",
    "Four attempts with exponential backoff",
    "The cap is configured in internal/retry/config.go",
)
DEFAULT_SELECTION_EXCLUDED = ("const MaxAttempts = 4", "toolu_01Example0000000000000000")


def harness_executable(binary: str) -> str | None:
    """Resolve ``binary`` once against the current working directory so subcommands in other cwds find it."""
    found = shutil.which(binary)
    if found is None:
        return None
    return found if os.path.isabs(found) else os.path.abspath(found)


def captured_stream(exc: subprocess.TimeoutExpired, name: str) -> str:
    value = getattr(exc, name, None)
    if isinstance(value, bytes):
        return value.decode("utf-8", "replace")
    return value or ""


def deadline_run(cmd: list[str], cwd: Path | None = None, env: dict[str, str] | None = None,
                 timeout: int = DEFAULT_COMMAND_TIMEOUT,
                 replace_env: bool = False) -> subprocess.CompletedProcess:
    """Run one command under its deadline; turn TimeoutExpired into a failed check + exit -1."""
    try:
        return run(cmd, cwd=cwd, env=env, timeout=timeout, replace_env=replace_env)
    except subprocess.TimeoutExpired as exc:
        words = f"timed out after {timeout}s: {bounded(' '.join(cmd), 300)}"
        record(f"{' '.join(cmd[:2])} answers within its {timeout}s bound", False, words)
        captured = captured_stream(exc, "stderr")
        if captured and not captured.endswith("\n"):
            captured += "\n"
        return subprocess.CompletedProcess(cmd, -1, captured_stream(exc, "stdout"), captured + words)


def ask_opencode(opencode: str, verb: list[str], data_root: Path, cwd: Path | None = None,
                 timeout: int = HARNESS_TIMEOUT) -> subprocess.CompletedProcess:
    return deadline_run([opencode, *opencode_arguments(verb)], cwd=cwd, env=opencode_environment(data_root),
                        timeout=timeout, replace_env=True)


def export_document(opencode: str, data_root: Path, session_id: str, cwd: Path | None = None,
                    ) -> tuple[dict | None, str, int]:
    completed = ask_opencode(opencode, ["session", "export", session_id], data_root, cwd=cwd)
    words = (completed.stdout or "") if completed.returncode == 0 else (completed.stderr or "")
    document = None
    if completed.returncode == 0:
        try:
            document = json.loads(completed.stdout)
        except json.JSONDecodeError:
            document = None
    return document, words.strip(), completed.returncode


def session_list(opencode: str, data_root: Path, cwd: Path) -> tuple[list[dict] | None, str]:
    completed = ask_opencode(opencode, ["session", "list", "--format", "json"], data_root, cwd=cwd)
    if completed.returncode != 0:
        return None, bounded(completed.stderr or completed.stdout or "", 300)
    try:
        listing = json.loads(completed.stdout or "[]")
    except json.JSONDecodeError:
        return None, bounded(completed.stdout, 300)
    if not isinstance(listing, list):
        return None, bounded(completed.stdout, 300)
    return listing, ""


def clear_own_unrelated_leftover(opencode: str, data_root: Path) -> bool:
    """Confirm ``UNRELATED_SESSION`` is absent, removing it only if the store holds our exact fixture."""
    document, words, status = export_document(opencode, data_root, UNRELATED_SESSION)
    if document is None and status != 0 and harness_line_names(words, SESSION_NOT_FOUND, UNRELATED_SESSION):
        record("the id this run plants is free in the store", True, bounded(words, 200))
        return True
    if document is None:
        record("the id this run plants is free in the store", False,
               f"the harness's own reader could not answer whether it holds {UNRELATED_SESSION} "
               f"(exit {status}; {bounded(words or 'no answer', 200)}), and a store that answered nothing "
               f"is not a store shown to be free")
        return False
    if not unrelated_is_this_checks(document):
        record("the id this run plants is free in the store", False,
               f"the store already holds {UNRELATED_SESSION} and its own document is not this check's "
               f"fixture, so this run may not remove it: {bounded(json.dumps(document), 300)}")
        return False
    completed = ask_opencode(opencode, ["session", "delete", UNRELATED_SESSION], data_root)
    answer = (completed.stdout or "") + (completed.stderr or "")
    after, after_words, after_status = export_document(opencode, data_root, UNRELATED_SESSION)
    removed = (completed.returncode == 0 and f"Session {UNRELATED_SESSION} deleted" in answer
               and after is None)
    record("an earlier run's own unrelated fixture is removed before this run plants", removed,
           bounded(answer if removed else
                   f"{answer}; the harness's own reader answers exit {after_status}: "
                   f"{after_words or 'nothing'}", 300))
    return removed


def plant_unrelated(opencode: str, data_root: Path, scratch: Path) -> tuple[bool, str]:
    """Plant the fabricated unrelated session through ``opencode session import`` with reconciliation."""
    staged = scratch / "unrelated-import.json"
    staged.write_text(json.dumps(unrelated_document()), encoding="utf-8")
    completed = ask_opencode(opencode, ["session", "import", str(staged), "--directory",
                                        str(UNRELATED_DIRECTORY)], data_root)
    answer = (completed.stdout or "") + (completed.stderr or "")
    acknowledged = harness_line_names(answer, IMPORT_ACKNOWLEDGMENT, UNRELATED_SESSION)
    if completed.returncode == 0 and acknowledged:
        return True, bounded(answer, 300)
    document, words, status = export_document(opencode, data_root, UNRELATED_SESSION)
    if document is not None:
        return True, bounded(
            f"the import process exited {completed.returncode} and its own acknowledgment "
            f"{'was' if acknowledged else 'was not'} printed, while the harness's own reader holds "
            f"{UNRELATED_SESSION}: this run published it, and removes it again. {answer}", 300)
    if acknowledged:
        return False, bounded(
            f"the harness's own acknowledgment names {UNRELATED_SESSION} but its own reader does not "
            f"resolve it (exit {status}; {words or 'no answer'}): unresolved, and nothing here removes "
            f"what it could not show is there. {answer}", 300)
    return False, bounded(answer, 300)


def plant_fixture(opencode: str, data_root: Path, fixture: Path, workspace: Path, session_id: str,
                  ) -> tuple[bool, str]:
    completed = ask_opencode(
        opencode, ["session", "import", str(fixture), "--directory", str(workspace)], data_root,
        cwd=workspace)
    answer = (completed.stdout or "") + (completed.stderr or "")
    if harness_line_names(answer, IMPORT_ACKNOWLEDGMENT, session_id):
        return True, f"the harness answered `Imported session: {session_id}` (exit {completed.returncode})"
    reconciled, words, status = export_document(opencode, data_root, session_id, cwd=workspace)
    if reconciled is not None:
        return True, (f"the import exited {completed.returncode}, and the harness's own reader answers the "
                      f"session it committed: exit {status}; id "
                      f"{reconciled.get('info', {}).get('id')!r}")
    return False, (f"exit {completed.returncode}; the import answered {bounded(answer or 'nothing', 200)} "
                   f"and the harness's own reader answers exit {status}: {bounded(words or 'nothing', 200)}")


def remove_planted(opencode: str, data_root: Path, published: bool,
                   session_id: str = UNRELATED_SESSION) -> None:
    if not published:
        return
    completed = ask_opencode(opencode, ["session", "delete", session_id], data_root)
    answer = (completed.stdout or "") + (completed.stderr or "")
    record("the planted session is removed through the harness's own session delete",
           completed.returncode == 0 and f"Session {session_id} deleted" in answer,
           bounded(answer, 200))
    after, words, status = export_document(opencode, data_root, session_id)
    record("the removed session no longer resolves",
           after is None and status != 0 and session_id in words,
           f"exit {status}; {bounded(words, 200)}")


def _build_ccc(go: str, repo: Path) -> bool:
    build_parent = (repo / BINARY).parent
    build_parent.mkdir(parents=True, exist_ok=True)
    build = deadline_run([go, "build", f"-tags={GO_TAGS}", "-o", str(repo / BINARY),
                          "./cmd/ccc"], cwd=repo / "ccc")
    if build.returncode != 0:
        record("ccc builds with the flags upstream ships", False, build.stderr.strip()[:400])
        return False
    record("ccc builds with the flags upstream ships", True)
    return True


def _read_conversion_report(convert: subprocess.CompletedProcess) -> tuple[dict, dict[str, dict]] | None:
    try:
        document = json.loads(convert.stdout)
    except json.JSONDecodeError:
        document = None
    if not isinstance(document, dict):
        record("ccc continue writes one JSON result document", False,
               bounded(convert.stdout or convert.stderr, 400))
        return None
    record("ccc continue writes one JSON result document", True)
    blocks = {name: document.get(name) or {} for name in
              ("conversion", "installation", "target_session", "verification", "source")}
    return document, blocks


def _record_carried_conversion(conversion: dict) -> None:
    carried = conversion.get("carried") or {}
    losses = {loss.get("category"): loss.get("count") for loss in conversion.get("losses") or []}
    record("the conversion reports the conversation it carried and every loss category",
           conversion.get("state") == "converted" and carried.get("messages", 0) > 0 and bool(losses),
           f"carried {carried.get('messages')} message(s), {carried.get('tool_calls')} call(s), "
           f"{carried.get('tool_results')} result(s); loss categories named: {len(losses)}")


def _record_conversion_exit(convert: subprocess.CompletedProcess) -> None:
    record("ccc continue exits 0", convert.returncode == 0,
           f"exit {convert.returncode}; stderr {bounded(convert.stderr, 300)}")


def _record_structure_read_back(verification: dict) -> None:
    structure = verification.get("structure") or {}
    record("the structural read-back verified the installed session",
           structure.get("state") == "verified", bounded(structure.get("detail") or "", 400))


def _run_turn(args: argparse.Namespace, target: dict, opencode: str, data_root: Path, store: Path,
              workspace: Path) -> None:
    arguments, problem = reported_turn(target, opencode)
    if problem:
        record("the turn ran through the printed invocation and exited 0", False,
               f"the report's own invocation is not the turn this check runs: {problem}")
        return
    environment, problem = turn_environment(target, data_root, store)
    if problem:
        record("the turn ran through the printed invocation and exited 0", False, problem)
        return
    session_id = target.get("session_id", "")
    before, before_words, before_status = export_document(opencode, data_root, session_id, cwd=workspace)
    if before is None:
        record("the installed session reads back before the turn", False,
               f"exit {before_status}; {bounded(before_words, 200)}")
        return
    turn = deadline_run([*arguments[:-1], args.resume_prompt], cwd=workspace, env=environment,
                        timeout=TURN_TIMEOUT, replace_env=True)
    record("the turn ran through the printed invocation and exited 0", turn.returncode == 0,
           f"exit {turn.returncode}; stderr {bounded(turn.stderr, 300)}")
    print_answer(turn.stdout)
    if args.expect:
        record(f"the turn's answer contains {args.expect!r}", args.expect in (turn.stdout or ""),
               bounded(turn.stdout, 200))
    after, after_words, after_status = export_document(opencode, data_root, session_id, cwd=workspace)
    if after is None:
        record("the session's own reader reads it back after the turn", False,
               f"exit {after_status}; {bounded(after_words, 200)}")
        return
    before_messages = before.get("messages") or []
    after_messages = after.get("messages") or []
    record("the turn grew the installed session, through the harness's own reader",
           len(after_messages) > len(before_messages),
           f"{len(before_messages)} message(s) before the turn, {len(after_messages)} after")
    record("the session's own records were not rewritten by the turn",
           after_messages[:len(before_messages)] == before_messages,
           f"the first {len(before_messages)} message(s) are unchanged")
    appended = after_messages[len(before_messages):]
    answer = (turn.stdout or "").strip()
    needle = args.expect or answer
    appended_answers = "\n".join(document_texts({"messages": appended}, "assistant"))
    record("the turn's own answer is in the session the harness reads",
           bool(needle) and needle in appended_answers,
           f"the turn appended {len(appended)} message(s); the appended assistant record(s) "
           + ("hold" if needle and needle in appended_answers else "do not hold")
           + f" {needle[:160]!r}")


def run_source_turn(args: argparse.Namespace, target: dict, codex: str, codex_home: Path, rollout: Path,
                    records_before: list[dict]) -> None:
    identity, problem = read_codex_turn_vector(target, codex)
    if problem:
        record("a real turn continues from the installed session", False, problem)
        return
    cwd = Path(str(target.get("cwd"))) if target.get("cwd") else None
    before_size = rollout.stat().st_size if rollout.is_file() else 0
    turn = deadline_run([codex, *identity, args.resume_prompt, "--skip-git-repo-check",
                         "-c", 'sandbox_mode="read-only"', "-c", 'approval_policy="never"'],
                        cwd=cwd, env={CODEX_HOME_ENV: str(codex_home)}, timeout=TURN_TIMEOUT)
    after_size = rollout.stat().st_size if rollout.is_file() else 0
    answer = (turn.stdout or "").strip()
    record("a real turn continues from the installed session",
           turn.returncode == 0 and after_size > before_size,
           f"exit {turn.returncode}, session {before_size} -> {after_size} bytes")
    print()
    print(TURN_OUTPUT_MARKER)
    for line in (turn.stdout or turn.stderr).splitlines():
        print("   ", line)
    if args.expect:
        record(f"the turn's answer contains {args.expect!r}", args.expect in answer,
               bounded(answer, 160))
    after_records = session_records(rollout.read_text(encoding="utf-8")) if rollout.is_file() else []
    unchanged = after_records[:len(records_before)] == records_before
    after_evidence = rollout_evidence(after_records)
    texts = after_evidence["user_texts"] + after_evidence["assistant_texts"]
    holds_prompt = any(args.resume_prompt in text for text in texts)
    record("the turn was appended to the installed session",
           len(after_records) > len(records_before) and unchanged and holds_prompt,
           f"{len(records_before)} record(s) before the turn, {len(after_records)} after; the records the "
           f"conversion wrote are {'unchanged' if unchanged else 'rewritten'}; the prompt is "
           f"{'in' if holds_prompt else 'not in'} the records it now holds")


def run_source_direction(args: argparse.Namespace, repo: Path, go: str, opencode: str, codex: str,
                         scratch: Path) -> int:
    def refuse(message: str) -> int:
        print(message, file=sys.stderr)
        shutil.rmtree(scratch, ignore_errors=True)
        return 2

    fixture = Path(args.source).resolve() if args.source else repo / FIXTURE_ROOT / OPENCODE_SOURCE_FIXTURE
    if not fixture.is_file():
        return refuse(f"{fixture} is not a file: this direction plants the committed OpenCode fixture "
                      f"document, or the one --source names")
    try:
        source = fixture_document(fixture)
    except SystemExit as exc:
        return refuse(str(exc))
    session_id = str(source["info"]["id"])
    if args.source is None and session_id != OPENCODE_SOURCE_SESSION:
        return refuse(f"the committed fixture {fixture} names {session_id}, not "
                      f"{OPENCODE_SOURCE_SESSION}: internal/ccc/fixturegen and this check's own identity "
                      f"have drifted apart, and the run would plant a session it does not know")
    try:
        expected = opencode_document_evidence(source)
        written = opencode_written_evidence(source)
    except SystemExit as exc:
        return refuse(str(exc))

    workspace = scratch / "workspace"
    workspace.mkdir(parents=True, exist_ok=True)
    data_root = scratch / "opencode-data"
    data_dir = data_root / OPENCODE_DATA_DIR
    data_dir.mkdir(parents=True, exist_ok=True)
    store = data_dir / OPENCODE_STORE
    codex_home = args.target_home.resolve() if args.target_home else scratch / "codex-home"

    version = deadline_run([opencode, "--version"]).stdout.strip()
    codex_version = deadline_run([codex, "--version"]).stdout.strip()
    shown = fixture.relative_to(repo) if fixture.is_relative_to(repo) else fixture
    print(f"repo:        {repo}")
    print(f"direction:   {args.direction} ({TARGET_PROVIDER}:{session_id} → {CODEX_TARGET_PROVIDER})")
    print(f"source:      {shown} (planted through the harness's own importer; the "
          f"store is materialised by the harness, not committed)")
    print(f"workspace:   {workspace} (the directory the session is planted under: the harness's own "
          f"importer refuses one that does not exist)")
    print(f"data root:   {data_root} (a scratch one this run made); the harness's own data directory is "
          f"{data_dir}, its store {store.name}")
    print(f"target:      {codex} ({codex_version[:60] or 'no version line'}); its home {codex_home}")
    print(f"opencode:    {opencode} ({version[:60] or 'no version line'})")
    print()

    parsed: dict = {}
    published = False
    target_session = ""

    def stop() -> int:
        remove_planted(opencode, data_root, published, session_id)
        return finish(args, scratch, parsed, target_session)

    if not _build_ccc(go, repo):
        return stop()

    published, detail = plant_fixture(opencode, data_root, fixture, workspace, session_id)
    record("the source session is planted through the harness's own importer", published, detail)
    if not published:
        return stop()

    planted, words, status = export_document(opencode, data_root, session_id, cwd=workspace)
    record("the harness's own reader answers the planted session's document",
           planted is not None and (planted.get("info") or {}).get("id") == session_id,
           f"exit {status}; {bounded(words, 200)}" if planted is None
           else f"exit {status}; id {(planted.get('info') or {}).get('id')!r}, "
                f"{len(planted.get('messages') or [])} message(s)")
    if planted is None:
        return stop()
    try:
        planting_differences = evidence_differences(expected, opencode_document_evidence(planted))
    except SystemExit as exc:
        planting_differences = [str(exc)]
    record("the store holds the fixture document's own conversation",
           not planting_differences,
           bounded("; ".join(planting_differences) if planting_differences
                   else f"{len(planted.get('messages') or [])} message(s), {len(expected['call_names'])} "
                        f"tool call(s) and their recorded results compared with the fixture's own bytes", 400))

    command = [str(repo / BINARY), "continue", f"{TARGET_PROVIDER}:{session_id}", "--to",
               CODEX_TARGET_PROVIDER, "--target-home", str(codex_home), "--target-binary", codex,
               "--verify", "load", "--json"]
    convert = deadline_run(command, cwd=repo, env={SOURCE_ROOT_ENV[TARGET_PROVIDER]: str(data_dir)})
    read = _read_conversion_report(convert)
    if read is None:
        return stop()
    document, blocks = read
    parsed = document

    conversion = blocks["conversion"]
    installation = blocks["installation"]
    target = blocks["target_session"]
    verification = blocks["verification"]
    source_report = blocks["source"]
    _record_carried_conversion(conversion)
    _record_conversion_exit(convert)

    target_session = str(target.get("session_id") or "")
    rollout = Path(str(target.get("path") or ""))
    record("the installation names the target's own mechanism and the installed rollout",
           installation.get("state") == "installed" and bool(target_session) and rollout.is_file(),
           f"{installation.get('state')} [{installation.get('mechanism')}] -> {target.get('path')!r}")
    _record_structure_read_back(verification)
    load = verification.get("load") or {}
    record("the target harness's own loader verified the installed session",
           load.get("state") == "verified", bounded(load.get("detail") or "", 400))

    boundary = source_report.get("boundary") or {}
    record("the conversion reports the container-member boundary it does not claim a file for",
           boundary.get("state") == "not-taken" and session_id in str(boundary.get("detail") or "")
           and store.name in str(boundary.get("detail") or "")
           and installation.get("source_check_state") == "not-verified",
           bounded(f"{boundary.get('state')}: {boundary.get('detail')}", 300))

    records: list[dict] = []
    if rollout.is_file():
        records = session_records(rollout.read_text(encoding="utf-8"))
        rollout_differences = evidence_differences(written, rollout_evidence(records))
        record("the installed rollout holds what a conversion writes of the fixture's own prompts, tool "
               "call, result text and texts",
               not rollout_differences,
               bounded("; ".join(rollout_differences) if rollout_differences
                       else f"{len(records)} record(s); {len(expected['user_texts'])} prompt(s), "
                            f"{len(expected['call_names'])} call(s) and their recorded results compared "
                            f"with the fixture's own bytes", 400))
    else:
        record("the installed rollout holds what a conversion writes of the fixture's own prompts, tool "
               "call, result text and texts",
               False, f"the report names no installed rollout ({target.get('path')!r})")

    record_codex_invocation(target, codex, codex_home)

    refusal, refusal_words, refusal_status = export_document(opencode, data_root, UNKNOWN_SESSION)
    record("the unknown-id control arm reports no such session, naming the id",
           refusal is None and refusal_status != 0 and UNKNOWN_SESSION in refusal_words,
           f"exit {refusal_status}; {bounded(refusal_words, 200)}")

    if args.resume_prompt:
        run_source_turn(args, target, codex, codex_home, rollout, records)
    else:
        record("a real turn was requested (--resume-prompt)", False,
               "not requested: this run verifies the offline half (the planting, the conversion, the "
               "target's own loader, the installed rollout's records and the printed invocation) and runs "
               "no model turn", skipped=True)

    planted_after, after_words, after_status = export_document(opencode, data_root, session_id, cwd=workspace)
    record("the source session's own records are unchanged",
           planted_after is not None and planted_after == planted,
           f"exit {after_status}; its document is "
           + ("byte-identical before and after" if planted_after == planted
              else bounded(after_words, 200)) +
           " (the database file's own bytes are not claimed: this harness's writes move them with its WAL"
           " handling, which is why the boundary names no digest for a member of a store)")

    return stop()


def finish(args: argparse.Namespace, scratch: Path, document: dict, session_id: str) -> int:
    provider = CODEX_TARGET_PROVIDER if args.direction == SOURCE_DIRECTION else TARGET_PROVIDER
    report(args, scratch, document, {"target_provider": provider} if session_id else None)
    failures = [name for name, state, _ in RESULTS if state == "FAIL"]
    if failures:
        print(f"RESULT: FAIL — {len(failures)} check(s) failed: {', '.join(failures)}")
        return 1
    print(f"RESULT: PASS — {len(RESULTS)} check(s), none failed")
    return 0


def _run_target_direction(args: argparse.Namespace, repo: Path, fixture_root: Path,
                          go: str, opencode: str) -> int:
    source_session = args.source or SOURCE_SESSION
    candidates = sorted((fixture_root / SOURCE_PROVIDER).rglob(f"*{source_session}.jsonl"))
    if len(candidates) != 1:
        print(f"expected exactly one {SOURCE_PROVIDER} fixture for {source_session} below "
              f"{fixture_root / SOURCE_PROVIDER}, found {len(candidates)}", file=sys.stderr)
        return 2
    source = candidates[0]

    scratch = Path(tempfile.mkdtemp(prefix="ccc-opencode-native-check-")).resolve()
    workspace = scratch / "workspace"
    workspace.mkdir(parents=True, exist_ok=True)
    source_root = scratch / f"{SOURCE_PROVIDER}-source"
    destination = source_root / source.relative_to(fixture_root / SOURCE_PROVIDER)
    recorded_cwd = rewrite_source_cwd(source, destination, str(workspace))

    named_home = args.target_home is not None
    data_root = (opencode_data_root_of(args.target_home.resolve())
                 if args.target_home else scratch / "opencode-data")
    conversion_home = conversion_target_home(args.target_home.resolve() if named_home else None, data_root)
    data_dir = data_root / OPENCODE_DATA_DIR
    store = data_dir / OPENCODE_STORE
    data_root.mkdir(parents=True, exist_ok=True)
    data_dir.mkdir(parents=True, exist_ok=True)

    version = deadline_run([opencode, "--version"]).stdout.strip()
    print(f"repo:        {repo}")
    print(f"direction:   {SOURCE_PROVIDER}:{source_session} → {TARGET_PROVIDER}")
    print(f"target:      {args.opencode} ({opencode}; {version[:60] or 'no version line'})")
    print(f"source:      {source.relative_to(repo)} (copied to {destination})")
    print(f"workspace:   {workspace}")
    print(f"data root:   {data_root}"
          + ("" if named_home else " (a scratch one this run made)")
          + (f"; the named directory resolves to it through the harness's own rule, because its own name "
             f"is {OPENCODE_DATA_DIR}" if named_home and data_root != args.target_home.resolve() else "")
          + f"; the harness's own data directory is {data_dir}, its store {store.name}")
    print(f"the source fixture's recorded working directory ({recorded_cwd or 'none recorded'}) is rewritten "
          f"to the workspace: the harness's own importer refuses a session whose directory does not exist "
          f"(measured: LocationNotFoundError)")
    print()

    parsed: dict = {}
    session_id = ""
    published = False

    def stop() -> int:
        remove_planted(opencode, data_root, published)
        return finish(args, scratch, parsed, session_id)

    source_root_before = tree_digest(source_root)
    if not clear_own_unrelated_leftover(opencode, data_root):
        return stop()
    published, planted_detail = plant_unrelated(opencode, data_root, scratch)
    record("the unrelated session is planted through the harness's own importer", published, planted_detail)
    if not published:
        return stop()
    unrelated_before, unrelated_words, unrelated_status = export_document(opencode, data_root,
                                                                         UNRELATED_SESSION)
    record("the harness's own reader answers the planted session's document",
           unrelated_before is not None,
           bounded(unrelated_words, 200) if unrelated_before is None else f"exit {unrelated_status}")
    if unrelated_before is None:
        return stop()

    if not _build_ccc(go, repo):
        return stop()

    command = [str(repo / BINARY), "continue", f"{SOURCE_PROVIDER}:{source_session}", "--to",
               TARGET_PROVIDER, "--target-home", str(conversion_home), "--target-binary", opencode,
               "--verify", "load", "--json"]
    if args.selection is not None:
        command += ["--select", args.selection]
    convert = deadline_run(command, cwd=repo, env={SOURCE_ROOT_ENV[SOURCE_PROVIDER]: str(source_root)})
    read = _read_conversion_report(convert)
    if read is None:
        return stop()
    document, blocks = read
    parsed = document

    conversion = blocks["conversion"]
    installation = blocks["installation"]
    target = blocks["target_session"]
    verification = blocks["verification"]
    carried = conversion.get("carried") or {}
    _record_carried_conversion(conversion)
    record("the installation names the harness's own importer",
           installation.get("state") == "installed"
           and "opencode session import" in (installation.get("mechanism") or ""),
           f"{installation.get('state')} — {bounded(installation.get('mechanism') or '', 200)}")
    _record_conversion_exit(convert)
    _record_structure_read_back(verification)
    if args.selection is not None:
        check_selection_report(args.selection, document)
    load = verification.get("load") or {}
    record("the route's own load check verified the installed session natively",
           load.get("state") == "verified", bounded(load.get("detail") or "", 400))
    record_model_binding(target, bool(args.resume_prompt))

    session_id = target.get("session_id") or ""
    record("the installed session has the identity the report names", bool(session_id), session_id)
    if not session_id:
        return stop()
    record("the report names the store the harness reads as the installed path",
           (installation.get("path") or "") == str(store),
           f"{installation.get('path')!r}, want {store}")

    exported, export_words, export_status = export_document(opencode, data_root, session_id,
                                                            cwd=workspace)
    if exported is None:
        record("the harness's own reader answers the installed session's document", False,
               f"exit {export_status}; {bounded(export_words, 300)}")
    else:
        record("the harness's own reader answers the installed session's document",
               exported.get("info", {}).get("id") == session_id,
               f"exit {export_status}; id {exported.get('info', {}).get('id')!r}, "
               f"{len(exported.get('messages') or [])} message(s)")
        stored = len(exported.get("messages") or [])
        expected = carried.get("messages", 0)
        record("the harness's own reader holds every message the conversion wrote",
               bool(expected) and stored == expected,
               f"the store's own document holds {stored} message(s); the conversion carried {expected}" +
               (" (the conversion ran no turn; this check's own turn, if requested, comes after this read)"
                if args.resume_prompt else ""))
        if args.selection is None:
            user_texts = document_texts(exported, "user")
            record("the installed session holds the source's own first prompt",
                   bool(user_texts) and user_texts[0].strip().startswith("Summarize the retry policy"),
                   f"{user_texts[0][:80]!r}" if user_texts else "no user text")
            expected_evidence = source_tool_evidence(destination)
            evidence = document_tool_evidence(exported)
            evidence_differences_ = tool_evidence_differences(expected_evidence, evidence)
            record("the installed session holds the source's tool call and its recorded result",
                   not evidence_differences_,
                   bounded("; ".join(evidence_differences_) if evidence_differences_
                           else recorded_tool_evidence(evidence), 400))
        compactions = document_compactions(exported)
        if args.selection is None:
            record("the installed session holds the compaction boundary with the harness's own members",
                   len(compactions) == 1 and compactions[0].get("status") == "completed"
                   and compactions[0].get("reason") == "auto" and bool(compactions[0].get("summary")),
                   json.dumps(compactions[0])[:200] if compactions else "no compaction message")
        else:
            wanted = carried.get("compaction_boundaries", 0)
            record("the exported selected history holds exactly the boundaries the conversion carried",
                   len(compactions) == wanted,
                   f"{len(compactions)} compaction message(s); the conversion carried {wanted}")
        if args.selection is not None:
            check_selected_native_view(args, exported, destination, carried)

    if args.selection is not None:
        check_excluded_in_source(args.excluded_marker, destination.read_text(encoding="utf-8"))

    refusal, refusal_words, refusal_status = export_document(opencode, data_root, UNKNOWN_SESSION)
    record("the unknown-id control arm reports no such session, naming the id",
           refusal is None and refusal_status != 0 and UNKNOWN_SESSION in refusal_words,
           f"exit {refusal_status}; {bounded(refusal_words, 200)}")

    here, here_words = session_list(opencode, data_root, workspace)
    record("the harness's own listing names the installed session from its own directory",
           here is not None and any(entry.get("id") == session_id for entry in here),
           f"{[entry.get('id') for entry in here][:4]}" if here else bounded(here_words or "no listing", 200))
    elsewhere, elsewhere_words = session_list(opencode, data_root, UNRELATED_DIRECTORY)
    record("the same listing from another directory does not name it",
           elsewhere is not None and not any(entry.get("id") == session_id for entry in elsewhere),
           f"{len(elsewhere)} session(s) listed from {UNRELATED_DIRECTORY}"
           if elsewhere is not None else bounded(elsewhere_words, 200))

    if exported is not None:
        again, again_words, again_status = export_document(opencode, data_root, session_id, cwd=workspace)
        check_exported_records_unchanged(
            exported, again,
            f"exit {again_status}; the harness's own document is "
            + ("identical before and after" if again == exported else bounded(again_words, 200)))

    _check_invocation(target, opencode, workspace, data_root, store)
    if args.resume_prompt:
        _run_turn(args, target, opencode, data_root, store, workspace)
    else:
        record("a real turn was requested (--resume-prompt)", False,
               "not requested: this run verifies the offline half (the importer, the harness's own "
               "reader and listing, the printed invocation) and runs no model turn",
               skipped=True)

    source_root_after = tree_digest(source_root)
    record("the source fixture tree is unchanged", source_root_after == source_root_before,
           f"{len(source_root_before)} file(s) digested before and after")
    unrelated_after, unrelated_words_after, unrelated_status_after = export_document(
        opencode, data_root, UNRELATED_SESSION)
    record("the planted unrelated session is unchanged",
           unrelated_after is not None and unrelated_after == unrelated_before,
           f"exit {unrelated_status_after}; its document is "
           + ("byte-identical before and after" if unrelated_after == unrelated_before
              else bounded(unrelated_words_after, 200)))

    return stop()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parent.parent)
    parser.add_argument("--direction", choices=DIRECTIONS, default=TARGET_DIRECTION,
                        help="the route this run verifies: claude-to-opencode is goal 0007's target "
                             "direction (the OpenCode binary's own importer *is* the installation), and "
                             "opencode-to-codex is goal 0008's source direction (the same harness's own "
                             "importer writes the source store, read through the inherited reader, and "
                             "Codex is the target)")
    parser.add_argument("--opencode", default="opencode",
                        help="the OpenCode binary this run drives (default: opencode on PATH). It is the "
                             "target harness of claude-to-opencode and the writer of the *source* store "
                             "in opencode-to-codex, where only its own importer can plant the session")
    parser.add_argument("--codex", default="codex",
                        help="the Codex binary opencode-to-codex verifies against (default: codex on "
                             "PATH): the target harness whose own loader opens the installed session")
    parser.add_argument("--source", default=None,
                        help=f"the source to convert: for claude-to-opencode, the committed "
                             f"{SOURCE_SESSION} Claude fixture's session id (default), or another id "
                             f"below the committed {SOURCE_PROVIDER} fixtures; for opencode-to-codex, the "
                             f"path to an OpenCode export document to plant (default: the committed "
                             f"opencode fixture document)")
    parser.add_argument("--target-home", type=Path,
                        help="the target's home directory (default: a scratch one). For claude-to-opencode "
                             "it is the harness's data root, and a directory whose own name is `opencode` "
                             "is the data directory itself -- the rule the route itself applies, whose "
                             "parent then becomes the root -- so the conversion and this check read the "
                             "same store: the conversion is handed this argument's own spelling and each "
                             "side applies the rule once. A caller's own root is used exactly as it is "
                             "found: nothing is installed into it but the converted session, and the "
                             "unrelated session this run plants is removed again -- an id the store "
                             "already holds is removed first only where its own document shows it to be an "
                             "earlier run's leftover of this same check, and a session holding anything "
                             "else stops the run untouched. For opencode-to-codex it is the CODEX_HOME "
                             "the conversion installs into; the OpenCode side is always this run's own "
                             "scratch store, because the harness's importer is what writes it")
    parser.add_argument("--resume-prompt",
                        help="run one real turn in the installed session with this prompt")
    parser.add_argument("--expect", help="require the resume turn's answer to contain this text")
    parser.add_argument("--keep", action="store_true", help="keep the scratch directory and say where it is")
    parser.add_argument("--json", action="store_true", help="also print a machine-readable summary")
    parser.add_argument("--selection", default=None,
                        help="convert with --select SPEC and assert the report's selection block, the "
                             "disposition table and the plan check; the marker expectations are read from "
                             "the harness's own session export answer (with --marker/--excluded-marker)")
    parser.add_argument("--marker", action="append", default=[],
                        help="a text the selected history must show in the harness's own session export "
                             "answer (repeatable; with --selection)")
    parser.add_argument("--excluded-marker", action="append", default=[],
                        help="a text the selected history must omit from the harness's own session export "
                             "answer, and the source copy must hold (repeatable; with --selection)")
    args = parser.parse_args(argv)

    if args.selection is not None and args.direction != TARGET_DIRECTION:
        print(f"--selection describes the Claude Code → OpenCode route, and --direction {args.direction} "
              f"is not that route: this build performs no selection on it", file=sys.stderr)
        return 2
    if args.selection is None and (args.marker or args.excluded_marker):
        print("--marker/--excluded-marker describe a selection and need --selection SPEC", file=sys.stderr)
        return 2
    if args.selection is not None and not args.marker and not args.excluded_marker:
        if args.selection != DEFAULT_SELECTION:
            print(f"--selection {args.selection} names no markers: pass --marker/--excluded-marker for a "
                  f"selection other than the default {DEFAULT_SELECTION}", file=sys.stderr)
            return 2
        args.marker = list(DEFAULT_SELECTION_MARKERS)
        args.excluded_marker = list(DEFAULT_SELECTION_EXCLUDED)

    repo = args.repo.resolve()
    fixture_root = repo / FIXTURE_ROOT
    opencode = harness_executable(args.opencode)
    if opencode is None:
        role = ("this route's installation *is* the harness's own importer, so there is nothing to verify "
                "without it" if args.direction == TARGET_DIRECTION else
                "this route's *source* store is written by that harness's own importer, so there is "
                "nothing to plant or read without it")
        print(f"RESULT: INCOMPLETE — 0 check(s) ran; {args.opencode} is not on PATH, so the native half of "
              f"{args.direction} could not run ({role})")
        return 2
    go = shutil.which("go")
    if go is None:
        print("go is not on PATH: this harness builds ccc with the Go toolchain", file=sys.stderr)
        return 2
    if args.direction == SOURCE_DIRECTION:
        codex = harness_executable(args.codex)
        if codex is None:
            print(f"RESULT: INCOMPLETE — 0 check(s) ran; {args.codex} is not on PATH, so the native half of "
                  f"{args.direction} could not run (that route's target harness is Codex, whose own loader "
                  f"is what a load or resume verdict rests on)")
            return 2
        scratch = Path(tempfile.mkdtemp(prefix="ccc-opencode-source-check-")).resolve()
        return run_source_direction(args, repo, go, opencode, codex, scratch)

    return _run_target_direction(args, repo, fixture_root, go, opencode)


if __name__ == "__main__":
    sys.exit(main())
