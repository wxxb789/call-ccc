"""Target-direction (``claude-to-opencode``) document inspection, tool evidence, and selection checks.

Pure readers over Claude source transcripts and OpenCode ``session export`` documents, plus the
selected-arm native assertions (goal 0020) and OpenCode/Codex CLI vector validation.
"""

from __future__ import annotations

import argparse
import copy
import json
import os
import tempfile
from pathlib import Path

from native_check_common import (
    PROMPT_PLACEHOLDER,
    SHELL_SYNTAX_CHARACTERS,
    bounded,
    json_strings as _json_strings,
    record,
    reported_invocation as _shared_reported_invocation,
    session_records,
    shell_words,
    unquoted_text,
)

OPENCODE_DATA_ROOT_ENV = "XDG_DATA_HOME"
OPENCODE_DB_ENV = "OPENCODE_DB"
CODEX_HOME_ENV = "CODEX_HOME"
OPENCODE_DATA_DIR = "opencode"
OPENCODE_STORE = "opencode.db"

UNRELATED_SESSION = "ses_nativecheckunrelated0"
UNRELATED_MESSAGE = "msg_unrelated_0000000000000"
UNRELATED_DIRECTORY = Path(tempfile.gettempdir())


def opencode_environment(data_root: Path) -> dict[str, str]:
    """Complete environment for one OpenCode setup command: sets ``XDG_DATA_HOME``, drops ``OPENCODE_DB``."""
    environment = dict(os.environ)
    environment[OPENCODE_DATA_ROOT_ENV] = str(data_root)
    environment.pop(OPENCODE_DB_ENV, None)
    return environment


def opencode_data_root_of(target: Path) -> Path:
    """Mirror ``openCodeDataRoot`` (internal/ccc/opencode_install.go)."""
    return target.parent if target.name == OPENCODE_DATA_DIR else target


def conversion_target_home(target_home: Path | None, data_root: Path) -> Path:
    """Avoid normalizing a caller's ``--target-home`` twice when handing it to ``ccc continue``."""
    return target_home if target_home is not None else data_root


def opencode_arguments(verb: list[str]) -> list[str]:
    """Place ``--standalone`` immediately after the subcommand (before any ``--`` terminator)."""
    return [verb[0], "--standalone", *verb[1:]]


def unrelated_document() -> dict:
    """Minimal fabricated OpenCode export document accepted by ``opencode session import``."""
    return {
        "info": {
            "id": UNRELATED_SESSION,
            "projectID": "",
            "cost": 0,
            "tokens": {"input": 0, "output": 0, "reasoning": 0, "cache": {"read": 0, "write": 0}},
            "time": {"created": 1760000000000, "updated": 1760000000000},
            "location": {"directory": str(UNRELATED_DIRECTORY)},
        },
        "messages": [{
            "id": UNRELATED_MESSAGE,
            "type": "user",
            "time": {"created": 1760000000000},
            "text": "a session this run must not touch",
            "files": [],
        }],
    }


def harness_line_names(answer: str, marker: str, session_id: str) -> bool:
    """Whether any line in ``answer`` is strictly ``<marker> <session_id>``."""
    for line in (answer or "").splitlines():
        rest = line.strip()
        if rest.startswith(marker) and rest[len(marker):].strip() == session_id:
            return True
    return False


def without_importer_metadata(document: dict) -> dict:
    """Strip ``info.projectID`` and ``info.time.updated``, the only two fields OpenCode's importer rewrites."""
    normalized = copy.deepcopy(document)
    info = normalized.get("info")
    if isinstance(info, dict):
        info.pop("projectID", None)
        recorded_time = info.get("time")
        if isinstance(recorded_time, dict):
            recorded_time.pop("updated", None)
    return normalized


def unrelated_is_this_checks(document: dict | None) -> bool:
    if not isinstance(document, dict):
        return False
    return without_importer_metadata(document) == without_importer_metadata(unrelated_document())


def document_texts(document: dict, kind: str) -> list[str]:
    texts: list[str] = []
    for message in document.get("messages") or []:
        if message.get("type") != kind:
            continue
        if isinstance(message.get("text"), str):
            texts.append(message["text"])
        for part in message.get("content") or []:
            if isinstance(part, dict) and part.get("type") == "text" and isinstance(part.get("text"), str):
                texts.append(part["text"])
    return texts


def tool_result_text(content: object) -> str:
    if isinstance(content, str):
        return content
    if not isinstance(content, list):
        return ""
    parts: list[str] = []
    for block in content:
        if not isinstance(block, dict):
            continue
        if isinstance(block.get("text"), str) and block["text"]:
            parts.append(block["text"])
        elif isinstance(block.get("result"), str) and block["result"]:
            parts.append(block["result"])
    return "".join(parts)


def source_tool_evidence(source: Path) -> dict[str, dict]:
    """Extract carryable ``tool_use``/``tool_result`` evidence directly from a Claude JSONL transcript."""
    evidence: dict[str, dict] = {}
    for line in source.read_text(encoding="utf-8").splitlines():
        stripped = line.strip()
        if not stripped:
            continue
        try:
            record_ = json.loads(stripped)
        except json.JSONDecodeError:
            continue
        if not isinstance(record_, dict):
            continue
        message = record_.get("message")
        if not isinstance(message, dict):
            continue
        content = message.get("content")
        if not isinstance(content, list):
            continue
        for block in content:
            if not isinstance(block, dict):
                continue
            if block.get("type") == "tool_use":
                evidence[str(block.get("id", ""))] = {
                    "name": str(block.get("name", "")),
                    "status": "completed",
                    "input": block.get("input"),
                    "result": None,
                }
            elif block.get("type") == "tool_result":
                entry = evidence.get(str(block.get("tool_use_id", "")))
                if entry is None:
                    continue
                entry["result"] = tool_result_text(block.get("content"))
                entry["status"] = "error" if block.get("is_error") is True else "completed"
    return {call_id: entry for call_id, entry in evidence.items()
            if entry["result"] is not None and entry["result"].strip() != ""}


def document_tool_evidence(document: dict) -> list[dict]:
    evidence: list[dict] = []
    for message in document.get("messages") or []:
        for part in message.get("content") or []:
            if not isinstance(part, dict) or part.get("type") != "tool":
                continue
            state = part.get("state") or {}
            text = ""
            content = state.get("content")
            if isinstance(content, list):
                text = "".join(block.get("text", "") for block in content
                               if isinstance(block, dict) and isinstance(block.get("text"), str))
            error = state.get("error")
            if isinstance(error, dict) and isinstance(error.get("message"), str):
                text = error["message"]
            evidence.append({
                "id": str(part.get("id", "")),
                "name": str(part.get("name", "")),
                "status": str(state.get("status", "")),
                "input": state.get("input"),
                "result": text,
            })
    return evidence


def tool_evidence_differences(expected: dict[str, dict], exported: list[dict]) -> list[str]:
    differences: list[str] = []
    seen: dict[str, dict] = {}
    for part in exported:
        if part["id"] in seen:
            differences.append(f"the store's document holds {part['id']} more than once")
            continue
        seen[part["id"]] = part
    for call_id, want in expected.items():
        part = seen.pop(call_id, None)
        if part is None:
            differences.append(f"the store's document holds no part for the source's call {call_id}")
            continue
        if part["name"] != want["name"]:
            differences.append(f"{call_id}'s name is {part['name']!r}, the source recorded "
                               f"{want['name']!r}")
        if part["status"] != want["status"]:
            differences.append(f"{call_id}'s status is {part['status']!r}, the source's result is "
                               f"{want['status']!r}")
        if part["input"] != want["input"]:
            differences.append(f"{call_id}'s input is {bounded(json.dumps(part['input']), 120)}, the "
                               f"source recorded {bounded(json.dumps(want['input']), 120)}")
        if part["result"] != want["result"]:
            differences.append(f"{call_id}'s result text is {bounded(part['result'], 120)!r}, the source "
                               f"recorded {bounded(want['result'], 120)!r}")
    for call_id in sorted(seen):
        differences.append(f"the store's document holds a part for {call_id}, which the source fixture "
                           f"records no carryable result for")
    return differences


def recorded_tool_evidence(evidence: list[dict]) -> str:
    return "; ".join(
        f"{part['id']} {part['name']} [{part['status']}] input {bounded(json.dumps(part['input']), 80)} "
        f"result {bounded(part['result'], 60)!r}" for part in evidence)


def selected_tool_evidence_differences(expected: dict[str, dict], exported: list[dict]) -> list[str]:
    carried = {part["id"] for part in exported if part["id"] in expected}
    return tool_evidence_differences({call_id: expected[call_id] for call_id in carried}, exported)


def exported_assistant_messages(document: dict) -> list[dict]:
    return [message for message in (document.get("messages") or [])
            if message.get("type") == "assistant"]


def document_compactions(document: dict) -> list[dict]:
    return [message for message in (document.get("messages") or [])
            if message.get("type") == "compaction"]


def document_message_strings(document: dict) -> list[str]:
    """History strings only (excludes message/part metadata like ids, roles, agent, model, timestamps)."""
    strings: list[str] = []
    for message in document.get("messages") or []:
        if not isinstance(message, dict):
            continue
        for key in ("text", "summary"):
            value = message.get(key)
            if isinstance(value, str):
                strings.append(value)
        content = message.get("content")
        if not isinstance(content, list):
            continue
        for part in content:
            if not isinstance(part, dict):
                continue
            if isinstance(part.get("text"), str):
                strings.append(part["text"])
            if part.get("type") != "tool":
                continue
            for key in ("id", "name"):
                value = part.get(key)
                if isinstance(value, str):
                    strings.append(value)
            state = part.get("state")
            if not isinstance(state, dict):
                continue
            strings.extend(_json_strings(state.get("input")))
            for block in state.get("content") or []:
                if isinstance(block, dict) and isinstance(block.get("text"), str):
                    strings.append(block["text"])
            error = state.get("error")
            if isinstance(error, dict) and isinstance(error.get("message"), str):
                strings.append(error["message"])
    return strings


def source_record_content_strings(source_text: str) -> list[str]:
    strings: list[str] = []
    for entry in session_records(source_text):
        message = entry.get("message") if isinstance(entry, dict) else None
        if isinstance(message, dict):
            strings.extend(_json_strings(message.get("content")))
    return strings


def check_selected_native_view(args: argparse.Namespace, exported: dict, source: Path,
                               carried: dict) -> None:
    strings = document_message_strings(exported)
    for marker in args.marker:
        record(f"the harness's own exported records hold the selected history: {marker!r}",
               any(marker in value for value in strings),
               f"{len(strings)} string(s) in the harness's own answer")
    for marker in args.excluded_marker:
        found = any(marker in value for value in strings)
        record(f"the harness's own exported records omit the excluded history: {marker!r}",
               not found,
               "absent from the harness's own answer" if not found else "found in the harness's own answer")

    assistants = exported_assistant_messages(exported)
    missing = [message.get("id") for message in assistants
               if not (message.get("time") or {}).get("completed")]
    want_assistants = int(carried.get("assistant_messages", 0))
    record("every exported assistant record carries the importer's own time.completed",
           len(assistants) == want_assistants and not missing,
           f"{len(assistants)} assistant record(s), {len(missing)} without time.completed; "
           f"the conversion carried {want_assistants}"
           + (f": {missing[:4]}" if missing else ""))

    expected = source_tool_evidence(source)
    evidence = document_tool_evidence(exported)
    differences = selected_tool_evidence_differences(expected, evidence)
    want_evidence = int(carried.get("tool_calls", 0))
    record("the exported selected history holds the source's tool evidence for the carried parts",
           len(evidence) == want_evidence and not differences,
           f"{len(evidence)} part(s); the conversion carried {want_evidence}"
           + (": " + bounded("; ".join(differences), 300) if differences
              else (": " + recorded_tool_evidence(evidence) if evidence else "")))


def check_excluded_in_source(markers: list[str], source_text: str) -> None:
    source_strings = source_record_content_strings(source_text)
    for marker in markers:
        record(f"the excluded marker is in the source the selection leaves behind: {marker!r}",
               any(marker in value for value in source_strings),
               f"{len(source_strings)} string(s) in the source copy")


def check_exported_records_unchanged(exported: dict, again: dict | None, detail: str) -> None:
    record("the installed session's own records are unchanged by the check (session export records, "
           "not the database file's bytes)",
           again is not None and again == exported, detail)


def record_model_binding(target: dict, turn_requested: bool) -> None:
    model = str(target.get("model") or "")
    provider = str(target.get("model_provider") or "")
    detail = str(target.get("model_provider_detail") or "")
    binding = bool(model) and bool(provider)
    record("the report names the harness's own version", bool(target.get("cli_version")),
           f"cli_version {target.get('cli_version')} ({target.get('cli_version_source')})")
    record("the report names the model a turn would run under, or says why the harness resolved none",
           binding or (not turn_requested and bool(detail)),
           f"model {provider or '(none recorded)'}/{model or '(none recorded)'} "
           f"({target.get('model_provider_source') or 'no source named'})"
           + (f"; the harness's own answer: {detail}" if detail else "")
           + ("" if binding or not turn_requested
              else " — a real turn was requested, so the home must resolve a model to run it under"))


def _read_turn_vector(target: dict, opencode: str, arguments_field: str,
                      prompt_word: str) -> tuple[list[str], str]:
    session_id = str(target.get("session_id") or "")
    words = [str(word) for word in (target.get(arguments_field) or [])]
    if not words:
        return [], f"the report printed no {arguments_field}"
    if Path(words[0]) != Path(opencode):
        return [], f"its program word is {words[0]!r}, not the harness this run probed ({opencode})"
    if words[1:2] != ["run"]:
        return [], f"its subcommand is {words[1:2]!r}, not the turn subcommand `run`"
    rest = words[2:]
    if rest[:1] != ["--standalone"]:
        return [], ("`--standalone` does not stand immediately after the subcommand: without it the turn "
                    "answers from the managed service, and a flag past the `--` terminator is read as part "
                    "of the prompt (measured)")
    if "--" not in rest:
        return [], "it carries no `--` terminator between its options and the prompt"
    terminator = rest.index("--")
    options = rest[:terminator]
    if "--session" not in options:
        return [], "it names no `--session`: the turn would create a session instead of resuming one"
    session_at = options.index("--session")
    named = options[session_at + 1] if session_at + 1 < len(options) else None
    if named != session_id:
        return [], f"its `--session` names {named!r}, not this conversion's own session {session_id!r}"
    prompt = rest[terminator + 1:]
    if prompt != [prompt_word]:
        return [], (f"its prompt side is {prompt!r}, not the single {prompt_word!r} word this check "
                    "expects behind the terminator")
    return words, ""


def reported_turn(target: dict, opencode: str) -> tuple[list[str], str]:
    return _read_turn_vector(target, opencode, "exec_resume_arguments", PROMPT_PLACEHOLDER)


def turn_environment(target: dict, data_root: Path, store: Path) -> tuple[dict[str, str], str]:
    reported = target.get("resume_environment") or {}
    if not isinstance(reported, dict):
        return {}, f"the report's resume_environment is {reported!r}, not an object of names"
    reported = {str(name): str(value) for name, value in reported.items()}
    expected = {OPENCODE_DATA_ROOT_ENV: str(data_root), OPENCODE_DB_ENV: str(store)}
    if reported != expected:
        return {}, f"the report names the environment {reported!r}, not this run's own {expected!r}"
    environment = dict(os.environ)
    environment.update(expected)
    return environment, ""


def _check_invocation(target: dict, opencode: str, workspace: Path, data_root: Path,
                      store: Path) -> None:
    pinned = {OPENCODE_DB_ENV: str(store)}
    expected_environment = {OPENCODE_DATA_ROOT_ENV: str(data_root), **pinned}
    record("the report names the environment the printed invocation sets",
           (target.get("resume_environment") or {}) == expected_environment,
           f"{target.get('resume_environment')!r}, want {expected_environment!r}")
    forms = (("resume_command", "resume_arguments", "", "the empty prompt"),
             ("exec_resume_command", "exec_resume_arguments", PROMPT_PLACEHOLDER,
              f"the {PROMPT_PLACEHOLDER!r} placeholder"))
    for field, arguments_field, prompt_word, prompt_name in forms:
        command = target.get(field, "")
        arguments = target.get(arguments_field) or []
        ok = (bool(command) and bool(arguments)
              and _shared_reported_invocation(command, workspace, data_root, OPENCODE_DATA_ROOT_ENV,
                                              arguments, also=pinned))
        record(f"the printed {field} reads as a POSIX shell line naming the session", ok,
               bounded(command, 220))
        vector, problem = _read_turn_vector(target, opencode, arguments_field, prompt_word)
        record(f"the report's {arguments_field} names the harness this run probed, this session and "
               f"{prompt_name}",
               bool(vector) and not problem,
               problem or bounded(" ".join(vector), 220))


def reads_as_a_codex_invocation(line: str, home: Path, arguments: list[str]) -> bool:
    text = unquoted_text(line)
    if text is None or not text.startswith(f"{CODEX_HOME_ENV}="):
        return False
    if set(text).intersection(SHELL_SYNTAX_CHARACTERS):
        return False
    return shell_words(line) == [f"{CODEX_HOME_ENV}={home}", *arguments]


def read_codex_resume_vector(target: dict, codex: str) -> tuple[list[str], str]:
    session_id = str(target.get("session_id") or "")
    words = [str(word) for word in (target.get("resume_arguments") or [])]
    if not words:
        return [], "the report printed no resume_arguments"
    if Path(words[0]) != Path(codex):
        return [], f"its program word is {words[0]!r}, not the harness this run probed ({codex})"
    if words[1:2] != ["resume"]:
        return [], f"its subcommand is {words[1:2]!r}, not the resume subcommand `resume`"
    if not session_id or words[2:] != [session_id]:
        return [], (f"it names {words[2:]!r} rather than this conversion's own session {session_id!r} "
                    f"and nothing else")
    return words, ""


def read_codex_turn_vector(target: dict, codex: str) -> tuple[list[str], str]:
    session_id = str(target.get("session_id") or "")
    words = [str(word) for word in (target.get("exec_resume_arguments") or [])]
    if not words:
        return [], "the report printed no exec_resume_arguments"
    if Path(words[0]) != Path(codex):
        return [], f"its program word is {words[0]!r}, not the harness this run probed ({codex})"
    if words[1:3] != ["exec", "resume"]:
        return [], f"its subcommand is {words[1:3]!r}, not the turn subcommand `exec resume`"
    if not session_id or words[3:4] != [session_id]:
        return [], (f"it names {words[3:4]!r} rather than this conversion's own session "
                    f"{session_id!r}")
    if len(words) != 5 or words[4] != PROMPT_PLACEHOLDER:
        return [], (f"it does not end with the single {PROMPT_PLACEHOLDER!r} placeholder: "
                    f"{bounded(json.dumps(words), 200)}")
    return words[1:4], ""


def record_codex_invocation(target: dict, codex: str, home: Path) -> None:
    session_id = str(target.get("session_id") or "")
    resume_arguments = [str(word) for word in (target.get("resume_arguments") or [])]
    exec_arguments = [str(word) for word in (target.get("exec_resume_arguments") or [])]
    environment = target.get("resume_environment") or {}
    resume_vector, resume_problem = read_codex_resume_vector(target, codex)
    exec_vector, exec_problem = read_codex_turn_vector(target, codex)
    problem = resume_problem or exec_problem
    detail = f"{target.get('resume_command')} | {target.get('exec_resume_command')}"
    record("the printed resume lines name this run's own home and session",
           bool(session_id) and bool(resume_vector) and bool(exec_vector) and not problem
           and environment.get(CODEX_HOME_ENV) == str(home)
           and reads_as_a_codex_invocation(str(target.get("resume_command") or ""), home, resume_arguments)
           and reads_as_a_codex_invocation(str(target.get("exec_resume_command") or ""), home, exec_arguments),
           bounded(f"{problem}: {detail}" if problem else detail, 300))
