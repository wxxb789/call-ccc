#!/usr/bin/env python3
"""Native acceptance for a selected Claude Code → Codex conversion (goal 0009d).

This harness answers the half of `0009d`'s D3 the gate cannot: whether **Codex itself** opens a session
lowered from a closed selection, and whether its own view holds the selected history while the excluded
marker is absent. It is the selected arm beside `.harness/codex-native-check.py`, which is not edited.

What it does, in order: builds `ccc`; copies a committed Claude Code fixture (hashed before and after);
converts it with `--select SPEC` into an isolated Codex data directory with `--verify none`, because the
script's own app-server session is the native load; checks the selection block and disposition table;
reads the installed file back through a second `ccc inspect`; asks the data directory's app server to
load the thread (`thread/resume`) and reads its own view (`thread/read`); and asserts every included
marker is present and every excluded one absent. The copy and the committed tree are re-hashed after the
native stages, so a mutation during the load is answered there rather than by an earlier verdict.

The scratch directory is removed at the end unless `--keep` is given; the session this run planted is
inside that directory and nothing else is written. It is **not** a gate step: it needs the Codex binary
(and a configured provider for the loader), so `.harness/gate.py` keeps deciding the offline half.

    python3 .harness/codex-selected-native-check.py
    python3 .harness/codex-selected-native-check.py --selection 0-3 \
        --expect "I will read the retry policy first." \
        --exclude "Four attempts with exponential backoff"
    python3 .harness/codex-selected-native-check.py --compaction light
    python3 .harness/codex-selected-native-check.py --compaction dense --compaction-protect 0-1
    python3 .harness/codex-selected-native-check.py --redact secrets,pii
    python3 .harness/codex-selected-native-check.py --json

`--compaction POLICY` is goal 0010's arm: it converts the compaction fixture with `--compact POLICY`,
the whole stream selected and the protected regions named. Its report checks read
`conversion.compaction` (policy, spans, reconciled totals, full digests, one disposition per record and
the narrowed losses), and its view checks require `[ccc:compacted policy=…` and every protected text in
the loader's own answer; nothing about the document is claimed from the file alone.

Exit codes: 0 every check passed; 1 a check failed; 2 the harness could not run (no Codex, no Go
toolchain, a missing fixture).

`--redact CATEGORIES [--redact-pattern REGEX]` is goal 0012's arm: it converts the redaction fixture
with the built-in rules and the fixture's custom expression, then asks the same loader for its view.
The report checks read `conversion.redaction` (non-null collections, reconciled totals, full digests,
one disposition per record, narrowed losses and no plaintext or raw pattern), and the view checks
require the fixture values absent while the `[ccc:redacted …]` markers and prose are present. It cannot
be combined with the other arms; composition is pinned by the Go tests.

`--reasoning drop|note [--reasoning-max-bytes N]` is goal 0013's arm: it converts the committed
persisted-reasoning fixture and asks the same Codex loader for its view. Under `drop` the audit must
reconcile (rows, digests, totals, one reasoning disposition per record, `reasoning_traces_dropped`) and
the view must hold the preserved dialogue and no trace text; under `note` the view must hold the visible
`[ccc:reasoning mode=note …]` envelopes and the demoted text. It cannot be combined with the other arms.
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

from native_check_common import (  # noqa: E402  (path set up above)
    RESULTS,
    jsonl_parse_error,
    record,
    run,
    sha256,
    tree_digest,
)


def _load_codex_native_check():
    """The unflagged route's harness, loaded by file location.

    Reusing its app-server client, its throw-away configuration seeding and its own fixture-copy rule is
    what keeps this arm from growing a second, drifting implementation of the protocol or of the
    credential policy; this increment may not edit that file, and it does not.
    """
    spec = importlib.util.spec_from_file_location("ccc_codex_native_check", HERE / "codex-native-check.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


CODEX_NATIVE = _load_codex_native_check()

SOURCE_PROVIDER = CODEX_NATIVE.SOURCE_PROVIDER
SOURCE_SESSION = CODEX_NATIVE.SOURCE_SESSION
FIXTURE_ROOT = CODEX_NATIVE.FIXTURE_ROOT
COPY_ROOT = CODEX_NATIVE.COPY_ROOT
GO_TAGS = CODEX_NATIVE.GO_TAGS
#: The binary both this arm and the unflagged harness name, so the read-back below runs the same build
#: the conversion did (``CODEX_NATIVE.inspect_counts`` invokes this path).
BINARY = CODEX_NATIVE.BINARY

#: The selection this harness converts by default, and the two marker sets its native assertions use.
#: The first fixture's records 0–3 are its prompt, the assistant's first answer and the recorded
#: Read call/result pair; record 4 is the answer after them, whose text is the excluded marker.
DEFAULT_SELECTION = "0-3"
DEFAULT_EXPECTED = ("Summarize the retry policy in internal/retry/policy.go.",
                    "I will read the retry policy first.")
DEFAULT_EXCLUDED = ("Four attempts with exponential backoff",)

#: Goal 0010's compaction arm: the evidence-rich fixture, the prompt the harness's own view must show
#: verbatim (multi-byte text included), and the regions the default run protects.
COMPACTION_SESSION = "d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58"
COMPACTION_PROMPT = ("Summarize the retry policy for the 重试预算 🚀, then read "
                     "internal/retry/policy.go.")
COMPACTION_SELECTION = "0-"
COMPACTION_PROTECT = "0-1"
COMPACTION_LOSSES = ("compacted_dialogue", "compacted_tool_results", "compacted_tool_inputs")

#: Goal 0011's summary arm: the styles the flag accepts, the placement modes, and the per-record
#: dispositions the report extends the 0009d/0010 table with.
SUMMARY_STYLES = ("brief", "evidence", "decisions")
SUMMARY_MODES = ("prepend", "replace")
SUMMARY_DISPOSITIONS = ("summarized_kept", "summarized_replaced", "retained", "omitted")
SUMMARY_MAX_BYTES = 65536

#: Goal 0012's redaction arm: the committed fixture holding synthetic secret/PII/multi-byte shapes, the
#: custom expression its tests supply, and the values neither the loader's view nor the report may hold.
REDACTION_SESSION = "1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46"
REDACTION_PATTERN = r"CCC-CUSTOM-[0-9a-f]{6}"
REDACTION_SELECTION = "0-"
REDACTION_EXPECTED = ("Check the redaction fixture:", "The fixture values were recorded")
REDACTION_SECRETS = ("abcabcabcabcabcabc", "hunter2hunter2", "redaction.fixture@example.invalid",
                     "4111 1111 1111 1111", "202 555 0147", "CCC-CUSTOM-7f3a9c")
REDACTION_LOSSES = ("redacted_dialogue", "redacted_tool_results", "redacted_tool_inputs")

#: Goal 0013's reasoning arm fixture: dialogue+reasoning, a reasoning-only turn, a non-assistant trace
#: and a multi-byte trace above the excerpt budget.
REASONING_SESSION = "3d7f2a91-5c4e-4b16-9f82-6a1d0e4c7b53"
REASONING_SELECTION = "0-"
REASONING_NOTED = ("[ccc:reasoning mode=note", "I will read the persisted trace first.")
REASONING_INTACT = ("I will read the persisted trace first.",)
REASONING_TRACES = ("Reading the fixture's own bytes before answering", "The trace exists only as persisted reasoning text", "A user row's trace is not assistant reasoning")
REASONING_ACTIONS = ("dropped", "preserved", "excerpted", "noted", "unchanged", "skipped_non_assistant", "skipped_compact_boundary", "skipped_unresolved_dialogue")


def region_count(regions: object) -> int | None:
    """The ordinals one region list spells, or ``None`` when a member is not a closed run.

    Every region the report writes comes from the summary core's run spelling, so an open or reversed
    run here is a report the check cannot reconcile rather than a shape to guess at.
    """
    if not isinstance(regions, list):
        return None
    total = 0
    for region in regions:
        first, separator, last = str(region).strip().partition("-")
        if not first.isdigit() or (separator and not last.isdigit()):
            return None
        if last:
            low, high = int(first), int(last)
            if high < low:
                return None
            total += high - low + 1
        else:
            total += 1
    return total


def last_meaningful_line(text: str) -> str:
    lines = [line.strip() for line in (text or "").splitlines() if line.strip()]
    return lines[-1] if lines else ""


def same_session_path(reported: str, installed: Path) -> bool:
    r"""Whether the loader's path names the installed file.

    A Windows loader answers a verbatim path (``\\?\Q:\…``) for the file it opened, which is the same
    file the conversion published under ``Q:\…``. The comparison strips that prefix and normalizes case and
    separators; on a POSIX host neither spelling differs from the other, so the same rule holds there.
    """
    def normalized(path) -> str:
        text = str(path)
        if text.startswith("\\\\?\\"):
            text = text[4:]
        return os.path.normcase(os.path.normpath(text))

    return normalized(reported) == normalized(installed)


def seed_home(home: Path, config: Path, provider: str, model: str) -> str:
    """Seed the throw-away Codex home's configuration and report what was copied.

    The loader compares a session against the provider its own configuration names, so an unseeded home
    asks a different question. The host's `config.toml` is read, never copied: the seeding policy (and
    the credential settings it refuses to copy) belongs to the unflagged harness and is reused here.
    """
    overrides = {}
    if provider:
        overrides["model_provider"] = provider
    if model:
        overrides["model"] = model
    seeding = CODEX_NATIVE.seed_configuration(
        config.read_text(encoding="utf-8") if config.is_file() else "", overrides)
    if seeding.text:
        (home / "config.toml").write_text(seeding.text, encoding="utf-8")
    if config.is_file():
        return f"seeded from: {config} — {seeding.report()}"
    if seeding.text:
        return f"seeded from: the command line (no configuration at {config}) — {seeding.report()}"
    return "seeded from: nothing (no host configuration and no command-line provider)"


def selection_checks(document: dict, expected_selection: str) -> bool:
    """Record the selected conversion's own report checks, and answer whether they passed."""
    conversion = document.get("conversion") or {}
    selection = conversion.get("selection") or {}
    dispositions = conversion.get("record_dispositions") or []
    space = selection.get("ordinal_space") or {}
    records = int(space.get("records") or 0)
    ok = True

    spec_ok = conversion.get("state") == "converted" and selection.get("spec") == expected_selection
    record("the conversion reports the selection it performed", spec_ok,
           f"state={conversion.get('state')}, spec={selection.get('spec')!r}, "
           f"included={selection.get('included', {}).get('count')}, "
           f"excluded={selection.get('excluded', {}).get('count')}")
    ok = ok and spec_ok

    table_ok = records > 0 and len(dispositions) == records
    record("the disposition table accounts for every source record", table_ok,
           f"{len(dispositions)} row(s) for the report's {records} record(s)")
    ok = ok and table_ok

    positions_ok = all(row.get("position") == index for index, row in enumerate(dispositions))
    record("the disposition rows name the read's own order", positions_ok,
           "positions 0..n-1" if positions_ok else f"positions={[row.get('position') for row in dispositions]}")
    ok = ok and positions_ok

    emitted = [row for row in dispositions if row.get("planned") == "emit"]
    emitted_ok = bool(emitted) and all(
        row.get("disposition") == "emitted" and row.get("items", 0) > 0 for row in emitted)
    record("every planned-emit record was emitted with at least one target item", emitted_ok,
           f"{len(emitted)} planned-emit row(s)")
    ok = ok and emitted_ok

    omitted = [row for row in dispositions if row.get("planned") == "omit"]
    omitted_ok = all(
        row.get("disposition") == "omitted" and row.get("items", 0) == 0 for row in omitted)
    record("every planned-omit record produced no target item", omitted_ok,
           f"{len(omitted)} planned-omit row(s)")
    return ok and omitted_ok


def compaction_checks(document: dict, policy: str) -> bool:
    """Record the compaction audit's own report checks, and answer whether they passed."""
    conversion = document.get("conversion") or {}
    compaction = conversion.get("compaction") or {}
    spans = compaction.get("compacted_spans") or []
    totals = compaction.get("totals") or {}
    ok = compaction.get("policy") == policy and bool(spans)
    record("the conversion reports the compaction it performed",
           ok,
           f"policy={compaction.get('policy')!r}, spans={len(spans)}, "
           f"totals={totals}")
    original = sum(int(span.get("original_bytes") or 0) for span in spans)
    compacted = sum(int(span.get("compacted_bytes") or 0) for span in spans)
    reconciled = (int(totals.get("original_bytes") or 0) == original
                  and int(totals.get("compacted_bytes") or 0) == compacted
                  and int(totals.get("bytes_saved") or 0) == original - compacted
                  and int(totals.get("records_compacted") or 0) > 0)
    record("the audit's totals are the spans' own sums", reconciled,
           f"spans {original} -> {compacted}, totals {totals.get('original_bytes')} -> "
           f"{totals.get('compacted_bytes')}")
    ok = ok and reconciled
    digests = all(isinstance(span.get("original_sha256"), str)
                  and len(span["original_sha256"]) == 64 for span in spans)
    record("every span names its full pre-compaction digest", digests,
           f"{len(spans)} span(s)")
    ok = ok and digests
    dispositions = conversion.get("record_dispositions") or []
    space = ((conversion.get("selection") or {}).get("ordinal_space") or {})
    records = int(space.get("records") or 0)
    covered = (records > 0 and len(dispositions) == records
               and all(row.get("compaction") for row in dispositions))
    record("every source record carries its compaction disposition", covered,
           f"{len(dispositions)} row(s) for {records} record(s)")
    ok = ok and covered
    losses = {loss.get("category"): loss for loss in conversion.get("losses") or []
              if loss.get("disposition") == "narrowed"}
    losses_ok = all(category in losses for category in COMPACTION_LOSSES)
    record("every compaction loss category is reported as narrowed", losses_ok,
           ", ".join(f"{category}={losses.get(category, {}).get('count')}"
                     for category in COMPACTION_LOSSES))
    ok = ok and losses_ok
    protected_regions = compaction.get("protected_regions") or {}
    explicit = protected_regions.get("explicit_protect") or {}
    protected_ok = int(explicit.get("count") or 0) > 0
    record("the audit names the protected regions", protected_ok,
           f"explicit={explicit.get('count')} regions={explicit.get('regions')}")
    return ok and protected_ok


def redaction_checks(document: dict, patterns: list[str]) -> bool:
    """Record the redaction audit's own report checks, and answer whether they passed."""
    conversion = document.get("conversion") or {}
    redaction = conversion.get("redaction") or {}
    spans = redaction.get("redacted_spans") or []
    totals = redaction.get("totals") or {}
    ok = bool(spans) and bool(redaction.get("categories"))
    record("the conversion reports the redaction it performed", ok,
           f"categories={redaction.get('categories')}, spans={len(spans)}, totals={totals}")
    lists = all(isinstance(redaction.get(field), list) for field in (
        "categories", "custom_pattern_sha256", "eligible_regions", "redacted_spans",
        "affected_ordinals"))
    record("every redaction collection is a JSON array", lists,
           ", ".join(f"{field}={redaction.get(field)!r}" for field in (
               "categories", "custom_pattern_sha256", "eligible_regions", "affected_ordinals")))
    ok = ok and lists
    original = sum(int(span.get("original_bytes") or 0) for span in spans)
    replacement = sum(int(span.get("replacement_bytes") or 0) for span in spans)
    reconciled = (int(totals.get("spans_redacted") or 0) == len(spans)
                  and int(totals.get("original_bytes") or 0) == original
                  and int(totals.get("replacement_bytes") or 0) == replacement
                  and int(totals.get("records_redacted") or 0) > 0)
    record("the audit's totals are the spans' own sums", reconciled,
           f"spans {original} -> {replacement}, totals {totals.get('original_bytes')} -> "
           f"{totals.get('replacement_bytes')}")
    ok = ok and reconciled
    audited = all(isinstance(span.get("redacted_sha256"), str)
                  and len(span["redacted_sha256"]) == 64
                  and int(span.get("replacement_bytes") or 0) == len(span.get("marker") or "")
                  and str(span.get("marker") or "").startswith("[ccc:redacted category=")
                  for span in spans)
    record("every span names its full digest and the marker it wrote", audited,
           f"{len(spans)} span(s)")
    ok = ok and audited
    dispositions = conversion.get("record_dispositions") or []
    covered = bool(dispositions) and all(row.get("redaction") for row in dispositions)
    record("every source record carries its redaction disposition", covered,
           f"{len(dispositions)} row(s)")
    ok = ok and covered
    losses = {loss.get("category"): loss for loss in conversion.get("losses") or []
              if loss.get("disposition") == "narrowed"}
    losses_ok = all(category in losses for category in REDACTION_LOSSES)
    record("every redaction loss category is reported as narrowed", losses_ok,
           ", ".join(f"{category}={losses.get(category, {}).get('count')}"
                     for category in REDACTION_LOSSES))
    ok = ok and losses_ok
    digests = redaction.get("custom_pattern_sha256") or []
    custom_ok = len(digests) == int(redaction.get("custom_pattern_count") or 0)
    record("the audit counts its custom patterns without echoing them", custom_ok,
           f"count={redaction.get('custom_pattern_count')}, digests={len(digests)}")
    ok = ok and custom_ok
    encoded = json.dumps(document)
    leaked = [needle for needle in REDACTION_SECRETS + tuple(patterns) if needle in encoded]
    record("the report holds no redacted plaintext or raw pattern", not leaked,
           "clean" if not leaked else f"leaked {len(leaked)} value(s)")
    return ok and not leaked


def reasoning_checks(document: dict, mode: str, max_bytes: int | None) -> bool:
    """Record the reasoning audit's own report checks, and answer whether they passed."""
    conversion = document.get("conversion") or {}
    reasoning = conversion.get("reasoning") or {}
    traces = reasoning.get("traces") or []
    totals = reasoning.get("totals") or {}
    ok = (reasoning.get("mode") == mode
          and reasoning.get("target_native_reasoning") is False
          and isinstance(traces, list) and bool(traces))
    record("the conversion reports the reasoning transform it performed", ok,
           f"mode={reasoning.get('mode')!r}, traces={len(traces)}, "
           f"native={reasoning.get('target_native_reasoning')!r}")
    expected_max = int(max_bytes or 0)
    budget_ok = int(reasoning.get("max_bytes") or 0) == expected_max
    record("the report names the effective trace budget", budget_ok,
           f"max_bytes={reasoning.get('max_bytes')}, expected={expected_max}")
    lists = all(isinstance(reasoning.get(field), list) for field in (
        "eligible_regions", "affected_ordinals", "traces"))
    record("every reasoning collection is a JSON array", lists,
           f"eligible={reasoning.get('eligible_regions')!r}, "
           f"affected={reasoning.get('affected_ordinals')!r}")
    rows_ok = all(
        isinstance(trace.get("ordinal"), int) and isinstance(trace.get("position"), int)
        and isinstance(trace.get("role"), str) and trace.get("action") in REASONING_ACTIONS
        and int(trace.get("original_bytes") or 0) > 0
        and isinstance(trace.get("original_sha256"), str)
        and len(trace.get("original_sha256") or "") == 64
        and (int(trace.get("output_bytes") or 0) == 0
             or len(trace.get("output_sha256") or "") == 64)
        for trace in traces)
    record("every trace row carries its action, bytes and full digest", rows_ok,
           f"{len(traces)} row(s)")
    counts = {action: sum(1 for trace in traces if trace.get("action") == action)
              for action in (REASONING_ACTIONS)}
    omitted = sum(1 for trace in traces if trace.get("record_omitted") is True)
    reconciled = (
        int(totals.get("traces_found") or 0) == len(traces)
        and int(totals.get("traces_dropped") or 0) == counts["dropped"]
        and int(totals.get("traces_preserved") or 0) == counts["preserved"]
        and int(totals.get("traces_excerpted") or 0) == counts["excerpted"]
        and int(totals.get("traces_noted") or 0) == counts["noted"]
        and int(totals.get("traces_unchanged") or 0) == counts["unchanged"]
        and int(totals.get("traces_skipped") or 0) == (
            counts["skipped_non_assistant"] + counts["skipped_compact_boundary"]
            + counts["skipped_unresolved_dialogue"])
        and int(totals.get("reasoning_only_omitted") or 0) == omitted
        and int(totals.get("original_bytes") or 0)
        == sum(int(trace.get("original_bytes") or 0) for trace in traces)
        and int(totals.get("output_bytes") or 0)
        == sum(int(trace.get("output_bytes") or 0) for trace in traces))
    record("the reasoning totals are the trace rows' own sums", reconciled,
           f"totals={totals}, counts={counts}, omitted={omitted}")
    dispositions = conversion.get("record_dispositions") or []
    covered = bool(dispositions) and all(row.get("reasoning") for row in dispositions)
    record("every source record carries its reasoning disposition", covered,
           f"{len(dispositions)} row(s)")
    losses = {loss.get("category"): loss for loss in conversion.get("losses") or []}
    dropped = losses.get("reasoning_traces_dropped") or {}
    demoted = losses.get("reasoning_traces_demoted_to_note") or {}
    if mode == "drop":
        losses_ok = (dropped.get("disposition") == "omitted"
                     and int(dropped.get("count") or 0) == counts["dropped"]
                     and not demoted.get("count"))
    else:
        losses_ok = (demoted.get("disposition") == "carried-with-caveat"
                     and int(demoted.get("count") or 0) == counts["noted"]
                     and not dropped.get("count"))
    record("the reasoning losses name what the transform did", losses_ok,
           f"dropped={losses.get('reasoning_traces_dropped')}, "
           f"demoted={losses.get('reasoning_traces_demoted_to_note')}")
    # A trace the budget bounded is the mode's own narrowing: an excerpt, and a note truncated by
    # --reasoning-max-bytes, are the same row, and the row states every bounded trace once.
    bounded = counts["excerpted"] + sum(
        1 for trace in traces
        if trace.get("action") == "noted" and trace.get("truncated") is True)
    excerpted = losses.get("reasoning_traces_excerpted") or {}
    if bounded:
        excerpt_ok = (excerpted.get("disposition") == "narrowed"
                      and int(excerpted.get("count") or 0) == bounded)
    else:
        excerpt_ok = not excerpted.get("count")
    record("the excerpt loss counts every trace the budget bounded", excerpt_ok,
           f"excerpted={excerpted}, expected={bounded}")
    route_reasoning = losses.get("reasoning_text") or {}
    expected_route = counts["skipped_non_assistant"] + counts["skipped_unresolved_dialogue"]
    target_ok = int(route_reasoning.get("count") or 0) == expected_route
    record("the target's reasoning_text count is exactly the skipped non-assistant traces",
           target_ok, f"reasoning_text={route_reasoning}, expected={expected_route}")
    return (ok and budget_ok and lists and rows_ok and reconciled and covered and losses_ok
            and excerpt_ok and target_ok)


def summary_checks(
    document: dict, *, origin: str, style: str, mode: str, keep_recent: int
) -> bool:
    """Record the summary audit's own report checks, and answer whether they passed."""
    conversion = document.get("conversion") or {}
    summary = conversion.get("summary") or {}
    rows = conversion.get("record_dispositions") or []
    ok = (summary.get("schema") == "ccc-summary/v1"
          and summary.get("origin") == origin
          and summary.get("style") == style
          and summary.get("mode") == mode)
    record("the conversion reports the summary it performed", ok,
           f"schema={summary.get('schema')!r}, origin={summary.get('origin')!r}, "
           f"style={summary.get('style')!r}, mode={summary.get('mode')!r}")
    lists = all(isinstance(summary.get(field), list) for field in (
        "summarized_regions", "replaced_regions", "retained_regions", "retained_closure_regions"))
    record("every summary region field is a JSON array", lists,
           f"summarized={summary.get('summarized_regions')}, replaced={summary.get('replaced_regions')}, "
           f"retained={summary.get('retained_regions')}, closure={summary.get('retained_closure_regions')}")
    ok = ok and lists
    expected_keep = keep_recent if mode == "replace" else 0
    keep_ok = int(summary.get("keep_recent") or 0) == expected_keep
    record("the report names the effective keep-recent count", keep_ok,
           f"keep_recent={summary.get('keep_recent')}, expected={expected_keep}")
    ok = ok and keep_ok
    digests_ok = all(isinstance(summary.get(field), str) and len(summary[field]) == 64
                     for field in ("source_records_sha256", "summary_sha256"))
    record("the summary names both full digests", digests_ok,
           f"source={summary.get('source_records_sha256')}, body={summary.get('summary_sha256')}")
    ok = ok and digests_ok
    rows_ok = bool(rows) and all(row.get("summary") in SUMMARY_DISPOSITIONS for row in rows)
    record("every source record carries its summary disposition", rows_ok,
           f"{len(rows)} row(s), values={sorted({str(row.get('summary')) for row in rows})}")
    ok = ok and rows_ok
    counts = {name: sum(1 for row in rows if row.get("summary") == name) for name in SUMMARY_DISPOSITIONS}
    totals = summary.get("totals") or {}
    reconciled = (
        int(totals.get("records_summarized") or 0) ==
        counts["summarized_kept"] + counts["summarized_replaced"]
        and int(totals.get("records_replaced") or 0) == counts["summarized_replaced"]
        and int(totals.get("records_retained") or 0) == counts["retained"]
        and int(totals.get("summary_bytes") or 0) == int(summary.get("summary_bytes") or 0)
        and int(summary.get("summary_bytes") or 0) > 0
    )
    record("the summary totals reconcile with the disposition table", reconciled,
           f"totals={totals}, rows={counts}, summary_bytes={summary.get('summary_bytes')}")
    ok = ok and reconciled
    spelled = {name: region_count(summary.get(field)) for name, field in (
        ("summarized", "summarized_regions"), ("replaced", "replaced_regions"),
        ("retained", "retained_regions"))}
    spelled_ok = (
        spelled["summarized"] is not None and spelled["replaced"] is not None
        and spelled["retained"] is not None
        and spelled["summarized"] == int(totals.get("records_summarized") or 0)
        and spelled["replaced"] == int(totals.get("records_replaced") or 0)
        and spelled["retained"] == int(totals.get("records_retained") or 0)
    )
    record("the region lists spell the totals' own record counts", spelled_ok,
           f"regions={spelled}, totals={totals}")
    ok = ok and spelled_ok
    plan = ((document.get("verification") or {}).get("structure") or {}).get("selection") or {}
    planned = int(plan.get("records") or 0)
    expected_planned = 1 + counts["retained"] + counts["summarized_kept"]
    plan_ok = planned == expected_planned and int(plan.get("planned_emit") or 0) == expected_planned
    record("the plan holds the summary record plus every carried record", plan_ok,
           f"planned={plan}, expected={expected_planned}")
    ok = ok and plan_ok
    losses = {loss.get("category"): loss for loss in conversion.get("losses") or []}
    added = losses.get("summary_context_added") or {}
    added_ok = added.get("count") == 1 and added.get("disposition") == "carried-with-caveat"
    record("summary_context_added is reported once, carried with a caveat", added_ok,
           f"summary_context_added={added}")
    ok = ok and added_ok
    if mode == "replace":
        replaced = losses.get("summarized_records_replaced") or {}
        replaced_ok = (counts["summarized_replaced"] == 0
                       or (replaced.get("count") == counts["summarized_replaced"]
                           and replaced.get("disposition") == "narrowed"))
        record("every replaced record is reported as narrowed", replaced_ok,
               f"rows={counts['summarized_replaced']}, loss={replaced}")
        ok = ok and replaced_ok
    else:
        prepend_ok = not summary.get("replaced_regions") and int(totals.get("records_replaced") or 0) == 0
        record("prepend replaces no record", prepend_ok,
               f"replaced_regions={summary.get('replaced_regions')}, totals={totals}")
        ok = ok and prepend_ok
    if origin == "external-file":
        external_ok = bool(summary.get("input_file")) and "external" in (summary.get("detail") or "")
        record("an external file is named and labelled as external", external_ok,
               f"input_file={summary.get('input_file')!r}, detail={summary.get('detail')!r}")
        ok = ok and external_ok
    return ok


def summary_file_style(path: Path) -> str:
    """The style a supplied JSON artifact declares, or ``external`` for plain text."""
    try:
        document = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeDecodeError, json.JSONDecodeError):
        return "external"
    if isinstance(document, dict) and document.get("schema") == "ccc-summary/v1":
        style = document.get("style")
        if style in SUMMARY_STYLES:
            return style
    return "external"


def load_codex_view(codex: str, home: Path, thread_id: str, installed: Path
                    ) -> tuple[bool, list[str], list[str], str]:
    """Ask the harness's own app server to load one session and answer its view of it."""
    server = CODEX_NATIVE.AppServer(codex, home)
    try:
        server.handshake()
        loaded = server.call("thread/resume", {"threadId": thread_id})
        loaded_thread = loaded.get("thread") or {}
        opened = (loaded_thread.get("id") == thread_id
                  and same_session_path(str(loaded_thread.get("path") or ""), installed))
        detail = (f"thread/resume -> {loaded_thread.get('id')} "
                  f"[{loaded_thread.get('historyMode')}] path={loaded_thread.get('path')}")
        view, kinds = CODEX_NATIVE.thread_view(server, thread_id)
        return opened, view, kinds, detail
    except RuntimeError as failure:
        return False, [], [], str(failure)
    finally:
        server.close()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", type=Path, default=HERE.parent)
    parser.add_argument("--codex", default="codex", help="the Codex binary to verify against")
    parser.add_argument("--session", default=None,
                        help=f"the Claude fixture session id to convert (default: {SOURCE_SESSION}, or "
                             f"{COMPACTION_SESSION} with --compaction)")
    parser.add_argument("--selection", default=None,
                        help=f"the ordinal specification the conversion carries (default: "
                             f"{DEFAULT_SELECTION}, or {COMPACTION_SELECTION} with --compaction)")
    parser.add_argument("--compaction", choices=("light", "dense"),
                        help="also compact the selected stream with this policy (goal 0010)")
    parser.add_argument("--compaction-protect", default=COMPACTION_PROTECT,
                        help=f"the ordinals the compaction arm protects (default: {COMPACTION_PROTECT})")
    parser.add_argument("--compaction-protect-recent", type=int, default=0,
                        help="the recent-tail count the compaction arm protects (default: 0)")
    parser.add_argument("--summary", choices=SUMMARY_STYLES,
                        help="also carry a deterministic handoff summary (goal 0011)")
    parser.add_argument("--summary-mode", choices=SUMMARY_MODES, default=None,
                        help="summary placement (default: prepend)")
    parser.add_argument("--summary-file", type=Path, default=None,
                        help="carry this ccc-summary/v1 artifact or plain text summary instead")
    parser.add_argument("--summary-regions", default=None,
                        help="ordinal regions the summary covers")
    parser.add_argument("--summary-keep-recent", type=int, default=2,
                        help="trailing carried records kept verbatim under replace (default: 2)")
    parser.add_argument("--summary-max-bytes", type=int, default=None,
                        help=f"summary body byte budget (default: {SUMMARY_MAX_BYTES} for a file)")
    parser.add_argument("--redact", default=None,
                        help="also redact built-in categories (secrets, pii or all; goal 0012)")
    parser.add_argument("--redact-pattern", action="append", default=None, dest="redact_patterns",
                        help=f"also redact this RE2 expression (repeatable; the redaction arm supplies "
                             f"{REDACTION_PATTERN})")
    parser.add_argument("--reasoning", choices=("drop", "note"),
                        help="handle persisted reasoning traces this way (goal 0013)")
    parser.add_argument("--reasoning-max-bytes", type=int, default=None,
                        help="trace byte budget for --reasoning note")
    parser.add_argument("--expect", action="append", default=None,
                        help="a text the target's own view must show (repeatable; defaults to the fixture's "
                             "selected prompt and first answer)")
    parser.add_argument("--exclude", action="append", default=None,
                        help="a text the target's own view must not show (repeatable; defaults to the "
                             "fixture's excluded answer)")
    parser.add_argument("--model-provider", help="provider the throw-away Codex config should name "
                                                 "(default: the host configuration's own answer)")
    parser.add_argument("--model", help="model the throw-away Codex config should name")
    parser.add_argument("--keep", action="store_true", help="keep the scratch directory and say where it is")
    parser.add_argument("--json", action="store_true", help="also print a machine-readable summary")
    args = parser.parse_args(argv)

    summary_enabled = bool(args.summary or args.summary_file)
    if args.summary and args.summary_file:
        parser.error("--summary and --summary-file name two different summaries; supply one")
    if (args.summary_mode or args.summary_regions or args.summary_max_bytes is not None) and not summary_enabled:
        parser.error("--summary-mode, --summary-regions and --summary-max-bytes need --summary or --summary-file")
    if args.summary_keep_recent < 0:
        parser.error("--summary-keep-recent is a count of carried records at or above 0")
    summary_mode = args.summary_mode or "prepend"
    redaction_enabled = bool(args.redact or args.redact_patterns)
    reasoning_enabled = args.reasoning is not None
    if args.reasoning_max_bytes is not None and args.reasoning != "note":
        parser.error("--reasoning-max-bytes is a setting of --reasoning note")
    if reasoning_enabled and (args.compaction or summary_enabled or redaction_enabled):
        parser.error("--reasoning cannot be combined with --compaction, --summary/--summary-file or "
                     "--redact in this harness: every arm re-derives its own committed fixture, and "
                     "the composition is pinned by the Go tests")
    if redaction_enabled and (args.compaction or summary_enabled):
        parser.error("--redact cannot be combined with --compaction or --summary/--summary-file in "
                     "this harness: every arm re-derives its own committed fixture, and the composition "
                     "is pinned by the Go tests")
    if redaction_enabled:
        args.redact_patterns = [REDACTION_PATTERN] + [
            pattern for pattern in args.redact_patterns or [] if pattern != REDACTION_PATTERN]
    redaction_session = redaction_enabled
    session = args.session or (
        REASONING_SESSION if reasoning_enabled else
        REDACTION_SESSION if redaction_session else
        COMPACTION_SESSION if (args.compaction or summary_enabled) else SOURCE_SESSION)
    selection = args.selection or (
        REASONING_SELECTION if reasoning_enabled else
        REDACTION_SELECTION if redaction_session else
        COMPACTION_SELECTION if (args.compaction or summary_enabled) else DEFAULT_SELECTION)
    if summary_enabled:
        expected = tuple(args.expect or (COMPACTION_PROMPT,))
        excluded = tuple(args.exclude or ())
        if summary_mode == "replace" and (args.summary == "brief" or args.summary_file):
            excluded = tuple(args.exclude or ("I will read the policy and the budget first.",))
    elif args.compaction:
        expected = tuple(args.expect or (COMPACTION_PROMPT,))
        excluded = tuple(args.exclude or ())
    elif reasoning_enabled:
        if args.reasoning == "note":
            expected = tuple(args.expect or REASONING_NOTED)
            excluded = tuple(args.exclude or ())
        else:
            expected = tuple(args.expect or REASONING_INTACT)
            excluded = tuple(args.exclude or REASONING_TRACES)
    elif redaction_session:
        expected = tuple(args.expect or REDACTION_EXPECTED)
        excluded = tuple(args.exclude or REDACTION_SECRETS)
    else:
        expected = tuple(args.expect or DEFAULT_EXPECTED)
        excluded = tuple(args.exclude or DEFAULT_EXCLUDED)
    repo = args.repo.resolve()
    fixture_root = repo / FIXTURE_ROOT
    candidates = sorted((fixture_root / SOURCE_PROVIDER).glob(f"*/{session}.jsonl"))
    if len(candidates) != 1:
        print(f"expected exactly one {SOURCE_PROVIDER} fixture named {session}.jsonl below "
              f"{fixture_root / SOURCE_PROVIDER}, found {len(candidates)}", file=sys.stderr)
        return 2
    source = candidates[0]
    codex = shutil.which(args.codex)
    if codex is None:
        print(f"{args.codex} is not on PATH: this harness verifies native behaviour, which needs the "
              f"target harness installed", file=sys.stderr)
        return 2
    go = shutil.which("go")
    if go is None:
        print("go is not on PATH: this harness builds ccc with the Go toolchain", file=sys.stderr)
        return 2

    scratch = Path(tempfile.mkdtemp(prefix="ccc-selected-native-check-"))
    source_root = scratch / COPY_ROOT
    copy = CODEX_NATIVE.copy_of_fixture(source, source_root)
    home = scratch / "codex-home"
    home.mkdir(parents=True, exist_ok=True)
    host_config = Path(os.environ.get("CODEX_HOME") or (Path.home() / ".codex")) / "config.toml"
    seeded = seed_home(home, host_config, args.model_provider, args.model)

    print(f"repo:        {repo}")
    print(f"codex:       {codex}")
    print(f"codex home:  {home}")
    print(seeded)
    print(f"source:      {source.relative_to(repo)}")
    print(f"copy:        {copy.relative_to(scratch)}")
    print(f"selection:   {selection}")
    if args.compaction:
        print(f"compaction:  {args.compaction} (protect {args.compaction_protect!r}, "
              f"recent {args.compaction_protect_recent})")
    if redaction_enabled:
        print(f"redaction:   categories {args.redact or 'none'}, "
              f"patterns {len(args.redact_patterns or [])}")
    if reasoning_enabled:
        budget = args.reasoning_max_bytes if args.reasoning_max_bytes is not None else "unlimited"
        print(f"reasoning:   {args.reasoning}, max bytes {budget}")
    print(f"scratch:     {scratch}")
    print()

    fixture_before = tree_digest(fixture_root)
    copy_before = sha256(copy)
    try:
        build = run([go, "build", f"-tags={GO_TAGS}", "-o", str(repo / BINARY), "./cmd/ccc"],
                    cwd=repo / "ccc")
        if build.returncode != 0:
            record("ccc builds with the flags upstream ships", False, build.stderr.strip()[:400])
            return 2
        record("ccc builds with the flags upstream ships", True)

        convert_args = [
            str(repo / BINARY), "continue", f"{SOURCE_PROVIDER}:{session}", "--to", "codex",
            "--select", selection, "--target-home", str(home), "--target-binary", codex,
            "--verify", "none", "--json",
        ]
        if args.redact:
            convert_args += ["--redact", args.redact]
        for pattern in args.redact_patterns or []:
            convert_args += ["--redact-pattern", pattern]
        if args.reasoning:
            convert_args += ["--reasoning", args.reasoning]
            if args.reasoning_max_bytes is not None:
                convert_args += ["--reasoning-max-bytes", str(args.reasoning_max_bytes)]
        if args.compaction:
            convert_args += ["--compact", args.compaction,
                             "--protect", args.compaction_protect,
                             "--protect-recent", str(args.compaction_protect_recent)]
        if args.summary:
            convert_args += ["--summary", args.summary, "--summary-mode", summary_mode]
            if summary_mode == "replace":
                convert_args += ["--summary-keep-recent", str(args.summary_keep_recent)]
            if args.summary_regions:
                convert_args += ["--summary-regions", args.summary_regions]
            if args.summary_max_bytes is not None:
                convert_args += ["--summary-max-bytes", str(args.summary_max_bytes)]
        elif args.summary_file:
            budget = args.summary_max_bytes if args.summary_max_bytes is not None else SUMMARY_MAX_BYTES
            convert_args += ["--summary-file", str(args.summary_file),
                             "--summary-mode", summary_mode,
                             "--summary-max-bytes", str(budget)]
            if summary_mode == "replace":
                convert_args += ["--summary-keep-recent", str(args.summary_keep_recent)]
            if args.summary_regions:
                convert_args += ["--summary-regions", args.summary_regions]
        convert = run(convert_args, cwd=repo, env={
            "CLAUDE_PROJECTS_DIR": str(source_root),
            "AGENTSVIEW_DATA_DIR": str(scratch / "data"),
        })
        try:
            document = json.loads(convert.stdout)
        except json.JSONDecodeError:
            document = {}
        if convert.returncode != 0 or not document:
            detail = (json.dumps(document.get("verification", {}))[:500] if document
                      else last_meaningful_line(convert.stderr))
            record("ccc continue converts and installs the selection", False, detail)
            return 1
        record("ccc continue converts and installs the selection", True)

        target = document.get("target_session") or {}
        thread_id = target.get("session_id", "")
        installed = Path(target.get("path", ""))
        conversion = document.get("conversion") or {}
        carried = conversion.get("carried") or {}
        verification = document.get("verification") or {}
        structure = verification.get("structure") or {}

        selection_ok = selection_checks(document, selection)
        if args.compaction:
            compaction_ok = compaction_checks(document, args.compaction)
            selection_ok = selection_ok and compaction_ok
        if args.summary:
            summary_ok = summary_checks(
                document, origin="generated", style=args.summary, mode=summary_mode,
                keep_recent=args.summary_keep_recent)
            selection_ok = selection_ok and summary_ok
        elif args.summary_file:
            summary_ok = summary_checks(
                document, origin="external-file", style=summary_file_style(args.summary_file),
                mode=summary_mode, keep_recent=args.summary_keep_recent)
            selection_ok = selection_ok and summary_ok
        if redaction_enabled:
            redaction_ok = redaction_checks(document, list(args.redact_patterns or []))
            selection_ok = selection_ok and redaction_ok
        if reasoning_enabled:
            reasoning_ok = reasoning_checks(document, args.reasoning, args.reasoning_max_bytes)
            selection_ok = selection_ok and reasoning_ok
        structure_ok = structure.get("state") == "verified" and (
            summary_enabled or (structure.get("selection") or {}).get("records")
            == len(conversion.get("record_dispositions") or []))
        record("the offline read-back verified the selected artifact against its plan", structure_ok,
               f"state={structure.get('state')}, plan={json.dumps(structure.get('selection'))}")
        selection_ok = selection_ok and structure_ok

        installed_ok = installed.is_file()
        record("the selected session is installed under the target's own sessions tree", installed_ok,
               str(installed))
        if not installed_ok:
            return 1
        record("the installed file is one JSON object per line",
               not jsonl_parse_error(installed.read_text(encoding="utf-8")))

        readback = run([str(repo / BINARY), "inspect", f"codex:{thread_id}", "--json"], cwd=repo,
                       env={"CODEX_HOME": str(home),
                            "CODEX_SESSIONS_DIR": str(home / "sessions"),
                            "AGENTSVIEW_DATA_DIR": str(scratch / "data")})
        try:
            read_back = json.loads(readback.stdout).get("source", {}).get("counts", {})
        except json.JSONDecodeError:
            read_back = {}
        agreed, detail = CODEX_NATIVE.readback_verdict(thread_id, read_back, carried)
        if readback.returncode != 0:
            detail += f"; inspect rc={readback.returncode}: {last_meaningful_line(readback.stderr)}"
        record("the inherited reader reads the selected file back as what was written", agreed, detail)

        invocation_ok = CODEX_NATIVE.reported_invocation(
            target.get("resume_command", ""), home, list(target.get("resume_arguments") or []))
        record("the reported resume invocation names the installed data directory and the session",
               invocation_ok, f"resume: {target.get('resume_command', '')}")

        opened, view, kinds, load_detail = load_codex_view(codex, home, thread_id, installed)
        record("the target harness's own loader opens the selected session", opened, load_detail)

        history = "\n".join(view)
        if view:
            print()
            print("the target harness's own view of the selected session:")
            for line in view:
                print("   ", line)
        record("the target's own view lists the selected turns",
               "userMessage" in kinds and "agentMessage" in kinds,
               f"{len(kinds)} item(s) in the reply's own turn list")
        for marker in expected:
            record(f"the target's own view shows the selected history: {marker!r}", marker in history,
                   f"{len(history)} characters of view")
        for marker in excluded:
            record(f"the target's own view omits the excluded marker: {marker!r}", marker not in history,
                   f"{len(history)} characters of view")
        if summary_enabled:
            marker = "[ccc:summary schema=ccc-summary/v1"
            record("the target's own view carries the summary provenance marker",
                   marker in history, f"{len(history)} characters of view")
        if args.compaction:
            provenance = f"[ccc:compacted policy={args.compaction}"
            record("the target's own view carries the compaction provenance marker",
                   provenance in history, f"{len(history)} characters of view")
            for text in expected:
                record(f"the target's own view shows the protected text verbatim: {text[:48]!r}",
                       text in history, f"{len(history)} characters of view")
        if redaction_enabled:
            record("the target's own view carries the redaction provenance marker",
                   "[ccc:redacted category=" in history, f"{len(history)} characters of view")
        if reasoning_enabled:
            if args.reasoning == "note":
                record("the target's own view carries the reasoning note envelope",
                       "[ccc:reasoning mode=note" in history, f"{len(history)} characters of view")
                if args.reasoning_max_bytes is None:
                    for text in REASONING_TRACES[:2]:
                        record(f"the target's own view shows the demoted trace: {text[:48]!r}",
                               text in history, f"{len(history)} characters of view")
            else:
                record("the target's own view holds no reasoning marker after drop",
                       "[ccc:reasoning" not in history, f"{len(history)} characters of view")

        if args.summary:
            artifact_path = scratch / "summary-artifact.json"
            summarize_args = [
                str(repo / BINARY), "summarize", f"{SOURCE_PROVIDER}:{session}",
                "--style", args.summary, "--json", "--select", selection,
                "--summary-max-bytes", str(SUMMARY_MAX_BYTES),
            ]
            summarize = run(summarize_args, cwd=repo, env={
                "CLAUDE_PROJECTS_DIR": str(source_root),
                "AGENTSVIEW_DATA_DIR": str(scratch / "data"),
            })
            try:
                artifact = json.loads(summarize.stdout)
            except json.JSONDecodeError:
                artifact = {}
            artifact_ok = summarize.returncode == 0 and artifact.get("schema") == "ccc-summary/v1"
            record("ccc summarize produces a ccc-summary/v1 artifact", artifact_ok,
                   f"rc={summarize.returncode}, schema={artifact.get('schema')!r}")
            if not artifact_ok:
                return 1
            artifact_path.write_text(summarize.stdout, encoding="utf-8", newline="")

            second_home = scratch / "codex-home-artifact"
            second_home.mkdir(parents=True, exist_ok=True)
            seed_home(second_home, host_config, args.model_provider, args.model)
            second_args = [
                str(repo / BINARY), "continue", f"{SOURCE_PROVIDER}:{session}", "--to", "codex",
                "--select", selection, "--target-home", str(second_home), "--target-binary", codex,
                "--verify", "none", "--json", "--summary-file", str(artifact_path),
                "--summary-mode", summary_mode, "--summary-max-bytes", str(SUMMARY_MAX_BYTES),
            ]
            if summary_mode == "replace":
                second_args += ["--summary-keep-recent", str(args.summary_keep_recent)]
            if args.summary_regions:
                second_args += ["--summary-regions", args.summary_regions]
            second = run(second_args, cwd=repo, env={
                "CLAUDE_PROJECTS_DIR": str(source_root),
                "AGENTSVIEW_DATA_DIR": str(scratch / "data"),
            })
            try:
                second_document = json.loads(second.stdout)
            except json.JSONDecodeError:
                second_document = {}
            record("ccc continue carries the artifact as an external summary",
                   second.returncode == 0 and bool(second_document),
                   last_meaningful_line(second.stderr) if second.returncode != 0 else "reported")
            if second.returncode != 0 or not second_document:
                return 1
            second_ok = summary_checks(
                second_document, origin="external-file", style=args.summary, mode=summary_mode,
                keep_recent=args.summary_keep_recent)
            second_structure = ((second_document.get("verification") or {}).get("structure") or {})
            record("the artifact round trip verifies its own structural read-back",
                   second_structure.get("state") == "verified",
                   f"state={second_structure.get('state')}")
            second_target = second_document.get("target_session") or {}
            second_installed = Path(second_target.get("path", ""))
            record("the artifact round trip is installed under the sessions tree",
                   second_installed.is_file(), str(second_installed))
            if second_installed.is_file():
                second_thread = second_target.get("session_id", "")
                opened, artifact_view, artifact_kinds, load_detail = load_codex_view(
                    codex, second_home, second_thread, second_installed)
                record("the target harness's own loader opens the artifact round trip", opened, load_detail)
                artifact_history = "\n".join(artifact_view)
                record("the artifact round trip's own view lists its turns",
                       "userMessage" in artifact_kinds and "agentMessage" in artifact_kinds,
                       f"{len(artifact_kinds)} item(s)")
                record("the artifact round trip's view carries the summary marker",
                       "[ccc:summary schema=ccc-summary/v1" in artifact_history,
                       f"{len(artifact_history)} characters of view")
                for marker in expected:
                    record(f"the artifact round trip's view shows the handoff: {marker!r}",
                           marker in artifact_history, f"{len(artifact_history)} characters of view")
                for marker in excluded:
                    record(f"the artifact round trip's view omits the replaced marker: {marker!r}",
                           marker not in artifact_history, f"{len(artifact_history)} characters of view")
            second_ok = second_ok and second_structure.get("state") == "verified"
            selection_ok = selection_ok and second_ok

        fixture_after = tree_digest(fixture_root)
        moved = sorted([name for name, digest in fixture_before.items()
                        if fixture_after.get(name) != digest]
                       + [name for name in fixture_after if name not in fixture_before])
        copy_ok = copy.is_file() and sha256(copy) == copy_before
        record("the committed fixture tree is unchanged", not moved,
               "identical" if not moved else f"changed: {', '.join(moved)}")
        record("the converted source copy is unchanged", copy_ok,
               f"sha256 {copy_before[:16]}…")

        failures = [name for name, state, _ in RESULTS if state == "FAIL"]
        print()
        print(f"{len([r for r in RESULTS if r[1] == 'PASS'])} check(s) passed, "
              f"{len([r for r in RESULTS if r[1] == 'FAIL'])} failed, "
              f"{len([r for r in RESULTS if r[1] == 'SKIP'])} skipped")
        if args.json:
            print(json.dumps({
                "results": [{"check": n, "state": s, "detail": d} for n, s, d in RESULTS],
                "target_session": thread_id,
                "installed": str(installed),
                "selection": selection,
                "compaction": args.compaction,
                "redaction": args.redact,
                "redaction_patterns": list(args.redact_patterns or []),
                "reasoning": args.reasoning,
                "reasoning_max_bytes": args.reasoning_max_bytes,
                "summary": args.summary,
                "summary_mode": summary_mode if summary_enabled else None,
                "summary_file": str(args.summary_file) if args.summary_file else None,
                "codex": codex,
                "codex_home": str(home),
            }, indent=2))
        return 1 if failures or not selection_ok else 0
    finally:
        if args.keep:
            print(f"kept {scratch}")
        else:
            shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
