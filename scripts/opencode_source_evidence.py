"""OpenCode source-direction (``opencode-to-codex``) evidence & comparison model.

Mirrors the carried AgentsView OpenCode v2 reader rules (Go ``strings.TrimSpace``, Go deterministic
JSON escaping for file/image result blocks, base64 attachment rendering, ``shell``/``bash`` exit
error branches, ``unresolved_dialogue`` omission on tool-bearing assistant records) so the native
check compares an installed Codex rollout against the fixture document's own bytes rather than
against the conversion report.
"""

from __future__ import annotations

import base64
import json
import re
from pathlib import Path

from native_check_common import bounded

# Message kinds the inherited reader turns into conversation records that this comparison does not model.
OPENCODE_UNMODELLED_MESSAGE_KINDS = ("shell",)

# gjson Int() string fallbacks for recorded exit codes.
DECIMAL_INTEGER_TEXT = re.compile(r"[+-]?[0-9]+")
DECIMAL_FLOAT_TEXT = re.compile(r"[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?")

# Go unicode.IsSpace Latin-1 subset (excludes \x1c-\x1f which Python str.isspace includes).
LATIN1_SPACE = "\t\n\v\f\r \x85\xa0"
IMAGE_URI_PREFIX = "data:image/"
CALL_RESULT_UNOWNED = "no call"

# Go json.Marshal(..., json.Deterministic(true)) escapes: short escapes + C0 \u00xx, no HTML/DEL escapes.
GO_JSON_SHORT_ESCAPES = {'"': '\\"', "\\": "\\\\", "\b": "\\b", "\t": "\\t", "\n": "\\n",
                         "\f": "\\f", "\r": "\\r"}


def fixture_document(path: Path) -> dict:
    """Parse one committed OpenCode export document and require a non-empty ``info.id``."""
    try:
        document = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise SystemExit(f"{path} is not a readable OpenCode document: {exc}") from exc
    if not isinstance(document, dict) or not str((document.get("info") or {}).get("id") or ""):
        raise SystemExit(f"{path} carries no info.id, so it names no session")
    return document


def canonical_json_value(value: object) -> str:
    """Canonical JSON spelling; strings containing valid JSON are parsed first so whitespace doesn't matter."""
    if isinstance(value, str):
        try:
            value = json.loads(value)
        except json.JSONDecodeError:
            return value
    try:
        return json.dumps(value, sort_keys=True, separators=(",", ":"))
    except (TypeError, ValueError):
        return str(value)


def opencode_tool_call_input(part: dict) -> str:
    state = part.get("state") if isinstance(part.get("state"), dict) else {}
    if str(state.get("status") or "") in ("pending", "streaming"):
        raw: object = ""
    else:
        raw = state.get("input")
    return "{}" if raw in (None, "") else canonical_json_value(raw)


def opencode_exit_is_nonzero(value: object) -> bool:
    if isinstance(value, bool):
        return value
    if isinstance(value, (int, float)):
        return int(value) != 0
    if isinstance(value, str):
        if DECIMAL_INTEGER_TEXT.fullmatch(value):
            return int(value) != 0
        if DECIMAL_FLOAT_TEXT.fullmatch(value):
            return float(value) != 0
    return False


def opencode_result_errored(part: dict, state: dict) -> bool:
    if str(state.get("status") or "") == "error":
        return True
    if str(part.get("name") or "") not in ("shell", "bash"):
        return False
    return any(opencode_exit_is_nonzero(member.get("exit"))
               for member in (state.get("metadata"), state.get("structured"))
               if isinstance(member, dict))


def go_json_string(value: str) -> str:
    out = ['"']
    for character in value:
        escape = GO_JSON_SHORT_ESCAPES.get(character)
        if escape is not None:
            out.append(escape)
        elif character < " ":
            out.append(f"\\u{ord(character):04x}")
        else:
            out.append(character)
    out.append('"')
    return "".join(out)


def opencode_go_json(blocks: list[dict[str, str]]) -> str:
    """Deterministic compact JSON matching Go ``json.Marshal(blocks, json.Deterministic(true))``."""
    encoded = []
    for block in blocks:
        members = ",".join(f"{go_json_string(name)}:{go_json_string(block[name])}"
                           for name in sorted(block))
        encoded.append("{" + members + "}")
    return "[" + ",".join(encoded) + "]"


def opencode_result_block_json(part: dict, state: dict) -> str:
    """Block-encoded result text for a tool part whose content contains a ``file`` block."""
    blocks: list[dict[str, str]] = []

    def append_text(text: str) -> None:
        blocks.append({"type": "text", "text": text})

    for block in state.get("content") or []:
        if not isinstance(block, dict):
            continue
        kind = block.get("type")
        if kind == "text":
            text = block.get("text")
            append_text(text if isinstance(text, str) else "")
        elif kind == "file":
            uri = block.get("uri") if isinstance(block.get("uri"), str) else ""
            mime = block.get("mime") if isinstance(block.get("mime"), str) else ""
            name = block.get("name") if isinstance(block.get("name"), str) else ""
            entry = {"type": "file", "uri": uri, "mime": mime}
            if name:
                entry["name"] = name
            if uri[:len(IMAGE_URI_PREFIX)].lower() == IMAGE_URI_PREFIX:
                entry["type"] = "input_image"
                entry["image_url"] = uri
                del entry["uri"]
            blocks.append(entry)
    structured = state.get("structured")
    if (str(part.get("name") or "") == "read" and isinstance(structured, dict)
            and structured.get("encoding") == "utf8"
            and isinstance(structured.get("content"), str) and structured["content"]):
        append_text(structured["content"])
    if opencode_result_errored(part, state):
        error = state.get("error")
        message = error.get("message") if isinstance(error, dict) else None
        if isinstance(message, str) and message:
            append_text(message)
    return opencode_go_json(blocks)


def opencode_tool_state_text(part: dict) -> str:
    """Terminal result text mirroring ``internal/parser``'s ``openCodeV2ToolCall``."""
    state = part.get("state") if isinstance(part.get("state"), dict) else {}
    content = [block for block in state.get("content") or [] if isinstance(block, dict)]
    if any(block.get("type") == "file" for block in content):
        return opencode_result_block_json(part, state)
    texts = [block["text"] for block in content
             if block.get("type") == "text" and isinstance(block.get("text"), str)]
    structured = state.get("structured")
    if (str(part.get("name") or "") == "read" and isinstance(structured, dict)
            and structured.get("encoding") == "utf8"
            and isinstance(structured.get("content"), str) and structured["content"]):
        texts.append(structured["content"])
    if opencode_result_errored(part, state):
        error = state.get("error")
        message = error.get("message") if isinstance(error, dict) else None
        if isinstance(message, str) and message:
            texts.append(message)
    return "\n".join(texts)


def opencode_is_space(character: str) -> bool:
    return character in LATIN1_SPACE if ord(character) <= 0xFF else character.isspace()


def opencode_trimmed(text: str) -> str:
    """Trim ends with Go ``strings.TrimSpace`` semantics (excludes ``\\x1c``-``\\x1f``)."""
    start, end = 0, len(text)
    while start < end and opencode_is_space(text[start]):
        start += 1
    while end > start and opencode_is_space(text[end - 1]):
        end -= 1
    return text[start:end]


def opencode_base64_text(value: object) -> str | None:
    if not isinstance(value, str) or not value:
        return None
    try:
        decoded = base64.b64decode(value.replace("\r", "").replace("\n", ""), validate=True)
    except ValueError:
        return None
    if not decoded:
        return None
    try:
        return decoded.decode("utf-8")
    except UnicodeDecodeError:
        return None


def opencode_user_text(message: dict) -> str:
    """User message text + attachment lines mirroring ``loadOpenCodeV2Messages``."""
    text = message.get("text") if isinstance(message.get("text"), str) else ""
    for file in message.get("files") or []:
        if not isinstance(file, dict):
            continue
        name = file.get("name") if isinstance(file.get("name"), str) else ""
        mime = file.get("mime") if isinstance(file.get("mime"), str) else ""
        if not name:
            name = mime
        attachment = "[Attachment: " + name + "]"
        if mime.startswith("text/"):
            decoded = opencode_base64_text(file.get("data"))
            if decoded is not None:
                attachment += "\n" + decoded
        if text:
            text += "\n"
        text += attachment
    return text


def opencode_reader_text(message: dict) -> str:
    """Assistant message content rendering (including ``[Thinking]`` blocks) mirroring the reader."""
    texts: list[str] = []
    for part in message.get("content") or []:
        if not isinstance(part, dict):
            continue
        if part.get("type") == "text" and isinstance(part.get("text"), str) and part["text"]:
            texts.append(part["text"])
        elif part.get("type") == "reasoning" and isinstance(part.get("text"), str) and part["text"]:
            texts.append(f"[Thinking]\n{part['text']}\n[/Thinking]")
    return "\n".join(texts)


def opencode_document_evidence(document: dict) -> dict[str, list[str]]:
    """Full document evidence used for document-vs-document planting comparison."""
    return _opencode_evidence(document, as_a_conversion_writes=False)


def opencode_written_evidence(document: dict) -> dict[str, list[str]]:
    """Evidence a conversion writes (omits text of tool-bearing assistant records: ``unresolved_dialogue``)."""
    return _opencode_evidence(document, as_a_conversion_writes=True)


def _opencode_evidence(document: dict, *, as_a_conversion_writes: bool) -> dict[str, list[str]]:
    evidence: dict[str, list[str]] = {"user_texts": [], "call_names": [], "call_inputs": [],
                                      "call_results": [], "call_result_owners": [],
                                      "assistant_texts": []}
    for message in document.get("messages") or []:
        if not isinstance(message, dict):
            continue
        kind = message.get("type")
        if kind in OPENCODE_UNMODELLED_MESSAGE_KINDS:
            raise SystemExit(
                f"the document records a {kind!r} message, a kind this comparison does not model: the "
                f"inherited reader answers its command as a user record and its call and recorded output "
                f"as tool evidence, and no member here holds them -- refused rather than compared as a "
                f"subset, before anything is planted")
        if kind == "user":
            text = opencode_user_text(message)
            if opencode_trimmed(text):
                evidence["user_texts"].append(text)
            continue
        if kind != "assistant":
            continue
        parts = message.get("content") or []
        carries_call = any(isinstance(part, dict) and part.get("type") == "tool" for part in parts)
        if not (as_a_conversion_writes and carries_call):
            rendering = opencode_reader_text(message)
            if opencode_trimmed(rendering):
                evidence["assistant_texts"].append(rendering)
        for part in parts:
            if not isinstance(part, dict) or part.get("type") != "tool":
                continue
            state = part.get("state") if isinstance(part.get("state"), dict) else {}
            evidence["call_names"].append(str(part.get("name") or ""))
            evidence["call_inputs"].append(opencode_tool_call_input(part))
            if str(state.get("status") or "") in ("completed", "error"):
                text = opencode_tool_state_text(part)
                if opencode_trimmed(text):
                    evidence["call_results"].append(text)
                    evidence["call_result_owners"].append(str(len(evidence["call_names"]) - 1))
    return evidence


def rollout_evidence(records: list[dict]) -> dict[str, list[str]]:
    """Extract comparable evidence (including call-to-output owner indices) from a Codex rollout."""
    evidence: dict[str, list[str]] = {"user_texts": [], "call_names": [], "call_inputs": [],
                                      "call_results": [], "call_result_owners": [],
                                      "assistant_texts": []}
    unmatched: dict[str, list[int]] = {}
    for record in records:
        payload = record.get("payload")
        if not isinstance(payload, dict):
            continue
        kind = payload.get("type")
        if kind == "message":
            text = "\n".join(block.get("text") or "" for block in payload.get("content") or []
                             if isinstance(block, dict))
            if payload.get("role") == "user":
                evidence["user_texts"].append(text)
            else:
                evidence["assistant_texts"].append(text)
        elif kind == "function_call":
            evidence["call_names"].append(str(payload.get("name") or ""))
            evidence["call_inputs"].append(canonical_json_value(payload.get("arguments")))
            unmatched.setdefault(str(payload.get("call_id") or ""), []).append(
                len(evidence["call_names"]) - 1)
        elif kind == "function_call_output":
            queue = unmatched.get(str(payload.get("call_id") or ""))
            evidence["call_results"].append(str(payload.get("output") or ""))
            evidence["call_result_owners"].append(str(queue.pop(0) if queue else CALL_RESULT_UNOWNED))
    return evidence


def evidence_differences(expected: dict[str, list[str]], got: dict[str, list[str]]) -> list[str]:
    differences: list[str] = []
    for key, label in (("user_texts", "user text"), ("call_names", "tool name"),
                       ("call_inputs", "recorded tool input"), ("call_results", "recorded tool result"),
                       ("call_result_owners", "recorded tool result owner"),
                       ("assistant_texts", "assistant text")):
        if expected[key] != got[key]:
            differences.append(f"the {label}(s) are {bounded(json.dumps(got[key]), 160)}, the source "
                               f"recorded {bounded(json.dumps(expected[key]), 160)}")
    return differences
