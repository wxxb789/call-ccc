"""Report-audit checks shared by `.harness/codex-selected-native-check.py` (goals 0009d–0013).

Each pure-Python check reads one conversion JSON document and records its named pass/fail
verdicts through ``native_check_common.record``, returning whether all assertions passed.
"""

from __future__ import annotations

import json
from pathlib import Path

from native_check_common import record

COMPACTION_LOSSES = ("compacted_dialogue", "compacted_tool_results", "compacted_tool_inputs")

SUMMARY_STYLES = ("brief", "evidence", "decisions")
SUMMARY_MODES = ("prepend", "replace")
SUMMARY_DISPOSITIONS = ("summarized_kept", "summarized_replaced", "retained", "omitted")
SUMMARY_MAX_BYTES = 65536

REDACTION_SECRETS = ("abcabcabcabcabcabc", "hunter2hunter2", "redaction.fixture@example.invalid",
                     "4111 1111 1111 1111", "202 555 0147", "CCC-CUSTOM-7f3a9c")
REDACTION_LOSSES = ("redacted_dialogue", "redacted_tool_results", "redacted_tool_inputs")

REASONING_ACTIONS = (
    "dropped", "preserved", "excerpted", "noted", "unchanged",
    "skipped_non_assistant", "skipped_compact_boundary", "skipped_unresolved_dialogue",
)


def region_count(regions: object) -> int | None:
    """The ordinals one region list spells, or ``None`` when a member is not a closed run."""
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
           f"policy={compaction.get('policy')!r}, spans={len(spans)}, totals={totals}")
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
    record("every span names its full pre-compaction digest", digests, f"{len(spans)} span(s)")
    ok = ok and digests
    dispositions = conversion.get("record_dispositions") or []
    space = (conversion.get("selection") or {}).get("ordinal_space") or {}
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
              for action in REASONING_ACTIONS}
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
