#!/usr/bin/env python3
"""Source-direction framing and evidence tests for `.harness/opencode-native-check.py`."""

from __future__ import annotations

import contextlib
import copy
import io
import json
import os
import shlex
import subprocess
import tempfile
import unittest
from pathlib import Path, PureWindowsPath
from unittest import mock

from opencode_test_helpers import (
    ANSWER,
    NATIVE_CHECK,
    NATIVE_COMMON,
    OPENCODE,
    PATH_FLAVOURS,
    SCRIPTS,
    SESSION,
    TURN_OUTPUT_MARKER,
    UNKNOWN,
    codex_invocation,
    completed,
    conversion_report_of,
    document,
    invocation,
    load_native_check,
    recorded,
    rollout_records_of,
    turn_target,
    vector_check,
)



# --- goal 0008's source direction (opencode-to-codex) ------------------------------------------------


class SourceDirectionFraming(unittest.TestCase):
    """The source direction needs *both* harnesses: the OpenCode binary writes the source store (only its
    own importer can plant a session) and Codex is the target whose loader answers. A host missing either
    is an INCOMPLETE run naming which, never a pass."""

    def test_a_missing_codex_binary_is_incomplete_and_runs_no_check(self) -> None:
        def which(name):
            return None if name == "codex" else ("/usr/local/bin/go" if name == "go" else "/bin/opencode")

        with mock.patch.object(NATIVE_CHECK.shutil, "which", side_effect=which):
            with recorded() as results:
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    code = NATIVE_CHECK.main(["--direction", NATIVE_CHECK.SOURCE_DIRECTION,
                                              "--opencode", "opencode"])
        printed = stdout.getvalue()
        self.assertEqual(code, 2, printed)
        self.assertIn("RESULT: INCOMPLETE", printed)
        self.assertIn("0 check(s) ran", printed)
        self.assertIn("codex", printed)
        self.assertEqual(list(results), [])

    def test_an_unknown_direction_is_refused(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit) as raised:
                NATIVE_CHECK.main(["--direction", "opencode-to-claude"])
        self.assertEqual(raised.exception.code, 2,
                         "a direction this check does not verify must not be accepted")

    def test_the_committed_fixture_is_the_source_document(self) -> None:
        """The fixture's own bytes are what this direction plants and compares against, so a fixture edit
        that dropped a member the comparison asks about has to fail a case here rather than silently
        narrow what the native run checks."""
        root = Path(__file__).resolve().parents[2]
        document = NATIVE_CHECK.fixture_document(root / NATIVE_CHECK.FIXTURE_ROOT
                                                 / NATIVE_CHECK.OPENCODE_SOURCE_FIXTURE)
        self.assertEqual((document.get("info") or {}).get("id"), NATIVE_CHECK.OPENCODE_SOURCE_SESSION)
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_names"], ["read"])
        self.assertEqual(len(evidence["call_results"]), 1)
        self.assertEqual(evidence["call_result_owners"], ["0"],
                         "the fixture's one result is not read under its own call")
        self.assertEqual(len(evidence["user_texts"]), 2)
        # The assistant side is the reader's own rendering of each record, byte for byte: a fixture edit
        # that dropped the reasoning part, or an extractor that stopped building the rendering, fails here.
        self.assertEqual(evidence["assistant_texts"], [
            "[Thinking]\nThe grep hit is maxBackoffSeconds = 30 in internal/retry/config.go.\n"
            "[/Thinking]\nThe cap is `maxBackoffSeconds = 30` in internal/retry/config.go.",
            "Four attempts, and thirty seconds of backoff between them.",
        ])

    def test_a_default_fixture_naming_another_session_is_refused(self) -> None:
        """The committed fixture is the identity this direction knows: a regenerated fixture whose id
        drifted would plant a session the direction line names wrongly, so the run refuses before the
        harness is asked to import anything (``--source`` names a document of the caller's own, and is not
        held to this identity)."""
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            (root / "opencode").mkdir()
            (root / "opencode" / "other.json").write_text(json.dumps({
                "info": {"id": "ses_someone_elses_fixture", "time": {"created": 1, "updated": 1}},
                "messages": []}), encoding="utf-8")
            stdout, stderr = io.StringIO(), io.StringIO()
            with mock.patch.object(NATIVE_CHECK, "FIXTURE_ROOT", "."), \
                 mock.patch.object(NATIVE_CHECK, "OPENCODE_SOURCE_FIXTURE", "opencode/other.json"), \
                 recorded() as results, \
                 contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
                code = NATIVE_CHECK.run_source_direction(
                    mock.Mock(direction=NATIVE_CHECK.SOURCE_DIRECTION, source=None, target_home=None,
                              resume_prompt=None, expect=None),
                    root, "/usr/local/bin/go", "opencode", "codex", root / "scratch")
            self.assertEqual(code, 2, stderr.getvalue())
            self.assertIn("drifted apart", stderr.getvalue())
            self.assertEqual(list(results), [],
                             "a fixture whose identity drifted must be refused before any check runs")

    def test_a_document_without_an_id_is_refused(self) -> None:
        with tempfile.TemporaryDirectory() as scratch:
            path = Path(scratch) / "no-id.json"
            path.write_text('{"info": {}, "messages": []}', encoding="utf-8")
            with self.assertRaises(SystemExit):
                NATIVE_CHECK.fixture_document(path)

    def test_a_document_with_an_unmodelled_message_kind_is_refused_before_planting(self) -> None:
        """The comparison's own refusal, driven through the direction: a document carrying a ``shell``
        record -- a kind whose command and tool evidence the comparison holds no member for -- stops the run
        at exit 2 naming the kind, with the harness never asked to import anything (so no session this run
        would have to remove is ever published)."""
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            (root / "opencode").mkdir()
            (root / "opencode" / "shell.json").write_text(json.dumps({
                "info": {"id": NATIVE_CHECK.OPENCODE_SOURCE_SESSION, "time": {"created": 1, "updated": 1}},
                "messages": [{"id": "msg_1", "type": "shell", "command": "ls",
                              "callID": "call_1", "time": {"completed": 1}}]}), encoding="utf-8")
            stdout, stderr = io.StringIO(), io.StringIO()
            with mock.patch.object(NATIVE_CHECK, "FIXTURE_ROOT", "."), \
                 mock.patch.object(NATIVE_CHECK, "OPENCODE_SOURCE_FIXTURE", "opencode/shell.json"), \
                 mock.patch.object(NATIVE_CHECK, "ask_opencode") as ask, \
                 recorded() as results, \
                 contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
                code = NATIVE_CHECK.run_source_direction(
                    mock.Mock(direction=NATIVE_CHECK.SOURCE_DIRECTION, source=None, target_home=None,
                              resume_prompt=None, expect=None),
                    root, "/usr/local/bin/go", "opencode", "codex", root / "scratch")
            self.assertEqual(code, 2, stderr.getvalue())
            self.assertIn("'shell'", stderr.getvalue())
            self.assertEqual(list(results), [],
                             "a document the comparison refuses must be refused before any check runs")
            ask.assert_not_called()

    def test_a_planting_that_the_readers_own_answer_does_not_confirm_is_not_published(self) -> None:
        refused = completed(stderr=f"Session not found: {NATIVE_CHECK.OPENCODE_SOURCE_SESSION}\n",
                            returncode=1)
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[completed(returncode=1), refused]):
            published, detail = NATIVE_CHECK.plant_fixture(
                "opencode", Path("/data"), Path(scratch) / "fixture.json", Path(scratch),
                NATIVE_CHECK.OPENCODE_SOURCE_SESSION)
        self.assertFalse(published, detail)

    def test_a_planting_whose_process_failed_after_committing_is_reconciled(self) -> None:
        """The route's own reconciliation, in this direction's planting: an import whose process overran
        its deadline after the harness committed the session leaves the harness's own reader as the next
        answer, and the run may convert what that reader holds."""
        overran = completed(stderr="timed out after 300s: opencode session import …\n", returncode=-1)
        answered = completed(stdout=json.dumps({"info": {"id": NATIVE_CHECK.OPENCODE_SOURCE_SESSION},
                                                "messages": []}))
        with tempfile.TemporaryDirectory() as scratch, \
             mock.patch.object(NATIVE_CHECK, "ask_opencode", side_effect=[overran, answered]):
            published, detail = NATIVE_CHECK.plant_fixture(
                "opencode", Path("/data"), Path(scratch) / "fixture.json", Path(scratch),
                NATIVE_CHECK.OPENCODE_SOURCE_SESSION)
        self.assertTrue(published, detail)
        self.assertIn("reader", detail)


class SourceEvidence(unittest.TestCase):
    """The comparison this direction rests on: the fixture document's own bytes against the target's own
    records, both read into the same members. Every case here breaks one member and requires it to be
    reported."""

    def expected(self) -> dict:
        return {"user_texts": ["a prompt"], "call_names": ["read"],
                "call_inputs": ['{"path":"/x"}'], "call_results": ["the file's lines"],
                "call_result_owners": ["0"],
                "assistant_texts": ["[Thinking]\nthe cap is thirty\n[/Thinking]\nthe cap is thirty",
                                    "four attempts"]}

    def rollout(self) -> dict:
        return dict(self.expected())

    def differences(self, **broken) -> list[str]:
        got = self.rollout()
        got.update(broken)
        return NATIVE_CHECK.evidence_differences(self.expected(), got)

    def test_a_target_that_mangled_the_call_or_a_prompt_is_a_difference(self) -> None:
        for label, broken in {
            "a tool name": {"call_names": ["grep"]},
            "a recorded input": {"call_inputs": ['{"path":"/y"}']},
            "a recorded result": {"call_results": ["something else"]},
            "a reassigned result": {"call_result_owners": ["1"]},
            "a user text": {"user_texts": ["another prompt"]},
            "an assistant text": {"assistant_texts": ["four attempts"]},
            "a dropped assistant record": {"assistant_texts": []},
        }.items():
            with self.subTest(case=label):
                self.assertTrue(self.differences(**broken), f"{label} difference was not reported")

    def test_the_rendering_is_what_a_target_must_hold(self) -> None:
        """The reader carries a persisted reasoning trace by rendering it into the record's text, so the
        target's own records hold the rendering -- measured on the installed rollout. A target that wrote
        the record's own words instead has dropped the trace, and nothing is compared by containment: the
        bare text is a difference, not a match."""
        self.assertEqual(self.differences(), [], "a correctly rendered record was reported as a difference")
        self.assertTrue(self.differences(assistant_texts=["the cap is thirty", "four attempts"]),
                        "a target that dropped the reader's rendering was reported as identical")

    def test_a_record_carrying_a_call_is_expected_with_no_text(self) -> None:
        """A record that carries a tool call has no text the source's read establishes: the reader renders a
        trace into ``Content`` and records no trace text and no projection, so nothing separates the
        rendering from the record's own words, and every writer omits the text and counts it
        (``unresolved_dialogue``) while the call and its result travel. Measured on the writer (one text part
        beside one completed tool part): the rollout holds the ``function_call`` and its
        ``function_call_output`` and no assistant message for the record.

        The expectation holds no text for it, which *pins* the omission: a target that wrote the rendering
        anyway holds an assistant text the read never established and is a difference. The planting's own
        comparison is document against document and keeps the stricter reading -- there the record's text is
        recorded (and a store whose assistant record lost a part must stay a difference)."""
        def mixed(with_text: bool) -> dict:
            parts = ([{"type": "text", "text": "Let me check the policy file too."}] if with_text else []) + [
                {"type": "tool", "name": "read",
                 "state": {"status": "completed", "input": {"path": "/x"},
                           "content": [{"type": "text", "text": "the file's lines"}]}}]
            return {"type": "assistant", "content": parts}

        document = {"messages": [mixed(with_text=True),
                                 {"type": "assistant", "content": [
                                     {"type": "reasoning", "text": "the cap is thirty"},
                                     {"type": "text", "text": "the cap is thirty"}]}]}
        recorded = NATIVE_CHECK.opencode_document_evidence(document)
        written = NATIVE_CHECK.opencode_written_evidence(document)
        rendering = "[Thinking]\nthe cap is thirty\n[/Thinking]\nthe cap is thirty"
        self.assertEqual(recorded["assistant_texts"], ["Let me check the policy file too.", rendering],
                         "the planting's own reading dropped a text the document records")
        self.assertEqual(written["assistant_texts"], [rendering],
                         "the written reading kept the text of a record that carries a call")
        for member in ("call_names", "call_inputs", "call_results", "call_result_owners"):
            self.assertEqual(written[member], recorded[member],
                             f"the two readings differ in {member}, which they must not")

        # A conversion's own answer for the document: the call, its recorded result, and the second
        # record's text -- and no message for the mixed record's text.
        rollout = {"user_texts": [], "call_names": ["read"], "call_inputs": ['{"path":"/x"}'],
                   "call_results": ["the file's lines"], "call_result_owners": ["0"],
                   "assistant_texts": [rendering]}
        self.assertEqual(NATIVE_CHECK.evidence_differences(written, rollout), [],
                         "a conversion that omits the unestablished text was reported as a difference")
        self.assertTrue(NATIVE_CHECK.evidence_differences(
            written, {**rollout, "assistant_texts": ["Let me check the policy file too.", rendering]}),
            "a target that wrote the mixed record's text was reported as identical")
        self.assertTrue(NATIVE_CHECK.evidence_differences(
            written, {**rollout, "call_names": []}),
            "a target that dropped the call the record carries was reported as identical")

    def test_a_second_output_for_one_call_is_a_difference(self) -> None:
        """A completed OpenCode tool part yields the part's own ``time.ran`` as a second, textless event;
        a target that wrote it as another output holds a tool output the source never recorded."""
        self.assertTrue(self.differences(call_results=["the file's lines", ""]),
                        "a textless progress event written as a second output was not reported")

    def test_an_output_reassigned_to_another_call_is_a_difference(self) -> None:
        """The finding the detached result list could not see: a two-call document whose target reassigns
        the recorded outputs to the wrong calls. **Same count, same order, same texts** -- only the
        ``call_id`` each output is written under moves -- so a comparison of detached result lists answers
        "identical", and the pairing member (``call_result_owners``) is what reports it. Both extractors are
        driven, not a hand-built dict: the document through ``opencode_written_evidence`` and the rollout
        through ``rollout_records_of``/``rollout_evidence``, which is the pairing a reader of the file
        makes."""
        document = {"messages": [
            {"type": "user", "text": "a prompt", "files": []},
            {"type": "assistant", "content": [
                {"type": "tool", "id": "call_a", "name": "read",
                 "state": {"status": "completed", "input": {"path": "/a"},
                           "content": [{"type": "text", "text": "A's lines"}]}},
                {"type": "tool", "id": "call_b", "name": "grep",
                 "state": {"status": "completed", "input": {"pattern": "x"},
                           "content": [{"type": "text", "text": "B's lines"}]}}]}]}
        expected = NATIVE_CHECK.opencode_written_evidence(document)
        records = rollout_records_of(document)
        self.assertEqual(expected["call_result_owners"], ["0", "1"],
                         "the source's own reading does not pair each result with its call")
        self.assertEqual(NATIVE_CHECK.evidence_differences(expected, NATIVE_CHECK.rollout_evidence(records)),
                         [], "the case's own rollout is not what a conversion writes")

        def with_owners(owners: list[str]) -> list[dict]:
            """The same records, each output written under the call ``owners`` names at its place -- the
            order, the texts and the count are the ones the conversion wrote."""
            mutated: list[dict] = []
            index = 0
            for record in records:
                payload = dict(record["payload"])
                if payload.get("type") == "function_call_output":
                    payload["call_id"] = owners[index]
                    index += 1
                mutated.append({**record, "payload": payload})
            return mutated

        for case, owners in {"both outputs claimed by the first call": ["call_a", "call_a"],
                             "the two outputs' owners swapped": ["call_b", "call_a"]}.items():
            with self.subTest(case=case):
                got = NATIVE_CHECK.rollout_evidence(with_owners(owners))
                self.assertEqual(got["call_results"], expected["call_results"],
                                 "the case moved a text, not only the ownership")
                self.assertEqual(got["call_names"], expected["call_names"])
                differences = NATIVE_CHECK.evidence_differences(expected, got)
                self.assertTrue(any("owner" in difference for difference in differences),
                                f"{case} was not reported: {differences}")
        self.assertEqual(
            NATIVE_CHECK.rollout_evidence(with_owners(["call_a", "call_a"]))["call_result_owners"],
            ["0", NATIVE_CHECK.CALL_RESULT_UNOWNED],
            "an output no unmatched call record answers is not read as unowned")

    def test_a_document_that_lost_the_reasoning_part_is_a_difference(self) -> None:
        """The planting's own comparison is document against document: a store whose assistant record lost
        the reasoning part renders a different text, and that is a difference even where the record's own
        words survived intact."""
        document = {"messages": [{"type": "assistant", "content": [
            {"type": "reasoning", "text": "the cap is thirty"},
            {"type": "text", "text": "the cap is thirty"}]}]}
        without = {"messages": [{"type": "assistant", "content": [
            {"type": "text", "text": "the cap is thirty"}]}]}
        self.assertTrue(NATIVE_CHECK.evidence_differences(
            NATIVE_CHECK.opencode_document_evidence(document),
            NATIVE_CHECK.opencode_document_evidence(without)))

    def test_the_tool_input_is_compared_as_a_value(self) -> None:
        """Measured: a Codex rollout writes a call's arguments as a JSON string and the harness's own store
        keeps the parsed value, so the comparison reads the value -- the key order and the whitespace are
        who wrote it, not what it says."""
        self.assertEqual(NATIVE_CHECK.canonical_json_value('{"a": 1, "b": 2}'),
                         NATIVE_CHECK.canonical_json_value({"b": 2, "a": 1}))

    def test_the_expectation_holds_what_a_conversion_writes_for_an_open_call(self) -> None:
        """A ``pending``/``streaming`` part's input is blanked by the read and written as ``{}`` by each
        writer (counted ``empty_tool_inputs``), and no result is written while the part is open: an
        expectation holding the document's own member would report a difference that is not one."""
        document = {"messages": [{"type": "assistant", "content": [{
            "type": "tool", "name": "read",
            "state": {"status": "streaming", "input": {"path": "/x"}}}]}]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_inputs"], ["{}"])
        self.assertEqual(evidence["call_results"], [])
        settled = {"user_texts": [], "call_names": ["read"], "call_inputs": ["{}"],
                   "call_results": [], "call_result_owners": [], "assistant_texts": []}
        self.assertEqual(NATIVE_CHECK.evidence_differences(evidence, settled), [],
                         "the empty object a writer holds for an open call was reported as a difference")

    def test_the_structured_attachment_is_expected_only_for_the_read_tool(self) -> None:
        """The reader appends a part's structured UTF-8 content only where the part's own name is ``read``
        (``internal/parser``'s ``openCodeV2ToolCall``), so the expectation has to gate on the name too: a
        target that wrote exactly what the reader answered for a ``grep`` part is not a difference."""
        def part(name: str) -> dict:
            return {"type": "tool", "name": name, "state": {
                "status": "completed", "input": {"path": "/x"},
                "content": [{"type": "text", "text": "the file's lines"}],
                "structured": {"encoding": "utf8", "content": "38: // policy.go"}}}

        for name, expected_text in (("read", "the file's lines\n38: // policy.go"),
                                    ("grep", "the file's lines")):
            with self.subTest(tool=name):
                document = {"messages": [{"type": "assistant", "content": [part(name)]}]}
                evidence = NATIVE_CHECK.opencode_document_evidence(document)
                self.assertEqual(evidence["call_results"], [expected_text])
                settled = {"user_texts": [], "call_names": [name], "call_inputs": ['{"path":"/x"}'],
                           "call_results": [expected_text], "call_result_owners": ["0"],
                           "assistant_texts": []}
                self.assertEqual(NATIVE_CHECK.evidence_differences(evidence, settled), [])

    def test_a_part_carrying_a_file_block_is_expected_as_the_parsers_own_encoding(self) -> None:
        """A part whose content carries a ``file`` block is answered by the carried parser as its own block
        *encoding*: the blocks' text moves into a JSON array, the event carries that array as its content,
        the read hands it on as decoded text (``internal/ccc/reader.go``'s result events) and every writer
        writes those bytes verbatim -- measured end to end on this host against OpenCode 2.2.5 and Codex
        0.170.0: a planted document of exactly this shape installs a rollout whose
        ``function_call_output`` holds this encoding, byte for byte.

        The expectation holds the same bytes (``opencode_result_block_json``), which is what makes a
        faithful conversion *not* a difference -- the pre-fix expectation held no text there and reported
        the rollout's own output as one -- and what makes a conversion that wrote a text of its own (or
        nothing) a difference. Both readings of the document hold it: what the document records and what a
        conversion writes are the same member for this shape, and the planting's document-against-document
        comparison uses it too."""
        document = {"messages": [{"type": "assistant", "content": [{
            "type": "tool", "name": "read",
            "state": {"status": "completed", "input": {"path": "/x"},
                      "content": [{"type": "file", "uri": "file:///x", "mime": "text/plain"},
                                  {"type": "text", "text": "the file's lines"}]}}]}]}
        encoded = ('[{"mime":"text/plain","type":"file","uri":"file:///x"},'
                   '{"text":"the file\'s lines","type":"text"}]')
        for reading in (NATIVE_CHECK.opencode_document_evidence, NATIVE_CHECK.opencode_written_evidence):
            with self.subTest(reading=reading.__name__):
                self.assertEqual(reading(document)["call_results"], [encoded],
                                 "the expectation does not hold the parser's own encoding")
        settled = {"user_texts": [], "call_names": ["read"], "call_inputs": ['{"path":"/x"}'],
                   "call_results": [encoded], "call_result_owners": ["0"], "assistant_texts": []}
        self.assertEqual(NATIVE_CHECK.evidence_differences(NATIVE_CHECK.opencode_written_evidence(document),
                                                           settled), [],
                         "a conversion holding the parser's own encoding was reported as a difference")
        for broken in ({"call_results": ["the file's lines"], "call_result_owners": ["0"]},
                       {"call_results": [], "call_result_owners": []}):
            with self.subTest(case=broken["call_results"]):
                self.assertTrue(NATIVE_CHECK.evidence_differences(
                    NATIVE_CHECK.opencode_written_evidence(document), {**settled, **broken}),
                    "a target that did not hold the encoding was reported as identical")

    def test_the_planting_comparison_reads_the_encoding_too(self) -> None:
        """The planting's document-against-document comparison carries the same member, so it compares the
        encoding's bytes rather than skipping the part: a store whose part records a different text inside
        the block encoding -- the harness's own importer is a store's only writer -- is a difference, and so
        is a store whose part lost its file block and answers a plain text instead. An expectation that
        answered no text for such a part would hold two empty members here and report both as identical."""
        def document(content: list[dict]) -> dict:
            return {"messages": [{"type": "assistant", "content": [{
                "type": "tool", "name": "read",
                "state": {"status": "completed", "input": {"path": "/x"}, "content": content}}]}]}

        file_block = {"type": "file", "uri": "file:///x", "mime": "text/plain"}
        checked = document([file_block, {"type": "text", "text": "the file's lines"}])
        self.assertEqual(NATIVE_CHECK.evidence_differences(
            NATIVE_CHECK.opencode_document_evidence(checked),
            NATIVE_CHECK.opencode_document_evidence(checked)), [])
        for case, other in {
            "a text inside the encoding": document([file_block, {"type": "text", "text": "another line"}]),
            "a lost file block": document([{"type": "text", "text": "the file's lines"}]),
        }.items():
            with self.subTest(case=case):
                self.assertTrue(NATIVE_CHECK.evidence_differences(
                    NATIVE_CHECK.opencode_document_evidence(checked),
                    NATIVE_CHECK.opencode_document_evidence(other)),
                    f"{case} was not reported as a difference")

    def test_the_encoding_mirrors_the_parsers_own_json_bytes(self) -> None:
        """The mirror of the carried parser's own ``json.Marshal(blocks, json.Deterministic(true))``
        (``internal/parser``'s ``openCodeV2ToolCall``), pinned against the bytes measured on this host
        through that call rather than against Python's encoder: every code point below ``0x20`` -- ``\\b``,
        ``\\t``, ``\\n``, ``\\f``, ``\\r`` by their short escapes and the remaining twenty-seven as
        lowercase ``\\u00xx`` -- and then a space, ``\\x7f``, ``<``, ``>``, ``&``, ``U+2028``, ``U+2029``
        and non-ASCII literal, because that encoder escapes neither HTML nor DEL. Python's own ``json.dumps``
        differs on exactly these bytes (it writes ``\\b``/``\\f`` as ``\\u0008``/``\\u000c`` and escapes
        ``<``/``>``/``&``), which is why the expectation carries its own encoder; the members' order is the
        encoder's own too -- byte-lexicographic by name, measured as ``{"":"e","A":"a","a":"b","a-":"c",
        "a1":"d",...}` -- and the array carries no whitespace."""
        short = {0x08: "\\b", 0x09: "\\t", 0x0A: "\\n", 0x0C: "\\f", 0x0D: "\\r"}
        for code in range(0x20):
            with self.subTest(code=code):
                fallback = f"\\u{code:04x}"  # outside the f-string: 3.11 forbids a backslash in one
                self.assertEqual(NATIVE_CHECK.go_json_string(chr(code)),
                                 f'"{short.get(code, fallback)}"')
        for character in (" ", "\x7f", "<", ">", "&", "'", "\u2028", "\u2029", "\u00e9", "\u4e2d",
                          "\U0001F600"):
            with self.subTest(character=character):
                self.assertEqual(NATIVE_CHECK.go_json_string(character), f'"{character}"')
        self.assertEqual(NATIVE_CHECK.opencode_go_json(
            [{"uri": "u", "type": "file", "mime": "m", "name": "n"}]),
            '[{"mime":"m","name":"n","type":"file","uri":"u"}]',
            "the block's members are not in their names' own order")

    def test_an_inline_image_block_is_encoded_in_the_readers_own_members(self) -> None:
        """A ``file`` block whose uri carries the ``data:image/`` prefix is the one shape the parser
        rewrites before encoding it: ``type`` becomes ``input_image`` and ``image_url`` the uri, with the
        ``uri`` member gone -- and *nothing else* moves, because the rewrite is those two members alone
        (``internal/parser``'s ``openCodeV2ToolCall``): a recorded ``mime`` and ``name`` stay on the block.
        The prefix is compared the way the parser's ``strings.EqualFold`` compares it (case-insensitively),
        and a uri that only looks like one (an image MIME with a plain uri) keeps the file shape."""
        def encoded(uri: str, name: str = "", mime: str = "image/png") -> str:
            content: dict = {"type": "file", "uri": uri, "mime": mime}
            if name:
                content["name"] = name
            return NATIVE_CHECK.opencode_tool_state_text({"type": "tool", "name": "read", "state": {
                "status": "completed", "input": {"path": "/x"}, "content": [content]}})

        self.assertEqual(encoded("DATA:IMAGE/png;base64,AAAA", "shot.png"),
                         '[{"image_url":"DATA:IMAGE/png;base64,AAAA","mime":"image/png",'
                         '"name":"shot.png","type":"input_image"}]')
        self.assertEqual(encoded("data:image/jpeg;base64,BBBB"),
                         '[{"image_url":"data:image/jpeg;base64,BBBB","mime":"image/png",'
                         '"type":"input_image"}]',
                         "the image shape must not be reshaped into other members")
        self.assertEqual(encoded("file:///x", "shot.png"),
                         '[{"mime":"image/png","name":"shot.png","type":"file","uri":"file:///x"}]')
        self.assertEqual(encoded("", "shot.png"),
                         '[{"mime":"image/png","name":"shot.png","type":"file","uri":""}]')

    def test_the_structured_content_and_error_message_follow_as_text_blocks(self) -> None:
        """The parser appends the ``read`` tool's structured UTF-8 content and an errored part's recorded
        ``error.message`` through the same ``appendText`` the content's own blocks go through, so with a
        ``file`` block present both arrive as *text blocks* after the content's own blocks, in that order --
        not as the joined text the file-less shape answers. Measured limit of this case's own arm: the
        harness's importer refuses a document carrying an errored tool part (`Failed to import session: Bad
        Request`, measured on 2.2.5), so a planted run cannot carry this shape and the ordering here is
        pinned at the expectation's level, like the other reader rules this comparison mirrors."""
        part = {"type": "tool", "name": "read", "state": {
            "status": "error", "input": {"path": "/x"},
            "content": [{"type": "file", "uri": "file:///x", "mime": "text/plain"}],
            "structured": {"encoding": "utf8", "content": "38: // policy.go"},
            "error": {"message": "boom"}}}
        self.assertEqual(
            NATIVE_CHECK.opencode_tool_state_text(part),
            '[{"mime":"text/plain","type":"file","uri":"file:///x"},'
            '{"text":"38: // policy.go","type":"text"},{"text":"boom","type":"text"}]')

    def test_an_errored_result_is_expected_because_the_writers_write_its_text(self) -> None:
        """The reader answers a result for an errored part as well as a completed one (its own switch) and
        the writers write its text; only the *outcome* is a counted loss (``tool_result_outcomes``)."""
        document = {"messages": [{"type": "assistant", "content": [{
            "type": "tool", "name": "shell",
            "state": {"status": "error", "input": {"command": "false"},
                      "content": [{"type": "text", "text": "exit status 1"}]}}]}]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_results"], ["exit status 1"])

    def test_an_empty_text_block_is_part_of_the_recorded_result(self) -> None:
        """The reader appends *every* ``text`` block of a part's terminal content, an empty one included
        (``internal/parser``'s ``openCodeV2ToolCall`` calls its own ``appendText`` unconditionally), and a
        conversion writes that joined text verbatim: measured on this host through the carried reader, a
        document whose part records ``[{"type":"text","text":""},{"type":"text","text":"read 12 lines"}]``
        makes the reader answer ``"\\nread 12 lines"`` (the reviewer measured the same shape end to end
        through the installed harness). An expectation that dropped the empty block would report a
        faithful conversion as a difference."""
        document = {"messages": [{"type": "assistant", "content": [{
            "type": "tool", "name": "read",
            "state": {"status": "completed", "input": {"path": "/x"},
                      "content": [{"type": "text", "text": ""},
                                  {"type": "text", "text": "read 12 lines"}]}}]}]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_results"], ["\nread 12 lines"])
        settled = {"user_texts": [], "call_names": ["read"], "call_inputs": ['{"path":"/x"}'],
                   "call_results": ["\nread 12 lines"], "call_result_owners": ["0"],
                   "assistant_texts": []}
        self.assertEqual(NATIVE_CHECK.evidence_differences(evidence, settled), [])

    def test_the_error_message_is_part_of_an_errored_result(self) -> None:
        """The reader's own errored branch appends the part's recorded ``state.error.message`` to the
        result text, and a ``shell``/``bash`` part whose recorded exit is nonzero takes that branch even
        when its status is ``completed`` (the reader's own ``shellFailed`` arm): both are text a target
        holds, so the expectation holds them; an exit that reads as zero cites no message."""
        def part(**state: object) -> dict:
            state.setdefault("input", {"command": "false"})
            return {"type": "tool", "name": "bash", "state": state}

        document = {"messages": [{"type": "assistant", "content": [
            part(status="error", content=[{"type": "text", "text": "exit 1"}], error={"message": "boom"}),
            part(status="completed", metadata={"exit": 1}, error={"message": "still boom"}),
            part(status="completed", metadata={"exit": 0}, error={"message": "not cited"}),
            part(status="completed", metadata={"exit": 1}),
            part(status="completed", structured={"exit": "2"}, error={"message": "from structured"})]}]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_results"], ["exit 1\nboom", "still boom", "from structured"])

    def test_a_user_message_with_files_is_expected_as_the_reader_renders_it(self) -> None:
        """The reader renders a user record's ``files`` into its own text -- ``[Attachment: <name>]`` with
        the name falling back to the recorded MIME type, and a ``text/*`` payload's decoded text under it
        where the member decodes to non-empty valid UTF-8 -- and a conversion carries that rendering as the
        prompt (measured: ``aGVsZA==`` decodes to ``held``; invalid base64 and an empty payload add
        nothing): an expectation holding only the message's own ``text`` would report a faithful conversion
        as a difference."""
        document = {"messages": [
            {"type": "user", "text": "look at these", "files": [
                {"name": "notes.txt", "mime": "text/plain", "data": "aGVsZA=="},
                {"name": "", "mime": "application/pdf", "data": "AAAA"},
                {"name": "broken.txt", "mime": "text/plain", "data": "not base64!!"}]},
            {"type": "user", "text": "", "files": [
                {"name": "solo", "mime": "text/plain", "data": ""}]},
        ]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["user_texts"], [
            "look at these\n[Attachment: notes.txt]\nheld\n[Attachment: application/pdf]\n"
            "[Attachment: broken.txt]",
            "[Attachment: solo]"])

    def test_a_whitespace_only_user_text_is_expected_with_no_prompt(self) -> None:
        """The reader's own filter drops a record whose content ``strings.TrimSpace`` empties and that
        carries neither tool use nor a compaction boundary -- a user record carries neither -- so the read
        answers no record and a conversion writes no prompt. The trimming is the reader's own and not
        Python's wider ``str.strip``: measured over every code point, Go's space set is Python's
        ``str.isspace`` set minus the information separators ``\\x1c``-``\\x1f``, so a record whose whole
        text is ``"\\x1c"`` *is* a record the read keeps, and the prompt a target holds."""
        document = {"messages": [{"type": "user", "text": "   ", "files": []},
                                 {"type": "user", "text": "\x1c", "files": []}]}
        self.assertEqual(NATIVE_CHECK.opencode_document_evidence(document)["user_texts"], ["\x1c"])

    def test_a_whitespace_only_assistant_text_is_expected_with_no_message(self) -> None:
        """An assistant record whose rendered text is only whitespace is not a message a conversion writes:
        the reader's own ``strings.TrimSpace`` filter drops the record where nothing else keeps it, and
        where token usage keeps it the writer's own whitespace rule still leaves the message out
        (``whitespace_only_dialogue``) -- because the target's own reader would read a blank-after-trimming
        message as no message at all. The membership is that same trimming, Go's own set and not Python's
        wider ``str.strip``: a record whose whole text is the separator ``\x1c`` *is* one the read carries
        and the writer writes, so it is a member."""
        document = {"messages": [
            {"type": "assistant", "content": [{"type": "text", "text": "   "}]},
            {"type": "assistant", "content": [{"type": "text", "text": "\x1c"}]}]}
        self.assertEqual(NATIVE_CHECK.opencode_written_evidence(document)["assistant_texts"], ["\x1c"])

    def test_a_document_with_an_unmodelled_message_kind_is_refused(self) -> None:
        """A ``shell`` record is the kind the reader answers as both a user record (the command) and tool
        evidence (the call and its recorded output) while this comparison holds no member for either: it is
        refused by name rather than compared as a subset."""
        document = {"messages": [{"id": "msg_1", "type": "shell", "command": "ls",
                                  "callID": "call_1", "time": {"completed": 1}}]}
        with self.assertRaises(SystemExit) as raised:
            NATIVE_CHECK.opencode_document_evidence(document)
        self.assertIn("'shell'", str(raised.exception))

    def test_a_textless_or_whitespace_only_result_is_expected_with_no_output(self) -> None:
        """A result whose text is empty or whitespace only is counted and left out of the target
        (``empty_tool_results``, ``whitespace_only_tool_results``), so the expectation holds no member for
        it -- an empty string there would be a difference the target cannot avoid."""
        document = {"messages": [{"type": "assistant", "content": [
            {"type": "tool", "name": "read", "state": {"status": "completed", "input": {}, "content": []}},
            {"type": "tool", "name": "read", "state": {"status": "completed", "input": {},
                                                       "content": [{"type": "text", "text": "   "}]}}]}]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_results"], [])
        settled = {"user_texts": [], "call_names": ["read", "read"], "call_inputs": ["{}", "{}"],
                   "call_results": [], "call_result_owners": [], "assistant_texts": []}
        self.assertEqual(NATIVE_CHECK.evidence_differences(evidence, settled), [])

    def test_a_result_whose_text_is_only_the_separator_is_expected(self) -> None:
        """The result membership asks the same Go-compatible predicate: ``\\x1c`` is not space to the
        reader's ``strings.TrimSpace`` (Go keeps the information separators Python's ``str.strip`` removes),
        so a result whose text is that one byte is one the writer writes -- dropping it, as the pre-fix
        Python trimming did, reports a faithful conversion as a difference."""
        document = {"messages": [{"type": "assistant", "content": [
            {"type": "tool", "name": "read", "state": {
                "status": "completed", "input": {},
                "content": [{"type": "text", "text": "\x1c"}]}}]}]}
        evidence = NATIVE_CHECK.opencode_document_evidence(document)
        self.assertEqual(evidence["call_results"], ["\x1c"])
        settled = {"user_texts": [], "call_names": ["read"], "call_inputs": ["{}"],
                   "call_results": ["\x1c"], "call_result_owners": ["0"], "assistant_texts": []}
        self.assertEqual(NATIVE_CHECK.evidence_differences(evidence, settled), [])


if __name__ == "__main__":
    unittest.main()
