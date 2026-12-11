#!/usr/bin/env python3
"""Regression tests for the pure checks in ``.harness/codex-selected-native-check.py`` (goal 0009d).

The native arm needs the Codex binary and a configured provider, so its loader is not a gate step. What
this module pins is the half a gate can run in-process: the report reading that decides whether the
conversion's own disposition table and plan check are coherent. The case drives the shipped module by
path, with no subprocess and no tool on ``PATH``, and mutates one field at a time so each assertion has
its own red arm.
"""

from __future__ import annotations

import contextlib
import importlib.util
import io
import json
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1]


def load_script(name: str, filename: str):
    spec = importlib.util.spec_from_file_location(name, SCRIPTS / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


NATIVE_CHECK = load_script("ccc_selected_native_check", "codex-selected-native-check.py")


def document() -> dict:
    """One selected conversion report in the shape the CLI writes."""
    return {
        "conversion": {
            "state": "converted",
            "selection": {
                "spec": "0-3",
                "ordinal_space": {"min": 0, "max": 5, "records": 6, "contiguous": True},
                "included": {"count": 4},
                "excluded": {"count": 2},
            },
            "record_dispositions": [
                {"position": 0, "ordinal": 0, "requirement": "selected", "planned": "emit",
                 "disposition": "emitted", "items": 1},
                {"position": 1, "ordinal": 1, "requirement": "selected", "planned": "emit",
                 "disposition": "emitted", "items": 1},
                {"position": 2, "ordinal": 2, "requirement": "selected", "planned": "emit",
                 "disposition": "emitted", "items": 1},
                {"position": 3, "ordinal": 3, "requirement": "counterpart", "planned": "emit",
                 "disposition": "emitted", "items": 1},
                {"position": 4, "ordinal": 4, "requirement": "not-required", "planned": "omit",
                 "disposition": "omitted", "items": 0},
                {"position": 5, "ordinal": 5, "requirement": "not-required", "planned": "omit",
                 "disposition": "omitted", "items": 0},
            ],
        },
    }


class SelectionChecks(unittest.TestCase):
    def run_checks(self, subject: dict) -> bool:
        saved = list(NATIVE_CHECK.RESULTS)
        NATIVE_CHECK.RESULTS.clear()
        try:
            return NATIVE_CHECK.selection_checks(subject, "0-3")
        finally:
            NATIVE_CHECK.RESULTS[:] = saved

    def test_a_coherent_report_passes(self) -> None:
        self.assertTrue(self.run_checks(document()))

    def test_a_missing_row_is_red(self) -> None:
        subject = document()
        subject["conversion"]["record_dispositions"].pop()
        self.assertFalse(self.run_checks(subject))

    def test_a_required_record_that_produced_nothing_is_red(self) -> None:
        subject = document()
        subject["conversion"]["record_dispositions"][0]["items"] = 0
        self.assertFalse(self.run_checks(subject))

    def test_an_omitted_record_that_produced_an_item_is_red(self) -> None:
        subject = document()
        subject["conversion"]["record_dispositions"][4]["items"] = 1
        self.assertFalse(self.run_checks(subject))

    def test_a_full_selection_with_no_omitted_rows_passes(self) -> None:
        subject = document()
        for row in subject["conversion"]["record_dispositions"][4:]:
            row["requirement"] = "selected"
            row["planned"] = "emit"
            row["disposition"] = "emitted"
            row["items"] = 1
        self.assertTrue(self.run_checks(subject))

    def test_a_different_specification_is_red(self) -> None:
        subject = document()
        subject["conversion"]["selection"]["spec"] = "0-1"
        self.assertFalse(self.run_checks(subject))


class LastMeaningfulLine(unittest.TestCase):
    def test_blank_tails_are_skipped(self) -> None:
        self.assertEqual(NATIVE_CHECK.last_meaningful_line("a\n\n b \n\n"), "b")

    def test_an_empty_answer_is_empty(self) -> None:
        self.assertEqual(NATIVE_CHECK.last_meaningful_line(""), "")


class RegionCount(unittest.TestCase):
    def test_closed_runs_and_lone_values_are_counted(self) -> None:
        self.assertEqual(NATIVE_CHECK.region_count(["0-2", "5"]), 4)

    def test_a_lone_trailing_hyphen_is_not_a_closed_run(self) -> None:
        self.assertIsNone(NATIVE_CHECK.region_count(["1-"]))

    def test_a_reversed_run_is_refused(self) -> None:
        self.assertIsNone(NATIVE_CHECK.region_count(["3-1"]))

    def test_a_non_list_is_unreadable(self) -> None:
        self.assertIsNone(NATIVE_CHECK.region_count("0-2"))


def compaction_document() -> dict:
    """One compacted conversion report in the shape goal 0010's CLI writes."""
    spans = [
        {"ordinal": 0, "position": 0, "kind": "dialogue", "tool_use_id": "",
         "original_bytes": 300, "compacted_bytes": 120,
         "original_sha256": "a" * 64, "action": "excerpted"},
        {"ordinal": 2, "position": 2, "kind": "tool_call_input", "tool_use_id": "call_1",
         "original_bytes": 400, "compacted_bytes": 140,
         "original_sha256": "b" * 64, "action": "condensed_json"},
    ]
    return {
        "conversion": {
            "state": "converted",
            "selection": {
                "spec": "0-",
                "ordinal_space": {"min": 0, "max": 2, "records": 3, "contiguous": True},
                "included": {"count": 3},
                "excluded": {"count": 0},
            },
            "record_dispositions": [
                {"position": position, "ordinal": position, "requirement": "selected",
                 "planned": "emit", "disposition": "emitted", "items": 1,
                 "compaction": "compacted" if position != 1 else "protected"}
                for position in range(3)
            ],
            "losses": [
                {"category": "compacted_dialogue", "disposition": "narrowed", "count": 1},
                {"category": "compacted_tool_results", "disposition": "narrowed", "count": 0},
                {"category": "compacted_tool_inputs", "disposition": "narrowed", "count": 1},
            ],
            "compaction": {
                "policy": "dense",
                "max_bytes": 256,
                "protected_regions": {
                    "explicit_protect": {"count": 1, "regions": ["1"]},
                    "recent_tail": {"count": 0, "regions": None},
                    "compact_boundary": {"count": 0, "regions": None},
                    "system_record": {"count": 0, "regions": None},
                },
                "compacted_spans": spans,
                "totals": {
                    "records_inspected": 3, "records_protected": 1,
                    "records_compacted": 2, "records_unchanged": 0,
                    "original_bytes": 700, "compacted_bytes": 260, "bytes_saved": 440,
                },
            },
        },
    }


def summary_document(origin: str = "generated", mode: str = "prepend") -> dict:
    """One summarized conversion report in the shape goal 0011's CLI writes."""
    rows = [
        {"position": 0, "ordinal": 0, "summary": "summarized_kept" if mode == "prepend" else "summarized_replaced"},
        {"position": 1, "ordinal": 1, "summary": "retained"},
        {"position": 2, "ordinal": 2, "summary": "retained"},
    ]
    replaced = 0 if mode == "prepend" else 1
    retained = 2
    carried = 1 + retained + (1 if mode == "prepend" else 0)
    losses = [
        {"category": "summary_context_added", "disposition": "carried-with-caveat", "count": 1},
    ]
    if replaced:
        losses.append({"category": "summarized_records_replaced", "disposition": "narrowed",
                       "count": replaced})
    return {
        "conversion": {
            "state": "converted",
            "summary": {
                "schema": "ccc-summary/v1",
                "origin": origin,
                "style": "brief",
                "mode": mode,
                "max_bytes": 4096,
                "keep_recent": 1 if mode == "replace" else 0,
                "summarized_regions": ["0"],
                "replaced_regions": ["0"] if mode == "replace" else [],
                "retained_regions": ["1-2"],
                "retained_closure_regions": [],
                "source_records_sha256": "a" * 64,
                "summary_sha256": "b" * 64,
                "summary_bytes": 900,
                "input_file": "artifact.json" if origin == "external-file" else "",
                "truncated": False,
                "totals": {
                    "records_summarized": 1,
                    "records_replaced": replaced,
                    "records_retained": retained,
                    "summary_bytes": 900,
                },
                "detail": "an external summary supplied as artifact.json was carried verbatim"
                if origin == "external-file" else "",
            },
            "record_dispositions": rows,
            "losses": losses,
        },
        "verification": {
            "structure": {
                "state": "verified",
                "selection": {"records": carried, "planned_emit": carried,
                              "planned_omit": 0, "emitted": carried, "omitted": 0},
            },
        },
    }


class SummaryChecks(unittest.TestCase):
    def run_checks(self, subject: dict, **kwargs) -> bool:
        saved = list(NATIVE_CHECK.RESULTS)
        NATIVE_CHECK.RESULTS.clear()
        try:
            return NATIVE_CHECK.summary_checks(subject, **kwargs)
        finally:
            NATIVE_CHECK.RESULTS[:] = saved

    def test_a_coherent_generated_summary_passes(self) -> None:
        self.assertTrue(self.run_checks(
            summary_document(), origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_coherent_replace_summary_passes(self) -> None:
        self.assertTrue(self.run_checks(
            summary_document(mode="replace"), origin="generated", style="brief", mode="replace",
            keep_recent=1))

    def test_a_coherent_external_summary_passes(self) -> None:
        self.assertTrue(self.run_checks(
            summary_document(origin="external-file"), origin="external-file", style="brief",
            mode="prepend", keep_recent=2))

    def test_a_wrong_schema_is_red(self) -> None:
        subject = summary_document()
        subject["conversion"]["summary"]["schema"] = "ccc-summary/v2"
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_null_region_slice_is_red(self) -> None:
        subject = summary_document()
        subject["conversion"]["summary"]["retained_regions"] = None
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_unreconciled_totals_are_red(self) -> None:
        subject = summary_document()
        subject["conversion"]["summary"]["totals"]["records_retained"] = 99
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_row_without_a_summary_disposition_is_red(self) -> None:
        subject = summary_document()
        subject["conversion"]["record_dispositions"][1].pop("summary")
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_replace_run_without_its_loss_is_red(self) -> None:
        subject = summary_document(mode="replace")
        subject["conversion"]["losses"] = subject["conversion"]["losses"][:1]
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="replace", keep_recent=1))

    def test_an_external_file_without_its_label_is_red(self) -> None:
        subject = summary_document(origin="external-file")
        subject["conversion"]["summary"]["input_file"] = ""
        self.assertFalse(self.run_checks(
            subject, origin="external-file", style="brief", mode="prepend", keep_recent=2))

    def test_a_region_list_that_disagrees_with_its_total_is_red(self) -> None:
        subject = summary_document()
        subject["conversion"]["summary"]["summarized_regions"] = ["0-1"]
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_replaced_region_that_disagrees_with_its_total_is_red(self) -> None:
        subject = summary_document(mode="replace")
        subject["conversion"]["summary"]["replaced_regions"] = ["0-1"]
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="replace", keep_recent=1))

    def test_an_open_region_is_red(self) -> None:
        subject = summary_document()
        subject["conversion"]["summary"]["retained_regions"] = ["1-"]
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_plan_without_the_summary_record_is_red(self) -> None:
        subject = summary_document()
        subject["verification"]["structure"]["selection"]["records"] = 3
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))

    def test_a_plan_that_omits_a_retained_record_is_red(self) -> None:
        subject = summary_document()
        subject["verification"]["structure"]["selection"]["planned_emit"] = 3
        self.assertFalse(self.run_checks(
            subject, origin="generated", style="brief", mode="prepend", keep_recent=2))


class SummaryFileStyle(unittest.TestCase):
    def test_a_plain_text_file_is_external(self) -> None:
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "summary.md"
            path.write_text("# handoff\n", encoding="utf-8")
            self.assertEqual(NATIVE_CHECK.summary_file_style(path), "external")

    def test_an_artifact_declares_its_style(self) -> None:
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "summary.json"
            path.write_text(json.dumps({"schema": "ccc-summary/v1", "style": "decisions"}),
                            encoding="utf-8")
            self.assertEqual(NATIVE_CHECK.summary_file_style(path), "decisions")

    def test_a_malformed_file_is_external(self) -> None:
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "summary.json"
            path.write_text("{", encoding="utf-8")
            self.assertEqual(NATIVE_CHECK.summary_file_style(path), "external")


class CompactionChecks(unittest.TestCase):
    """The compaction arm's report reading, with one red arm per assertion it makes."""

    def run_checks(self, subject: dict) -> bool:
        saved = list(NATIVE_CHECK.RESULTS)
        NATIVE_CHECK.RESULTS.clear()
        try:
            return NATIVE_CHECK.compaction_checks(subject, "dense")
        finally:
            NATIVE_CHECK.RESULTS[:] = saved

    def test_a_coherent_report_passes(self) -> None:
        self.assertTrue(self.run_checks(compaction_document()))

    def test_a_different_policy_is_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["compaction"]["policy"] = "light"
        self.assertFalse(self.run_checks(subject))

    def test_an_empty_span_set_is_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["compaction"]["compacted_spans"] = []
        self.assertFalse(self.run_checks(subject))

    def test_totals_that_are_not_the_spans_sums_are_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["compaction"]["totals"]["bytes_saved"] = 1
        self.assertFalse(self.run_checks(subject))

    def test_a_short_digest_is_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["compaction"]["compacted_spans"][0]["original_sha256"] = "abc"
        self.assertFalse(self.run_checks(subject))

    def test_a_record_without_a_compaction_disposition_is_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["record_dispositions"][1].pop("compaction")
        self.assertFalse(self.run_checks(subject))

    def test_a_missing_loss_category_is_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["losses"].pop()
        self.assertFalse(self.run_checks(subject))

    def test_no_protected_region_is_red(self) -> None:
        subject = compaction_document()
        subject["conversion"]["compaction"]["protected_regions"]["explicit_protect"]["count"] = 0
        self.assertFalse(self.run_checks(subject))


def redaction_document() -> dict:
    """One redacted conversion report in the shape the CLI writes."""
    marker = "[ccc:redacted category=secrets sha256=abcdef12]"
    spans = [
        {"ordinal": index, "position": index, "kind": "dialogue", "category": "secrets",
         "rule_id": "secrets:assignment", "original_bytes": 18,
         "replacement_bytes": len(marker), "redacted_sha256": "b" * 64, "marker": marker}
        for index in (0, 1)
    ]
    return {
        "conversion": {
            "redaction": {
                "categories": ["pii", "secrets", "custom"],
                "custom_pattern_count": 1,
                "custom_pattern_sha256": ["a" * 64],
                "eligible_regions": ["0-2"],
                "preserved_regions": {"count": 0, "regions": []},
                "category_counts": {"secrets": 2},
                "redacted_spans": spans,
                "affected_ordinals": ["0-1"],
                "totals": {"records_inspected": 3, "records_preserved": 0,
                           "records_redacted": 2, "records_unchanged": 1, "spans_redacted": 2,
                           "original_bytes": 36, "replacement_bytes": 2 * len(marker)},
            },
            "record_dispositions": [
                {"position": 0, "redaction": "redacted"},
                {"position": 1, "redaction": "redacted"},
                {"position": 2, "redaction": "unchanged"},
            ],
            "losses": [{"category": category, "disposition": "narrowed", "count": 1}
                       for category in NATIVE_CHECK.REDACTION_LOSSES],
        },
    }


class RedactionChecks(unittest.TestCase):
    """The redaction arm's report reading, with one red arm per assertion it makes."""

    def run_checks(self, subject: dict, patterns: list[str] | None = None) -> bool:
        saved = list(NATIVE_CHECK.RESULTS)
        NATIVE_CHECK.RESULTS.clear()
        try:
            return NATIVE_CHECK.redaction_checks(subject, patterns or [])
        finally:
            NATIVE_CHECK.RESULTS[:] = saved

    def test_a_coherent_report_passes(self) -> None:
        self.assertTrue(self.run_checks(redaction_document()))

    def test_an_empty_span_set_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["redacted_spans"] = []
        self.assertFalse(self.run_checks(subject))

    def test_a_null_collection_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["affected_ordinals"] = None
        self.assertFalse(self.run_checks(subject))

    def test_unreconciled_totals_are_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["totals"]["original_bytes"] = 1
        self.assertFalse(self.run_checks(subject))

    def test_a_short_digest_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["redacted_spans"][0]["redacted_sha256"] = "b" * 8
        self.assertFalse(self.run_checks(subject))

    def test_a_marker_that_disagrees_with_its_length_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["redacted_spans"][0]["replacement_bytes"] += 1
        self.assertFalse(self.run_checks(subject))

    def test_a_record_without_a_redaction_disposition_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["record_dispositions"][1].pop("redaction")
        self.assertFalse(self.run_checks(subject))

    def test_a_missing_loss_category_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["losses"].pop()
        self.assertFalse(self.run_checks(subject))

    def test_a_custom_digest_count_that_disagrees_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["custom_pattern_sha256"] = []
        self.assertFalse(self.run_checks(subject))

    def test_a_redacted_plaintext_is_red(self) -> None:
        subject = redaction_document()
        subject["warnings"] = ["the value redaction.fixture@example.invalid stayed"]
        self.assertFalse(self.run_checks(subject))

    def test_a_raw_custom_pattern_is_red(self) -> None:
        subject = redaction_document()
        subject["conversion"]["redaction"]["detail"] = NATIVE_CHECK.REDACTION_PATTERN
        self.assertFalse(self.run_checks(subject, [NATIVE_CHECK.REDACTION_PATTERN]))


class RedactionArmArguments(unittest.TestCase):
    """The redaction arm re-derives one committed fixture, so a combination it cannot read says so."""

    def test_a_redaction_combined_with_compaction_is_refused(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as refusal:
            NATIVE_CHECK.main(["--redact", "secrets", "--compaction", "light"])
        self.assertEqual(refusal.exception.code, 2)

    def test_a_redaction_combined_with_a_summary_is_refused(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as refusal:
            NATIVE_CHECK.main(["--redact", "secrets", "--summary", "brief"])
        self.assertEqual(refusal.exception.code, 2)


def reasoning_document(mode: str = "drop", truncated: int = 0, max_bytes: int = 0) -> dict:
    """One reasoning arm's report in the shape the CLI writes, for Codex."""
    noted = mode == "note"
    traces = [
        {"ordinal": 1, "position": 1, "role": "assistant", "reasoning_only": False,
         "action": "noted" if noted else "dropped", "record_omitted": False, "truncated": False,
         "original_bytes": 142, "output_bytes": 260 if noted else 0,
         "original_sha256": "a" * 64, **({"output_sha256": "b" * 64} if noted else {})},
        {"ordinal": 2, "position": 2, "role": "assistant", "reasoning_only": True,
         "action": "noted" if noted else "dropped", "record_omitted": not noted, "truncated": False,
         "original_bytes": 68, "output_bytes": 165 if noted else 0,
         "original_sha256": "c" * 64, **({"output_sha256": "d" * 64} if noted else {})},
        {"ordinal": 3, "position": 3, "role": "user", "reasoning_only": False,
         "action": "skipped_non_assistant", "record_omitted": False, "truncated": False,
         "original_bytes": 79, "output_bytes": 79,
         "original_sha256": "e" * 64, "output_sha256": "e" * 64},
        {"ordinal": 4, "position": 4, "role": "assistant", "reasoning_only": False,
         "action": "noted" if noted else "dropped", "record_omitted": False, "truncated": False,
         "original_bytes": 1920, "output_bytes": 300 if noted else 0,
         "original_sha256": "f" * 64, **({"output_sha256": "0" * 64} if noted else {})},
    ]
    for trace in [trace for trace in traces if trace["action"] == "noted"][:truncated]:
        trace["truncated"] = True
    actions = [trace["action"] for trace in traces]
    totals = {
        "records_inspected": 5,
        "traces_found": len(traces),
        "traces_dropped": actions.count("dropped"),
        "traces_preserved": actions.count("preserved"),
        "traces_excerpted": actions.count("excerpted"),
        "traces_noted": actions.count("noted"),
        "traces_unchanged": actions.count("unchanged"),
        "traces_skipped": actions.count("skipped_non_assistant"),
        "reasoning_only_omitted": sum(1 for trace in traces if trace["record_omitted"]),
        "original_bytes": sum(trace["original_bytes"] for trace in traces),
        "output_bytes": sum(trace["output_bytes"] for trace in traces),
    }
    losses = [
        {"category": "reasoning_text", "disposition": "omitted",
         "count": actions.count("skipped_non_assistant"), "detail": "none"},
    ]
    if noted:
        losses.append({"category": "reasoning_traces_demoted_to_note",
                       "disposition": "carried-with-caveat",
                       "count": totals["traces_noted"], "detail": "moved"})
        narrowed = sum(1 for trace in traces
                       if trace["action"] == "noted" and trace["truncated"])
        if narrowed:
            losses.append({"category": "reasoning_traces_excerpted",
                           "disposition": "narrowed", "count": narrowed, "detail": "bounded"})
    else:
        losses.append({"category": "reasoning_traces_dropped", "disposition": "omitted",
                       "count": totals["traces_dropped"], "detail": "cleared"})
    return {
        "conversion": {
            "state": "converted",
            "reasoning": {
                "mode": mode,
                "max_bytes": max_bytes,
                "target_native_reasoning": False,
                "eligible_regions": ["0-4"],
                "preserved_regions": {"count": 0, "regions": []},
                "affected_ordinals": ["1-2", "4"],
                "traces": traces,
                "totals": totals,
            },
            "record_dispositions": [
                {"position": index, "ordinal": index,
                 "reasoning": traces[index - 1]["action"] if 1 <= index <= 4 else "unchanged"}
                for index in range(5)
            ],
            "losses": losses,
        },
    }


class ReasoningChecks(unittest.TestCase):
    def run_checks(self, subject: dict, mode: str = "drop",
                   max_bytes: int | None = None) -> bool:
        saved = list(NATIVE_CHECK.RESULTS)
        NATIVE_CHECK.RESULTS.clear()
        try:
            return NATIVE_CHECK.reasoning_checks(subject, mode, max_bytes)
        finally:
            NATIVE_CHECK.RESULTS[:] = saved

    def test_a_coherent_drop_report_passes(self) -> None:
        self.assertTrue(self.run_checks(reasoning_document("drop"), "drop"))

    def test_a_coherent_note_report_passes(self) -> None:
        self.assertTrue(self.run_checks(reasoning_document("note"), "note"))

    def test_a_different_mode_is_red(self) -> None:
        self.assertFalse(self.run_checks(reasoning_document("drop"), "note"))

    def test_a_null_trace_list_is_red(self) -> None:
        subject = reasoning_document()
        subject["conversion"]["reasoning"]["traces"] = None
        self.assertFalse(self.run_checks(subject))

    def test_totals_that_are_not_the_rows_sums_are_red(self) -> None:
        subject = reasoning_document()
        subject["conversion"]["reasoning"]["totals"]["traces_dropped"] = 1
        self.assertFalse(self.run_checks(subject))

    def test_a_short_digest_is_red(self) -> None:
        subject = reasoning_document()
        subject["conversion"]["reasoning"]["traces"][0]["original_sha256"] = "abc"
        self.assertFalse(self.run_checks(subject))

    def test_an_output_without_its_digest_is_red(self) -> None:
        subject = reasoning_document("note")
        subject["conversion"]["reasoning"]["traces"][0].pop("output_sha256")
        self.assertFalse(self.run_checks(subject, "note"))

    def test_a_record_without_a_reasoning_disposition_is_red(self) -> None:
        subject = reasoning_document()
        subject["conversion"]["record_dispositions"][2].pop("reasoning")
        self.assertFalse(self.run_checks(subject))

    def test_a_missing_loss_category_is_red(self) -> None:
        subject = reasoning_document()
        subject["conversion"]["losses"].pop()
        self.assertFalse(self.run_checks(subject))

    def test_a_note_run_reporting_a_drop_loss_is_red(self) -> None:
        subject = reasoning_document("note")
        subject["conversion"]["losses"].append(
            {"category": "reasoning_traces_dropped", "disposition": "omitted", "count": 1})
        self.assertFalse(self.run_checks(subject, "note"))

    def test_a_truncated_note_reports_its_excerpt_loss(self) -> None:
        self.assertTrue(self.run_checks(
            reasoning_document("note", truncated=2, max_bytes=128), "note", 128))

    def test_a_truncated_note_without_its_excerpt_loss_is_red(self) -> None:
        subject = reasoning_document("note", truncated=2, max_bytes=128)
        subject["conversion"]["losses"] = [
            loss for loss in subject["conversion"]["losses"]
            if loss["category"] != "reasoning_traces_excerpted"]
        self.assertFalse(self.run_checks(subject, "note", 128))

    def test_an_excerpt_loss_without_a_bounded_trace_is_red(self) -> None:
        subject = reasoning_document("note")
        subject["conversion"]["losses"].append(
            {"category": "reasoning_traces_excerpted", "disposition": "narrowed", "count": 1})
        self.assertFalse(self.run_checks(subject, "note"))

    def test_a_route_reasoning_text_count_is_red(self) -> None:
        subject = reasoning_document()
        subject["conversion"]["losses"][0]["count"] = 2
        self.assertFalse(self.run_checks(subject))


class ReasoningArmArguments(unittest.TestCase):
    def test_a_budget_without_the_arm_is_refused(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as refusal:
            NATIVE_CHECK.main(["--reasoning-max-bytes", "128"])
        self.assertEqual(refusal.exception.code, 2)

    def test_a_budget_with_drop_is_refused(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as refusal:
            NATIVE_CHECK.main(["--reasoning", "drop", "--reasoning-max-bytes", "128"])
        self.assertEqual(refusal.exception.code, 2)

    def test_a_reasoning_combined_with_compaction_is_refused(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as refusal:
            NATIVE_CHECK.main(["--reasoning", "note", "--compaction", "light"])
        self.assertEqual(refusal.exception.code, 2)


if __name__ == "__main__":
    unittest.main()
