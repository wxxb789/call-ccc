#!/usr/bin/env python3
"""Verify the Oh My Pi route natively, both directions, against the installed OMP binary.

Target-side and source-side native verification for goals 0006 and 0019 (not a gate step: requires
``omp`` and/or ``claude`` on PATH plus Go). Copies the source fixture into a scratch workspace,
rewrites only its ``cwd``, seeds a loopback-only credential-free scratch home (or respects
``--target-home`` without seeding), runs ``ccc continue --json``, verifies written bytes and offline
loader RPC answers against a copy, optionally runs one real turn (``--resume-prompt``), and
re-digests source and pre-existing sessions.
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
    CONTINUE_TERMINATOR,
    PROMPT_PLACEHOLDER,
    RESULTS,
    bounded,
    check_selection_report,
    home_holds_id,
    installed_counts,
    json_strings as _json_strings,
    jsonl_parse_error,
    print_answer,
    record,
    report,
    reported_invocation,
    rewrite_source_cwd,
    rpc_answer,
    run,
    session_records,
    sha256,
    tree_digest,
)
from omp_seed import (  # noqa: E402
    OMP_HOME_ENV,
    SANDBOX_KEY,
    _generated_block,
    configured_default_role,
    host_omp_home,
    seed_omp_home,
    yaml_scalar,
)
# Re-exported alongside local use for .harness/tests/test_omp_native_check.py.
from omp_session_io import (  # noqa: E402
    CLAUDE_HOME_ENV,
    CLAUDE_PROJECTS_SUBDIR,
    OMP_SESSION_DIR_ENV,
    OMP_SESSIONS_SUBDIR,
    TITLE_SLOT_BYTES,
    ask_claude_loader,
    ask_omp_loader,
    assistant_records_without_pair,
    check_assistant_providers,
    claude_project_dir,
    last_json_line,
    omp_model_visible_roles,
    omp_project_dir,
    omp_separator_spelling as omp_separator_spelling,
    omp_session_tree,
    session_binding,
    title_slot_line,
)

FIXTURE_ROOT = Path("ccc/internal/ccc/testdata/fixtures")
SOURCE_PROVIDER = "claude"
SOURCE_SESSION = "9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10"
OMP_TARGET = "omp"

OMP_BACK_SOURCE_PROVIDER = "omp"
OMP_BACK_SOURCE_SESSION = "01a1c338-9e4f-7c21-8f3d-2b6a05e1d7a4"
OMP_BACK_TARGET = "claude"

GO_TAGS = "fts5"

DEFAULT_SELECTION = "0-3"
DEFAULT_SELECTION_MARKERS = (
    "Summarize the retry policy in internal/retry/policy.go.",
    "I will read the retry policy first.",
    "const MaxAttempts = 4",
)
DEFAULT_SELECTION_EXCLUDED = ("Four attempts with exponential backoff",)

BINARY = Path("bin", "ccc-native-check-omp")
SOURCE_ROOT_ENV = {"claude": "CLAUDE_PROJECTS_DIR", "omp": "OMP_DIR"}

OMP_MISSING_SESSION_MARKER = "not found"
CLAUDE_CONTROL_ARM_TEXT = "No conversation found with session ID"

UNRELATED_PROJECT = "ccc-native-check-unrelated"
UNRELATED_SESSION = "00000000-0000-4000-8000-0000000000ff"
UNRELATED_TIMESTAMP = "2026-01-01T00-00-00-000Z"
WORKSPACE = "workspace"
PLANTED: list[Path] = []


def _report(args: argparse.Namespace, scratch: Path, document: dict) -> None:
    target = document.get("target_session") or {}
    report(args, scratch, document, {"installed": target.get("path", "")})


def verdict(native_missing: str) -> int:
    failures = [name for name, state, _ in RESULTS if state == "FAIL"]
    if failures:
        print(f"RESULT: FAIL — {len(failures)} check(s) failed: {', '.join(failures)}")
        return 1
    if native_missing:
        print(f"RESULT: INCOMPLETE — {len(RESULTS)} check(s) ran, none failed; {native_missing}")
        return 2
    print(f"RESULT: PASS — {len(RESULTS)} check(s), none failed")
    return 0


def finish(args: argparse.Namespace, scratch: Path, document: dict, native_missing: str = "") -> int:
    _report(args, scratch, document)
    return verdict(native_missing)


def _build_ccc(args: argparse.Namespace, repo: Path, scratch: Path) -> int | None:
    build_parent = (repo / BINARY).parent
    build_parent.mkdir(parents=True, exist_ok=True)
    build = run([shutil.which("go") or "go", "build", f"-tags={GO_TAGS}", "-o",
                 str(repo / BINARY), "./cmd/ccc"], cwd=repo / "ccc", env={"CGO_ENABLED": "1"})
    if build.returncode != 0:
        record("ccc builds with the flags upstream ships", False, build.stderr.strip()[:400])
        return finish(args, scratch, {})
    record("ccc builds with the flags upstream ships", True)
    return None


def _plant_unrelated(args: argparse.Namespace, scratch: Path, unrelated: Path, body: str,
                     named_home: bool) -> int | None:
    if named_home:
        return None
    if unrelated.exists():
        print(f"{unrelated} already exists: this harness plants its own fabricated session under that "
              f"name and will not overwrite one that is there", file=sys.stderr)
        return finish(args, scratch, {},
                      f"the fabricated session this run plants at {unrelated} was already there, and "
                      f"this harness never overwrites one that is")
    unrelated.parent.mkdir(parents=True, exist_ok=True)
    unrelated.write_text(body, encoding="utf-8")
    PLANTED.append(unrelated)
    return None


def _convert_and_read_report(args: argparse.Namespace, repo: Path, scratch: Path, home: Path,
                             command: list[str], env: dict[str, str]):
    convert = run(command, cwd=repo, env=env)
    try:
        document = json.loads(convert.stdout)
    except json.JSONDecodeError:
        record("ccc continue writes one JSON result document", False,
               bounded(convert.stdout or convert.stderr, 400))
        return finish(args, scratch, {})
    record("ccc continue writes one JSON result document", True)

    conversion = document.get("conversion") or {}
    installation = document.get("installation") or {}
    target = document.get("target_session") or {}
    verification = document.get("verification") or {}
    carried = conversion.get("carried") or {}
    losses = {loss.get("category"): loss.get("count") for loss in conversion.get("losses") or []}
    record("the conversion reports the conversation it carried and every loss category",
           conversion.get("state") == "converted" and carried.get("messages", 0) > 0 and bool(losses),
           f"carried {carried.get('messages')} message(s), {carried.get('tool_calls')} call(s), "
           f"{carried.get('tool_results')} result(s); loss categories named: {len(losses)}")
    record("the structural read-back verified the installed session",
           (verification.get("structure") or {}).get("state") == "verified",
           bounded((verification.get("structure") or {}).get("detail", ""), 300))
    record("ccc continue exits 0 for a conversion whose verification ran", convert.returncode == 0,
           f"exit {convert.returncode}; stderr {bounded(convert.stderr, 300)}")

    session_id = target.get("session_id", "")
    installed = Path(target.get("path", ""))
    if not session_id or not installed.is_file():
        record("the installed session exists at the reported path", False,
               f"session_id={session_id!r} path={target.get('path')!r}")
        return finish(args, scratch, document)
    record("the installed session exists at the reported path", True,
           f"{installed.relative_to(home)} [{(installation or {}).get('mechanism')}]")
    return document, convert, target, verification, session_id, installed


def _record_unchanged_evidence(source_root: Path, source_root_before: dict[str, str], named_home: bool,
                               unrelated: Path, planted_before: str,
                               existing_sessions: dict[Path, str]) -> None:
    source_root_after = tree_digest(source_root)
    record("the source fixture tree is unchanged", source_root_after == source_root_before,
           f"{len(source_root_before)} file(s) digested before and after")
    if named_home:
        record("the planted unrelated session is unchanged", False,
               "not planted: this run was given the caller's home with --target-home and seeds nothing "
               "into it (the converted session the conversion installs there is the file it leaves); "
               "every session that home holds is digested instead", skipped=True)
    else:
        record("the planted unrelated session is unchanged", sha256(unrelated) == planted_before)
    moved = [str(path) for path, digest in existing_sessions.items()
             if not path.is_file() or sha256(path) != digest]
    record("every session the home already held is unchanged", not moved, "; ".join(moved[:3]))


def resolved_report_model(target: dict) -> str:
    provider = str(target.get("model_provider") or "").strip()
    model = str(target.get("model") or "").strip()
    return f"{provider}/{model}" if provider and model else ""


def requested_turn_model(default_role: str, caller_role: str, target: dict) -> str:
    for candidate in (default_role, caller_role, resolved_report_model(target)):
        if candidate:
            return candidate
    return ""


def record_unavailable_requested_turn(expect: str) -> None:
    record("a real turn answered from the installed session and only appended", False,
           "not attempted: this run's data directory selects no model role and the harness's own answer "
           "names no model either, so the requested turn has no model to run under"
           + (f"; --expect {expect!r} was left unchecked" if expect else ""))


def _claude_to_omp(args: argparse.Namespace, repo: Path, scratch: Path, workspace: Path,
                   source_root: Path, destination: Path, recorded_cwd: str, source: Path) -> int:
    omp = shutil.which(args.omp)
    assert omp is not None
    named_home = args.target_home is not None
    home = args.target_home.resolve() if args.target_home else scratch / "omp-home"
    home.mkdir(parents=True, exist_ok=True)

    seeded: list[str] = []
    left_out: list[str] = []
    default_role = ""
    caller_role = ""
    if named_home:
        caller_role = configured_default_role(home)
    else:
        seeded, left_out, default_role = seed_omp_home(home, host_omp_home(), args.model,
                                                       args.provider_base_url)
    spelling = omp_project_dir(str(workspace))

    unrelated = home / OMP_SESSIONS_SUBDIR / f"-{UNRELATED_PROJECT}" / \
        f"{UNRELATED_TIMESTAMP}_{UNRELATED_SESSION}.jsonl"
    planted = _plant_unrelated(args, scratch, unrelated, json.dumps({
        "type": "title", "v": 1, "title": "", "updatedAt": "2026-01-01T00:00:00.000Z", "pad": "",
    }) + "\n" + json.dumps({
        "type": "session", "version": 3, "id": UNRELATED_SESSION,
        "timestamp": "2026-01-01T00:00:00.000Z", "cwd": f"/tmp/{UNRELATED_PROJECT}",
        "records": "a session this run must not touch",
    }) + "\n", named_home)
    if planted is not None:
        return planted

    print(f"repo:        {repo}")
    print(f"direction:   {args.direction} ({SOURCE_PROVIDER}:{args.source or SOURCE_SESSION} → omp)")
    print(f"omp:         {omp} ({run([omp, '--version']).stdout.strip()[:40]})")
    print(f"source:      {source.relative_to(repo)} (copied to {destination})")
    print(f"workspace:   {workspace} -> OMP project dir {spelling}")
    print(f"target home: {home}")
    if named_home:
        print(f"omp models:  the caller's home is not seeded: this run reads its modelRoles.default as "
              f"{caller_role or '(none)'}, and the harness's own answer is reported below; the conversion "
              f"installs the session into it")
    else:
        print(f"omp models:  seeded provider(s) {', '.join(seeded) or '(none)'} from {host_omp_home()}"
              + (f"; left out: {'; '.join(left_out)}" if left_out else "")
              + f"; apiKey values replaced by {SANDBOX_KEY!r}, headers dropped, "
              + f"modelRoles.default {default_role or '(none written)'}")
    print(f"the source fixture's recorded working directory ({recorded_cwd or 'none recorded'}) is rewritten "
          f"to the workspace, so the session belongs to a path this run owns and the target's own lookup "
          f"can find what it installs")
    print()

    if not named_home:
        host_home = host_omp_home()
        if seeded:
            seed_detail = (f"seeded {', '.join(seeded)}; modelRoles.default {default_role or '(none)'}; "
                           f"apiKey values replaced by {SANDBOX_KEY!r}")
        else:
            reasons = "; ".join(left_out) if left_out else f"{host_home / 'models.yml'} lists none"
            seed_detail = f"no provider survived the seed: {reasons}"
        record("an OMP provider definition was seeded into the run's own scratch home", bool(seeded),
               seed_detail, skipped=not seeded)
        record("the seeded home selects a model role a real turn can use", bool(default_role),
               f"modelRoles.default {default_role}" if default_role else
               "no model role was written, so this home answers no model: a turn (--resume-prompt) has "
               "nothing to run under",
               skipped=not default_role)

    source_root_before = tree_digest(source_root)
    planted_before = sha256(unrelated) if unrelated.is_file() else ""
    existing_sessions = {path: sha256(path) for path in home.rglob("*.jsonl") if path != unrelated}

    built = _build_ccc(args, repo, scratch)
    if built is not None:
        return built

    command = [str(repo / BINARY), "continue", f"{SOURCE_PROVIDER}:{args.source or SOURCE_SESSION}",
               "--to", OMP_TARGET, "--target-home", str(home), "--target-binary", omp, "--json"]
    if args.selection is not None:
        command += ["--select", args.selection]
    read = _convert_and_read_report(args, repo, scratch, home, command,
                                    {SOURCE_ROOT_ENV[SOURCE_PROVIDER]: str(source_root)})
    if isinstance(read, int):
        return read
    document, convert, target, verification, session_id, installed = read

    if args.selection is not None:
        _check_selection(args, document)
        source_text = destination.read_text(encoding="utf-8", errors="replace")
        source_strings = list(_json_strings(session_records(source_text)))
        for marker in args.excluded_marker:
            found = sum(1 for text in source_strings if marker in text)
            record(f"the excluded marker is in the source the selection leaves behind: {marker!r}",
                   found > 0,
                   f"{found} occurrence(s) in the copied source's decoded records")

    if named_home:
        resolved = resolved_report_model(target)
        answered = resolved or caller_role
        record("the caller's home names a model role its loader can start from", bool(answered),
               f"the harness's own get_state answer resolved {resolved}" if resolved else
               (f"this run reads modelRoles.default as {caller_role}" if caller_role else
                f"{home / 'config.yml'} names no modelRoles.default this run can read and the harness "
                f"answered no model for this home, so the conversion writes no binding (its own measured "
                f"behaviour)"),
               skipped=not answered)

    record("the installed session is filed under this run's own OMP spelling of the workspace",
           installed.parent == home / OMP_SESSIONS_SUBDIR / spelling,
           f"{installed.relative_to(home)}; this run's OMP spelling of {workspace} is {spelling}")
    counts = installed_counts(installed)
    record("the installed file is an OMP session", counts.get("session") == 1 and counts.get("message", 0) > 0,
           f"entries {dict(sorted(counts.items()))}")
    width, is_title = title_slot_line(installed)
    record(f"the installed file opens with a {TITLE_SLOT_BYTES}-byte title slot record",
           is_title and width == TITLE_SLOT_BYTES,
           f"first line {width} byte(s) including its line feed, type {'title' if is_title else 'other'}")
    assistants, without_pair = assistant_records_without_pair(installed)
    record("every assistant record carries a non-empty model and provider",
           assistants > 0 and without_pair == 0,
           f"{assistants} assistant message(s), {without_pair} without the pair")
    if args.selection is not None:
        check_assistant_providers(installed, SOURCE_PROVIDER)
    report_load = verification.get("load") or {}
    record("the load check verified the installed session natively",
           report_load.get("state") == "verified", bounded(report_load.get("detail", ""), 400))

    data = installed.read_text(encoding="utf-8")
    file_roles = omp_model_visible_roles(data)
    _check_omp_loader(omp, home, workspace, installed, session_id, file_roles, named_home,
                      selection=args.selection is not None,
                      markers=tuple(args.marker), excluded=tuple(args.excluded_marker))

    _check_omp_invocation(target, workspace, home, omp)

    if args.resume_prompt:
        if not requested_turn_model(default_role, caller_role, target):
            record_unavailable_requested_turn(args.expect)
        else:
            _run_omp_turn(args, target, workspace, installed)

    _record_unchanged_evidence(source_root, source_root_before, named_home, unrelated, planted_before,
                               existing_sessions)
    record("the conversion wrote no id the home already held",
           not home_holds_id(home, session_id, exclude=installed),
           f"{session_id} is new among the session id(s) the home's own header lines record")

    return finish(args, scratch, document)


def _check_selection(args: argparse.Namespace, document: dict) -> None:
    check_selection_report(args.selection, document)


def _check_omp_loader(omp: str, home: Path, workspace: Path, installed: Path, session_id: str,
                      file_roles: list[str], named_home: bool, selection: bool = False,
                      markers: tuple[str, ...] = (), excluded: tuple[str, ...] = ()) -> None:
    """Drive OMP's offline RPC loader against a copy of the installed session."""
    before = sha256(installed)
    loader_home = Path(tempfile.mkdtemp(prefix="ccc-omp-native-loader-"))
    try:
        for name in ("models.yml", "config.yml"):
            source = home / name
            if not named_home and source.is_file():
                shutil.copyfile(source, loader_home / name)
        if not (loader_home / "models.yml").is_file():
            provider, model = session_binding(installed.read_text(encoding="utf-8"))
            if provider and model:
                (loader_home / "models.yml").write_text(
                    "providers:\n" + "\n".join(_generated_block(provider, "https://example.invalid/v1",
                                                               model)) + "\n", encoding="utf-8")
                (loader_home / "config.yml").write_text(
                    f"modelRoles:\n  default: {yaml_scalar(f'{provider}/{model}')}\n", encoding="utf-8")
        copy = loader_home / OMP_SESSIONS_SUBDIR / installed.parent.name / installed.name
        copy.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(installed, copy)
        session_dir = loader_home / OMP_SESSIONS_SUBDIR / installed.parent.name
        try:
            completed = ask_omp_loader(omp, loader_home, session_dir, workspace, session_id)
        except subprocess.TimeoutExpired:
            record("the harness's own loader answers about the installed session", False,
                   "the loader did not answer inside its deadline")
            return
        state = rpc_answer(completed.stdout, "get_state")
        messages = rpc_answer(completed.stdout, "get_messages")
        built = ((messages or {}).get("data") or {}).get("messages") or []
        messages_answered = messages is not None and bool(messages.get("success"))
        count = len(built)
        if state is not None and state.get("success"):
            data = state.get("data") or {}
            answered_file = str(data.get("sessionFile") or "")
            same_copy = bool(answered_file) and Path(answered_file).resolve() == copy.resolve()
            if selection:
                counted = messages_answered and count > 0 and data.get("messageCount") == count
                count_detail = f"get_messages answered {count}"
            else:
                counted = data.get("messageCount") == len(file_roles)
                count_detail = f"the file's own history holds {len(file_roles)}"
            record("the harness's own loader answers about the installed session",
                   data.get("sessionId") == session_id and counted and same_copy,
                   f"sessionId {data.get('sessionId')!r}, messageCount {data.get('messageCount')} "
                   f"({count_detail}), sessionFile "
                   f"{'the copy this check installed' if same_copy else answered_file!r}")
        else:
            record("the harness's own loader answers about the installed session", False,
                   bounded(completed.stderr or completed.stdout, 300))
        if selection:
            strings = list(_json_strings(built))
            record("the loader's own view holds the selected history (get_messages answered)",
                   messages_answered and count > 0,
                   f"{count} message(s) in the harness's own list")
            if messages_answered and count > 0:
                for marker in markers:
                    record(f"the loader's own view holds the selected history: {marker!r}",
                           any(marker in text for text in strings),
                           f"{sum(1 for text in strings if marker in text)} of {len(strings)} string(s)")
                for marker in excluded:
                    record(f"the loader's own view omits the excluded history: {marker!r}",
                           not any(marker in text for text in strings),
                           f"{sum(1 for text in strings if marker in text)} of {len(strings)} string(s)")
        else:
            roles = [(message or {}).get("role", "") for message in built]
            record("the loader's own message list is the file's model-visible history",
                   bool(roles) and roles == file_roles,
                   f"loader {roles} vs file {file_roles}" if roles != file_roles
                   else f"{len(roles)} message(s): {roles}")

        unknown = "01a1c338-dead-beef-0000-000000000000"
        try:
            control = ask_omp_loader(omp, loader_home, session_dir, workspace, unknown)
        except subprocess.TimeoutExpired:
            record("the unknown-id control arm reports no such session", False,
                   "the control arm did not answer inside its deadline")
        else:
            record("the unknown-id control arm reports no such session",
                   OMP_MISSING_SESSION_MARKER in (control.stderr or "") + (control.stdout or "")
                   and rpc_answer(control.stdout, "get_state") is None,
                   bounded(control.stderr or control.stdout, 200))
    finally:
        shutil.rmtree(loader_home, ignore_errors=True)
    record("the load ran against a copy and left the installed file alone", sha256(installed) == before)


def _run_omp_turn(args: argparse.Namespace, target: dict, workspace: Path, installed: Path) -> None:
    words = list(target.get("exec_resume_arguments") or [])
    environment = os.environ.copy()
    environment.update(target.get("resume_environment") or {})
    if not words or words[-1] != PROMPT_PLACEHOLDER:
        record("a real turn answered from the installed session and only appended", False,
               f"the printed exec invocation does not end with the placeholder word: {words!r}")
        return
    words[-1] = args.resume_prompt
    before = installed.read_bytes()
    try:
        completed = subprocess.run(words, cwd=str(workspace), env=environment, capture_output=True,
                                   text=True, timeout=900)
    except subprocess.TimeoutExpired:
        record("a real turn answered from the installed session and only appended", False,
               "the turn did not answer inside its deadline")
        return
    after = installed.read_bytes()
    answer = (completed.stdout or "").strip() or (completed.stderr or "").strip()
    grew = len(after) > len(before)
    appended = after.startswith(before)
    record("a real turn answered from the installed session and only appended",
           completed.returncode == 0 and bool(answer) and grew and appended,
           f"exit {completed.returncode}, session {len(before)} -> {len(after)} bytes"
           + ("" if appended else "; the pre-existing bytes are not a prefix of the new file")
           + f"; ran {' '.join(words)}")
    print_answer(completed.stdout or completed.stderr or "")
    if args.expect:
        record(f"the turn's answer contains {args.expect!r}", args.expect in (completed.stdout or ""),
               bounded(completed.stdout, 160))


def _check_omp_invocation(target: dict, workspace, home, omp: str) -> None:
    binary = target.get("binary") or omp
    project_dir = Path(target.get("path", "")).parent.name
    session_id = target.get("session_id", "")
    for field, arguments_field, arguments in (
            ("resume_command", "resume_arguments", [binary, "--resume", session_id]),
            ("exec_resume_command", "exec_resume_arguments",
             [binary, "-p", "--resume", session_id, CONTINUE_TERMINATOR, PROMPT_PLACEHOLDER])):
        command = target.get(field, "")
        printed = target.get(arguments_field) or []
        session_dir = omp_session_tree(home, project_dir)
        expected_environment = {OMP_HOME_ENV: str(home), OMP_SESSION_DIR_ENV: session_dir}
        ok = (bool(command) and printed == arguments
              and (target.get("resume_environment") or {}) == expected_environment
              and reported_invocation(command, workspace, home, OMP_HOME_ENV, arguments,
                                      OMP_SESSION_DIR_ENV, session_dir))
        record(f"the printed {field} reads as a POSIX shell line naming the session", ok,
               bounded(command, 200))


def _omp_to_claude(args: argparse.Namespace, repo: Path, scratch: Path, workspace: Path,
                   source_root: Path, destination: Path, recorded_cwd: str, source: Path) -> int:
    claude = shutil.which(args.claude)
    named_home = args.target_home is not None
    home = args.target_home.resolve() if args.target_home else scratch / "claude-home"
    home.mkdir(parents=True, exist_ok=True)
    spelling = claude_project_dir(str(workspace))

    unrelated = home / CLAUDE_PROJECTS_SUBDIR / f"-{UNRELATED_PROJECT}" / f"{UNRELATED_SESSION}.jsonl"
    planted = _plant_unrelated(args, scratch, unrelated, json.dumps({
        "type": "user", "uuid": UNRELATED_SESSION, "sessionId": UNRELATED_SESSION,
        "timestamp": "2026-01-01T00:00:00.000Z", "cwd": f"/tmp/{UNRELATED_PROJECT}",
        "message": {"role": "user", "content": "an unrelated session this run must not touch"},
    }) + "\n", named_home)
    if planted is not None:
        return planted

    print(f"repo:        {repo}")
    print(f"direction:   {args.direction} (omp:{args.source or OMP_BACK_SOURCE_SESSION} → claude)")
    print(f"claude:      {args.claude}" + (f" ({claude})" if claude else " (not on PATH)"))
    print(f"source:      {source.relative_to(repo)} (copied to {destination})")
    print(f"workspace:   {workspace} -> Claude project dir {spelling}")
    print(f"target home: {home}")
    print(f"the source fixture's recorded working directory ({recorded_cwd or 'none recorded'}) is rewritten "
          f"to the workspace, so the session belongs to a path this run owns and the target's own loader "
          f"can find what it installs")
    print()

    source_root_before = tree_digest(source_root)
    planted_before = sha256(unrelated) if unrelated.is_file() else ""
    existing_sessions = {path: sha256(path) for path in home.rglob("*.jsonl") if path != unrelated}
    existing_ids = [path.stem for path in home.rglob("*.jsonl")]

    built = _build_ccc(args, repo, scratch)
    if built is not None:
        return built

    command = [str(repo / BINARY), "continue", f"{OMP_BACK_SOURCE_PROVIDER}:"
               f"{args.source or OMP_BACK_SOURCE_SESSION}", "--to", OMP_BACK_TARGET,
               "--target-home", str(home), "--target-binary", args.claude, "--json"]
    if args.resume_prompt:
        command += ["--verify", "resume", "--resume-prompt", args.resume_prompt]
    read = _convert_and_read_report(args, repo, scratch, home, command,
                                    {SOURCE_ROOT_ENV[OMP_BACK_SOURCE_PROVIDER]: str(source_root)})
    if isinstance(read, int):
        return read
    document, convert, target, verification, session_id, installed = read

    record("the installed transcript is filed under this run's own Claude project spelling of the workspace",
           installed.parent == home / CLAUDE_PROJECTS_SUBDIR / spelling,
           f"{installed.relative_to(home)}; this run's Claude spelling of {workspace} is {spelling}")
    counts = installed_counts(installed)
    parse_error = jsonl_parse_error(installed.read_text(encoding="utf-8"))
    record("the installed file is one JSON object per line", not parse_error,
           parse_error or f"{installed.stat().st_size} bytes, {sum(counts.values())} record(s)")

    if claude is None:
        record(f"Claude Code's own loader resolves the installed session ({args.claude} on PATH)", False,
               f"{args.claude} is not on PATH, so the native half of {args.direction} could not run",
               skipped=True)
    else:
        report_load = verification.get("load") or {}
        record("the load check verified the installed session natively",
               report_load.get("state") == "verified", bounded(report_load.get("detail", ""), 400))
        _check_claude_loader(claude, installed, workspace, session_id)

    _check_claude_invocation(target, workspace, home, args.claude)

    if args.resume_prompt:
        resume = verification.get("resume") or {}
        record("the resume check verified one real turn through the printed invocation",
               resume.get("state") == "verified", bounded(resume.get("detail", ""), 400))
        print_answer(resume.get("output", ""))
        if args.expect:
            record(f"the turn's answer contains {args.expect!r}",
                   args.expect in (resume.get("output") or ""),
                   bounded(resume.get("output", ""), 160))

    _record_unchanged_evidence(source_root, source_root_before, named_home, unrelated, planted_before,
                               existing_sessions)
    record("the conversion wrote no id the home already held",
           session_id not in existing_ids, f"{session_id}, not one of the {len(existing_ids)} id(s) already "
                                           f"in the home")

    missing = "" if claude is not None else (
        f"{args.claude} is not on PATH, so the native half of {args.direction} could not run")
    return finish(args, scratch, document, missing)


def _check_claude_loader(claude: str, installed: Path, workspace: Path, session_id: str) -> None:
    before = sha256(installed)
    loader_home = Path(tempfile.mkdtemp(prefix="ccc-claude-native-loader-"))
    try:
        copy = loader_home / CLAUDE_PROJECTS_SUBDIR / installed.parent.name / installed.name
        copy.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(installed, copy)
        try:
            completed = ask_claude_loader(claude, loader_home, workspace, session_id)
        except subprocess.TimeoutExpired:
            record("Claude Code's own loader resolves the installed session", False,
                   "the loader did not answer inside its deadline")
            return
        answer = last_json_line(completed.stdout)
        record("Claude Code's own loader resolves the installed session",
               answer is not None and answer.get("session_id") == session_id,
               f"exit {completed.returncode}; session_id "
               f"{(answer or {}).get('session_id')!r}"
               + ("" if answer is not None else f"; {bounded(completed.stderr or completed.stdout, 200)}"))

        unknown = "01a1c338-dead-beef-0000-000000000000"
        try:
            control = ask_claude_loader(claude, loader_home, workspace, unknown)
        except subprocess.TimeoutExpired:
            record("the unknown-id control arm reports no conversation", False,
                   "the control arm did not answer inside its deadline")
        else:
            record("the unknown-id control arm reports no conversation",
                   last_json_line(control.stdout) is None
                   and CLAUDE_CONTROL_ARM_TEXT in ((control.stdout or "") + (control.stderr or "")),
                   bounded(control.stderr or control.stdout, 200))
    finally:
        shutil.rmtree(loader_home, ignore_errors=True)
    record("the load ran against a copy and left the installed file alone", sha256(installed) == before)


def _check_claude_invocation(target: dict, workspace, home, claude: str) -> None:
    binary = target.get("binary") or claude
    session_id = target.get("session_id", "")
    for field, arguments_field, arguments in (
            ("resume_command", "resume_arguments", [binary, "--resume", session_id]),
            ("exec_resume_command", "exec_resume_arguments",
             [binary, "-p", "--output-format", "json", "--resume", session_id,
              CONTINUE_TERMINATOR, PROMPT_PLACEHOLDER])):
        command = target.get(field, "")
        printed = target.get(arguments_field) or []
        ok = (bool(command) and printed == arguments
              and (target.get("resume_environment") or {}) == {CLAUDE_HOME_ENV: str(home)}
              and reported_invocation(command, workspace, home, CLAUDE_HOME_ENV, arguments))
        record(f"the printed {field} reads as a POSIX shell line naming the session", ok,
               bounded(command, 200))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parent.parent)
    parser.add_argument("--omp", default="omp", help="the OMP binary to verify against")
    parser.add_argument("--claude", default="claude",
                        help="the Claude Code binary the omp-to-claude direction verifies against "
                             "(default: claude on PATH)")
    parser.add_argument("--direction", choices=("claude-to-omp", "omp-to-claude"), default="claude-to-omp",
                        help="which route to verify (default: the OMP target)")
    parser.add_argument("--source", default=None,
                        help="the source session to convert (default: the committed Claude fixture, or the "
                             "committed OMP fixture for omp-to-claude)")
    parser.add_argument("--target-home", type=Path,
                        help="the target harness's data directory (default: a scratch one this run makes "
                             "and seeds from the host's own OMP home)")
    parser.add_argument("--resume-prompt",
                        help="run one real turn in the installed session with this prompt")
    parser.add_argument("--expect", help="require the resume turn's answer to contain this text")
    parser.add_argument("--selection", default=None,
                        help="convert with --select SPEC and assert the selected history against the "
                             f"harness's own get_messages answer (default markers: the committed "
                             f"fixture's records {DEFAULT_SELECTION})")
    parser.add_argument("--marker", action="append", default=[],
                        help="a text the selected history must show in the harness's own get_messages "
                             "answer (repeatable; with --selection)")
    parser.add_argument("--excluded-marker", action="append", default=[],
                        help="a text the selected history must not show in the harness's own "
                             "get_messages answer (repeatable; with --selection)")
    parser.add_argument("--keep", action="store_true", help="keep the scratch directory and say where it is")
    parser.add_argument("--json", action="store_true", help="also print a machine-readable summary")
    parser.add_argument("--model", default=os.environ.get("CCC_OMP_NATIVE_MODEL", ""),
                        help="the model the run's own scratch home prefers as its default role, when the "
                             "host's own home defines (or --provider-base-url defines) its provider; "
                             "empty (the default) uses the host home's own configured default, and no "
                             "model id is baked into this script")
    parser.add_argument("--provider-base-url", default=os.environ.get("LITELLM_BASE_URL", ""),
                        help="an endpoint for --model's provider, used only when the host's own home does "
                             "not define it (default: $LITELLM_BASE_URL)")
    args = parser.parse_args(argv)
    if args.selection is not None and not args.marker and not args.excluded_marker:
        if args.selection != DEFAULT_SELECTION:
            print(f"--selection {args.selection} names no markers: pass --marker/--excluded-marker for a "
                  f"specification other than the committed fixture's default ({DEFAULT_SELECTION})",
                  file=sys.stderr)
            return 2
        args.marker = list(DEFAULT_SELECTION_MARKERS)
        args.excluded_marker = list(DEFAULT_SELECTION_EXCLUDED)
    if args.selection is None and (args.marker or args.excluded_marker):
        print("--marker/--excluded-marker describe a selection and need --selection SPEC", file=sys.stderr)
        return 2
    if args.selection is not None and args.direction != "claude-to-omp":
        print(f"--selection describes the Claude Code → OMP route, and --direction {args.direction} is "
              f"not that route: this build performs no selection on it", file=sys.stderr)
        return 2

    repo = args.repo.resolve()
    fixture_root = repo / FIXTURE_ROOT
    if args.direction == "claude-to-omp":
        source_provider = SOURCE_PROVIDER
        source_session = args.source or SOURCE_SESSION
        omp = shutil.which(args.omp)
        if omp is None:
            print(f"RESULT: INCOMPLETE — 0 check(s) ran; {args.omp} is not on PATH, so the native half of "
                  f"{args.direction} (whose target harness is OMP) could not run")
            return 2
    else:
        source_provider = OMP_BACK_SOURCE_PROVIDER
        source_session = args.source or OMP_BACK_SOURCE_SESSION
    candidates = sorted((fixture_root / source_provider).rglob(f"*{source_session}.jsonl"))
    if len(candidates) != 1:
        print(f"expected exactly one {source_provider} fixture for {source_session} below "
              f"{fixture_root / source_provider}, found {len(candidates)}", file=sys.stderr)
        print(f"RESULT: INCOMPLETE — 0 check(s) ran; the {source_provider} fixture for {source_session} "
              f"was not found exactly once below {fixture_root / source_provider}")
        return 2
    source = candidates[0]
    if shutil.which("go") is None:
        print("go is not on PATH: this harness builds ccc with the Go toolchain", file=sys.stderr)
        print("RESULT: INCOMPLETE — 0 check(s) ran; the Go toolchain this harness builds ccc with is not "
              "on PATH")
        return 2

    scratch = Path(tempfile.mkdtemp(prefix="ccc-omp-native-check-")).resolve()
    workspace = scratch / WORKSPACE
    workspace.mkdir(parents=True, exist_ok=True)
    source_root = scratch / f"{source_provider}-source"
    destination = source_root / source.relative_to(fixture_root / source_provider)
    recorded_cwd = rewrite_source_cwd(source, destination, workspace)

    try:
        if args.direction == "claude-to-omp":
            return _claude_to_omp(args, repo, scratch, workspace, source_root, destination, recorded_cwd,
                                  source)
        return _omp_to_claude(args, repo, scratch, workspace, source_root, destination, recorded_cwd,
                              source)
    finally:
        for planted in PLANTED:
            planted.unlink(missing_ok=True)


if __name__ == "__main__":
    sys.exit(main())
