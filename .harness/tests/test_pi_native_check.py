#!/usr/bin/env python3
"""Invocation, fixture-rewrite, usage, seeding, and history-walk tests for Pi native check."""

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


class ReportedInvocationReading(unittest.TestCase):
    """The printed resume commands are read the way a POSIX shell reads them.

    The rule is the sibling ``.harness/claude-native-check.py``'s, and it reads two halves: the *words* a
    shell splits the line into -- compared with the `cd`, the working directory the loader is started from,
    the data directory the session was installed into and the exact argument vector the report itself
    printed -- and the line's own *spelling* (``spelled_as_invocation``), what a shell reads once the
    quoting is taken into account. A check with only the spelling half would accept any `cd <anything>`
    beside any `NAME=<anything>` beside any session id, because those are the right words in the right
    order; a check with only the word half would accept an unquoted value a shell acts on, because that
    reads back as the same word. Both refusal families are below, so a check that dropped either half
    would accept a line this run did not print.
    """

    def assert_rejected(self, line: str, workspace, home, arguments: list[str],
                        words: list[str]) -> None:
        """``line`` is not the invocation, and the shell's own reading says why.

        The words are asserted first, so a refusal cannot come from a spelling accident: the case names the
        vector a shell splits the line into (another directory, another home, another session, a directory
        the shell splits), and then both halves of the rule refuse it.
        """
        self.assertEqual(NATIVE_CHECK.shell_words(line), words, line)
        for flavour in PATH_FLAVOURS:
            with self.subTest(flavour=flavour.__name__):
                self.assertFalse(
                    NATIVE_CHECK.reported_invocation(line, flavour(workspace), flavour(home),
                                                     PI_HOME_ENV, arguments,
                                                     NATIVE_CHECK.PI_SESSION_DIR_ENV), line)
        target = {"session_id": SESSION, "resume_command": line, "exec_resume_command": line,
                  "resume_arguments": arguments, "exec_resume_arguments": arguments}
        states = invocation_states(target, "pi", workspace=workspace, home=home)
        self.assertNotIn("PASS", states.values(), f"{line!r} was accepted: {states}")

    def test_accepts_a_pi_rendering_the_renderer_emits(self) -> None:
        """Both printed lines read back as the `cd`, the assignments and the argument vector."""
        for cwd, home in RENDERINGS:
            for flavour in PATH_FLAVOURS:
                with self.subTest(cwd=cwd, home=home, flavour=flavour.__name__):
                    session_dir = NATIVE_CHECK.pi_session_tree(flavour(home), flavour(cwd))
                    resume = invocation(flavour(cwd), flavour(home), PI_HOME_ENV, RESUME_ARGUMENTS,
                                        NATIVE_CHECK.PI_SESSION_DIR_ENV, session_dir)
                    exec_resume = invocation(flavour(cwd), flavour(home), PI_HOME_ENV,
                                             EXEC_RESUME_ARGUMENTS, NATIVE_CHECK.PI_SESSION_DIR_ENV,
                                             session_dir)
                    words = [NATIVE_CHECK.CD_WORD, str(flavour(cwd)), NATIVE_CHECK.OPERATOR_WORD,
                             f"{PI_HOME_ENV}={flavour(home)}",
                             f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}={session_dir}"]
                    self.assertEqual(NATIVE_CHECK.shell_words(resume), [*words, *RESUME_ARGUMENTS],
                                     resume)
                    self.assertEqual(NATIVE_CHECK.shell_words(exec_resume),
                                     [*words, *EXEC_RESUME_ARGUMENTS], exec_resume)
                    target = {"session_id": SESSION, "resume_command": resume,
                              "exec_resume_command": exec_resume,
                              "resume_arguments": RESUME_ARGUMENTS,
                              "exec_resume_arguments": EXEC_RESUME_ARGUMENTS}
                    states = invocation_states(target, "pi", workspace=flavour(cwd), home=flavour(home))
                    self.assertEqual(states.get(RESUME_CHECK), "PASS",
                                     f"a correct rendering was rejected: {resume!r} — {states}")
                    self.assertEqual(states.get(EXEC_RESUME_CHECK), "PASS",
                                     f"a correct rendering was rejected: {exec_resume!r} — {states}")
                    self.assertTrue(NATIVE_CHECK.spelled_as_invocation(resume, PI_HOME_ENV), resume)

    def test_rejects_a_pi_line_without_the_sessions_tree(self) -> None:
        """A line naming only the data directory is not this run's invocation.

        Pi reads ``PI_CODING_AGENT_SESSION_DIR`` ahead of the agent directory's own default, so a caller
        whose shell holds the variable, or a data directory whose ``settings.json`` names another tree,
        would send this line looking in that tree while the conversion installed the session under the
        data directory's own sessions root. The route prints the tree for that reason, and a line without
        it is another invocation however plausible it reads.
        """
        line = invocation("workspace", "pi-home", PI_HOME_ENV, RESUME_ARGUMENTS)
        self.assert_rejected(
            line, "workspace", "pi-home", RESUME_ARGUMENTS,
            ["cd", "workspace", "&&", f"{PI_HOME_ENV}=pi-home", PI, "--session", SESSION])

    def test_rejects_a_pi_line_that_names_another_sessions_tree(self) -> None:
        self.assert_rejected(
            invocation("workspace", "pi-home", PI_HOME_ENV, RESUME_ARGUMENTS,
                       NATIVE_CHECK.PI_SESSION_DIR_ENV, "pi-home/sessions/--elsewhere--"),
            "workspace", "pi-home", RESUME_ARGUMENTS,
            ["cd", "workspace", "&&", f"{PI_HOME_ENV}=pi-home",
             f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}=pi-home/sessions/--elsewhere--",
             PI, "--session", SESSION])

    def test_rejects_a_pi_line_for_another_working_directory(self) -> None:
        self.assert_rejected(
            invocation("workspace-elsewhere", "pi-home", PI_HOME_ENV, RESUME_ARGUMENTS,
                       NATIVE_CHECK.PI_SESSION_DIR_ENV,
                       NATIVE_CHECK.pi_session_tree("pi-home", "workspace-elsewhere")),
            "workspace", "pi-home", RESUME_ARGUMENTS,
            ["cd", "workspace-elsewhere", "&&", f"{PI_HOME_ENV}=pi-home",
             f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}="
             + NATIVE_CHECK.pi_session_tree("pi-home", "workspace-elsewhere"),
             PI, "--session", SESSION])

    def test_rejects_a_pi_line_that_names_another_home(self) -> None:
        self.assert_rejected(
            invocation("workspace", "pi-elsewhere", PI_HOME_ENV, RESUME_ARGUMENTS,
                       NATIVE_CHECK.PI_SESSION_DIR_ENV,
                       NATIVE_CHECK.pi_session_tree("pi-elsewhere", "workspace")),
            "workspace", "pi-home", RESUME_ARGUMENTS,
            ["cd", "workspace", "&&", f"{PI_HOME_ENV}=pi-elsewhere",
             f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}="
             + NATIVE_CHECK.pi_session_tree("pi-elsewhere", "workspace"),
             PI, "--session", SESSION])

    def test_rejects_a_pi_line_for_another_session(self) -> None:
        self.assert_rejected(
            invocation("workspace", "pi-home", PI_HOME_ENV,
                       [PI, "--session", OTHER_SESSION], NATIVE_CHECK.PI_SESSION_DIR_ENV,
                       NATIVE_CHECK.pi_session_tree("pi-home", "workspace")),
            "workspace", "pi-home", RESUME_ARGUMENTS,
            ["cd", "workspace", "&&", f"{PI_HOME_ENV}=pi-home",
             f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}="
             + NATIVE_CHECK.pi_session_tree("pi-home", "workspace"),
             PI, "--session", OTHER_SESSION])

    def test_rejects_a_pi_working_directory_a_shell_would_split(self) -> None:
        # The defect the quoted rendering prevents: a shell reads the space as the end of the directory
        # word, so the loader is started somewhere else and finds another session, or none at all. The
        # sessions tree is spelled as the renderer would quote it, so the split is the cwd's own.
        sessions_tree = NATIVE_CHECK.pi_session_tree("pi-home", "work space")
        self.assert_rejected(
            f"cd work space && {PI_HOME_ENV}=pi-home "
            f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}={shlex.quote(sessions_tree)} {PI} --session {SESSION}",
            "work space", "pi-home", RESUME_ARGUMENTS,
            ["cd", "work", "space", "&&", f"{PI_HOME_ENV}=pi-home",
             f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}={sessions_tree}", PI, "--session", SESSION])

    def test_rejects_a_pi_assignment_a_shell_reads_as_a_command(self) -> None:
        """The words read back right and the line is still not the invocation.

        A shell recognizes an assignment only while nothing in its name or its `=` is quoted, so each
        spelling below is the *program* to run -- one named ``PI_CODING_AGENT_DIR=pi-home``, or one whose
        name a shell would spell that way only after removing the quoting -- and nothing sets the agent
        directory.
        """
        assignment = f"{PI_HOME_ENV}=pi-home"
        for line in (
            f"cd workspace && '{assignment}' {PI} --session {SESSION}",
            f'cd workspace && "{assignment}" {PI} --session {SESSION}',
            f"cd workspace && PI_CODING_AGENT_'DIR=pi-home' {PI} --session {SESSION}",
            f"cd workspace && {PI_HOME_ENV}\\=pi-home {PI} --session {SESSION}",
        ):
            with self.subTest(line=line):
                self.assertFalse(NATIVE_CHECK.spelled_as_invocation(line, PI_HOME_ENV), line)
                states = invocation_states(
                    {"session_id": SESSION, "resume_command": line, "exec_resume_command": line,
                     "resume_arguments": RESUME_ARGUMENTS,
                     "exec_resume_arguments": RESUME_ARGUMENTS}, "pi")
                self.assertNotIn("PASS", states.values(), f"{line!r} was accepted: {states}")

    def test_rejects_pi_syntax_the_value_leaves_unquoted(self) -> None:
        """A value the renderer quotes, spelled bare: the words read back right and the line is another
        command line -- `;` ends the assignment and starts a program, a bare `&` does the same, `$HOME` is
        substituted before the variable is set, and a backquote substitutes a command. The rule is about
        spellings: a character a shell acts on has to be quoted, which `shellQuote` does for every one."""
        for home in ("a;b", "a&b", "$HOME", "`id`", "~"):
            line = (f"cd workspace && {PI_HOME_ENV}={home} "
                    f"{NATIVE_CHECK.PI_SESSION_DIR_ENV}="
                    f"{NATIVE_CHECK.pi_session_tree(home, 'workspace')} {PI} --session {SESSION}")
            with self.subTest(line=line):
                self.assertFalse(NATIVE_CHECK.spelled_as_invocation(line, PI_HOME_ENV), line)
                # The line's own value is the home this case names, so the word vector matches and only
                # the spelling refuses it: that is what makes the case about the spelling rule. The
                # sessions-tree value is the tree under that same home, spelled bare the same way.
                self.assertFalse(
                    NATIVE_CHECK.reported_invocation(line, Path("workspace"), Path(home), PI_HOME_ENV,
                                                     RESUME_ARGUMENTS,
                                                     NATIVE_CHECK.PI_SESSION_DIR_ENV), line)
                states = invocation_states(
                    {"session_id": SESSION, "resume_command": line, "exec_resume_command": line,
                     "resume_arguments": RESUME_ARGUMENTS,
                     "exec_resume_arguments": RESUME_ARGUMENTS}, "pi", home=home)
                self.assertNotIn("PASS", states.values(), f"{line!r} was accepted: {states}")

    def test_rejects_a_pi_operator_glued_to_a_word(self) -> None:
        """``PI_CODING_AGENT_DIR=a&&b`` is one word to the shell's reading and two commands to a shell.

        A `&&` a shell reads as its operator is a word of its own, with whitespace on both sides; glued to
        a value it is part of that word, so the line sets the variable to `a` and then runs `b`.
        """
        line = f"cd workspace && {PI_HOME_ENV}=a&&b {PI} --session {SESSION}"
        self.assertFalse(NATIVE_CHECK.spelled_as_invocation(line, PI_HOME_ENV), line)
        states = invocation_states(
            {"session_id": SESSION, "resume_command": line, "exec_resume_command": line,
             "resume_arguments": RESUME_ARGUMENTS, "exec_resume_arguments": RESUME_ARGUMENTS},
            "pi", home="a&&b")
        self.assertNotIn("PASS", states.values(), states)

    def test_rejects_a_quoted_operator_a_shell_would_read_as_a_word(self) -> None:
        """A quoted `&&` reads back as the same words and is not the operator.

        A shell reads ``'&&'`` as a word, so the `cd` is followed by an argument spelled `&&` and nothing
        separates the change from the assignment.
        """
        line = f"cd workspace '&&' {PI_HOME_ENV}=pi-home {PI} --session {SESSION}"
        self.assertFalse(NATIVE_CHECK.spelled_as_invocation(line, PI_HOME_ENV), line)
        states = invocation_states(
            {"session_id": SESSION, "resume_command": line, "exec_resume_command": line,
             "resume_arguments": RESUME_ARGUMENTS, "exec_resume_arguments": RESUME_ARGUMENTS}, "pi")
        self.assertNotIn("PASS", states.values(), states)

    def test_rejects_a_pi_line_a_shell_cannot_read(self) -> None:
        # An unbalanced quote is not a command line at all: a shell would keep reading. The word reading
        # answers None, and the check records its refusal for that reason.
        line = f"cd 'workspace && {PI_HOME_ENV}=pi-home {PI} --session {SESSION}"
        self.assertIsNone(NATIVE_CHECK.shell_words(line))
        self.assertFalse(NATIVE_CHECK.spelled_as_invocation(line, PI_HOME_ENV), line)
        states = invocation_states(
            {"session_id": SESSION, "resume_command": line, "exec_resume_command": line,
             "resume_arguments": RESUME_ARGUMENTS, "exec_resume_arguments": RESUME_ARGUMENTS}, "pi")
        self.assertNotIn("PASS", states.values(), states)


class AnswerBlockShape(unittest.TestCase):
    """The target's answer is printed under its marker, indented by four spaces, one line per line.

    ``.harness/tests/test_evidence_claims.py`` reads a recorded answer from the lines a run prints under
    ``TURN_OUTPUT_MARKER`` that start with four spaces, and both sibling harnesses indent by four; a run
    whose answer block is printed bare would leave that reading with zero recorded answer lines, so the
    record's §5 quotation would read as uncited.
    """

    def test_the_answer_is_printed_four_space_indented_under_the_marker(self) -> None:
        printed = io.StringIO()
        with contextlib.redirect_stdout(printed):
            NATIVE_CHECK.print_answer("PROBE-TURN-OK\n")
        self.assertIn(f"{TURN_OUTPUT_MARKER}\n    PROBE-TURN-OK\n", printed.getvalue(),
                      f"the answer block is not indented under its marker: {printed.getvalue()!r}")

    def test_a_long_answer_is_bounded_and_marked(self) -> None:
        # The bound is the shared one (lines and characters), and what it drops is named rather than
        # silently truncated.
        printed = io.StringIO()
        with contextlib.redirect_stdout(printed):
            NATIVE_CHECK.print_answer("\n".join(f"line {number}" for number in range(1000)) + "\n")
        lines = printed.getvalue().splitlines()
        self.assertIn(TURN_OUTPUT_MARKER, lines)
        self.assertTrue(any("were dropped" in line for line in lines),
                        "a bounded answer was not marked where it was cut")
        self.assertLess(len(lines), 300, "the printed answer block was not bounded by its line count")


class SourceCopyRewritesTheRecordField(unittest.TestCase):
    """The fixture copy is rewritten through the session's own JSON record field, not its raw bytes.

    Both the Pi and the Claude harnesses share ``rewrite_source_cwd``: it parses each record and rewrites
    the `cwd` field, so a value a message happens to spell as a byte run -- a topic the conversation is
    about -- is left alone, while a raw byte replace would rewrite it too. The recorded directory is what
    the copy answers back, so the run's header can name it.
    """

    def test_rewrites_the_cwd_field_and_not_a_value_a_message_spells(self) -> None:
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-rewrite-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        source = scratch / "source.jsonl"
        source.write_text(json.dumps({
            "type": "user", "cwd": "/home/user/code/example-api",
            "message": {"role": "user", "content": "I edited a file under /home/user/code/example-api"},
        }) + "\n", encoding="utf-8")
        destination = scratch / "copy.jsonl"
        recorded = NATIVE_CHECK.rewrite_source_cwd(source, destination, "/scratch/workspace")
        self.assertEqual(recorded, "/home/user/code/example-api")
        copied = json.loads(destination.read_text(encoding="utf-8").splitlines()[0])
        self.assertEqual(copied["cwd"], "/scratch/workspace")
        self.assertEqual(copied["message"]["content"],
                         "I edited a file under /home/user/code/example-api",
                         "the copy rewrote a value inside a message rather than the record's own field")

    def test_a_torn_line_is_carried_through_verbatim(self) -> None:
        # A session a crash left torn is not one JSON record; the target's own reader tolerates it, so the
        # copy carries the bytes through rather than failing to parse them.
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-rewrite-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        source = scratch / "source.jsonl"
        torn = '{"type":"assistant","message":{"text":"Reading the ret'
        source.write_text(json.dumps({"type": "session", "cwd": "/home/user/code/example-api"}) + "\n"
                          + torn + "\n", encoding="utf-8")
        destination = scratch / "copy.jsonl"
        recorded = NATIVE_CHECK.rewrite_source_cwd(source, destination, "/scratch/workspace")
        self.assertEqual(recorded, "/home/user/code/example-api")
        self.assertEqual(destination.read_text(encoding="utf-8").splitlines()[-1], torn)


class AssistantUsageRule(unittest.TestCase):
    """An assistant record without a ``usage`` object is caught by the parsed records, not a substring.

    Pi's own loader indexes ``message.usage`` on every assistant message it reads, so the check walks the
    file's records the way ``installed_entry_counts`` does and requires every assistant *message* to carry
    the object. A whole-file substring search for ``usage`` would be satisfied by a message whose text
    merely spells the word -- which is not a usage object, and a revert to one must fail this case.
    """

    def test_a_message_text_spelling_usage_is_not_a_usage_object(self) -> None:
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-usage-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        session = scratch / "session.jsonl"
        session.write_text("\n".join([
            json.dumps({"type": "session", "id": SESSION}),
            json.dumps({"type": "message",
                        "message": {"role": "assistant",
                                    "content": "the field is spelled usage in this prose"}}),
            json.dumps({"type": "message", "message": {"role": "assistant", "usage": {"input": 1}}}),
            json.dumps({"type": "message", "message": {"role": "user", "content": "hi"}}),
        ]) + "\n", encoding="utf-8")
        assistants, without = NATIVE_CHECK.assistant_messages_without_usage(session)
        self.assertEqual((assistants, without), (2, 1),
                         "the count did not read the records: a prose `usage` must not satisfy it, and a "
                         "user message must not be counted")


class SessionIdentityRule(unittest.TestCase):
    """A session id is read from each file's header, never from its name.

    A Pi session file is named ``<timestamp>_<id>.jsonl``; the stem carries the timestamp too, so a
    conversion that reused an id the home already held under *another* timestamp would compare as a
    different name. The rule reads the `session` record's own `id`, so the collision is caught.
    """

    def test_an_id_colliding_under_another_timestamp_is_already_held(self) -> None:
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-identity-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        home = scratch / "home" / "--x--"
        home.mkdir(parents=True)
        first = home / "2026-01-01T00-00-00-000Z_11111111-1111-4111-8111-111111111111.jsonl"
        installed = home / "2026-02-02T00-00-00-000Z_11111111-1111-4111-8111-111111111111.jsonl"
        collision = "11111111-1111-4111-8111-111111111111"
        for path in (first, installed):
            path.write_text(json.dumps({"type": "session", "id": collision}) + "\n", encoding="utf-8")
        self.assertNotEqual(first.stem, installed.stem,
                            "the case is vacuous unless the two names differ")
        self.assertEqual(NATIVE_CHECK.session_id_from_header(first), collision)
        self.assertTrue(NATIVE_CHECK.home_holds_id(scratch / "home", collision, exclude=installed),
                        "a colliding id under another timestamp was not seen as already held")


class HostProvidersReadIsGuarded(unittest.TestCase):
    """A host with no usable ``models.json`` reads as no providers rather than crashing.

    The module docstring promises "a host with no provider configured for the chosen model is reported as
    a named skip with that reason, not as a pass"; the guarded read is what keeps a missing file, an empty
    document and a ``providers`` value that is not an object from raising out of the run before its
    ``RESULT:`` line.
    """

    def test_a_missing_empty_or_malformed_models_file_reads_as_no_providers(self) -> None:
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-providers-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        self.assertEqual(NATIVE_CHECK.host_pi_providers(scratch / "missing"), {})
        models = scratch / "models.json"
        models.write_text("{}", encoding="utf-8")
        self.assertEqual(NATIVE_CHECK.host_pi_providers(scratch), {})
        models.write_text('{"providers": [1, 2]}', encoding="utf-8")
        self.assertEqual(NATIVE_CHECK.host_pi_providers(scratch), {})
        models.write_text("not json", encoding="utf-8")
        self.assertEqual(NATIVE_CHECK.host_pi_providers(scratch), {})


class SeedPiHomeDropsEveryCredentialLevel(unittest.TestCase):
    """``seed_pi_home`` copies the host's provider definitions with no credential, at every level.

    Pi resolves a literal secret wherever its schema allows one: a provider's own ``apiKey`` and
    ``headers``, a ``models`` entry's ``headers``, and a ``modelOverrides`` entry's ``headers`` (Pi's own
    reference says a header's values "resolve like apiKey"). A filter that looked only at the provider's
    own level would write a model-level ``Authorization`` header into the scratch ``models.json`` -- a
    second copy of a secret, in a home ``--keep`` prints and leaves on disk.
    """

    def test_nested_definitions_are_scrubbed_and_the_key_is_an_env_reference(self) -> None:
        host = Path(tempfile.mkdtemp(prefix="ccc-pi-seed-host-")).resolve()
        self.addCleanup(shutil.rmtree, host, ignore_errors=True)
        home = Path(tempfile.mkdtemp(prefix="ccc-pi-seed-home-")).resolve()
        self.addCleanup(shutil.rmtree, home, ignore_errors=True)
        (host / "models.json").write_text(json.dumps({"providers": {
            "probe": {
                "apiKey": "sk-literal-provider-secret",
                "baseUrl": "https://example.invalid",
                "headers": {"Authorization": "Bearer a-provider-header-secret"},
                "models": [{"id": "probe-model", "baseUrl": "https://example.invalid",
                            "headers": {"Authorization": "Bearer a-model-header-secret"}}],
                "modelOverrides": {"probe-model": {"headers": {"x-api-key": "an-override-secret"}}},
            },
            "unneeded": {"apiKey": "an-unneeded-secret"},
        }}), encoding="utf-8")

        seeded, left_out, refused = NATIVE_CHECK.seed_pi_home(home, host, ["probe"])

        self.assertEqual(seeded, ["probe"], seeded)
        self.assertEqual(left_out, ["unneeded"], left_out)
        self.assertEqual(refused, [], refused)
        document = json.loads((home / "models.json").read_text(encoding="utf-8"))
        probe = document["providers"]["probe"]
        self.assertEqual(probe["apiKey"], "$PROBE_API_KEY", probe)
        self.assertEqual(probe["models"],
                         [{"id": "probe-model", "baseUrl": "https://example.invalid"}], probe)
        self.assertEqual(probe["modelOverrides"], {"probe-model": {}}, probe)
        # A provider the run does not need is left out entirely: its definitions (and every credential
        # in them) never reach the scratch document.
        self.assertEqual(sorted(document["providers"]), ["probe"], document)
        for secret in ("sk-literal-provider-secret", "a-provider-header-secret",
                       "a-model-header-secret", "an-override-secret", "an-unneeded-secret"):
            self.assertNotIn(secret, json.dumps(document), secret)

    def test_a_key_reference_survives_and_a_header_reference_does_not(self) -> None:
        """The two fields' rules are different on purpose, and both are the shipped ones: the document's
        ``apiKey`` is re-spelled as the ``$ENV`` reference the seeded home resolves its credential from
        (dropping the host's literal or ``!command`` value either way), while a ``headers`` object is
        dropped at every level, reference or not, exactly as the provider's own ``headers`` have been."""
        host = Path(tempfile.mkdtemp(prefix="ccc-pi-seed-host-")).resolve()
        self.addCleanup(shutil.rmtree, host, ignore_errors=True)
        home = Path(tempfile.mkdtemp(prefix="ccc-pi-seed-home-")).resolve()
        self.addCleanup(shutil.rmtree, home, ignore_errors=True)
        (host / "models.json").write_text(json.dumps({"providers": {"probe": {
            "apiKey": "$HOST_NAMED_KEY",
            "headers": {"Authorization": "$A_HOST_HEADER_REFERENCE"},
            "models": [{"id": "probe-model", "headers": {"Authorization": "$HOST_NAMED_HEADER"}}],
        }}}), encoding="utf-8")

        NATIVE_CHECK.seed_pi_home(home, host, ["probe"])

        document = json.loads((home / "models.json").read_text(encoding="utf-8"))
        probe = document["providers"]["probe"]
        self.assertEqual(probe["apiKey"], "$HOST_NAMED_KEY", document)
        self.assertNotIn("headers", probe, document)
        self.assertEqual(probe["models"], [{"id": "probe-model"}], document)
        for reference in ("A_HOST_HEADER_REFERENCE", "HOST_NAMED_HEADER"):
            self.assertNotIn(reference, json.dumps(document), reference)


class SeedPiHomeRefusesACredentialBearingEndpoint(unittest.TestCase):
    """A provider whose endpoint URL carries a credential is not copied, at any depth.

    The scrubber drops a definition's credential *fields*; an endpoint is not one -- it is the address the
    harness itself would call -- so rewriting it would send the run somewhere the host did not name, and
    copying it as it stands would write a second copy of a secret into the scratch ``models.json`` (and
    into the directory ``--keep`` prints and leaves on disk). The provider is left out whole, the same
    policy the Codex checker applies to a provider's ``base_url``, and the run's own report names it.
    """

    SHAPES = {
        "userinfo": "https://user:sk-endpoint-secret@example.invalid/v1",
        "query": "https://example.invalid/v1?token=sk-endpoint-secret",
        "fragment": "https://example.invalid/v1#token=sk-endpoint-secret",
    }

    def seed(self, provider: dict) -> tuple[list[str], list[str], list[str], Path]:
        host = Path(tempfile.mkdtemp(prefix="ccc-pi-endpoint-host-")).resolve()
        self.addCleanup(shutil.rmtree, host, ignore_errors=True)
        home = Path(tempfile.mkdtemp(prefix="ccc-pi-endpoint-home-")).resolve()
        self.addCleanup(shutil.rmtree, home, ignore_errors=True)
        (host / "models.json").write_text(json.dumps({"providers": {"probe": provider}}),
                                          encoding="utf-8")
        seeded, left_out, refused = NATIVE_CHECK.seed_pi_home(home, host, ["probe"])
        return seeded, left_out, refused, home

    def test_every_url_shape_and_level_is_refused_whole(self) -> None:
        # Every branch of `credential_free_url` (userinfo, query, fragment) at both levels a definition
        # can name an endpoint at, because either half alone would stay green with the other removed.
        for shape, url in self.SHAPES.items():
            for level in ("the provider's own baseUrl", "a models entry's baseUrl"):
                with self.subTest(credential_in=shape, at=level):
                    provider = {"baseUrl": "https://example.invalid", "apiKey": "$PROBE_API_KEY",
                                "models": [{"id": "probe-model"}]}
                    if level == "the provider's own baseUrl":
                        provider["baseUrl"] = url
                    else:
                        provider["models"] = [{"id": "probe-model", "baseUrl": url}]
                    seeded, left_out, refused, home = self.seed(provider)
                    self.assertEqual(seeded, [], f"a provider holding a credential was copied: {seeded}")
                    self.assertEqual(left_out, [], left_out)
                    self.assertEqual(refused, ["probe"], refused)
                    self.assertFalse((home / "models.json").exists(),
                                     "the refused provider still reached a seeded models.json")
                    self.assertNotIn("sk-endpoint-secret", json.dumps(seeded), seeded)

    def test_a_credential_free_endpoint_is_copied(self) -> None:
        """The other side of the rule, so the cases above cannot pass by refusing every provider: an
        endpoint with no userinfo, query or fragment is copied as it stands."""
        seeded, left_out, refused, home = self.seed({"baseUrl": "https://example.invalid/v1",
                                                     "apiKey": "$PROBE_API_KEY"})
        self.assertEqual(seeded, ["probe"], seeded)
        self.assertEqual((left_out, refused), ([], []), (left_out, refused))
        provider = json.loads((home / "models.json").read_text(encoding="utf-8"))["providers"]["probe"]
        self.assertEqual(provider["baseUrl"], "https://example.invalid/v1", provider)


class ModelVisibleHistoryWalk(unittest.TestCase):
    """``model_visible_roles`` walks the file's own ``parentId`` chain, not its file order.

    Measured on the harness's own loader: it starts at the file's last entry, follows ``parentId`` back to
    the root and rebuilds the reversed path, so an entry no later record hangs off is recorded history and
    not context. The flat reading -- take the latest compaction in file order, then every message after it,
    off the path or not -- is only accidentally right for a single-chain file, and both halves of the walk
    are pinned here: a compaction off the last entry's path must not report a ``compactionSummary``, and a
    branch hanging off a path entry must not be folded into the context.
    """

    def test_a_compaction_and_a_branch_off_the_last_entrys_path_are_not_context(self) -> None:
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-walk-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        session = scratch / "session.jsonl"
        # The last entry's path is root -> user -> assistant -> last: the compaction entry, the turn after
        # it and the branch entry all hang off that path's assistant, so no later record names them.
        session.write_text("\n".join([
            json.dumps({"type": "session", "id": "header"}),
            json.dumps({"type": "message", "id": "u", "parentId": None,
                        "message": {"role": "user"}}),
            json.dumps({"type": "message", "id": "a1", "parentId": "u",
                        "message": {"role": "assistant"}}),
            json.dumps({"type": "compaction", "id": "c", "parentId": "a1"}),
            json.dumps({"type": "message", "id": "u2", "parentId": "c",
                        "message": {"role": "user"}}),
            json.dumps({"type": "message", "id": "a2", "parentId": "u2",
                        "message": {"role": "assistant"}}),
            json.dumps({"type": "message", "id": "branch", "parentId": "a1",
                        "message": {"role": "assistant"}}),
            json.dumps({"type": "message", "id": "last", "parentId": "a1",
                        "message": {"role": "assistant"}}),
        ]) + "\n", encoding="utf-8")
        self.assertEqual(NATIVE_CHECK.model_visible_roles(session), ["user", "assistant", "assistant"])

    def test_a_compaction_on_the_path_is_still_a_boundary(self) -> None:
        # The other half, so the walk is not merely "never report a compaction": when the last entry does
        # hang off the compaction, the summary is reported and only the messages after it on the path.
        scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-walk-")).resolve()
        self.addCleanup(shutil.rmtree, scratch, ignore_errors=True)
        session = scratch / "session.jsonl"
        session.write_text("\n".join([
            json.dumps({"type": "session", "id": "header"}),
            json.dumps({"type": "message", "id": "u", "parentId": None,
                        "message": {"role": "user"}}),
            json.dumps({"type": "message", "id": "a1", "parentId": "u",
                        "message": {"role": "assistant"}}),
            json.dumps({"type": "compaction", "id": "c", "parentId": "a1"}),
            json.dumps({"type": "message", "id": "u2", "parentId": "c",
                        "message": {"role": "user"}}),
            json.dumps({"type": "message", "id": "a2", "parentId": "u2",
                        "message": {"role": "assistant"}}),
        ]) + "\n", encoding="utf-8")
        self.assertEqual(NATIVE_CHECK.model_visible_roles(session),
                         ["compactionSummary", "user", "assistant"])


if __name__ == "__main__":
    unittest.main()
