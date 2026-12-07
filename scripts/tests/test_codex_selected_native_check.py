#!/usr/bin/env python3
"""Regression tests for the pure checks in ``scripts/codex-selected-native-check.py`` (goal 0009d).

The native arm needs the Codex binary and a configured provider, so its loader is not a gate step. What
this module pins is the half a gate can run in-process: the report reading that decides whether the
conversion's own disposition table and plan check are coherent. The case drives the shipped module by
path, with no subprocess and no tool on ``PATH``, and mutates one field at a time so each assertion has
its own red arm.
"""

from __future__ import annotations

import importlib.util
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


if __name__ == "__main__":
    unittest.main()
