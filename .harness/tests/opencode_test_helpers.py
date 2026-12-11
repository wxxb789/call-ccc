"""Shared fixtures and helpers for OpenCode native-check tests."""

from __future__ import annotations

import copy
import importlib
import json
import shlex
from pathlib import Path, PureWindowsPath

from native_test_helpers import (
    TURN_OUTPUT_MARKER,
    load_harness_module,
    mock_completed as completed,
    recorded_results,
)

SCRIPTS = Path(__file__).resolve().parents[1]


def load_native_check():
    return load_harness_module("shipped_opencode_native_check", "opencode-native-check.py")


NATIVE_CHECK = load_native_check()
NATIVE_COMMON = importlib.import_module("native_check_common")

SESSION = "ses_installed000000000000000"
UNKNOWN = "ses_unknown_control_0000000000"
ANSWER = "TURN-ANSWER-OK"
OPENCODE = "/usr/local/bin/opencode"
PATH_FLAVOURS = (Path, PureWindowsPath)


def recorded():
    return recorded_results(NATIVE_CHECK)


def document(messages: int, session_id: str = SESSION, answer: str | None = None) -> dict:
    """One exported session document with `messages` messages: as much of the harness's answer as the
    checks read. When `answer` is given, the messages beyond the third one are the turn's own records --
    a user message carrying the prompt and an assistant message carrying the harness's answer -- which is
    the shape a real turn appends."""
    stored = [{"id": f"msg_{index}", "type": "user", "text": f"turn {index}"} for index in range(min(messages, 3))]
    for index in range(3, messages, 2):
        stored.append({"id": f"msg_{index}", "type": "user", "text": "a turn"})
        if index + 1 < messages:
            stored.append({"id": f"msg_{index + 1}", "type": "assistant", "agent": "build",
                           "model": {"id": "m", "providerID": "p"},
                           "content": [{"type": "text", "text": answer or ""}]})
    return {"info": {"id": session_id}, "messages": stored[:messages]}


#: The harness path the report's own invocations name, as the cases hand it to the conversion: one
#: absolute word, so the program word of a report's vector and the harness this check probed are the same
#: word (the shipped check reads them with ``Path``, so a case can drive either flavour).
OPENCODE = "/usr/local/bin/opencode"

#: The path flavours a case drives the check with: this host's own, and Windows' answer on any host. The
#: printed line is read the way a POSIX shell reads it, and a Windows-spelled path holds a backslash, which
#: an unquoted word hands to the shell as an escape -- so the line is only readable because
#: ``internal/ccc/continue.go``'s ``shellQuote`` quotes it, and a case that spelled the line by hand for
#: one host alone held only on that host (the shape the ``windows-latest`` job failed on).
PATH_FLAVOURS = (Path, PureWindowsPath)

#: One report target as the shipped checks read it: the two argument vectors the route prints (the plain
#: form with the empty prompt, the exec form with the placeholder), and the environment the printed line
#: sets -- this run's own data root and the store's own database pinned beside it. A case overrides one
#: member to drive the rule it is about.
def turn_target(flavour=Path, session_id: str = SESSION, *, host: str = OPENCODE,
                data_root: str = "/data", store: str = "/data/opencode/opencode.db") -> dict:
    environment = {NATIVE_CHECK.OPENCODE_DATA_ROOT_ENV: str(flavour(data_root)),
                   NATIVE_CHECK.OPENCODE_DB_ENV: str(flavour(store))}
    return {
        "session_id": session_id,
        "resume_arguments": [host, "run", "--standalone", "--session", session_id, "--", ""],
        "exec_resume_arguments": [host, "run", "--standalone", "--session", session_id, "--",
                                  NATIVE_CHECK.PROMPT_PLACEHOLDER],
        "resume_environment": environment,
    }


def vector_check(arguments_field: str, prompt_name: str) -> str:
    """The record name the shipped check's own vector reading produces for one form, so a case asserts on
    the record rather than on a copy of its wording."""
    return (f"the report's {arguments_field} names the harness this run probed, this session and "
            f"{prompt_name}")


#: The Codex argument vector the source direction's reports print: the harness this run probed, the
#: resume subcommand, and the session a caller resumes.
CODEX_RESUME_ARGUMENTS = ["codex", "resume", "01a1f342-0000-7000-8000-000000000001"]


def codex_invocation(home, arguments: list[str]) -> str:
    """One printed **Codex** line as ``internal/ccc/continue.go``'s renderer spells it: the
    ``CODEX_HOME`` assignment -- its value quoted where a POSIX shell would act on it, which ``shellQuote``
    does for exactly those words -- then the argument vector, each word quoted the same way. (Codex takes
    its data directory from that variable alone, so the route prints no ``cd``; ``invocation`` below is the
    OpenCode target's own form, which pins the store beside the root.)

    A case builds the line it hands a reading with this, so the line is one the shipped renderer really
    prints: a hand-spelling holds only where ``str(Path(...))`` has no backslash in it, and a Windows path
    -- the spelling the ``windows-latest`` job has -- is quoted, so a case that spelled the line bare
    failed there against a report no renderer produced."""
    return " ".join([f"{NATIVE_CHECK.CODEX_HOME_ENV}={shlex.quote(str(home))}",
                     *(shlex.quote(word) for word in arguments)])


def invocation(workspace, environment: dict[str, str], arguments: list[str],
               whole_quoted: str | None = None) -> str:
    """One printed invocation as ``internal/ccc/continue.go``'s renderer spells it.

    ``renderInvocation`` starts with ``cd <shellQuote(workingDir)> &&``, then ``renderResumeCommand``
    spells each assignment as its bare ``NAME=`` beside a quoted value -- the names sorted -- and every
    argument quoted where a POSIX shell would act on it, which is what ``shlex.quote`` does. The cases
    build the report's own ``resume_command`` with this, so the line they hand the check is one the shipped
    renderer really prints rather than a hand-spelling that happens to read back on this host.

    ``whole_quoted`` names one variable whose *whole* assignment is spelled as a single quoted word
    (``'NAME=value'``) instead: a spelling the renderer never emits, whose words are the invocation's while
    a shell reads that word as the program to run. It is the negative arm the cases drive, not a spelling
    any route writes."""
    pieces = [shlex.quote(NATIVE_COMMON.CD_WORD), shlex.quote(str(workspace)),
              NATIVE_COMMON.OPERATOR_WORD]
    pieces += ["'" + f"{name}={value}" + "'" if name == whole_quoted
               else f"{name}={shlex.quote(value)}" for name, value in sorted(environment.items())]
    pieces += [shlex.quote(word) for word in arguments]
    return " ".join(pieces)



def rollout_records_of(document: dict) -> list[dict]:
    """A Codex rollout's records for one OpenCode document, in the shapes the comparison reads: what a
    conversion writes (``opencode_written_evidence``). Used by the driven cases above, which need a target
    file without a conversion.

    Every membership is the comparison's own rule, read through the same functions (``opencode_user_text``
    and ``opencode_trimmed``, ``opencode_reader_text``, ``opencode_tool_state_text``): a user record's
    rendered text and a tool result contribute a record only where the text survives the reader's own
    ``strings.TrimSpace``, and a whitespace-only assistant rendering is not written (the writer's
    ``whitespace_only_dialogue``), because the target's own reader would read a blank message as no message.

    A record that carries a tool call contributes its ``function_call`` and, where the recorded text is one
    the writers write, its ``function_call_output`` -- and *no* assistant message, whatever text parts the
    document gives it: the read establishes no dialogue for a record carrying calls, so no writer writes
    its text (measured on the writer; see the comparison's own case)."""
    records = [{"type": "session_meta", "payload": {"id": "x"}}]
    for message in document.get("messages") or []:
        if message.get("type") == "user":
            text = NATIVE_CHECK.opencode_user_text(message)
            if NATIVE_CHECK.opencode_trimmed(text):
                records.append({"type": "response_item", "payload": {
                    "type": "message", "role": "user", "content": [{"text": text}]}})
        elif message.get("type") == "assistant":
            carries_call = False
            for part in message.get("content") or []:
                if part.get("type") == "tool":
                    carries_call = True
                    records.append({"type": "response_item", "payload": {
                        "type": "function_call", "name": part.get("name"),
                        "arguments": NATIVE_CHECK.opencode_tool_call_input(part),
                        "call_id": part.get("id")}})
                    text = NATIVE_CHECK.opencode_tool_state_text(part)
                    if NATIVE_CHECK.opencode_trimmed(text):
                        records.append({"type": "response_item", "payload": {
                            "type": "function_call_output", "call_id": part.get("id"),
                            "output": text}})
            rendering = NATIVE_CHECK.opencode_reader_text(message)
            if NATIVE_CHECK.opencode_trimmed(rendering) and not carries_call:
                records.append({"type": "response_item", "payload": {
                    "type": "message", "role": "assistant", "content": [{"text": rendering}]}})
    return records


def conversion_report_of(document: dict, rollout: Path, codex_home: Path, codex: str) -> dict:
    """The report a `ccc continue … --json` run writes for one OpenCode source, as the driven case's stub:
    the states and the vectors the flow reads, with the target path pointing at the case's own file. The
    vectors name this run's own harness and home, because the flow reads them against exactly that, and the
    two printed lines are rendered the way the route's own renderer spells them (``codex_invocation``):
    the case's own home is a real directory, whose spelling a POSIX shell would act on wherever it holds a
    backslash (Windows), so a hand-spelled line would hand the flow's own reading a command line the route
    never prints."""
    session_id = document["info"]["id"]
    home = str(codex_home)
    resume_arguments = [codex, "resume", "01a1f342-0000-7000-8000-000000000001"]
    exec_resume_arguments = [codex, "exec", "resume", "01a1f342-0000-7000-8000-000000000001",
                             NATIVE_CHECK.PROMPT_PLACEHOLDER]
    return {
        "ref": {"Provider": "opencode", "ID": session_id},
        "target": "codex",
        "source": {"identity": {"provider": "opencode", "agent": "OpenCode", "session_id":
                                f"opencode:{session_id}", "source_path": f"<store>#{session_id}"},
                   "counts": {"messages": 4, "tool_calls": 1, "tool_results": 1},
                   "boundary": {"state": "not-taken",
                                "detail": f"the source read resolved member {session_id} inside the "
                                          f"container <store>/opencode.db, and no file holds this member's "
                                          f"own bytes to compare"}},
        "conversion": {"state": "converted", "format": "codex-rollout-jsonl", "read_from": "source",
                       "carried": {"messages": 4, "tool_calls": 1, "tool_results": 1},
                       "losses": [{"category": "unprojected_dialogue", "disposition":
                                   "carried-with-caveat", "count": 4, "detail": "…"}]},
        "installation": {"state": "installed", "path": str(rollout), "mechanism": "hard-link",
                         "source_check_state": "not-verified", "detail": "no file holds this member"},
        "target_session": {"provider": "codex", "session_id": "01a1f342-0000-7000-8000-000000000001",
                           "path": str(rollout), "cwd": str(rollout.parent),
                           "resume_arguments": resume_arguments,
                           "exec_resume_arguments": exec_resume_arguments,
                           "resume_environment": {NATIVE_CHECK.CODEX_HOME_ENV: home},
                           "resume_command": codex_invocation(codex_home, resume_arguments),
                           "exec_resume_command": codex_invocation(codex_home, exec_resume_arguments)},
        "verification": {"structure": {"state": "verified", "detail": "read back"},
                         "load": {"state": "verified", "detail": "the harness's loader answered"}},
    }
