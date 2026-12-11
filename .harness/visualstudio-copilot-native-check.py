#!/usr/bin/env python3
"""Native verification for the Visual Studio Copilot trace -> Codex route (goal 0017).

Builds ``ccc`` and the inherited reader's oracle, copies the committed Visual Studio Copilot trace
fixtures into a throw-away trace root, asks the inherited reader what the copy holds, converts the
conversation trace into an isolated ``CODEX_HOME``, reads the installed rollout back through
``ccc inspect`` and the inherited reader, opens it through Codex's own app server (``thread/resume`` +
``thread/read``), optionally runs one real turn, and proves the contrasting case: a trace whose spans
record token usage only yields the ``no-transferable-conversation`` refusal and no target session. The
source trace files' bytes are compared before and after every stage.

Every expectation about the source is the reader's own answer for it. This harness decodes no
OpenTelemetry span of its own: the reader is that format's one owner
(agentsview/internal/parser/visualstudio_copilot.go), so a second reading in Python could only disagree
with the expectation this check compares against.

Not a gate step: requires the Codex binary and the Go toolchain.

    python3 .harness/visualstudio-copilot-native-check.py
    python3 .harness/visualstudio-copilot-native-check.py --resume-prompt "Which file holds the cap?"
    python3 .harness/visualstudio-copilot-native-check.py --model-provider custom \\
        --resume-prompt "Run the retry tests and report the result."
    python3 .harness/visualstudio-copilot-native-check.py --json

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

#: The provider identifier AgentsView registers for Visual Studio's Copilot OpenTelemetry spans. It is
#: deliberately not ``vscode-copilot`` (VS Code's chat sessions) or ``copilot`` (the Copilot CLI).
SOURCE_PROVIDER = "visualstudio-copilot"
SOURCE_SESSION = "7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35"
USAGE_ONLY_SESSION = "2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43"
FIXTURE_ROOT = Path("ccc", "internal", "ccc", "testdata", "fixtures", "visualstudio-copilot")
CONVERSATION_TRACE = "20261209T081500_5f2c8a1e_VSGitHubCopilot_traces.jsonl"
USAGE_TRACE = "20261209T083000_9d4e7b02_VSGitHubCopilot_traces.jsonl"
GO_TAGS = "fts5"
BINARY = Path("bin", "ccc-visualstudio-native-check")
READER_BINARY = Path("bin", "ccc-visualstudio-reader-oracle")
COPY_ROOT = Path("visualstudio-traces")
NO_CONVERSATION_STATE = "no-transferable-conversation"


def fixture_paths(repo: Path) -> tuple[Path, Path]:
    """The committed conversation trace and the committed usage-only trace."""
    root = repo / FIXTURE_ROOT
    return root / CONVERSATION_TRACE, root / USAGE_TRACE


def arguments_match(expected: str, written: str) -> bool:
    """Whether the installed call's arguments hold the reader's own input object.

    Compared as parsed objects, not bytes: the reader and the writer both answer canonical JSON, and
    comparing the values keeps key order and spacing from standing in for a lost or altered argument. A
    call the read answers no input object for is written as an empty object (the Codex writer's own
    rule), so an empty expectation is compared as ``{}``.
    """
    try:
        return json.loads(expected or "{}") == json.loads(written)
    except json.JSONDecodeError:
        return False


def reader_evidence(conversation: dict) -> dict:
    """The expected facts, as the inherited reader answered them for the source conversation.

    ``.harness/visualstudio-copilot-native-check.py`` asks ``internal/ccc/readeroracle`` for the read and
    then derives what the conversion must carry from this answer alone: the prompts, the plain answers,
    every call in the read's order with its whole input object (the writer carries it as the target's
    arguments), the result the read answered for each call, the text it rendered for a call-bearing record
    (which the conversion must not publish as the model's words), and how many records carry calls. A
    second reading of the trace's spans in this language would decide how a call, its execute_tool span
    and its chat step combine, which is exactly the disagreement between this harness and the carried
    parser that a native check must not have.
    """
    source = conversation.get("source") or {}
    prompts, answers, renderings, call_ids, inputs, results = [], [], [], [], [], []
    tool_bearing = 0
    for message in conversation.get("messages") or []:
        if not isinstance(message, dict):
            continue
        content = str(message.get("content") or "")
        calls = [call for call in message.get("tool_calls") or [] if isinstance(call, dict)]
        if message.get("role") == "user" and content:
            prompts.append(content)
            continue
        if calls:
            tool_bearing += 1
            if content:
                renderings.append(content)
            answered = {str(result.get("tool_use_id")): str(result.get("content_raw") or "")
                        for result in message.get("tool_results") or [] if isinstance(result, dict)}
            for call in calls:
                call_id = str(call.get("tool_use_id") or "")
                call_ids.append(call_id)
                inputs.append(str(call.get("input_json") or ""))
                results.append(answered.get(call_id, ""))
            continue
        if message.get("role") == "assistant" and content:
            answers.append(content)
    fidelity = conversation.get("fidelity") or {}
    return {
        "provider": str(source.get("provider") or ""),
        "agent": str(source.get("agent") or ""),
        "project": str(source.get("project") or ""),
        "prompts": prompts,
        "answers": answers,
        "renderings": renderings,
        "call_ids": call_ids,
        "inputs": inputs,
        "results": results,
        "tool_bearing_messages": tool_bearing,
        "records_no_cwd": not str(source.get("cwd") or ""),
        "malformed_lines": int(fidelity.get("malformed_lines") or 0),
    }


def copy_source(conversation: Path, usage: Path, root: Path) -> Path:
    """Plant both committed traces as the provider's own trace root, under a throw-away directory."""
    root.mkdir(parents=True, exist_ok=True)
    target = root / conversation.name
    shutil.copyfile(conversation, target)
    shutil.copyfile(usage, root / usage.name)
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


def installed_evidence(records: list[dict]) -> tuple[str, list[str], list[tuple[str, str]], list[str]]:
    """The directory the file records, its message texts, its (call id, arguments) pairs, and its outputs."""
    meta = (records[0].get("payload") or {}) if records else {}
    cwd = meta.get("cwd") if records and records[0].get("type") == "session_meta" else None
    texts: list[str] = []
    calls: list[tuple[str, str]] = []
    outputs: list[str] = []
    for record_ in records:
        payload = record_.get("payload") or {}
        if record_.get("type") != "response_item":
            continue
        kind = payload.get("type")
        if kind == "message":
            texts.extend(block.get("text", "") for block in payload.get("content") or []
                         if isinstance(block, dict))
        elif kind == "function_call":
            calls.append((str(payload.get("call_id")), str(payload.get("arguments"))))
        elif kind == "function_call_output":
            outputs.append(str(payload.get("output")))
    return str(cwd or ""), texts, calls, outputs


def refusal_is_no_conversation(document: dict, provider: str, session: str) -> bool:
    """Whether ``document`` is the CLI's machine-readable no-transferable-conversation answer."""
    return (document.get("state") == NO_CONVERSATION_STATE
            and document.get("provider") == provider
            and document.get("session_id") == session
            and "no transferable conversation" in str(document.get("detail") or "")
            and "target_session" not in document)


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
    """A child environment with no reach into the host's configuration, archive or trace directory."""
    return {
        "HOME": str(scratch / "home"),
        "USERPROFILE": str(scratch / "home"),
        "AGENTSVIEW_DATA_DIR": str(scratch / "archive"),
        "VISUALSTUDIO_COPILOT_DIR": str(source_root),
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
    conversation_trace, usage_trace = fixture_paths(repo)
    for path in (conversation_trace, usage_trace):
        if not path.is_file():
            print(f"the committed fixture {path} is missing: this harness reads the provider's own trace",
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

    scratch = Path(tempfile.mkdtemp(prefix="ccc-visualstudio-copilot-check-"))
    source_root = scratch / COPY_ROOT
    copied = copy_source(conversation_trace, usage_trace, source_root)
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
    print(f"source:      {conversation_trace.relative_to(repo)} (copied to {copied.relative_to(scratch)})")
    print(f"scratch:     {scratch}")
    print()

    fixture_before = tree_digest(repo / FIXTURE_ROOT)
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
        record("the inherited reader answers the copied trace's conversation",
               answered.returncode == 0
               and evidence["provider"] == SOURCE_PROVIDER
               and evidence["agent"] == "Visual Studio Copilot"
               and bool(evidence["prompts"]) and bool(evidence["call_ids"])
               and bool(evidence["answers"])
               and all(evidence["results"])
               and evidence["malformed_lines"] == 0,
               f"exit {answered.returncode}, {len(evidence['prompts'])} prompt(s), "
               f"{len(evidence['answers'])} answer(s), {len(evidence['call_ids'])} call(s), "
               f"{evidence['tool_bearing_messages']} record(s) with calls"
               + (f": {reader_problems[-400:]}" if reader_problems else ""))
        if not evidence["prompts"] or not evidence["call_ids"] or not evidence["answers"]:
            return 1

        refused_read = run([str(reader), "--provider", SOURCE_PROVIDER, "--session", USAGE_ONLY_SESSION],
                           cwd=repo, env=environment)
        record("the usage-only trace's read answers the no-transferable-conversation refusal",
               refused_read.returncode != 0
               and "no transferable conversation" in (refused_read.stderr or ""),
               f"exit {refused_read.returncode}: {(refused_read.stderr or '').strip()[-300:]}")

        inspected = run([str(binary), "inspect", f"{SOURCE_PROVIDER}:{SOURCE_SESSION}", "--json",
                         "--data-dir", str(scratch / "archive")], cwd=repo, env=environment)
        try:
            inspection = json.loads(inspected.stdout)
        except json.JSONDecodeError:
            inspection = {}
        identity = (inspection.get("source") or {}).get("identity") or {}
        counts = (inspection.get("source") or {}).get("counts") or {}
        record("the source is the trace provider's own conversation, read by its inherited provider",
               inspected.returncode == 0
               and identity.get("provider") == SOURCE_PROVIDER
               and identity.get("agent") == "Visual Studio Copilot"
               and identity.get("session_id") == f"{SOURCE_PROVIDER}:{SOURCE_SESSION}"
               and identity.get("project") == "visualstudio"
               and not identity.get("cwd")
               and counts.get("user_messages") == len(evidence["prompts"])
               and counts.get("tool_calls") == len(evidence["call_ids"])
               and counts.get("tool_results") == len(evidence["results"]),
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
               and carried.get("tool_calls") == len(evidence["call_ids"])
               and carried.get("tool_results") == len(evidence["results"]),
               f"exit {conversion.returncode}, carried={json.dumps(carried)}")
        record("the report prints the command that resumes the installed session",
               bool(thread_id) and reported_invocation(str(target.get("resume_command")),
                                                      codex, thread_id, home),
               f"resume: {target.get('resume_command')}")
        record("the source's own losses are counted, not presented as carried",
               all(losses.get(name, {}).get("count") == count for name, count in [
                   ("session_cwd", 1),
                   ("unresolved_dialogue", evidence["tool_bearing_messages"]),
               ])
               and losses.get("unresolved_dialogue", {}).get("disposition") == "omitted"
               and losses.get("session_cwd", {}).get("disposition") == "carried-with-caveat"
               and losses.get("unprojected_dialogue", {}).get("count") == carried.get("messages")
               and losses.get("unprojected_dialogue", {}).get("disposition") == "carried-with-caveat",
               "; ".join(f"{name}={json.dumps(losses.get(name))}" for name in
                         ("session_cwd", "unresolved_dialogue", "unprojected_dialogue")))
        if not installed.is_file():
            record("the installed rollout is one JSON object per line", False,
                   f"the report names no installed file: {target.get('path')!r}")
            return 1

        records = installed_records(installed)
        cwd, texts, calls, outputs = installed_evidence(records)
        record("the installed rollout is one JSON object per line", True,
               f"{installed.name}: {installed.stat().st_size} bytes, {len(records)} record(s)")
        record("the installed session records a working directory the trace never had",
               evidence["records_no_cwd"] and cwd == str(repo),
               f"the read records no source cwd; the file records {cwd!r}")
        record("the installed file holds the read's prompts, answers, calls and results",
               all(prompt in texts for prompt in evidence["prompts"])
               and all(answer in texts for answer in evidence["answers"])
               and [call_id for call_id, _ in calls] == evidence["call_ids"]
               and all(arguments_match(input_json, arguments)
                       for input_json, (_, arguments) in zip(evidence["inputs"], calls))
               and len(outputs) == len(evidence["results"])
               and all(result in output for result, output in zip(evidence["results"], outputs)),
               f"texts={json.dumps(texts)} calls={json.dumps([list(call) for call in calls])} "
               f"outputs={json.dumps(outputs)}")
        record("the installed file presents no call rendering as the model's words",
               not any(rendering and rendering in texts for rendering in evidence["renderings"]),
               f"renderings={json.dumps(evidence['renderings'])}")

        readback = run([str(binary), "inspect", f"codex:{thread_id}", "--json"],
                       cwd=repo, env={**environment, "CODEX_HOME": str(home)})
        try:
            read_counts = (json.loads(readback.stdout).get("source") or {}).get("counts") or {}
        except json.JSONDecodeError:
            read_counts = {}
        record("the inherited reader reads the installed file back as what was written",
               readback.returncode == 0
               and read_counts.get("user_messages") == carried.get("user_messages")
               and read_counts.get("tool_calls") == carried.get("tool_calls")
               and read_counts.get("tool_results") == carried.get("tool_results"),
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

        empty_home = scratch / "codex-empty-home"
        refused = run([str(binary), "continue", f"{SOURCE_PROVIDER}:{USAGE_ONLY_SESSION}", "--to", "codex",
                       "--target-home", str(empty_home), "--target-binary", codex,
                       "--data-dir", str(scratch / "archive"), "--json"],
                      cwd=repo, env=environment)
        try:
            refusal = json.loads(refused.stdout)
        except json.JSONDecodeError:
            refusal = {}
        record("a usage-only trace yields the machine-readable no-transferable-conversation refusal",
               refused.returncode == 1
               and refusal_is_no_conversation(refusal, SOURCE_PROVIDER, USAGE_ONLY_SESSION)
               and not (empty_home / "sessions").exists(),
               f"exit {refused.returncode}, stdout={json.dumps(refusal)[:400]}, "
               f"stderr={(refused.stderr or '').strip()[-300:]}")

        refused_target = run([str(binary), "continue", f"{SOURCE_PROVIDER}:{SOURCE_SESSION}", "--to",
                              SOURCE_PROVIDER], cwd=repo, env=environment)
        record("this build writes no Visual Studio Copilot session",
               refused_target.returncode == 2 and SOURCE_PROVIDER in refused_target.stderr
               and "codex" in refused_target.stderr,
               f"exit {refused_target.returncode}: {refused_target.stderr.strip().splitlines()[-1] or ''}")

        # The source must be intact after every native stage, and so must the committed fixture.
        record("the provider's trace root did not move",
               tree_digest(source_root) == source_before,
               f"{len(source_before)} file(s) under the copied trace root, unchanged by digest")
        record("the committed fixture did not move",
               tree_digest(repo / FIXTURE_ROOT) == fixture_before,
               f"{len(fixture_before)} file(s) under {FIXTURE_ROOT}")

        failures = [name for name, state, _ in RESULTS if state == "FAIL"]
        print()
        print(f"{len([r for r in RESULTS if r[1] == 'PASS'])} check(s) passed, "
              f"{len([r for r in RESULTS if r[1] == 'FAIL'])} failed, "
              f"{len([r for r in RESULTS if r[1] == 'SKIP'])} skipped")
        if args.json:
            print(json.dumps({"results": [{"check": n, "state": s, "detail": d} for n, s, d in RESULTS],
                              "source": f"{SOURCE_PROVIDER}:{SOURCE_SESSION}",
                              "usage_only_source": f"{SOURCE_PROVIDER}:{USAGE_ONLY_SESSION}",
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
