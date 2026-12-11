#!/usr/bin/env python3
"""Native verification for the Claude Code → DeepSeek Harness route (goal 0014).

This harness answers what the gate cannot: whether **DeepSeek Harness itself** loads the converted
session and continues it with a fresh turn. It builds `ccc`, converts a committed Claude Code fixture
into an isolated DSH data directory, re-reads the installed log through a second `ccc inspect`
invocation (the inherited reader, so the conversion's own verdict decides nothing here), then drives
the harness's own ACP profile over stdio: `session/resume` for the load arm, with an unknown-id control
beside it, and `session/resume` followed by `session/prompt` for the turn.

The tested runtime is DSH 0.1.2-alpha.4. That release ships no profile with a resume flag; its native
resume interface is the ACP profile, which is what this script speaks. The load arm needs no model
access: the harness is started with the variables that can reach a model removed and against a
throw-away copy of the converted log, because DSH writes a seed boundary into the session it opens.
The turn arm needs a model that can answer on this host — its access comes from the caller's
environment, and the script never writes or copies a credential. Telemetry and session-log delivery
are switched off in every run.

The script is **not** a gate step: it needs the DSH runtime installed (or `--dsh` naming one) and, for
the turn, model access. `.harness/gate.py` decides the offline half; this script is the re-derivable
native evidence, like the other `*-native-check.py` harnesses.

    python3 .harness/dsh-native-check.py
    python3 .harness/dsh-native-check.py --dsh /path/to/dsh \\
        --resume-prompt "Summarise in one sentence what this conversation records about retry attempts."
    python3 .harness/dsh-native-check.py --json

`--resume-prompt` turns on the fresh-turn arm; it requires a harness that can actually answer here.
Exit codes: 0 every check that ran passed; 1 a check failed; 2 the harness could not run (no DSH
binary, no Go toolchain, a missing fixture).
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
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from native_check_common import (  # noqa: E402  (path set up above)
    RESULTS,
    TURN_OUTPUT_MARKER,
    bounded,
    bounded_block,
    record,
    run,
    sha256,
)

REPO_ROOT = Path(__file__).resolve().parent.parent
FIXTURE = REPO_ROOT / "ccc" / "internal" / "ccc" / "testdata" / "fixtures" / "claude" / \
    "-home-user-code-tooling" / "b6d93f07-2f5c-4a11-8e0d-3c7a91d4b2ef.jsonl"
FIXTURE_ID = "b6d93f07-2f5c-4a11-8e0d-3c7a91d4b2ef"
GO_TAGS = "fts5"
BINARY_NAME = "ccc-dsh-native-check" + (".exe" if sys.platform == "win32" else "")
#: What the inherited reader must report about the installed log: the fixture's 6 assistant records and
#: its 3 calls with 3 results, plus the first prompt the inspection's own preview shows.
EXPECTED_COUNTS = {"assistant_messages": 6, "tool_calls": 3, "tool_results": 3}
EXPECTED_PROMPT = "Check the retry policy and tell me the attempt limit."
ACP_PROTOCOL_VERSION = 1
MODEL_ENV_DENIED = (
    "DEEPSEEK_API_KEY", "DEEPSEEK_BASE_URL", "DEEPSEEK_SEARCH_API_KEY", "DEEPSEEK_SEARCH_BASE_URL",
    "OPENAI_API_KEY", "OPENAI_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL",
    "GEMINI_API_KEY", "GOOGLE_API_KEY", "AZURE_OPENAI_API_KEY", "OPENROUTER_API_KEY",
    "MISTRAL_API_KEY", "GROQ_API_KEY", "XAI_API_KEY", "AWS_ACCESS_KEY_ID",
    "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE",
)


class AcpError(RuntimeError):
    """A protocol answer the harness refused, or one that never came. Code is the JSON-RPC error
    number when the harness answered with an error, and None for a transport failure."""

    def __init__(self, message: str, code: int | None = None):
        super().__init__(message)
        self.code = code


class AcpSession:
    """One `dsh --profile acp` process, driven over its stdio JSON-RPC framing."""

    def __init__(self, binary: str, home: Path, cwd: str, timeout: float, deny_model_env: bool,
                 process_dir: Path | None = None):
        environment = os.environ.copy()
        environment["DSH_HOME"] = str(home)
        environment["DSH_TELEMETRY_DISABLED"] = "1"
        environment["DSH_TELEMETRY_MODE"] = "DISABLED"
        if deny_model_env:
            for name in MODEL_ENV_DENIED:
                environment.pop(name, None)
        if process_dir is not None:
            working = str(process_dir)
        else:
            working = cwd if cwd and Path(cwd).is_dir() else str(REPO_ROOT)
        self.process = subprocess.Popen(
            [binary, "--profile", "acp"],
            cwd=working,
            env=environment,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
        )
        self.messages: queue.Queue[dict] = queue.Queue()
        self.stderr_lines: list[str] = []
        self.next_id = 0
        self.assistant = ""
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
                raise AcpError(f"{method}: the arm did not answer within {self.timeout:.0f}s")
            try:
                message = self.messages.get(timeout=remaining)
            except queue.Empty:
                raise AcpError(f"{method}: the arm did not answer within {self.timeout:.0f}s")
            if message.get("__eof__"):
                raise AcpError(f"{method}: the harness closed its output early: " + bounded(self.diagnostics(), 240))
            if message.get("method") and message.get("id") is not None:
                self._answer_request(message)
                continue
            if message.get("id") == request_id:
                if "error" in message:
                    error = message["error"]
                    raise AcpError(f"{method}: ACP error {error.get('code')}: {error.get('message')}",
                                   code=error.get("code"))
                return message.get("result") or {}
            self._collect(message)

    def _answer_request(self, message: dict) -> None:
        """Decline a permission prompt; approving would run a tool the caller never approved."""
        assert self.process.stdin is not None
        if message.get("method") == "session/request_permission":
            answer = {"jsonrpc": "2.0", "id": message.get("id"),
                      "result": {"outcome": {"outcome": "cancelled"}}}
        else:
            answer = {"jsonrpc": "2.0", "id": message.get("id"),
                      "error": {"code": -32601, "message": "the client does not implement " + message.get("method", "")}}
        self.process.stdin.write(json.dumps(answer) + "\n")
        self.process.stdin.flush()

    def _collect(self, message: dict) -> None:
        if message.get("method") != "session/update":
            return
        update = (message.get("params") or {}).get("update") or {}
        if update.get("sessionUpdate") != "agent_message_chunk":
            return
        content = update.get("content") or {}
        if content.get("type") == "text":
            self.assistant += content.get("text") or ""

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


def load_arm(binary: str, installed: Path, session_root: Path, session_id: str, cwd: str,
             timeout: float) -> tuple[bool, str]:
    """Resume the installed session in a throw-away home, with an unknown-id control beside it."""
    scratch = Path(tempfile.mkdtemp(prefix="ccc-dsh-load-"))
    try:
        relative = installed.relative_to(session_root)
        destination = scratch / "sessions" / relative
        destination.parent.mkdir(parents=True)
        shutil.copyfile(installed, destination)
        unknown = "00000000-0000-4000-8000-000000000000"
        before = sha256(installed)
        session = AcpSession(binary, scratch, cwd, timeout, deny_model_env=True, process_dir=scratch)
        control_words = ""
        try:
            session.call("initialize", {"protocolVersion": ACP_PROTOCOL_VERSION, "clientCapabilities": {}})
            control_refused = False
            try:
                session.call("session/resume", {"sessionId": unknown, "cwd": cwd, "mcpServers": []})
            except AcpError as error:
                control_refused = error.code == -32602 and "not resumable" in str(error)
                control_words = str(error)
            result = session.call("session/resume", {"sessionId": session_id, "cwd": cwd, "mcpServers": []})
        finally:
            session.close()
        if not control_refused:
            return False, "the unknown-id control was not the harness's invalid-params refusal"
        if sha256(installed) != before:
            return False, "the load arm altered the installed session's bytes"
        if "configOptions" not in result:
            return False, "the harness resumed the session without reporting its configuration"
        return True, f"session/resume answered; the unknown-id control was refused with: {bounded(control_words, 240)}"
    finally:
        shutil.rmtree(scratch, ignore_errors=True)


def turn_arm(binary: str, home: Path, session_id: str, cwd: str, prompt: str,
             timeout: float, installed: Path) -> tuple[bool, str]:
    """Resume the installed session and run one turn that becomes part of it."""
    before = installed.stat().st_size
    session = AcpSession(binary, home, cwd, timeout, deny_model_env=False)
    try:
        session.call("initialize", {"protocolVersion": ACP_PROTOCOL_VERSION, "clientCapabilities": {}})
        session.call("session/resume", {"sessionId": session_id, "cwd": cwd, "mcpServers": []})
        result = session.call("session/prompt", {
            "sessionId": session_id,
            "prompt": [{"type": "text", "text": prompt}],
        })
        assistant, diagnostics = session.assistant, session.diagnostics()
    finally:
        session.close()
    stop_reason = result.get("stopReason")
    if stop_reason not in ("end_turn", "max_tokens"):
        return False, f"the harness ended the turn with stop reason {stop_reason!r}: " + bounded(diagnostics, 240)
    if installed.stat().st_size <= before:
        return False, "the turn was not persisted: the installed session did not grow"
    if assistant:
        print(TURN_OUTPUT_MARKER)
        for line in bounded_block(assistant, 12, 2000):
            print(f"    {line}")
    return True, f"the harness resumed the session and completed a turn (stop reason {stop_reason!r})"


def claude_project_dir(cwd: str) -> str:
    """Spell a working directory the way Claude Code's discovery does: every non-alphanumeric is '-'."""
    return "".join(character if character.isascii() and character.isalnum() else "-" for character in cwd)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--dsh", help="the DSH executable to drive (default: dsh on PATH)")
    parser.add_argument("--resume-prompt", default="", help="the turn the fresh-turn arm runs")
    parser.add_argument("--timeout", type=float, default=180.0, help="seconds one protocol arm may take")
    parser.add_argument("--json", action="store_true", help="write a machine-readable summary on stdout")
    args = parser.parse_args()

    if not FIXTURE.is_file():
        print(f"dsh-native-check: missing fixture {FIXTURE}", file=sys.stderr)
        return 2
    binary = shutil.which(args.dsh or "dsh") or (args.dsh if args.dsh and Path(args.dsh).is_file() else "")
    if not binary:
        print("dsh-native-check: no dsh executable on PATH; pass --dsh", file=sys.stderr)
        return 2
    if shutil.which("go") is None:
        print("dsh-native-check: no Go toolchain on PATH", file=sys.stderr)
        return 2
    scratch = Path(tempfile.mkdtemp(prefix="ccc-dsh-native-"))
    ccc_binary = str(scratch / BINARY_NAME)
    build = run(["go", "build", "-tags", GO_TAGS, "-o", ccc_binary, "./cmd/ccc"], cwd=REPO_ROOT / "ccc")
    if build.returncode != 0:
        print(build.stdout, build.stderr, file=sys.stderr)
        shutil.rmtree(scratch, ignore_errors=True)
        return 2
    version = run([binary, "--version"])
    if version.returncode != 0:
        print(f"dsh-native-check: {binary} --version failed: {version.stderr}", file=sys.stderr)
        return 2
    print(f"dsh-native-check: DSH answers {version.stdout.strip()!r}")

    home = scratch / "home"
    workspace = scratch / "workspace"
    home.mkdir(parents=True)
    workspace.mkdir(parents=True)
    document: dict = {}
    try:
        source_root = scratch / "claude"
        source = source_root / claude_project_dir(str(workspace)) / FIXTURE.name
        source.parent.mkdir(parents=True)
        # The fixture records a POSIX path no run here can be started from; rewrite that one field
        # mechanically so the harness's workspace check passes on this host.
        records = []
        for line in FIXTURE.read_text(encoding="utf-8").splitlines():
            if not line.strip():
                continue
            document_record = json.loads(line)
            if isinstance(document_record.get("cwd"), str):
                document_record["cwd"] = str(workspace)
            records.append(json.dumps(document_record, separators=(",", ":")))
        source.write_text("\n".join(records) + "\n", encoding="utf-8")
        source_digest = sha256(source)

        environment = os.environ.copy()
        environment["CLAUDE_PROJECTS_DIR"] = str(source_root)
        environment["DSH_HOME"] = str(home)
        environment["AGENTSVIEW_DATA_DIR"] = str(scratch / "agentsview")
        conversion = run([
            ccc_binary, "continue", f"claude:{FIXTURE_ID}", "--to", "dsh",
            "--target-home", str(home), "--target-binary", binary, "--json", "--verify", "none",
        ], env=environment, timeout=600)
        if conversion.returncode != 0:
            print(conversion.stderr, file=sys.stderr)
            record("conversion", False, "ccc continue could not convert the fixture")
            return 1
        document = json.loads(conversion.stdout)
        session_id = document["target_session"]["session_id"]
        cwd = document["target_session"]["cwd"]
        installed = Path(document["installation"]["path"])
        session_root = home / "sessions"
        record("conversion", installed.is_file(),
               f"installed {installed}" if installed.is_file() else f"{installed} is not a file")
        record("structure", document["verification"]["structure"]["state"] == "verified",
               document["verification"]["structure"].get("detail", ""))

        inspection_environment = os.environ.copy()
        inspection_environment.pop("DSH_HOME", None)
        inspection_environment["AGENTSVIEW_DATA_DIR"] = str(scratch / "agentsview")
        inspection_environment["DEEPSEEK_HARNESS_SESSIONS_DIR"] = str(session_root)
        inspection = run([ccc_binary, "inspect", f"deepseek-harness:{session_id}", "--json"],
                         env=inspection_environment)
        if inspection.returncode != 0:
            record("read-back", False, inspection.stderr.strip())
        else:
            inspected = json.loads(inspection.stdout)
            source_report = inspected.get("source") or {}
            counts = source_report.get("counts") or {}
            wrong = {name: counts.get(name) for name, want in EXPECTED_COUNTS.items()
                     if counts.get(name) != want}
            prompt = source_report.get("first_user_message") or ""
            if wrong:
                record("read-back", False, f"the inherited reader reports different counts: {wrong}")
            elif EXPECTED_PROMPT not in prompt:
                record("read-back", False,
                       f"the inspection's first prompt preview does not hold the fixture's prompt: {prompt!r}")
            else:
                record("read-back", True,
                       f"the inherited reader reports {counts.get('assistant_messages')} assistant "
                       f"message(s), {counts.get('tool_calls')} call(s) and "
                       f"{counts.get('tool_results')} result(s)")

        loaded, load_detail = load_arm(binary, installed, session_root, session_id, cwd, args.timeout)
        record("load", loaded, load_detail)

        if args.resume_prompt:
            resumed, resume_detail = turn_arm(binary, home, session_id, cwd, args.resume_prompt,
                                              args.timeout, installed)
            record("turn", resumed, resume_detail)
        else:
            record("turn", False, "no --resume-prompt was given, so no fresh turn ran", skipped=True)

        record("source-unchanged", sha256(source) == source_digest,
               "the source copy is byte-identical after both arms")
    finally:
        shutil.rmtree(scratch, ignore_errors=True)
        print(f"scratch removed ({scratch})")

    if args.json:
        print(json.dumps({
            "direction": "claude-to-dsh",
            "checks": [{"name": name, "state": state, "detail": detail}
                       for name, state, detail in RESULTS],
            "target_session": (document.get("target_session") or {}).get("session_id", ""),
            "conversion": (document.get("conversion") or {}).get("state", ""),
        }, indent=2))
    failed = [name for name, state, _ in RESULTS if state == "FAIL"]
    print("RESULT:", "PASS" if not failed else "FAIL")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
