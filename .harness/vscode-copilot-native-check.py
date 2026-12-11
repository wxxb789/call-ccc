#!/usr/bin/env python3
"""Native verification for the VS Code Copilot → Codex route (goal 0016).

Builds ``ccc`` and the inherited reader's oracle, copies the committed VS Code Copilot fixture into a
throw-away editor storage root, asks the inherited reader what the copy holds, converts the copy into an
isolated ``CODEX_HOME``, reads the installed rollout back through ``ccc inspect`` and the inherited reader,
opens it through Codex's own app server (``thread/resume`` + ``thread/read``), optionally runs one real
turn, and asserts the source chat session's bytes did not move.

Every expectation about the source is the reader's own answer for it. This harness decodes no editor
format: the reader is that format's one owner (agentsview/internal/parser/vscode_copilot.go), so a second
reading in Python could only disagree with the expectation this check compares against.

Not a gate step: requires the Codex binary and the Go toolchain.

    python3 .harness/vscode-copilot-native-check.py
    python3 .harness/vscode-copilot-native-check.py --resume-prompt "What is the retry cap?"
    python3 .harness/vscode-copilot-native-check.py --model-provider custom \\
        --resume-prompt "Which file holds the cap, and how many attempts are allowed?"
    python3 .harness/vscode-copilot-native-check.py --json

Exit codes: 0 every check passed; 1 a check failed; 2 missing prerequisites.
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from codex_app_server import AppServer, seed_configuration  # noqa: E402
from native_check_common import (  # noqa: E402
    SHELL_SYNTAX_CHARACTERS,
    RESULTS,
    TURN_OUTPUT_MARKER,
    jsonl_parse_error,
    record,
    run,
    shell_words,
    tree_digest,
    unquoted_text,
)

#: The provider identifier AgentsView registers for VS Code's chat sessions. It is deliberately not
#: ``copilot`` (the Copilot CLI) or ``visualstudio-copilot`` (Visual Studio's).
SOURCE_PROVIDER = "vscode-copilot"
SOURCE_SESSION = "aa11bb22-cc33-4dd4-ee55-ff6677889900"
WORKSPACE = "0a1b2c3d4e5f"
FIXTURE_ROOT = Path("ccc", "internal", "ccc", "testdata", "fixtures")
GO_TAGS = "fts5"
BINARY = Path("bin", "ccc-vscode-native-check")
READER_BINARY = Path("bin", "ccc-vscode-reader-oracle")
COPY_ROOT = Path("vscode-user")


def fixture_paths(repo: Path) -> tuple[Path, Path]:
    """The committed chat-session document and the workspace manifest beside it."""
    root = repo / FIXTURE_ROOT / SOURCE_PROVIDER / "workspaceStorage" / WORKSPACE
    return root / "chatSessions" / f"{SOURCE_SESSION}.json", root / "workspace.json"


def argument_command(input_json: str) -> str:
    """The command the reader's own input object records for a call, or "" when it records none."""
    try:
        value = json.loads(input_json)
    except json.JSONDecodeError:
        return ""
    command = value.get("command") if isinstance(value, dict) else None
    return command if isinstance(command, str) else ""


def reader_evidence(conversation: dict) -> dict:
    """The expected facts, as the inherited reader answered them for the source session.

    ``.harness/vscode-copilot-native-check.py`` asks ``internal/ccc/readeroracle`` for the read and then
    derives what the conversion must carry from this answer alone: the prompts, the plain answers, every
    call in the read's order with the command the reader itself extracted, how many records carry calls,
    and how many call ids repeat. A second reading of the editor's document in this language would decide
    how a hidden invocation and a duplicate visible one are treated, which is exactly the disagreement
    between this harness and ``agentsview/internal/parser/vscode_copilot.go`` that a native check must not
    have: the reader owns that answer.
    """
    source = conversation.get("source") or {}
    prompts, answers, call_ids, commands = [], [], [], []
    tool_bearing = 0
    for message in conversation.get("messages") or []:
        if not isinstance(message, dict):
            continue
        content = str(message.get("content") or "")
        calls = [call for call in message.get("tool_calls") or [] if isinstance(call, dict)]
        if message.get("role") == "user" and content:
            prompts.append(content)
        elif calls:
            tool_bearing += 1
            for call in calls:
                call_ids.append(str(call.get("tool_use_id") or ""))
                commands.append(argument_command(str(call.get("input_json") or "")))
        elif message.get("role") == "assistant" and content:
            answers.append(content)
    seen: set[str] = set()
    repeated = 0
    for call_id in call_ids:
        if call_id:
            repeated += call_id in seen
            seen.add(call_id)
    fidelity = conversation.get("fidelity") or {}
    return {
        "prompts": prompts,
        "answers": answers,
        "commands": commands,
        "call_ids": call_ids,
        "repeated_tool_ids": repeated,
        "tool_bearing_messages": tool_bearing,
        "records_no_cwd": not str(source.get("cwd") or ""),
        "malformed_lines": int(fidelity.get("malformed_lines") or 0),
    }


def copy_source(document: Path, manifest: Path, root: Path) -> Path:
    """Plant the fixture as the editor's own storage tree, under a throw-away user directory."""
    chat_dir = root / "workspaceStorage" / WORKSPACE / "chatSessions"
    chat_dir.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(manifest, root / "workspaceStorage" / WORKSPACE / "workspace.json")
    target = chat_dir / document.name
    shutil.copyfile(document, target)
    return target


def reported_invocation(command: str, codex: str, thread_id: str, home: Path) -> bool:
    """Whether ``command`` is ``CODEX_HOME=<home> <codex> resume <thread>`` as a POSIX shell reads it."""
    text = unquoted_text(command)
    if text is None or not text.startswith("CODEX_HOME="):
        return False
    if set(text).intersection(SHELL_SYNTAX_CHARACTERS):
        return False
    return shell_words(command) == [f"CODEX_HOME={home}", codex, "resume", thread_id]


def loss_rows(document: dict) -> dict[str, dict]:
    """Every loss category the conversion reported, keyed by its name."""
    rows = ((document.get("conversion") or {}).get("losses") or [])
    return {str(row.get("category")): row for row in rows if isinstance(row, dict)}


def installed_records(path: Path) -> list[dict]:
    """The installed rollout's own records, refusing a line that is not one JSON object."""
    text = path.read_text(encoding="utf-8")
    problem = jsonl_parse_error(text)
    if problem:
        raise ValueError(problem)
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def installed_evidence(records: list[dict]) -> tuple[str, list[str], list[tuple[str, str]]]:
    """The directory the file records, its message texts, and its (call id, arguments) pairs."""
    meta = (records[0].get("payload") or {}) if records else {}
    cwd = meta.get("cwd") if records and records[0].get("type") == "session_meta" else None
    texts: list[str] = []
    calls: list[tuple[str, str]] = []
    for record_ in records:
        payload = record_.get("payload") or {}
        if record_.get("type") != "response_item":
            continue
        if payload.get("type") == "message":
            texts.extend(block.get("text", "") for block in payload.get("content") or []
                         if isinstance(block, dict))
        elif payload.get("type") == "function_call":
            calls.append((str(payload.get("call_id")), str(payload.get("arguments"))))
    return str(cwd or ""), texts, calls


def view_of(server: AppServer, thread_id: str) -> tuple[list[str], list[str]]:
    """Render ``thread/read`` into lines and the item kinds beside them."""
    thread = server.call("thread/read", {"threadId": thread_id, "includeTurns": True}).get("thread") or {}
    lines = [f"thread {thread.get('id')} provider={thread.get('modelProvider')} cwd={thread.get('cwd')}"]
    kinds: list[str] = []
    for turn in thread.get("turns") or []:
        lines.append(f"  turn {turn.get('id')}")
        for item in turn.get("items") or []:
            kind = str(item.get("type"))
            kinds.append(kind)
            text = ("".join(part.get("text", "") for part in item.get("content") or [])
                    if kind == "userMessage" else (item.get("text") or ""))
            lines.append(f"    {kind}: {text}")
    return lines, kinds


def seed_home(home: Path, args: argparse.Namespace) -> str:
    """Write the throw-away Codex home's configuration from non-credential host settings."""
    host_config = Path(os.environ.get("CODEX_HOME") or (Path.home() / ".codex")) / "config.toml"
    overrides = {}
    if args.model_provider:
        overrides["model_provider"] = args.model_provider
    if args.model:
        overrides["model"] = args.model
    seeding = seed_configuration(host_config.read_text(encoding="utf-8") if host_config.is_file() else "",
                                 overrides)
    if seeding.text:
        (home / "config.toml").write_text(seeding.text, encoding="utf-8")
    if host_config.is_file():
        return f"seeded from: {host_config} — {seeding.report()}"
    return f"seeded from the command line only (no configuration at {host_config})"


def same_file(left: Path, right: Path) -> bool:
    """Whether two paths name one file, tolerating a host's own spelling of it."""
    try:
        return left.is_file() and os.path.samefile(left, right)
    except OSError:
        return False


def ccc_environment(scratch: Path, source_root: Path) -> dict[str, str]:
    """A child environment with no reach into the host's configuration, archive or editor storage."""
    return {
        "HOME": str(scratch / "home"),
        "USERPROFILE": str(scratch / "home"),
        "AGENTSVIEW_DATA_DIR": str(scratch / "archive"),
        "VSCODE_COPILOT_DIR": str(source_root),
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parent.parent)
    parser.add_argument("--codex", default=os.environ.get("CCC_CODEX_BINARY") or "codex",
                        help="the Codex binary to verify against (or $CCC_CODEX_BINARY)")
    parser.add_argument("--codex-home", type=Path, help="Codex data directory to use (default: a temporary one)")
    parser.add_argument("--resume-prompt", help="run one real turn in the installed session with this prompt")
    parser.add_argument("--model-provider", help="provider the throw-away Codex config should name")
    parser.add_argument("--model", help="model the throw-away Codex config should name")
    parser.add_argument("--keep", action="store_true", help="keep the scratch directory and say where it is")
    parser.add_argument("--json", action="store_true", help="also print a machine-readable summary")
    args = parser.parse_args(argv)

    repo = args.repo.resolve()
    document, manifest = fixture_paths(repo)
    for path in (document, manifest):
        if not path.is_file():
            print(f"the committed fixture {path} is missing: this harness reads the editor's own session",
                  file=sys.stderr)
            return 2
    codex = shutil.which(args.codex)
    if codex is None:
        print(f"{args.codex} is not on PATH: this harness verifies native behaviour, which needs the "
              f"target harness installed", file=sys.stderr)
        return 2
    go = shutil.which("go")
    if go is None:
        print("go is not on PATH: this harness builds ccc with the Go toolchain", file=sys.stderr)
        return 2

    scratch = Path(tempfile.mkdtemp(prefix="ccc-vscode-copilot-check-"))
    source_root = scratch / COPY_ROOT
    copied = copy_source(document, manifest, source_root)
    home = args.codex_home.resolve() if args.codex_home else scratch / "codex-home"
    home.mkdir(parents=True, exist_ok=True)
    seeded = "" if args.codex_home else seed_home(home, args)
    environment = ccc_environment(scratch, source_root)
    binary = repo / BINARY
    reader = repo / READER_BINARY

    print(f"repo:        {repo}")
    print(f"codex:       {codex}")
    print(f"codex home:  {home}")
    if seeded:
        print(seeded)
    print(f"source:      {document.relative_to(repo)} (copied to {copied.relative_to(scratch)})")
    print(f"scratch:     {scratch}")
    print()

    fixture_before = tree_digest(repo / FIXTURE_ROOT / SOURCE_PROVIDER)
    source_before = tree_digest(source_root)
    try:
        build = run([go, "build", f"-tags={GO_TAGS}", "-o", str(binary), "./cmd/ccc"], cwd=repo / "ccc")
        reader_build = run([go, "build", f"-tags={GO_TAGS}", "-o", str(reader),
                            "./internal/ccc/readeroracle"], cwd=repo / "ccc")
        built = build.returncode == 0 and reader_build.returncode == 0
        record("ccc and its inherited reader's oracle build", built,
               ((build if build.returncode != 0 else reader_build).stderr or "").strip()[-400:])
        if not built:
            return 1

        answered = run([str(reader), "--provider", SOURCE_PROVIDER, "--session", SOURCE_SESSION],
                       cwd=repo, env=environment)
        try:
            conversation = json.loads(answered.stdout)
        except json.JSONDecodeError:
            conversation = {}
        evidence = reader_evidence(conversation)
        reader_problems = (answered.stderr or "").strip()
        record("the inherited reader answers the copied source session",
               answered.returncode == 0
               and bool(evidence["prompts"]) and bool(evidence["call_ids"])
               and evidence["malformed_lines"] == 0,
               f"exit {answered.returncode}, {len(evidence['prompts'])} prompt(s), "
               f"{len(evidence['call_ids'])} call(s), {evidence['tool_bearing_messages']} "
               f"record(s) with calls" + (f": {reader_problems[-400:]}" if reader_problems else ""))
        if not evidence["prompts"] or not evidence["call_ids"]:
            return 1

        inspected = run([str(binary), "inspect", f"{SOURCE_PROVIDER}:{SOURCE_SESSION}", "--json",
                         "--data-dir", str(scratch / "archive")], cwd=repo, env=environment)
        try:
            inspection = json.loads(inspected.stdout)
        except json.JSONDecodeError:
            inspection = {}
        identity = (inspection.get("source") or {}).get("identity") or {}
        counts = (inspection.get("source") or {}).get("counts") or {}
        record("the source is the editor's own chat session, read by its inherited provider",
               inspected.returncode == 0
               and identity.get("provider") == SOURCE_PROVIDER
               and identity.get("agent") == "VSCode Copilot"
               and identity.get("session_id") == f"{SOURCE_PROVIDER}:{SOURCE_SESSION}"
               and identity.get("project") == "example-api"
               and counts.get("user_messages") == len(evidence["prompts"])
               and counts.get("tool_calls") == len(evidence["call_ids"]),
               f"provider={identity.get('provider')} agent={identity.get('agent')} "
               f"counts={json.dumps(counts)}")

        conversion = run([str(binary), "continue", f"{SOURCE_PROVIDER}:{SOURCE_SESSION}", "--to", "codex",
                          "--target-home", str(home), "--target-binary", codex,
                          "--data-dir", str(scratch / "archive"), "--verify", "load", "--json"],
                         cwd=repo, env=environment)
        try:
            report = json.loads(conversion.stdout)
        except json.JSONDecodeError:
            report = {}
        target = report.get("target_session") or {}
        thread_id = str(target.get("session_id") or "")
        installed = Path(str(target.get("path") or ""))
        carried = (report.get("conversion") or {}).get("carried") or {}
        losses = loss_rows(report)
        record("the conversion converts, installs and reads the session back",
               conversion.returncode == 0
               and (report.get("conversion") or {}).get("state") == "converted"
               and (report.get("installation") or {}).get("state") == "installed"
               and ((report.get("verification") or {}).get("structure") or {}).get("state") == "verified"
               and carried.get("user_messages") == len(evidence["prompts"])
               and carried.get("tool_calls") == len(evidence["call_ids"]),
               f"exit {conversion.returncode}, carried={json.dumps(carried)}")
        record("the report prints the command that resumes the installed session",
               bool(thread_id) and reported_invocation(str(target.get("resume_command")),
                                                      codex, thread_id, home),
               f"resume: {target.get('resume_command')}")
        record("the source's own losses are counted, not presented as carried",
               all(losses.get(name, {}).get("count") == count for name, count in [
                   ("session_cwd", 1),
                   ("repeated_tool_ids", evidence["repeated_tool_ids"]),
                   ("unresolved_dialogue", evidence["tool_bearing_messages"]),
               ])
               and losses.get("unresolved_dialogue", {}).get("disposition") == "omitted"
               and losses.get("session_cwd", {}).get("disposition") == "carried-with-caveat"
               and losses.get("repeated_tool_ids", {}).get("disposition") == "carried-with-caveat",
               "; ".join(f"{name}={json.dumps(losses.get(name))}" for name in
                         ("session_cwd", "repeated_tool_ids", "unresolved_dialogue")))
        if not installed.is_file():
            record("the installed rollout is one JSON object per line", False,
                   f"the report names no installed file: {target.get('path')!r}")
            return 1

        records = installed_records(installed)
        cwd, texts, calls = installed_evidence(records)
        record("the installed rollout is one JSON object per line", True,
               f"{installed.name}: {installed.stat().st_size} bytes, {len(records)} record(s)")
        record("the installed session records a working directory the source never had",
               evidence["records_no_cwd"] and cwd == str(repo),
               f"the read records no source cwd; the file records {cwd!r}")
        record("the installed file holds the read's prompts, its plain answers and its calls",
               all(prompt in texts for prompt in evidence["prompts"])
               and all(answer in texts for answer in evidence["answers"])
               and [call_id for call_id, _ in calls] == evidence["call_ids"]
               and all((not command) or command in arguments for command, (_, arguments)
                       in zip(evidence["commands"], calls)),
               f"texts={json.dumps(texts)} calls={json.dumps([list(call) for call in calls])}")

        readback = run([str(binary), "inspect", f"codex:{thread_id}", "--json"],
                       cwd=repo, env={**environment, "CODEX_HOME": str(home)})
        try:
            read_counts = (json.loads(readback.stdout).get("source") or {}).get("counts") or {}
        except json.JSONDecodeError:
            read_counts = {}
        record("the inherited reader reads the installed file back as what was written",
               readback.returncode == 0
               and read_counts.get("user_messages") == carried.get("user_messages")
               and read_counts.get("tool_calls") == carried.get("tool_calls"),
               f"counts={json.dumps(read_counts)} carried={json.dumps(carried)}")

        server = AppServer(codex, home)
        try:
            server.handshake()
            loaded = server.call("thread/resume", {"threadId": thread_id}).get("thread") or {}
            lines, kinds = view_of(server, thread_id)
            record("the target harness's own loader opens the installed session",
                   loaded.get("id") == thread_id
                   and same_file(Path(str(loaded.get("path"))), installed),
                   f"thread/resume -> {loaded.get('id')} cwd={loaded.get('cwd')}")
        except RuntimeError as failure:
            record("the target harness's own loader opens the installed session", False, str(failure))
            lines, kinds = [], []
        finally:
            server.close()
        if lines:
            print()
            print("the target harness's own view of the installed session:")
            for line in lines:
                print("   ", line)
        record("the harness's own view holds the conversation the source recorded",
               "userMessage" in kinds and "agentMessage" in kinds
               and all(any(prompt in line for line in lines) for prompt in evidence["prompts"])
               and bool(evidence["answers"])
               and all(any(answer in line for line in lines) for answer in evidence["answers"]),
               f"{len(kinds)} item(s): {json.dumps(sorted(set(kinds)))}")

        if args.resume_prompt:
            before = installed.stat().st_size
            turn = run([codex, "exec", "resume", thread_id, args.resume_prompt, "--skip-git-repo-check",
                        "-c", 'sandbox_mode="read-only"', "-c", 'approval_policy="never"'],
                       cwd=repo, env={**environment, "CODEX_HOME": str(home)}, timeout=900)
            after = installed.stat().st_size
            record("a real turn continues from the installed session",
                   turn.returncode == 0 and after > before,
                   f"exit {turn.returncode}, session {before} -> {after} bytes")
            print()
            print(TURN_OUTPUT_MARKER)
            for line in (turn.stdout or turn.stderr).splitlines():
                print("   ", line)
        else:
            record("a real turn continues from the installed session", False,
                   "not attempted: pass --resume-prompt to run one", skipped=True)

        refused = run([str(binary), "continue", f"{SOURCE_PROVIDER}:{SOURCE_SESSION}", "--to",
                       SOURCE_PROVIDER], cwd=repo, env=environment)
        record("this build writes no VS Code chat session back into the editor",
               refused.returncode == 2 and SOURCE_PROVIDER in refused.stderr
               and "codex" in refused.stderr,
               f"exit {refused.returncode}: {refused.stderr.strip().splitlines()[-1] or ''}")

        # The source must be intact after every native stage, and so must the committed fixture.
        record("the editor's chat session and its workspace manifest did not move",
               tree_digest(source_root) == source_before,
               f"{len(source_before)} file(s) under the copied editor storage, unchanged by digest")
        record("the committed fixture did not move",
               tree_digest(repo / FIXTURE_ROOT / SOURCE_PROVIDER) == fixture_before,
               f"{len(fixture_before)} file(s) under {FIXTURE_ROOT / SOURCE_PROVIDER}")

        failures = [name for name, state, _ in RESULTS if state == "FAIL"]
        print()
        print(f"{len([r for r in RESULTS if r[1] == 'PASS'])} check(s) passed, "
              f"{len([r for r in RESULTS if r[1] == 'FAIL'])} failed, "
              f"{len([r for r in RESULTS if r[1] == 'SKIP'])} skipped")
        if args.json:
            print(json.dumps({"results": [{"check": n, "state": s, "detail": d} for n, s, d in RESULTS],
                              "source": f"{SOURCE_PROVIDER}:{SOURCE_SESSION}",
                              "target_session": thread_id, "installed": str(installed),
                              "codex": codex, "codex_home": str(home)}, indent=2))
        return 1 if failures else 0
    finally:
        binary.unlink(missing_ok=True)
        reader.unlink(missing_ok=True)
        if args.keep:
            print(f"kept {scratch} and {home}")
        else:
            shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
