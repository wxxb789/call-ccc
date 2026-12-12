#!/usr/bin/env python3
"""Native verification for the GitHub Copilot CLI routes (goal 0015).

Two directions, each against the real harness:

``claude-to-copilot``
    Convert a copied Claude Code fixture into an isolated ``COPILOT_HOME`` with ``ccc continue``,
    re-read the installed session through ``ccc inspect``, list it through
    ``copilot sessions list --json``, load it through the harness's own ACP interface
    (``copilot --acp``, ``session/load``, plus an unknown-id control) against a throw-away copy, and
    optionally run one fresh turn through ``copilot --resume <id> -p <prompt>``.

``copilot-to-codex``
    Convert the committed Copilot CLI fixture into an isolated ``CODEX_HOME``, re-read the installed
    rollout through ``ccc inspect``, and open it through Codex's app server (``thread/resume`` plus
    ``thread/read``); ``--codex-resume-prompt`` runs one real Codex turn.

Not a gate step: the native harnesses and the Go toolchain are required.

    python3 .harness/copilot-native-check.py --direction claude-to-copilot --resume-prompt "…"
    python3 .harness/copilot-native-check.py --direction copilot-to-codex
    python3 .harness/copilot-native-check.py --json

Exit codes: 0 every check passed; 1 a check failed; 2 a missing prerequisite.
"""

from __future__ import annotations

import argparse
import json
import os
import queue
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from datetime import datetime, timezone
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from codex_app_server import AppServer, seed_configuration  # noqa: E402
from native_check_common import (  # noqa: E402
    RESULTS,
    TURN_OUTPUT_MARKER,
    bounded,
    bounded_block,
    print_answer,
    record,
    rewrite_source_cwd,
    run,
    sha256,
    tree_digest,
)

REPO_ROOT = Path(__file__).resolve().parent.parent
FIXTURES = REPO_ROOT / "ccc" / "internal" / "ccc" / "testdata" / "fixtures"
CLAUDE_FIXTURE = FIXTURES / "claude" / "-home-user-code-tooling" / \
    "b6d93f07-2f5c-4a11-8e0d-3c7a91d4b2ef.jsonl"
CLAUDE_SESSION_ID = "b6d93f07-2f5c-4a11-8e0d-3c7a91d4b2ef"
COPILOT_FIXTURE = FIXTURES / "copilot" / "session-state" / \
    "0cb916db-26aa-40f2-86b5-1ba81b225fd2"
COPILOT_SESSION_ID = "0cb916db-26aa-40f2-86b5-1ba81b225fd2"
GO_TAGS = "fts5"
BINARY_NAME = "ccc-copilot-native-check" + (".exe" if sys.platform == "win32" else "")
EXPECTED_COPILOT_COUNTS = {"assistant_messages": 6, "tool_calls": 3, "tool_results": 9}
EXPECTED_CODEX_COUNTS = {"assistant_messages": 6, "tool_calls": 3, "tool_results": 3}
# Every host variable that carries a credential, selects a model endpoint, or points at a credential
# file. Names are compared case-insensitively because Windows environment names are.
CREDENTIAL_ENV_DENIED = frozenset({
    "GH_TOKEN", "GITHUB_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_ENTERPRISE_TOKEN",
    "COPILOT_GITHUB_TOKEN", "COPILOT_ALLOW_ALL", "COPILOT_ASSISTED_APPROVAL",
    "COPILOT_PROVIDERS_CONFIG",
    "OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID",
    "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
    "AZURE_OPENAI_API_KEY", "AZURE_OPENAI_ENDPOINT", "AZURE_OPENAI_AD_TOKEN",
    "GOOGLE_API_KEY", "GEMINI_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS",
    "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
})
UNKNOWN_SESSION = "00000000-0000-4000-8000-000000000000"
ACP_UPDATE_LIMIT = 100_000


def scrubbed_environment(environment: dict[str, str] | None = None) -> dict[str, str]:
    """A copy of an environment with every credential-bearing name removed (case-insensitively)."""
    source = os.environ if environment is None else environment
    return {name: value for name, value in source.items()
            if name.upper() not in CREDENTIAL_ENV_DENIED}


# --- pure expectations and comparisons -------------------------------------------------------------


def written_expectations(events: str) -> dict:
    """What one Copilot CLI event log this build wrote says the harness should replay."""
    expectations = {"users": [], "assistants": [], "calls": {}, "completions": {}}
    for line in events.splitlines():
        line = line.strip()
        if not line:
            continue
        record_value = json.loads(line)
        kind = record_value.get("type")
        data = record_value.get("data") or {}
        if kind == "user.message" and data.get("content"):
            expectations["users"].append(data["content"])
        elif kind == "assistant.message":
            if data.get("content"):
                expectations["assistants"].append(data["content"])
            for request in data.get("toolRequests") or []:
                expectations["calls"][request.get("toolCallId", "")] = request.get("name", "")
        elif kind == "tool.execution_complete":
            completion = data.get("result") or {}
            expectations["completions"][data.get("toolCallId", "")] = {
                "success": bool(data.get("success")),
                "content": completion.get("content", ""),
            }
    return expectations


def replayed_items(updates: list[dict]) -> dict:
    """What a ``session/load`` replay answered: its dialogue and its tool outcomes."""
    replayed = {"users": [], "assistants": [], "calls": [], "completions": {},
                "failed_outputs_omitted": 0}
    for update in updates:
        kind = update.get("sessionUpdate")
        if kind in ("user_message_chunk", "agent_message_chunk"):
            content = update.get("content") or {}
            if content.get("type") == "text" and content.get("text"):
                replayed["users" if kind == "user_message_chunk" else "assistants"].append(
                    content["text"])
        elif kind == "tool_call":
            replayed["calls"].append(update.get("toolCallId", ""))
        elif kind == "tool_call_update":
            raw = update.get("rawOutput") or {}
            replayed["completions"][update.get("toolCallId", "")] = {
                "status": update.get("status", ""),
                "content": raw.get("content", ""),
            }
    return replayed


def replay_problems(expected: dict, replayed: dict) -> list[str]:
    """Every way the harness's own replay differs from the log this build wrote."""
    problems: list[str] = []
    for name in ("users", "assistants"):
        if sorted(expected[name]) != sorted(replayed[name]):
            problems.append(f"{name}: wrote {sorted(expected[name])!r}, "
                            f"replayed {sorted(replayed[name])!r}")
    for call_id in expected["calls"]:
        if call_id not in replayed["calls"]:
            problems.append(f"call {call_id}: the replay holds no tool_call")
        completion = expected["completions"].get(call_id)
        if completion is None:
            problems.append(f"call {call_id}: the log holds no completion")
            continue
        answered = replayed["completions"].get(call_id)
        if answered is None:
            problems.append(f"call {call_id}: the replay holds no tool_call_update")
            continue
        want_status = "completed" if completion["success"] else "failed"
        if answered["status"] != want_status:
            problems.append(f"call {call_id}: wrote {want_status!r}, replayed "
                            f"{answered['status']!r}")
        if completion["content"] and answered["content"] != completion["content"]:
            # Copilot CLI 1.0.125 replays a failed completion as its status alone. The log keeps the
            # recorded text; the omission is counted and reported, and any other text is a mismatch.
            if not completion["success"] and not answered["content"]:
                replayed["failed_outputs_omitted"] += 1
            else:
                problems.append(f"call {call_id}: wrote output {completion['content']!r}, replayed "
                                f"{answered['content']!r}")
    return problems


def workspace_cwd(workspace: str) -> str:
    """The working directory one ``workspace.yaml`` this build wrote records."""
    for line in workspace.splitlines():
        if line.startswith("cwd: "):
            value = line[len("cwd: "):].strip()
            return json.loads(value) if value.startswith('"') else value
    return ""


def copilot_invocation(copilot: str, session_id: str, prompt: str) -> list[str]:
    words = [copilot, "--resume", session_id, "-p", prompt, "--output-format", "json",
             "--no-auto-update"]
    return words


# --- the ACP load arm -------------------------------------------------------------------------------


class AcpError(RuntimeError):
    def __init__(self, message: str, code: int | None = None):
        super().__init__(message)
        self.code = code


class AcpSession:
    """One ``copilot --acp`` process, driven over its stdio JSON-RPC framing."""

    def __init__(self, binary: str, home: Path, timeout: float, deny_credentials: bool):
        environment = scrubbed_environment() if deny_credentials else os.environ.copy()
        environment["COPILOT_HOME"] = str(home)
        environment["COPILOT_AUTO_UPDATE"] = "false"
        self.process = subprocess.Popen(
            [binary, "--acp", "--no-auto-update"],
            cwd=str(home),
            env=environment,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
        )
        self.messages: queue.Queue[dict] = queue.Queue()
        self.stderr_lines: list[str] = []
        self.updates: list[dict] = []
        self.updates_dropped = False
        self.assistant = ""
        self.next_id = 0
        self.timeout = timeout
        self.deadline = time.monotonic() + timeout
        threading.Thread(target=self._read_stdout, daemon=True).start()
        threading.Thread(target=self._read_stderr, daemon=True).start()

    def _read_stdout(self) -> None:
        assert self.process.stdout is not None
        for line in self.process.stdout:
            line = line.strip()
            if not line:
                continue
            try:
                self.messages.put(json.loads(line))
            except json.JSONDecodeError:
                continue
        self.messages.put({"__eof__": True})

    def _read_stderr(self) -> None:
        assert self.process.stderr is not None
        for line in self.process.stderr:
            self.stderr_lines.append(line.rstrip())

    def diagnostics(self) -> str:
        return "\n".join(self.stderr_lines[-8:])

    def call(self, method: str, params: dict) -> dict:
        self.next_id += 1
        request_id = self.next_id
        assert self.process.stdin is not None
        self.process.stdin.write(json.dumps({
            "jsonrpc": "2.0", "id": request_id, "method": method, "params": params,
        }) + "\n")
        self.process.stdin.flush()
        while True:
            remaining = self.deadline - time.monotonic()
            if remaining <= 0:
                raise AcpError(f"{method}: no answer within {self.timeout:.0f}s")
            try:
                message = self.messages.get(timeout=remaining)
            except queue.Empty:
                raise AcpError(f"{method}: no answer within {self.timeout:.0f}s")
            if message.get("__eof__"):
                raise AcpError(f"{method}: the harness closed its output early: "
                               + bounded(self.diagnostics(), 240))
            if message.get("method") and message.get("id") is not None:
                self._answer_request(message)
                continue
            if message.get("method") == "session/update":
                update = (message.get("params") or {}).get("update") or {}
                if len(self.updates) < ACP_UPDATE_LIMIT:
                    self.updates.append(update)
                else:
                    self.updates_dropped = True
                content = update.get("content") or {}
                if update.get("sessionUpdate") == "agent_message_chunk" and \
                        content.get("type") == "text":
                    self.assistant += content.get("text") or ""
                continue
            if message.get("id") == request_id:
                if "error" in message:
                    error = message["error"]
                    raise AcpError(f"{method}: ACP error {error.get('code')}: "
                                   f"{error.get('message')}", code=error.get("code"))
                return message.get("result") or {}
            if message.get("id") is None:
                continue

    def _answer_request(self, message: dict) -> None:
        assert self.process.stdin is not None
        if message.get("method") == "session/request_permission":
            answer = {"jsonrpc": "2.0", "id": message.get("id"),
                      "result": {"outcome": {"outcome": "cancelled"}}}
        else:
            answer = {"jsonrpc": "2.0", "id": message.get("id"),
                      "error": {"code": -32601,
                                "message": "the client does not implement " +
                                           str(message.get("method"))}}
        self.process.stdin.write(json.dumps(answer) + "\n")
        self.process.stdin.flush()

    def close(self) -> None:
        if self.process.stdin is not None:
            try:
                self.process.stdin.close()
            except OSError:
                pass
        try:
            self.process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait(timeout=10)


def load_arm(copilot: str, installed: Path, events: str, workspace: Path, timeout: float) -> tuple[bool, str]:
    """Load a throw-away copy through the harness's own ACP loader, with an unknown-id control."""
    scratch = Path(tempfile.mkdtemp(prefix="ccc-copilot-load-"))
    try:
        session_id = installed.parent.name
        copy = scratch / "session-state" / session_id
        copy.mkdir(parents=True)
        shutil.copyfile(installed, copy / "events.jsonl")
        loaded_at = datetime.now(timezone.utc).isoformat(timespec="milliseconds") \
            .replace("+00:00", "Z")
        (copy / "workspace.yaml").write_text(
            f"id: {json.dumps(session_id)}\ncwd: {json.dumps(str(workspace))}\n"
            f"created_at: {loaded_at}\nupdated_at: {loaded_at}\n", encoding="utf-8")
        before = sha256(installed)
        session = AcpSession(copilot, scratch, timeout, deny_credentials=True)
        control_refused = False
        control_words = ""
        try:
            session.call("initialize", {"protocolVersion": 1, "clientCapabilities": {}})
            try:
                session.call("session/load", {"sessionId": UNKNOWN_SESSION, "cwd": str(workspace),
                                              "mcpServers": []})
            except AcpError as error:
                control_refused = error.code == -32002 or "not found" in str(error).lower()
                control_words = str(error)
            session.call("session/load", {"sessionId": session_id, "cwd": str(workspace),
                                          "mcpServers": []})
            updates = list(session.updates)
        finally:
            session.close()
        if session.updates_dropped:
            return False, "the loader replayed more updates than this check keeps"
        if not control_refused:
            return False, "the unknown-id control was not the harness's own not-found refusal"
        if sha256(installed) != before:
            return False, "the load arm altered the converted session's bytes"
        replayed = replayed_items(updates)
        problems = replay_problems(written_expectations(events), replayed)
        if problems:
            return False, "; ".join(problems[:4])
        detail = (f"session/load replayed {len(updates)} update(s); the control was refused with: "
                  f"{bounded(control_words, 200)}")
        if replayed["failed_outputs_omitted"]:
            detail += (f"; the loader replayed {replayed['failed_outputs_omitted']} failed "
                       "completion(s) without their recorded output")
        return True, detail
    finally:
        shutil.rmtree(scratch, ignore_errors=True)


# --- directions -------------------------------------------------------------------------------------


def target_direction(copilot: str, ccc: Path, scratch: Path, resume_prompt: str,
                     timeout: float) -> None:
    workspace = scratch / "workspace"
    workspace.mkdir(parents=True)
    home = scratch / "copilot-home"
    home.mkdir()
    source_root = scratch / "claude"
    source = source_root / "-home-user-code-tooling" / CLAUDE_FIXTURE.name
    source.parent.mkdir(parents=True)
    rewrite_source_cwd(CLAUDE_FIXTURE, source, str(workspace))
    source_digest = sha256(source)
    environment = os.environ.copy()
    environment["CLAUDE_PROJECTS_DIR"] = str(source_root)
    environment["COPILOT_HOME"] = str(home)
    environment["AGENTSVIEW_DATA_DIR"] = str(scratch / "agentsview")
    conversion = run([
        str(ccc), "continue", f"claude:{CLAUDE_SESSION_ID}", "--to", "copilot",
        "--target-home", str(home), "--target-binary", copilot, "--json", "--verify", "none",
    ], env=environment, timeout=600)
    if conversion.returncode != 0:
        print(conversion.stderr, file=sys.stderr)
        record("conversion", False, "ccc continue could not convert the Claude fixture")
        return
    document = json.loads(conversion.stdout)
    session_id = document["target_session"]["session_id"]
    installed = Path(document["installation"]["path"])
    record("conversion", installed.is_file(), f"installed {installed}" if installed.is_file()
           else f"{installed} is not a file")
    record("structure", document["verification"]["structure"]["state"] == "verified",
           document["verification"]["structure"].get("detail", ""))
    workspace_file = installed.parent / "workspace.yaml"
    recorded = workspace_cwd(workspace_file.read_text(encoding="utf-8")) \
        if workspace_file.is_file() else ""
    record("workspace", recorded == str(workspace),
           f"workspace.yaml records {recorded!r}" if recorded else "workspace.yaml is missing")
    listed = run([copilot, "sessions", "list", "--json"], env=environment, timeout=120)
    sessions = json.loads(listed.stdout or "{}").get("sessions", []) if listed.returncode == 0 else []
    record("list", any(item.get("resumeId") == session_id for item in sessions),
           f"copilot sessions list --json {'names' if sessions else 'does not name'} the session")

    inspection_environment = os.environ.copy()
    inspection_environment["AGENTSVIEW_DATA_DIR"] = str(scratch / "agentsview")
    inspection_environment.pop("COPILOT_HOME", None)
    inspection_environment["COPILOT_DIR"] = str(home)
    inspection = run([str(ccc), "inspect", f"copilot:{session_id}", "--json"],
                     env=inspection_environment)
    if inspection.returncode != 0:
        record("read-back", False, inspection.stderr.strip())
    else:
        counts = ((json.loads(inspection.stdout).get("source") or {}).get("counts") or {})
        wrong = {name: counts.get(name) for name, want in EXPECTED_COPILOT_COUNTS.items()
                 if counts.get(name) != want}
        record("read-back", not wrong,
               f"the inherited reader reports {counts.get('assistant_messages')} assistant "
               f"message(s), {counts.get('tool_calls')} call(s) and {counts.get('tool_results')} "
               f"result(s)" if not wrong else f"different counts: {wrong}")

    loaded, load_detail = load_arm(copilot, installed, installed.read_text(encoding="utf-8"),
                                   workspace, timeout)
    record("load", loaded, load_detail)

    if resume_prompt:
        before = installed.stat().st_size
        turn = run(copilot_invocation(copilot, session_id, resume_prompt),
                   cwd=workspace, env=environment, timeout=600)
        result_code = None
        assistant = ""
        if turn.returncode == 0:
            for line in turn.stdout.splitlines():
                try:
                    value = json.loads(line)
                except json.JSONDecodeError:
                    continue
                if value.get("type") == "result":
                    result_code = value.get("exitCode")
                elif value.get("type") == "assistant.message":
                    assistant = (value.get("data") or {}).get("content") or assistant
        grew = installed.stat().st_size > before
        passed = turn.returncode == 0 and result_code == 0 and grew
        if passed and assistant:
            print(TURN_OUTPUT_MARKER)
            for line in bounded_block(assistant, 12, 2000):
                print(f"    {line}")
        record("turn", passed,
               f"the harness resumed the session and completed a turn (result exit code "
               f"{result_code}; the log went from {before} to {installed.stat().st_size} bytes)"
               if passed else bounded(turn.stderr or turn.stdout, 400))
    else:
        record("turn", False, "no --resume-prompt was given, so no fresh turn ran", skipped=True)
    record("source-unchanged", sha256(source) == source_digest,
           "the source copy is byte-identical after every arm")


def source_direction(codex: str, ccc: Path, scratch: Path, resume_prompt: str) -> None:
    workspace = scratch / "workspace"
    workspace.mkdir(parents=True)
    copied = scratch / "copilot"
    source = copied / "session-state" / COPILOT_SESSION_ID
    source.parent.mkdir(parents=True)
    source.mkdir()
    rewrite_source_cwd(COPILOT_FIXTURE / "events.jsonl", source / "events.jsonl", str(workspace))
    shutil.copyfile(COPILOT_FIXTURE / "workspace.yaml", source / "workspace.yaml")
    source_before = tree_digest(copied)
    codex_home = scratch / "codex-home"
    codex_home.mkdir()
    host_config = Path.home() / ".codex" / "config.toml"
    seeded = seed_configuration(host_config.read_text(encoding="utf-8")
                                if host_config.is_file() else "", {})
    (codex_home / "config.toml").write_text(seeded.text, encoding="utf-8")
    environment = os.environ.copy()
    environment["COPILOT_DIR"] = str(copied)
    environment["CODEX_HOME"] = str(codex_home)
    environment["AGENTSVIEW_DATA_DIR"] = str(scratch / "agentsview")
    conversion = run([
        str(ccc), "continue", f"copilot:{COPILOT_SESSION_ID}", "--to", "codex",
        "--target-home", str(codex_home), "--target-binary", codex, "--json", "--verify", "none",
    ], env=environment, timeout=600)
    if conversion.returncode != 0:
        print(conversion.stderr, file=sys.stderr)
        record("conversion", False, "ccc continue could not convert the Copilot CLI fixture")
        return
    document = json.loads(conversion.stdout)
    session_id = document["target_session"]["session_id"]
    installed = Path(document["installation"]["path"])
    record("conversion", installed.is_file(), f"installed {installed}" if installed.is_file()
           else f"{installed} is not a file")
    record("structure", document["verification"]["structure"]["state"] == "verified",
           document["verification"]["structure"].get("detail", ""))

    inspection_environment = os.environ.copy()
    inspection_environment["AGENTSVIEW_DATA_DIR"] = str(scratch / "agentsview")
    inspection_environment["CODEX_SESSIONS_DIR"] = str(codex_home / "sessions")
    inspection = run([str(ccc), "inspect", f"codex:{session_id}", "--json"],
                     env=inspection_environment)
    if inspection.returncode != 0:
        record("read-back", False, inspection.stderr.strip())
    else:
        counts = ((json.loads(inspection.stdout).get("source") or {}).get("counts") or {})
        wrong = {name: counts.get(name) for name, want in EXPECTED_CODEX_COUNTS.items()
                 if counts.get(name) != want}
        record("read-back", not wrong,
               f"the inherited reader reports {counts.get('assistant_messages')} assistant "
               f"message(s), {counts.get('tool_calls')} call(s) and {counts.get('tool_results')} "
               f"result(s)" if not wrong else f"different counts: {wrong}")

    server = AppServer(codex, codex_home)
    try:
        server.handshake()
        loaded = server.call("thread/resume", {"threadId": session_id})
        thread = loaded.get("thread") or loaded
        read = server.call("thread/read", {"threadId": session_id, "includeTurns": True})
        blob = json.dumps(read)
        wanted = [value for value in [
            "Check the retry policy and tell me the attempt limit.",
            "The attempt limit is four.",
            "Which file holds the backoff cap?",
            "The cap is `maxBackoffSeconds = 30` in internal/retry/config.go.",
        ] if value not in blob]
        record("load", thread.get("id") == session_id and not wanted,
               f"thread/resume answered {thread.get('id')!r}; thread/read holds every prompt and "
               f"answer" if not wanted else f"thread/read does not hold {wanted!r}")
    finally:
        server.close()
    if resume_prompt:
        turn = run([codex, "exec", "resume", session_id, resume_prompt,
                    "--skip-git-repo-check", "-c", 'sandbox_mode="read-only"',
                    "-c", 'approval_policy="never"'],
                   cwd=REPO_ROOT, env=environment, timeout=900)
        passed = turn.returncode == 0 and bool(turn.stdout.strip())
        if passed:
            print_answer(turn.stdout)
        else:
            blocker = (turn.stderr or turn.stdout or "").lower()
            if "not logged in" in blocker or "codex login" in blocker:
                record("turn", False, "the host's Codex has no login: " +
                       bounded(turn.stderr or turn.stdout, 240), skipped=True)
                turn = None
        if turn is not None:
            record("turn", passed,
                   "the harness resumed the session and completed a turn" if passed
                   else bounded(turn.stderr or turn.stdout, 400))
    record("source-unchanged", tree_digest(copied) == source_before,
           "the source copy is byte-identical after every arm")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--copilot", help="the Copilot CLI executable to drive (default: copilot)")
    parser.add_argument("--codex", help="the Codex executable (default: codex)")
    parser.add_argument("--direction", choices=("claude-to-copilot", "copilot-to-codex", "both"),
                        default="both", help="which route to verify")
    parser.add_argument("--resume-prompt", default="", help="the fresh Copilot CLI turn to run")
    parser.add_argument("--codex-resume-prompt", default="", help="the fresh Codex turn to run")
    parser.add_argument("--timeout", type=float, default=180.0,
                        help="seconds one load arm may take")
    parser.add_argument("--json", action="store_true", help="write a machine-readable summary")
    args = parser.parse_args()

    if not CLAUDE_FIXTURE.is_file() or not (COPILOT_FIXTURE / "events.jsonl").is_file():
        print("copilot-native-check: missing fixture(s)", file=sys.stderr)
        return 2
    copilot = shutil.which(args.copilot or "copilot") or \
        (args.copilot if args.copilot and Path(args.copilot).is_file() else "")
    codex = shutil.which(args.codex or "codex") or \
        (args.codex if args.codex and Path(args.codex).is_file() else "")
    if args.direction in ("claude-to-copilot", "both") and not copilot:
        print("copilot-native-check: no Copilot CLI executable on PATH; pass --copilot",
              file=sys.stderr)
        return 2
    if args.direction in ("copilot-to-codex", "both") and not codex:
        print("copilot-native-check: no Codex executable on PATH; pass --codex", file=sys.stderr)
        return 2
    if shutil.which("go") is None:
        print("copilot-native-check: no Go toolchain on PATH", file=sys.stderr)
        return 2
    scratch = Path(tempfile.mkdtemp(prefix="ccc-copilot-native-"))
    ccc_binary = scratch / BINARY_NAME
    build = run(["go", "build", "-tags", GO_TAGS, "-o", str(ccc_binary), "./cmd/ccc"],
                cwd=REPO_ROOT / "ccc")
    if build.returncode != 0:
        print(build.stdout, build.stderr, file=sys.stderr)
        shutil.rmtree(scratch, ignore_errors=True)
        return 2
    if copilot:
        version = run([copilot, "--version"])
        if version.returncode != 0:
            print(f"copilot-native-check: {copilot} --version failed: {version.stderr}",
                  file=sys.stderr)
            shutil.rmtree(scratch, ignore_errors=True)
            return 2
        print(f"copilot-native-check: Copilot CLI answers {version.stdout.splitlines()[0]!r}")
    try:
        if args.direction in ("claude-to-copilot", "both"):
            print("== claude-to-copilot")
            target_direction(copilot, ccc_binary, scratch / "target", args.resume_prompt,
                             args.timeout)
        if args.direction in ("copilot-to-codex", "both"):
            print("== copilot-to-codex")
            source_direction(codex, ccc_binary, scratch / "source", args.codex_resume_prompt)
    finally:
        shutil.rmtree(scratch, ignore_errors=True)
        print(f"scratch removed ({scratch})")
    if args.json:
        print(json.dumps({"checks": [{"name": name, "state": state, "detail": detail}
                                     for name, state, detail in RESULTS]}, indent=2))
    failed = [name for name, state, _ in RESULTS if state == "FAIL"]
    print("RESULT:", "PASS" if not failed else "FAIL")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
