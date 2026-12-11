#!/usr/bin/env python3
"""Driver, direction, credential-isolation, and selected-arm tests for Pi native check."""

from __future__ import annotations

import argparse
import contextlib
import io
import json
import os
import shlex
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path, PureWindowsPath
from unittest import mock

from pi_test_helpers import (
    EXEC_RESUME_ARGUMENTS,
    EXEC_RESUME_CHECK,
    MISSING_TARGET_CHECK,
    NATIVE_CHECK,
    OTHER_SESSION,
    PATH_FLAVOURS,
    PI,
    PI_HOME_ENV,
    RENDERINGS,
    RESUME_ARGUMENTS,
    RESUME_CHECK,
    SCRIPTS,
    SESSION,
    TURN_OUTPUT_MARKER,
    invocation,
    invocation_states,
    load_native_check,
)


class NativeCheckDriver(unittest.TestCase):
    """One run of the shipped ``main`` against stubs, shared by the cases below.

    The native half cannot run offline -- it needs the target harness installed and, for a turn, model
    access -- so a case drives ``main`` with the seams that half stands on replaced: the subprocess
    runner and ``shutil.which`` for the tools. The stub for ``ccc continue`` answers a conversion
    document whose target session this case can choose to have installed or not, which is what lets a run
    be driven to its route checks and verdict without a target harness. This class holds no ``test_``
    method of its own -- it is the driver -- so it adds no case to the suite.
    """

    def drive(self, direction: str = "claude-to-pi", *, claude_on_path: bool = False,
              write_installed: bool = True, pi_provider: str | None = "probe",
              load_state: str = "verified", claude: str | None = None,
              pi: str | None = None, pi_on_path: bool = True, give_home: bool = True,
              host_models: dict | None = None,
              pi_loader_answer: tuple[str, str] | None = None
              ) -> tuple[int, dict[str, tuple[str, str]], str, dict]:
        """One run of the shipped ``main`` against stubs; answers its exit code, its recorded checks, its
        printed output and the facts the stub captured (the conversion's ``--to`` target, the
        ``--target-binary`` it was given, whether the target home held a seeded ``models.json`` while the
        stub ran, among them).

        ``pi_provider`` is what ``$CCC_PI_NATIVE_PROVIDER`` holds for the run (``None`` sets it empty, so
        the run takes the "no provider configured" path); ``load_state`` is what the stub's conversion
        report says its load verification answered; ``claude`` names the binary for the pi-to-claude
        direction, which the ``--claude`` flag carries; ``pi`` is what the ``--pi`` flag names (the
        default is left off the command line, which is the shipped default ``pi``), and ``pi_on_path``
        says whether the executable lookup answers it -- ``False`` is the host without the harness.
        ``give_home`` says whether the run is handed ``--target-home`` (``False`` leaves it the scratch
        home it makes itself); ``host_models`` is what the host agent directory's ``models.json`` holds,
        which is what the scratch home's seeding copies. ``pi_loader_answer`` is what the Pi loader seam
        answers when a case drives a Pi-target run far enough to reach it -- the default is to refuse,
        because a case that does not name it is not a case about the loader.
        """
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-native-check-case-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        repo = scratch / "repo"
        fixture_root = repo / NATIVE_CHECK.FIXTURE_ROOT
        claude_fixture = (fixture_root / "claude" / "-fake-project"
                          / f"{NATIVE_CHECK.SOURCE_SESSION}.jsonl")
        claude_fixture.parent.mkdir(parents=True)
        claude_fixture.write_text(json.dumps({"type": "user", "cwd": "/home/user/code/example-api",
                                              "message": {"role": "user", "content": "hello"}}) + "\n", encoding="utf-8")
        pi_fixture = fixture_root / "pi" / f"{NATIVE_CHECK.PI_BACK_SOURCE_SESSION}.jsonl"
        pi_fixture.parent.mkdir(parents=True)
        pi_fixture.write_text(json.dumps({"type": "session",
                                          "id": NATIVE_CHECK.PI_BACK_SOURCE_SESSION,
                                          "cwd": "/home/user/code/example-api"}) + "\n", encoding="utf-8")
        home = scratch / "target-home"
        home.mkdir()
        go = str(scratch / "go")
        claude_binary = str(scratch / "claude") if claude is None else claude
        thread_id = "01a1e000-0000-7000-8000-000000000002"
        captured: dict = {}
        if host_models is not None:
            host_agent_dir = scratch / "pi-agent"
            host_agent_dir.mkdir(parents=True, exist_ok=True)
            (host_agent_dir / "models.json").write_text(json.dumps({"providers": host_models}),
                                                        encoding="utf-8")

        # The Pi spelling this run resolves: the ``--pi`` flag's own value, or the shipped default. The
        # lookup is answered under that spelling so a case can read back which executable ``--pi``
        # produced -- a name the case spelled as a path is answered as that path, and a bare name as one
        # inside this case's scratch tree.
        pi_spelling = pi or "pi"

        def fake_which(name, *args, **kwargs):
            # The Claude Code binary may be named by the ``--claude`` flag, so the name can be a path;
            # its basename is what says it is the Claude binary this case stands up.
            spelled = str(name)
            if os.path.basename(spelled) == "claude":
                return claude_binary if claude_on_path else None
            if spelled == pi_spelling:
                captured.setdefault("which", {})[spelled] = None if not pi_on_path else (
                    spelled if spelled != Path(spelled).name else str(scratch / spelled))
                return captured["which"][spelled]
            return str(scratch / spelled)

        def fake_ask_pi_loader(*args, **kwargs):
            if pi_loader_answer is None:
                raise AssertionError("this case's run reached the Pi loader seam it did not stub")
            return pi_loader_answer

        def fake_run(cmd, cwd=None, env=None, timeout=600):
            command = [str(part) for part in cmd]
            if command[0] == go:
                captured["build"] = command
                return subprocess.CompletedProcess(cmd, 0, "", "")
            if "--version" in command:
                # The one version query a run makes is the Pi binary's own, and the executable it names is
                # what a case reads back: a case that names one with `--pi` must reach its own assertions,
                # not the stub's refusal, and the query is one of the stages `--pi` has to reach.
                captured["version_query"] = command
                return subprocess.CompletedProcess(cmd, 0, "1.5.2\n", "")
            if command[0] == str(repo / NATIVE_CHECK.BINARY):
                env = env or {}
                to_provider = command[command.index("--to") + 1]
                captured["to"] = to_provider
                captured["target_binary"] = command[command.index("--target-binary") + 1]
                target_home = Path(command[command.index("--target-home") + 1])
                captured["target_home"] = str(target_home)
                # What the target home held **while the conversion ran**: a seeded `models.json` is the
                # only way a real turn reaches a provider here, and whether one is there is what tells a
                # seeded scratch home from a caller's home this harness must not write to.
                captured["home_models"] = (target_home / "models.json").is_file()
                if captured["home_models"]:
                    captured["home_models_seeded"] = json.loads(
                        (target_home / "models.json").read_text(encoding="utf-8")).get("providers")
                source_root = Path(env.get("CLAUDE_PROJECTS_DIR") or env.get("PI_DIR"))
                cwd_path = source_root.parent / NATIVE_CHECK.WORKSPACE
                installed = target_home / "installed" / f"{thread_id}.jsonl"
                if to_provider == "claude":
                    home_env = "CLAUDE_CONFIG_DIR"
                    session_dir_env = None
                    session_dir = None
                    resume_arguments = ["claude", "--resume", thread_id]
                    exec_arguments = ["claude", "-p", "--output-format", "json", "--resume", thread_id,
                                      "--", NATIVE_CHECK.PROMPT_PLACEHOLDER]
                else:
                    home_env = PI_HOME_ENV
                    session_dir_env = NATIVE_CHECK.PI_SESSION_DIR_ENV
                    session_dir = NATIVE_CHECK.pi_session_tree(target_home, cwd_path)
                    resume_arguments = ["pi", "--session", thread_id]
                    exec_arguments = ["pi", "-p", "--session", thread_id, "--",
                                      NATIVE_CHECK.PROMPT_PLACEHOLDER]
                if write_installed:
                    installed.parent.mkdir(parents=True, exist_ok=True)
                    installed.write_text(json.dumps({"type": "user"}) + "\n", encoding="utf-8")
                document = {
                    "conversion": {
                        "state": "converted",
                        "carried": {"messages": 3, "tool_calls": 1, "tool_results": 1},
                        "losses": [{"category": "message_model_attribution", "disposition": "omitted",
                                    "count": 1, "detail": "the stub's one loss"}],
                    },
                    "installation": {"state": "installed", "path": str(installed),
                                     "mechanism": "hard-link"},
                    "target_session": {
                        "session_id": thread_id, "path": str(installed),
                        "resume_arguments": resume_arguments,
                        "exec_resume_arguments": exec_arguments,
                        "resume_command": invocation(cwd_path, target_home, home_env, resume_arguments,
                                                     session_dir_env, session_dir),
                        "exec_resume_command": invocation(cwd_path, target_home, home_env,
                                                          exec_arguments, session_dir_env,
                                                          session_dir),
                    },
                    "verification": {
                        "structure": {"state": "verified", "method": "the stub's read-back"},
                        "load": {"state": load_state, "detail": "the stub's own loader answered"},
                        "resume": {"state": "not-requested"},
                    },
                }
                return subprocess.CompletedProcess(cmd, 0, json.dumps(document), "")
            raise AssertionError(f"the case's stub was asked for an unexpected command: {command}")

        before = len(NATIVE_CHECK.RESULTS)
        printed = io.StringIO()
        argv = ["--repo", str(repo), "--direction", direction, "--pi-dir", str(scratch / "pi-agent")]
        if give_home:
            argv += ["--target-home", str(home)]
        if claude is not None:
            argv += ["--claude", claude]
        if pi is not None:
            argv += ["--pi", pi]
        try:
            with mock.patch.object(NATIVE_CHECK, "run", fake_run), \
                    mock.patch.object(NATIVE_CHECK, "ask_pi_loader", fake_ask_pi_loader), \
                    mock.patch.dict(os.environ, {"CCC_PI_NATIVE_PROVIDER": pi_provider or ""}), \
                    mock.patch("shutil.which", fake_which), \
                    contextlib.redirect_stdout(printed):
                code = NATIVE_CHECK.main(argv)
        finally:
            results = {name: (state, detail)
                       for name, state, detail in NATIVE_CHECK.RESULTS[before:]}
            del NATIVE_CHECK.RESULTS[before:]
        return code, results, printed.getvalue(), captured


class DirectionSelection(NativeCheckDriver):
    """``--direction`` selects the source provider, the source session and the target provider.

    The two directions are the two routes this script verifies, and each names a different committed
    fixture and a different target; the header and the ``--to`` the conversion is asked for are where a
    run says which one it is.
    """

    def test_claude_to_pi_converts_the_claude_fixture_into_a_pi_session(self) -> None:
        _, _, printed, captured = self.drive("claude-to-pi", write_installed=False)
        self.assertIn(f"direction:   claude-to-pi (claude:{NATIVE_CHECK.SOURCE_SESSION} → pi)",
                      printed, printed)
        self.assertEqual(captured.get("to"), "pi", captured)

    def test_pi_to_claude_converts_the_pi_fixture_into_a_claude_session(self) -> None:
        _, _, printed, captured = self.drive("pi-to-claude", write_installed=False)
        self.assertIn(f"direction:   pi-to-claude (pi:{NATIVE_CHECK.PI_BACK_SOURCE_SESSION} → claude)",
                      printed, printed)
        self.assertEqual(captured.get("to"), "claude", captured)

    def test_a_pi_to_claude_run_does_not_name_the_pi_project_directory(self) -> None:
        # The installed path in this direction is the target's own spelling (Claude's), so naming Pi's
        # project directory for it would name a directory that does not exist.
        _, _, printed, _ = self.drive("pi-to-claude", write_installed=False)
        header = printed.split("target home:", 1)[0]
        self.assertIn("workspace:", header, printed)
        self.assertNotIn("project dir", header, printed)


class IncompleteWhenTheTargetHarnessIsAbsent(NativeCheckDriver):
    """A run whose one failure is the absent target harness reports ``INCOMPLETE``, not a pass or a
    defect.

    Every check this script can run without the target harness's own loader passed, and the one check that
    needs it says why it could not run: that is an INCOMPLETE run, named with what could not run, and it
    exits 2 -- the distinction a reader of the verdict must not take for either a pass or a failure.
    """

    def test_reports_incomplete_naming_what_could_not_run(self) -> None:
        code, results, printed, _ = self.drive("pi-to-claude", claude_on_path=False)
        failed = sorted(name for name, (state, _) in results.items() if state == "FAIL")
        self.assertEqual(failed, [MISSING_TARGET_CHECK],
                         f"the absent harness was not the run's only failure: {results}")
        self.assertIn("RESULT: INCOMPLETE", printed, printed)
        self.assertIn("claude is not on PATH", printed, printed)
        self.assertIn("native half of pi-to-claude could not run", printed, printed)
        self.assertEqual(code, 2, f"exit {code} for an INCOMPLETE run: {results}")

    def test_the_other_checks_pass_so_incomplete_is_not_hiding_a_defect(self) -> None:
        # A run that failed some other check would print FAIL, not INCOMPLETE: the verdict is only
        # reachable when the absent harness is the sole failure, so the same drive with the harness on
        # PATH runs every check that arm can and fails none.
        code, results, printed, _ = self.drive("pi-to-claude", claude_on_path=True)
        failed = [name for name, (state, _) in results.items() if state == "FAIL"]
        self.assertEqual(failed, [], f"a run with the harness present failed a check: {results}")
        self.assertEqual(code, 0, f"exit {code} for a run whose checks all passed: {results}")
        self.assertNotIn("INCOMPLETE", printed, printed)

    def test_the_non_pi_direction_records_the_load_state(self) -> None:
        # The loader's own answer has to appear for a non-Pi target too, so a PASS rests on it rather
        # than only on the CLI's exit code.
        _, results, _, _ = self.drive("pi-to-claude", claude_on_path=True)
        state = results.get("the load check verified the installed session natively")
        self.assertIsNotNone(state, f"the non-Pi load check was not recorded: {results}")
        self.assertEqual(state[0], "PASS", results)

    def test_a_non_verified_load_state_fails(self) -> None:
        code, results, printed, _ = self.drive("pi-to-claude", claude_on_path=True,
                                               load_state="not-run")
        self.assertEqual(results.get("the load check verified the installed session natively", (None,))[0],
                         "FAIL", results)
        self.assertIn("RESULT: FAIL", printed, printed)
        self.assertEqual(code, 1, results)


class NoProviderConfiguredIsANamedSkip(NativeCheckDriver):
    """A host with no provider configured is reported as a named SKIP, not a crash and not a pass.

    The docstring's promise is the check's own words: the run reaches its ``RESULT:`` line (the gate's
    offline run has no provider configured) and the check that needs one says so, so the run does not
    traceback out of ``models.json``.
    """

    def test_a_host_with_no_provider_records_a_named_skip(self) -> None:
        # The loader seam answers so the run reaches its verdict: the skip is what this case is about,
        # and a run that stopped before its RESULT line would not show that the skip did not stop it.
        loader_answer = "\n".join([
            json.dumps({"type": "response", "command": "get_state", "success": True,
                        "data": {"sessionId": "the-stub", "messageCount": 0}}),
            json.dumps({"type": "response", "command": "get_messages", "data": {"messages": []}}),
        ]) + "\n"
        # `give_home=False` is what puts this case on the seeding path: a run that makes its own scratch
        # home seeds it from the host's configuration, and *that* is the path whose skip names the host's
        # models.json and $CCC_PI_NATIVE_PROVIDER (the caller's-home path has its own case below).
        _, results, printed, _ = self.drive("claude-to-pi", pi_provider=None, give_home=False,
                                            pi_loader_answer=(loader_answer, ""))
        state = results.get("a Pi provider is configured for the chosen model")
        self.assertIsNotNone(state, f"no skip was recorded for a host without a provider: {results}")
        self.assertEqual(state[0], "SKIP", results)
        self.assertIn("no provider configured", state[1], state[1])
        self.assertIn("RESULT:", printed, printed)


class ClaudeBinaryFlag(NativeCheckDriver):
    """``--claude PATH`` names the Claude Code binary for the pi-to-claude direction.

    The flag is the sibling's own spelling, and it does what the sibling's does: the named path is printed
    in the header and handed to the CLI as ``--target-binary``, so a Claude Code binary that is not on
    ``PATH`` can be named directly instead of by a ``PATH`` prefix.
    """

    def test_the_claude_flag_names_the_target_binary_and_is_printed(self) -> None:
        _, _, printed, captured = self.drive("pi-to-claude", claude_on_path=True,
                                             claude="/opt/named/claude")
        self.assertIn("claude:      /opt/named/claude", printed, printed)
        self.assertEqual(captured.get("target_binary"), "/opt/named/claude", captured)


class PiBinaryFlag(NativeCheckDriver):
    """``--pi PATH`` names the executable the *conversion* is driven through, not only the one this
    harness queries.

    The resolved path is what the CLI is handed as ``--target-binary`` and what the version query names
    beside it, so a caller with Pi outside ``PATH`` -- or with a second installation on ``PATH`` -- has
    the installation they named verified instead of whichever one a bare name finds.
    """

    def test_the_pi_flag_resolves_the_executable_the_conversion_is_driven_through(self) -> None:
        for named in ("pi-named", "/opt/pi/bin/pi"):
            with self.subTest(named=named):
                _, _, printed, captured = self.drive("claude-to-pi", pi=named, write_installed=False)
                resolved = captured.get("which", {}).get(named)
                self.assertIsNotNone(resolved, captured)
                self.assertIn(f"pi:          {resolved}", printed, printed)
                self.assertEqual(captured.get("target_binary"), resolved,
                                 "the conversion was driven through a different executable than the one "
                                 "--pi resolved")
                self.assertEqual(captured.get("version_query", [None])[0], resolved,
                                 "the version query and the conversion named different installations")


class MissingPiEndsInIncomplete(NativeCheckDriver):
    """A host without Pi gets the script's own INCOMPLETE verdict, not a bare exit code.

    The Pi target is the claude-to-pi direction's target harness: with no binary there is no loader to
    drive and no version to record, so its native half cannot run, and that is the verdict the other
    native checks already report for an absent harness -- exit 2 with the reason on its own RESULT line.
    The reverse direction does not need Pi at all: its source is a committed fixture read by the inherited
    reader and its native half is Claude's loader, so a host with no Pi still verifies it.
    """

    def test_the_pi_target_direction_reports_incomplete(self) -> None:
        code, _, printed, _ = self.drive("claude-to-pi", pi_on_path=False)
        self.assertIn("RESULT: INCOMPLETE", printed, printed)
        self.assertIn("pi is not on PATH", printed, printed)
        self.assertIn("native half of claude-to-pi", printed, printed)
        self.assertEqual(code, 2, printed)

    def test_the_reverse_direction_does_not_need_a_pi_binary(self) -> None:
        code, results, printed, _ = self.drive("pi-to-claude", pi_on_path=False, claude_on_path=True)
        self.assertNotIn("INCOMPLETE", printed, printed)
        self.assertEqual(code, 0, f"exit {code} for a run whose checks all passed: {results}")


class TheRunsOwnHomeIsSeededAndACallersIsNot(NativeCheckDriver):
    """The scratch home a run makes is seeded; a home the caller names is not.

    Seeding is what lets a real turn reach a model: the provider definitions are the host's own, with
    every credential-bearing field dropped and the key left as an ``$ENV`` reference. Writing that
    document into a home the caller named would replace whatever configuration the caller keeps there --
    provider definitions and credential references among it -- and the comparisons a run makes cover
    session files only, so nothing it reports would have seen the loss.
    """

    HOST_PROVIDERS = {
        "probe": {"apiKey": "$PROBE_API_KEY", "baseUrl": "https://example.invalid",
                  "headers": {"x-api-key": "a-host-secret"},
                  "models": [{"id": "probe-model", "baseUrl": "https://example.invalid",
                              "headers": {"Authorization": "Bearer a-model-secret"}}],
                  "modelOverrides": {"probe-model": {"headers": {"x-api-key": "an-override-secret"}}}},
        "unused": {"apiKey": "a-host-secret"},
    }

    def test_the_scratch_home_is_seeded_without_credentials(self) -> None:
        _, _, printed, captured = self.drive("claude-to-pi", write_installed=False, give_home=False,
                                             host_models=self.HOST_PROVIDERS)
        seeded = captured.get("home_models_seeded")
        self.assertIsNotNone(seeded, f"the run's own scratch home was not seeded: {captured}")
        self.assertEqual(sorted(seeded), ["probe"], seeded)
        self.assertEqual(seeded["probe"].get("apiKey"), "$PROBE_API_KEY", seeded)
        self.assertEqual(seeded["probe"].get("models"),
                         [{"id": "probe-model", "baseUrl": "https://example.invalid"}], seeded)
        self.assertEqual(seeded["probe"].get("modelOverrides"), {"probe-model": {}}, seeded)
        for secret in ("a-host-secret", "a-model-secret", "an-override-secret"):
            self.assertNotIn(secret, json.dumps(seeded), seeded)
        self.assertIn("seeded provider(s) probe", printed, printed)

    def test_a_provider_whose_endpoint_carries_a_credential_is_not_seeded(self) -> None:
        """A refused provider is a named skip, not a silent one: the run seeds nothing, writes nothing,
        and says which provider it left out and why, so a turn that cannot reach a model has a reason in
        the report rather than a failure the caller has to decode -- and the credential is not quoted."""
        _, results, printed, captured = self.drive(
            "claude-to-pi", write_installed=False, give_home=False, pi_provider="probe",
            host_models={"probe": {"apiKey": "$PROBE_API_KEY",
                                   "baseUrl": "https://probe-user:an-endpoint-secret@example.invalid/v1"}})
        self.assertFalse(captured.get("home_models"),
                         "a provider whose endpoint carries a credential was seeded into the scratch home")
        self.assertNotIn("an-endpoint-secret", printed, printed)
        self.assertIn("left out (their endpoint URL carries a credential): probe", printed, printed)
        state = results.get("a Pi provider is configured for the chosen model")
        self.assertIsNotNone(state, f"no provider check was recorded: {results}")
        self.assertEqual(state[0], "SKIP", results)
        self.assertIn("carrying a credential", state[1], state[1])
        self.assertIn("probe", state[1], state[1])

    def test_a_callers_home_is_never_seeded(self) -> None:
        _, results, printed, captured = self.drive("claude-to-pi", write_installed=False,
                                                   host_models=self.HOST_PROVIDERS)
        self.assertFalse(captured.get("home_models"),
                         "the run seeded models.json into a home the caller named")
        self.assertFalse(Path(captured["target_home"], "models.json").exists(),
                         "the run left a models.json in the caller's home")
        self.assertIn("nothing was seeded into it", printed, printed)
        state = results.get("a Pi provider is configured for the chosen model")
        self.assertIsNotNone(state, f"no provider check was recorded: {results}")
        self.assertEqual(state[0], "SKIP", results)
        self.assertIn("a home the caller named is not seeded", state[1], state[1])


class LoaderCopyCarriesNoCredentials(unittest.TestCase):
    """The loader half's throw-away copy holds the session and none of the caller's configuration.

    A caller-named ``--target-home`` may hold literal API keys in its ``models.json`` (or authorization
    headers, in that document or in ``settings.json``), and copying either document into the loader home
    would copy a credential the conversion contract copies nowhere -- the original home staying unchanged
    does not make a second copy of a secret acceptable. Measured on 1.5.2: with the sessions tree named
    through ``PI_CODING_AGENT_SESSION_DIR``, the loader answers ``get_state``/``get_messages`` from a home
    holding the session alone, because an RPC run is started with ``--offline --no-tools``; nothing about
    the copy's configuration is needed for the question the check asks.
    """

    SESSION = "01a1e225-a986-7372-bf0f-2c51da684752"

    def setUp(self) -> None:
        self.home = Path(tempfile.mkdtemp(prefix="ccc-loader-case-home-"))
        self.addCleanup(shutil.rmtree, self.home, ignore_errors=True)
        self.workspace = Path("workspace")
        self.installed = (self.home / NATIVE_CHECK.PI_SESSION_SUBDIR
                          / NATIVE_CHECK.pi_project_dir(str(self.workspace))
                          / f"2026-01-01T00-00-00-000Z_{self.SESSION}.jsonl")
        self.installed.parent.mkdir(parents=True)
        self.installed.write_text(json.dumps({"type": "session", "version": 3,
                                              "id": self.SESSION}) + "\n", encoding="utf-8")
        (self.home / "models.json").write_text(json.dumps({"providers": {"probe": {
            "baseUrl": "https://example.invalid", "apiKey": "sk-literal-secret",
            "headers": {"Authorization": "Bearer header-secret"}}}}), encoding="utf-8")
        (self.home / "settings.json").write_text(json.dumps({"sessionDir": "/somewhere/else",
                                                            "apiKey": "sk-settings-secret"}),
                                                 encoding="utf-8")

    def test_the_loader_home_holds_the_session_copy_and_no_configuration(self) -> None:
        captured: dict = {}

        def fake_ask_pi_loader(pi, loader_home, cwd, session_id, timeout=90):
            loader_home = Path(loader_home)
            if session_id == self.SESSION:
                # The arm under test: the check's copy of the installed session. The control arm below
                # asks about an id nothing holds, from an empty home of its own.
                captured["home"] = loader_home
                captured["cwd"] = str(cwd)
                captured["files"] = {str(path.relative_to(loader_home)): path.read_text(encoding="utf-8")
                                     for path in loader_home.rglob("*") if path.is_file()}
                state = json.dumps({"type": "response", "command": "get_state", "success": True,
                                    "data": {"sessionId": self.SESSION, "messageCount": 1}})
                messages = json.dumps({"type": "response", "command": "get_messages", "success": True,
                                       "data": {"messages": []}})
                return state + "\n" + messages + "\n", ""
            return "", f"No session found matching '{session_id}'"

        before = len(NATIVE_CHECK.RESULTS)
        try:
            with mock.patch.object(NATIVE_CHECK, "ask_pi_loader", fake_ask_pi_loader), \
                    contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK._check_pi_loader("pi", self.home, self.workspace, self.SESSION,
                                              self.installed)
            states = {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
        finally:
            del NATIVE_CHECK.RESULTS[before:]

        joined = json.dumps(captured.get("files", {}))
        for secret in ("sk-literal-secret", "header-secret", "sk-settings-secret"):
            self.assertNotIn(secret, joined,
                             f"the loader copy holds the caller's credential: {joined}")
        names = {PureWindowsPath(name).name for name in captured.get("files", {})}
        self.assertNotIn("models.json", names, f"the loader home holds the caller's models.json: {names}")
        self.assertNotIn("settings.json", names,
                         f"the loader home holds the caller's settings.json: {names}")
        # The session itself is what the copy is for, at the path the installed layout gives it.
        self.assertIn(str(self.installed.relative_to(self.home)), captured.get("files", {}))
        self.assertEqual(captured.get("cwd"), str(self.workspace))
        self.assertIn("the harness's own loader answers about the installed session", states)

    def test_the_loader_run_names_the_sessions_tree_the_printed_line_names(self) -> None:
        """The check runs the printed environment: the agent directory, and the sessions tree inside it.

        Pi reads ``PI_CODING_AGENT_SESSION_DIR`` ahead of the agent directory's own default, so a check
        that removed the variable would verify a lookup the printed command does not make whenever the
        caller's shell holds it, or the data directory's ``settings.json`` names another tree. The home is
        driven under this host's own flavour and under ``PureWindowsPath`` -- what ``Path`` is on Windows,
        whose ``str`` folds a rooted value to a backslash spelling -- and the expected value is the home
        the check was given, so the case pins the value itself on every host rather than one host's
        spelling of it. The expected sessions tree is the same ``pi_session_tree`` the printed line is
        built from, which is what makes the two the same directory rather than two spellings of one.
        """
        for home in (Path("/loader-home"), PureWindowsPath(r"C:\loader-home")):
            with self.subTest(home=str(home)):
                captured: dict = {}

                def fake_run(command, cwd=None, env=None, timeout=None, **kwargs):
                    captured["command"] = [str(part) for part in command]
                    captured["env"] = dict(env or {})
                    captured["cwd"] = str(cwd)
                    return subprocess.CompletedProcess(command, 0, "", "")

                with mock.patch.object(NATIVE_CHECK.subprocess, "run", fake_run):
                    NATIVE_CHECK.ask_pi_loader("pi", home, self.workspace, self.SESSION)
                self.assertEqual(captured["env"].get(PI_HOME_ENV), str(home))
                self.assertEqual(captured["env"].get(NATIVE_CHECK.PI_SESSION_DIR_ENV),
                                 NATIVE_CHECK.pi_session_tree(home, self.workspace))
                self.assertEqual(captured["cwd"], str(self.workspace))


class BuildOutputStaysOutOfTheRepositoryRoot(NativeCheckDriver):
    """The built binary lives under ``bin/``, which the ignore rules cover.

    A build output written into the repository root is a file that is neither carried nor
    project-owned, which is exactly what ``.harness/upstream-parity.py`` refuses; the sibling harnesses
    build under ``bin/`` and so does this one.
    """

    def test_the_binary_constant_is_a_bin_path(self) -> None:
        self.assertEqual(NATIVE_CHECK.BINARY, Path("bin", "ccc-native-check-pi"))

    def test_the_build_writes_into_bin(self) -> None:
        _, _, _, captured = self.drive("pi-to-claude", write_installed=False)
        build = captured.get("build")
        self.assertIsNotNone(build, f"the run did not build: {captured}")
        output = Path(build[build.index("-o") + 1])
        self.assertEqual(output.parent.name, "bin", build)
        self.assertEqual(output.name, "ccc-native-check-pi", build)


def selection_document(**plan_overrides) -> dict:
    """One selected conversion's report, with the plan block's members overridable per case."""
    plan = {"records": 2, "planned_emit": 1, "planned_omit": 1, "emitted": 1, "omitted": 1}
    plan.update(plan_overrides)
    return {
        "conversion": {
            "state": "converted",
            "selection": {
                "spec": "0-1",
                "ordinal_space": {"records": 2},
                "included": {"count": 1},
                "excluded": {"count": 1},
                "necessities_added": {"count": 0},
            },
            "record_dispositions": [
                {"position": 0, "planned": "emit", "disposition": "emitted", "items": 1},
                {"position": 1, "planned": "omit", "disposition": "omitted", "items": 0},
            ],
        },
        "verification": {"structure": {"state": "verified", "selection": plan}},
    }


class SelectedArmReportChecks(unittest.TestCase):
    """The selected arm's report checks: the selection it says it performed, one disposition row per
    record in the read's order, and the plan check the offline read-back performed against the file.

    The cases drive the shipped function in-process, one layer per defect, so a check that stopped
    reading the report -- or read another field than the one it names -- turns its own case red.
    """

    def run_checks(self, document: dict):
        before = len(NATIVE_CHECK.RESULTS)
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK._check_selection(argparse.Namespace(selection="0-1"), document)
            return {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
        finally:
            del NATIVE_CHECK.RESULTS[before:]

    def test_the_selected_arm_is_refused_for_the_other_direction(self) -> None:
        stderr = io.StringIO()
        with contextlib.redirect_stderr(stderr), contextlib.redirect_stdout(io.StringIO()):
            code = NATIVE_CHECK.main(["--direction", "pi-to-claude", "--selection", "0-3"])
        self.assertEqual(code, 2, stderr.getvalue())
        self.assertIn("--selection describes the Claude Code → Pi route", stderr.getvalue())

    def test_a_matching_report_passes_every_check(self) -> None:
        states = self.run_checks(selection_document())
        self.assertTrue(states)
        self.assertEqual({state for state in states.values()}, {"PASS"}, states)

    def test_a_mismatched_plan_check_turns_its_own_case_red(self) -> None:
        states = self.run_checks(selection_document(emitted=0))
        self.assertEqual(states.get("the offline read-back verified the selected artifact against its plan"),
                         "FAIL", states)

    def test_a_missing_selection_block_is_named(self) -> None:
        document = selection_document()
        del document["conversion"]["selection"]
        states = self.run_checks(document)
        self.assertEqual(states.get("the conversion reports the selection it performed"), "FAIL", states)

    def test_a_planned_emit_row_with_no_item_turns_its_case_red(self) -> None:
        document = selection_document()
        document["conversion"]["record_dispositions"][0]["items"] = 0
        states = self.run_checks(document)
        self.assertEqual(
            states.get("every planned-emit record was emitted with at least one target item"), "FAIL", states)

    def test_a_disposition_table_that_loses_a_record_turns_its_case_red(self) -> None:
        document = selection_document()
        document["conversion"]["record_dispositions"].pop()
        states = self.run_checks(document)
        self.assertEqual(
            states.get("the disposition table accounts for every record the read surfaced"), "FAIL", states)


class SelectedArmNativeViewChecks(unittest.TestCase):
    """The selected arm's native expectation is the harness's own ``get_messages`` answer.

    The unflagged arm compares the loader's roles with a walk this script re-derives from the file; the
    selected arm must not, because the goal's native claim is about the harness's own view. The case
    stubs the loader's answer, asserts the markers against it in both directions, and asserts that the
    mirror comparison is not recorded at all -- a selected run that still compared roles would fail this
    last assertion rather than pass by reading the file.
    """

    SESSION = "01a1e225-a986-7372-bf0f-2c51da684752"

    def setUp(self) -> None:
        self.home = Path(tempfile.mkdtemp(prefix="ccc-selected-view-home-"))
        self.addCleanup(shutil.rmtree, self.home, ignore_errors=True)
        self.workspace = Path("workspace")
        self.installed = (self.home / NATIVE_CHECK.PI_SESSION_SUBDIR
                          / NATIVE_CHECK.pi_project_dir(str(self.workspace))
                          / f"2026-01-01T00-00-00-000Z_{self.SESSION}.jsonl")
        self.installed.parent.mkdir(parents=True)
        self.installed.write_text(json.dumps({"type": "session", "version": 3,
                                              "id": self.SESSION}) + "\n", encoding="utf-8")

    def ask_loader(self, pi, loader_home, cwd, session_id, timeout=90):
        if session_id != self.SESSION:
            return "", f"No session found matching '{session_id}'"
        state = json.dumps({"type": "response", "command": "get_state", "success": True,
                            "data": {"sessionId": self.SESSION, "messageCount": 2}})
        messages = json.dumps({"type": "response", "command": "get_messages", "success": True,
                               "data": {"messages": [
                                   {"role": "user", "content": "the kept prompt"},
                                   {"role": "assistant", "content": [
                                       {"type": "text", "text": "the kept answer"}]},
                               ]}})
        return state + "\n" + messages + "\n", ""

    def run_loader(self, **kwargs):
        before = len(NATIVE_CHECK.RESULTS)
        try:
            with mock.patch.object(NATIVE_CHECK, "ask_pi_loader", self.ask_loader), \
                    contextlib.redirect_stdout(io.StringIO()):
                NATIVE_CHECK._check_pi_loader("pi", self.home, self.workspace, self.SESSION,
                                              self.installed, selection=True, **kwargs)
            return {name: state for name, state, _ in NATIVE_CHECK.RESULTS[before:]}
        finally:
            del NATIVE_CHECK.RESULTS[before:]

    def test_the_markers_are_asserted_against_the_loaders_own_answer(self) -> None:
        states = self.run_loader(markers=("the kept prompt", "the kept answer"),
                                 excluded=("the excluded answer",))
        for marker in ("the kept prompt", "the kept answer"):
            self.assertEqual(
                states.get(f"the loader's own view holds the selected history: {marker!r}"), "PASS", states)
        self.assertEqual(
            states.get("the loader's own view omits the excluded history: 'the excluded answer'"),
            "PASS", states)
        self.assertNotIn("the loader's own message list is the file's model-visible history", states,
                         "the selected arm compared the loader with a mirror of the file")

    def test_an_excluded_marker_the_loader_shows_turns_its_case_red(self) -> None:
        states = self.run_loader(markers=("the kept prompt",), excluded=("the kept answer",))
        self.assertEqual(
            states.get("the loader's own view omits the excluded history: 'the kept answer'"), "FAIL", states)

    def test_an_expected_marker_the_loader_does_not_show_turns_its_case_red(self) -> None:
        states = self.run_loader(markers=("a text the loader never built",))
        self.assertEqual(
            states.get("the loader's own view holds the selected history: 'a text the loader never built'"),
            "FAIL", states)


if __name__ == "__main__":
    unittest.main()
