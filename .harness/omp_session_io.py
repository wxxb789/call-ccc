"""OMP session-file inspection, project-dir spelling, and offline loader helpers.

Provides pure-Python readings of written OMP JSONL sessions (``parentId`` model-visible walk,
256-byte title slot, assistant ``model``/``provider`` pairs, ``model_change`` bindings) and offline
loader invocations for OMP and Claude Code.
"""

from __future__ import annotations

import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

from native_check_common import (
    CONTINUE_TERMINATOR,
    record,
    session_records,
    session_tree,
)

OMP_HOME_ENV = "PI_CODING_AGENT_DIR"
OMP_SESSION_DIR_ENV = "PI_CODING_AGENT_SESSION_DIR"
CLAUDE_HOME_ENV = "CLAUDE_CONFIG_DIR"

OMP_SESSIONS_SUBDIR = "sessions"
CLAUDE_PROJECTS_SUBDIR = "projects"
TITLE_SLOT_BYTES = 256

# Mirror internal/ccc/omp_verify.go (ompLoadEnvDenied) and claude_verify.go (claudeLoadEnvDenied).
OMP_LOAD_ENV_DENIED = (
    "PI_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_OAUTH_TOKEN", "OPENAI_API_KEY", "OPENROUTER_API_KEY",
    "GOOGLE_API_KEY", "GEMINI_API_KEY", "XAI_API_KEY", "DEEPSEEK_API_KEY", "GROQ_API_KEY",
    "MISTRAL_API_KEY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AZURE_OPENAI_API_KEY",
    "LITELLM_API_KEY", "LITELLM_BASE_URL",
)
CLAUDE_LOAD_ENV_DENIED = (
    "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
    "ANTHROPIC_SMALL_FAST_MODEL", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK",
    "CLAUDE_CODE_USE_VERTEX",
)


def omp_separator_spelling(path: str) -> str:
    return path.replace("/", "-").replace("\\", "-").replace(":", "-")


def omp_within(base: str, path: str) -> str | None:
    """Mirror ``ompWithin`` (internal/ccc/omp_target.go): relative path if inside ``base``, else None."""
    if not base.strip():
        return None
    try:
        relative = os.path.relpath(path, base)
    except ValueError:
        return None
    if relative in ("", "."):
        return ""
    if relative == ".." or relative.startswith(".." + os.sep) or relative.startswith("../"):
        return None
    if os.path.isabs(relative):
        return None
    return relative


def omp_join_spelling(prefix: str, relative: str) -> str:
    spelled = omp_separator_spelling(relative)
    if spelled == "":
        return prefix
    if prefix.endswith("-"):
        return prefix + spelled
    return prefix + "-" + spelled


def omp_project_dir(cwd, home=None, tmp=None) -> str:
    """Mirror ``OMPProjectDir`` (internal/ccc/omp_target.go): ``-tmp…``, ``-…``, or ``--…--``."""
    resolved = os.path.abspath(str(cwd))
    base_tmp = str(tmp) if tmp else tempfile.gettempdir()
    base_home = str(home) if home else str(Path.home())
    relative = omp_within(base_tmp, resolved)
    if relative is not None:
        return omp_join_spelling("-tmp", relative)
    relative = omp_within(base_home, resolved)
    if relative is not None:
        return omp_join_spelling("-", relative)
    return "--" + omp_separator_spelling(resolved.lstrip("/\\")) + "--"


def claude_project_dir(cwd) -> str:
    """Mirror ``ClaudeProjectDir`` (internal/ccc/claude_wire.go)."""
    return re.sub(r"[^A-Za-z0-9]", "-", str(cwd))


def omp_session_tree(home, project_dir: str) -> str:
    return session_tree(home, OMP_SESSIONS_SUBDIR, project_dir)


def omp_model_visible_roles(text: str) -> list[str]:
    """Mirror ``piModelVisibleRoles`` (internal/ccc/pi_rpc.go), skipping OMP's title/session headers."""
    records = [entry for entry in session_records(text) if entry.get("type") not in ("", "session", "title")]
    if not records:
        return []
    index_by_id = {entry.get("id"): index for index, entry in enumerate(records) if entry.get("id")}
    reversed_path: list[dict] = []
    visited: set[int] = set()
    index = len(records) - 1
    while index not in visited:
        visited.add(index)
        entry = records[index]
        reversed_path.append(entry)
        parent = entry.get("parentId")
        if not isinstance(parent, str) or parent not in index_by_id:
            break
        index = index_by_id[parent]
    path = list(reversed(reversed_path))
    boundary = -1
    for position, entry in enumerate(path):
        if entry.get("type") == "compaction":
            boundary = position
    roles: list[str] = []
    if boundary >= 0:
        roles.append("compactionSummary")
    for entry in path[boundary + 1:]:
        if entry.get("type") != "message":
            continue
        message = entry.get("message")
        roles.append(message.get("role", "") if isinstance(message, dict) else "")
    return roles


def assistant_record_pairs(session: Path) -> list[tuple[str, str]]:
    """Every assistant message record's ``(model, provider)`` pair, in file order."""
    pairs: list[tuple[str, str]] = []
    for entry in session_records(session.read_text(encoding="utf-8")):
        if entry.get("type") != "message":
            continue
        message = entry.get("message")
        if not isinstance(message, dict) or message.get("role") != "assistant":
            continue
        pairs.append((str(message.get("model") or "").strip(),
                      str(message.get("provider") or "").strip()))
    return pairs


def assistant_records_without_pair(session: Path) -> tuple[int, int]:
    """Count assistant records and how many lack a non-empty ``model`` or ``provider``."""
    pairs = assistant_record_pairs(session)
    without = sum(1 for model, provider in pairs if not model or not provider)
    return len(pairs), without


def title_slot_line(session: Path) -> tuple[int, bool]:
    """First line byte length (including ``\\n``) and whether it parses as a ``title`` record."""
    raw = session.read_bytes()
    first = raw.split(b"\n", 1)[0]
    try:
        entry = json.loads(first)
    except json.JSONDecodeError:
        return len(first) + 1, False
    return len(first) + 1, isinstance(entry, dict) and entry.get("type") == "title"


def session_binding(text: str) -> tuple[str, str]:
    """Provider/model from ``model_change``, else last assistant pair (mirrors ``ompSessionBinding``)."""
    provider, model = "", ""
    for entry in session_records(text):
        if entry.get("type") == "model_change":
            recorded = str(entry.get("model") or "").strip()
            slash = recorded.find("/")
            if 0 < slash < len(recorded) - 1:
                return recorded[:slash], recorded[slash + 1:]
            continue
        if entry.get("type") != "message":
            continue
        message = entry.get("message")
        if not isinstance(message, dict) or message.get("role") != "assistant":
            continue
        if str(message.get("provider") or "").strip() and str(message.get("model") or "").strip():
            provider = str(message["provider"]).strip()
            model = str(message["model"]).strip()
    return provider, model


def model_change_provider(text: str) -> str:
    """Provider named by the file's ``model_change`` record (no fallback to message pairs)."""
    for entry in session_records(text):
        if entry.get("type") != "model_change":
            continue
        recorded = str(entry.get("model") or "").strip()
        slash = recorded.find("/")
        if 0 < slash < len(recorded) - 1:
            return recorded[:slash]
    return ""


def check_assistant_providers(installed: Path, source_label: str) -> None:
    """Assert every assistant record's provider matches ``model_change`` and is not ``source_label``."""
    provider = model_change_provider(installed.read_text(encoding="utf-8"))
    pairs = assistant_record_pairs(installed)
    providers = sorted({stated for _, stated in pairs})
    record("every assistant record's provider is the target home's own answer",
           bool(pairs) and bool(provider) and all(stated == provider for _, stated in pairs),
           f"{len(pairs)} assistant record(s), provider(s) {providers or '(none)'}; the session "
           f"binding's model_change names {provider or '(no provider)'}")
    record("no assistant record carries the source's harness label as its provider",
           bool(pairs) and all(stated != source_label for _, stated in pairs),
           f"provider(s) {providers or '(none)'}, the source's own label is {source_label!r}")


def omp_rpc_arguments(session_id: str) -> list[str]:
    return ["--mode", "rpc", "--no-tools", "--resume", session_id]


def omp_rpc_environment(home, session_dir) -> dict[str, str]:
    environment = {name: value for name, value in os.environ.items()
                   if name not in OMP_LOAD_ENV_DENIED}
    environment[OMP_HOME_ENV] = str(home)
    environment[OMP_SESSION_DIR_ENV] = str(session_dir)
    return environment


def ask_omp_loader(omp: str, home, session_dir, cwd, session_id: str,
                   timeout: int = 120) -> subprocess.CompletedProcess:
    commands = "\n".join([
        json.dumps({"id": "state", "type": "get_state"}),
        json.dumps({"id": "messages", "type": "get_messages"}),
    ]) + "\n"
    return subprocess.run(
        [omp, *omp_rpc_arguments(session_id)], input=commands, cwd=str(cwd),
        env=omp_rpc_environment(home, session_dir), capture_output=True, text=True, timeout=timeout)


def last_json_line(output: str) -> dict | None:
    for line in reversed((output or "").splitlines()):
        stripped = line.strip()
        if not stripped.startswith("{"):
            continue
        try:
            parsed = json.loads(stripped)
        except json.JSONDecodeError:
            continue
        if isinstance(parsed, dict):
            return parsed
    return None


def ask_claude_loader(claude: str, home, cwd, session_id: str,
                      timeout: int = 90) -> subprocess.CompletedProcess:
    environment = {name: value for name, value in os.environ.items()
                   if name not in CLAUDE_LOAD_ENV_DENIED}
    environment[CLAUDE_HOME_ENV] = str(home)
    return subprocess.run(
        [claude, "--bare", "-p", "--output-format", "json", "--resume", session_id,
         CONTINUE_TERMINATOR, "load check"],
        cwd=str(cwd), env=environment, capture_output=True, text=True, timeout=timeout)
