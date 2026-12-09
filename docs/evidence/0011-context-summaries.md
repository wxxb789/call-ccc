# Evidence — 0011 Context Summaries

**Goal:** [`docs/goals/archive/0011-context-summaries.md`](../goals/archive/0011-context-summaries.md)  
**Plan:** [`docs/plans/0011-context-summaries.md`](../plans/0011-context-summaries.md)  
**Citations:** [`0011-citations.tsv`](0011-citations.tsv)

All commands ran in the repository's `ccc/` module with `-tags fts5`. The fixture session is
`claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58` (the evidence-rich 0010 fixture: multi-turn dialogue,
a tool call/result, a source compaction boundary and multi-byte UTF-8).

The source reads addressed the committed fixture trees through `CLAUDE_PROJECTS_DIR` and
`CODEX_SESSIONS_DIR` (`ccc/internal/ccc/testdata/fixtures/{claude,codex}`) with `AGENTSVIEW_DATA_DIR`
at a scratch directory. Target installs went to a scratch directory (`$TARGET_HOME` below), never a
real harness home; `$MISSING_BINARY` is a path that does not exist, so a run with `--verify none`
reports the harness as absent instead of probing a host installation.

## 1. Standalone `ccc summarize`

```text
$ ccc summarize claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --style evidence --json | jq ...
{
  "schema": "ccc-summary/v1",
  "origin": "generated",
  "style": "evidence",
  "source": {
    "provider": "claude",
    "session_id": "d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58",
    "cwd": "/home/user/code/compaction",
    "read_from": "source",
    "boundary_sha256": "04aef7141f65cfc72087a87668c86497089df4db2b31bde2e14ba161d6ac0725",
    "ordinal_space": {"min": 0, "max": 7, "records": 8, "contiguous": true}
  },
  "coverage": {
    "summarized_regions": ["0-7"],
    "record_count": 8,
    "user_messages": 3,
    "assistant_messages": 5,
    "tool_calls": 1,
    "tool_results": 1,
    "compaction_boundaries": 1,
    "source_records_sha256": "d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23"
  },
  "provenance_count": 8,
  "sections": {
    "tool_names": ["Read"],
    "undischarged_calls": [],
    "error_results": ["toolu_01Compaction00000000000001@3"],
    "omissions": [
      "unprojected_dialogue: 1 record(s) in the summarized span answer no source projection, so the text restated for them is the reader's own Content rather than an answer the source gave"
    ]
  },
  "body_bytes": 2053,
  "body_sha256": "fc915809afbfa202007a3389c4923ac63839511b44db4c411b5ebec7c502e6ca",
  "truncated": false
}
```

Every slice above is a JSON array (`[]` when empty). The one `omissions` entry is the artifact's own
disclosure: a record's dialogue has no source projection, so the text a writer would restate is the
reader's `Content`, and the summary says so rather than presenting it as the model's words. The default
Markdown export is the machine-parseable envelope, so it can be inspected and pasted into a continuation
with its provenance:

```text
$ ccc summarize claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --style brief | head -12
[ccc:summary schema=ccc-summary/v1 origin=generated style=brief source=claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 ordinals=0-7 source_sha256=d54ae22b summary_sha256=552b0375]
# Conversation summary (brief)

- source: claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58
- cwd: /home/user/code/compaction
- source boundary sha256: 04aef7141f65cfc72087a87668c86497089df4db2b31bde2e14ba161d6ac0725
- records: 8 (3 user, 5 assistant, 1 tool call(s), 1 tool result(s), 1 compaction boundary(ies))
- ordinals: 0-7
- source_records_sha256: d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23
```

The body's `## Disclosure` section is where a summary says what it did not restate. It is emitted for
`brief` and `decisions` as well as `evidence`:

```text
$ ccc summarize claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --style brief | sed -n '/## Disclosure/,$p'
## Disclosure

- unprojected_dialogue: 1 record(s) in the summarized span answer no source projection, so the text restated for them is the reader's own Content rather than an answer the source gave

[/ccc:summary]
```

A 256-byte budget cuts the body at a UTF-8 rune boundary and states the cut:

```text
$ ccc summarize claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --style evidence --summary-max-bytes 256 | tail -3
[ccc:summary truncated: body bounded at 256 bytes]

[/ccc:summary]
```

## 2. `ccc continue` audit block

```text
$ ccc continue claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --to codex \
    --summary evidence --summary-mode replace --verify none --json \
    --target-home "$TARGET_HOME" --target-binary "$MISSING_BINARY" \
  | jq '{summary: .conversion.summary, structure: .verification.structure.selection}'
{
  "summary": {
    "schema": "ccc-summary/v1",
    "origin": "generated",
    "style": "evidence",
    "mode": "replace",
    "max_bytes": 4096,
    "keep_recent": 2,
    "summarized_regions": ["0-5"],
    "replaced_regions": ["0-5"],
    "retained_regions": ["6-7"],
    "retained_closure_regions": [],
    "source_records_sha256": "a78a1af0a9e49a7d9e78537f94bf0719aac6eec16e0dbf6b7d27c14d54863a99",
    "summary_sha256": "f80fefd06913eaaf74771cad199b48e1e799f77cfc844b6e4a2d96268c0845dd",
    "summary_bytes": 2202,
    "truncated": false,
    "totals": {"records_summarized": 6, "records_replaced": 6, "records_retained": 2, "summary_bytes": 2202}
  },
  "structure": {"records": 3, "planned_emit": 3, "planned_omit": 0, "emitted": 3, "omitted": 0}
}
```

The disposition table keeps one row per source record and the summary column:

```text
position  planned  disposition  summary
0         omit     omitted      summarized_replaced
1         omit     omitted      summarized_replaced
2         omit     omitted      summarized_replaced
3         omit     omitted      summarized_replaced
4         omit     omitted      summarized_replaced
5         omit     omitted      summarized_replaced
6         emit     emitted      retained
7         emit     emitted      retained
```

Losses include `summary_context_added` (carried-with-caveat, 1) and
`summarized_records_replaced` (narrowed, 6). Two invariants keep that audit honest across the
reduction. The summary's closed selection is built from the source binding's own answers, never
re-derived over the reduced stream: a result the read could not pair (two recorded calls sharing its
tool-use id) stays unpaired after a summary replaces one of those calls, and the writer states it as
`unpaired_tool_results` instead of publishing an invented link
(`TestSummaryKeepsThePairingTheReadCouldNotCloseUnpaired`). And a bookkeeping record whose whole content
is text no target holds is filtered out before lowering, but the writer still counts its normal
`system_records` (or `tool_role_messages` / `unclassified_role_messages`) omission from the withheld
set, so requesting a summary never understates `conversion.losses[]`
(`TestSummaryKeepsTheSystemRecordOmissionInTheConversionLosses`,
`TestSummaryWithheldRecordsAreCountedLikeTheUnflaggedRunOnEverySeamRoute`).

The delivery rule also withholds the records no target writer answers with a record of its own, which
review round 3 found planned as required: a sidechain turn (every writer's first branch omits it) and a
reasoning-only row. A plaintext trace crosses only on the assistant message that produced it, and only
where the format persists one (Pi, OMP and OpenCode); Claude Code and Codex keep no trace row at all, so
they withhold an assistant row too, and a trace on any other role (`user`, `tool`, `system` or an
unclassified role) has no shape in any of the five and is withheld on every route. Planning one in made
`closeSummaryStream` require an emitted record the writer produces no item for, so the whole conversion
refused with `ErrUnrepresentableSelection` — including the Codex → Claude pair the unflagged run
converts cleanly. Withheld, the same writer count states the omission the unflagged run states for the
record: `sidechain_messages`; `reasoning_text` plus the role's own
`tool_role_messages`/`system_records`/`unclassified_role_messages` and the record's own
`empty_user_messages` or `whitespace_only_dialogue` on Claude Code and Codex; and
`non_assistant_reasoning` plus that role omission on Pi, OMP and OpenCode. The rule asks the boundary
shape before the trace shape, so a compaction boundary that carries a trace and an empty dialogue
projection is still the boundary record every writer emits, never a withheld trace.
`TestSummaryKeepsAReasoningOnlyCodexRowOutOfClaudesRequiredStream` (prepend and `--summary-file` over a
Codex rollout grown by the committed `codex-reasoning-only.jsonl` fragment),
`TestSummaryCarriesReasoningOnlyAndSidechainRowsOnEverySeamRoute` (all four Claude Code source targets),
`TestSummaryWithheldRecordsAreCountedLikeTheUnflaggedRunOnEverySeamRoute` (the non-assistant roles, every
route, every omission category) and `TestSummaryKeepsACompactionBoundaryThatCarriesATrace` (the boundary
precedence on the two routes that hold no trace row) pin the lowered documents, the loss parity and the
structural read-back.

The three targets that persist a plaintext trace carry an assistant row's instead: Pi and OMP write it as
a `thinking` block of the assistant message, OpenCode as a reasoning part. Pi's and OMP's selected
lowering names that block as the record's own plan evidence (`ItemReasoning`, whose text the round-trip
comparison reads back from the installed message), OpenCode's assistant item already carries the
rendered reasoning part, and `TestPiSelectedConversionCarriesATraceOnlyRecord` pins the Pi ledger and the
installed session's read-back of that block. `ccc summarize` has no target, so its coverage stays
target-independent and includes the record
(`TestSummarizeSourceStaysTargetIndependentForATargetInexpressibleRow`).

Two selected-lowering refusals remain deliberate and are not delivery-rule omissions: Q-0009d-01 settles
that a delivered record whose own text has no truthful target record refuses even when the record also
carries tool evidence (the Claude Code and Codex writers), and Q-0020-02 settles that OpenCode refuses a
closed result with no recorded status word rather than publish the unflagged writer's `completed` mapping.
A summary run over a transcript holding those shapes answers them as the same seam rules, not as a row
the writer skips.

A split call/result pair is pulled into the retained tail when no strict arm is requested:

```text
$ ccc continue ... --summary evidence --summary-mode replace --summary-keep-recent 5 --json
"summarized_regions": ["0-1"],
"replaced_regions": ["0-1"],
"retained_regions": ["2-7"],
"retained_closure_regions": ["2"],
"totals": {"records_summarized": 2, "records_replaced": 2, "records_retained": 6, "summary_bytes": 1234}
```

Under `--strict-selection` the same boundary refuses before installation (`ErrStrictSelection`,
exit `1`, zero files under the target home), as `TestSummaryContinueStrictRefusesASplitBoundary` pins.

## 3. Prepend vs replace vs baseline across the seam routes

Installed-artifact byte counts on the same source, `--verify none`:

| Route | Baseline bytes | Prepend bytes | Replace bytes | Prepend `summary_bytes` | Replace `summary_bytes` |
| --- | ---: | ---: | ---: | ---: | ---: |
| claude → codex | 5367 | 10443 | 6091 | 2247 | 2202 |
| claude → pi | 5072 | 7532 | 3179 | 2247 | 2202 |
| claude → omp | 5328 | 7788 | 3435 | 2247 | 2202 |
| claude → opencode | store-backed | store-backed | store-backed | 2247 | 2202 |
| codex → claude | 5370 | 7748 | 3072 | 1986 | 1885 |

The OpenCode rows were measured against the real `opencode` importer (`--target-binary opencode`,
isolated `XDG_DATA_HOME`); the other four are file artifacts. All five were structurally verified
(`verification.structure.state: verified`). The last two columns are the run's own
`conversion.summary.summary_bytes` — the emitted summary record's length, computed from the source
records and the options, so it does not depend on the target. The same source/options produce the same
summary digests across the four Claude targets:

```text
codex    d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23 fc915809afbfa202007a3389c4923ac63839511b44db4c411b5ebec7c502e6ca
pi       d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23 fc915809afbfa202007a3389c4923ac63839511b44db4c411b5ebec7c502e6ca
omp      d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23 fc915809afbfa202007a3389c4923ac63839511b44db4c411b5ebec7c502e6ca
opencode d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23 fc915809afbfa202007a3389c4923ac63839511b44db4c411b5ebec7c502e6ca
```

The fixture's source compaction boundary is ordinal 5, and a prepend run places the handoff after it:
the installed codex rollout holds the `compacted` record on line 11 and the `[ccc:summary …]` user
record on lines 13–14, and the Pi/OMP trees record the `compaction` entry's id as the handoff's
`parentId` with the next message hanging off the handoff's own id, so the loader's walk from the leaf
reads compaction → handoff → next turn. `TestSummaryHandoffFollowsTheLastCompactionBoundary` pins that
order — stream, planned items, and the leaf's own parent chain — for `prepend` and `replace` on all
five routes.

Source files were hash-compared before and after each conversion; `Installation.SourceCheckState` was
`unchanged` in every run, and `TestSummaryLowersEverySeamRouteAndKeepsTheSourceIntact` asserts the same
for committed fixtures.

## 4. `--summary-file` round trip

```text
$ ccc summarize claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --style brief --select 0- \
    --json --summary-max-bytes 65536 --output artifact.json
$ ccc continue claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --to codex \
    --summary-file artifact.json --summary-max-bytes 65536 --verify none --json \
    --target-home "$TARGET_HOME" --target-binary "$MISSING_BINARY" \
  | jq '{origin: .conversion.summary.origin, style: .conversion.summary.style,
         input_file: .conversion.summary.input_file, detail: .conversion.summary.detail,
         source_records_sha256: .conversion.summary.source_records_sha256,
         structure: .verification.structure.selection}'
{
  "origin": "external-file",
  "style": "brief",
  "input_file": "artifact.json",
  "detail": "an external summary supplied as artifact.json was carried verbatim; it is not a deterministic extraction of the source",
  "source_records_sha256": "d54ae22bdcea6a81ef5b4811b0b1ed3834abc93b2dace94ec50e767f551dcb23",
  "structure": {"records": 9, "planned_emit": 9, "planned_omit": 0, "emitted": 9, "omitted": 0}
}
```

The body is emitted under `origin=external-file` and the declared style; a plain UTF-8 text file is
stamped `external`. Missing, directory-typed, empty, whitespace-only, non-UTF-8, oversized (plain text
or an artifact body above `--summary-max-bytes`, or a container above the reader's 16 MiB safety cap),
malformed JSON, source-mismatched, and tampered artifacts all answer `ErrSummaryInputInvalid` (exit `1`)
with zero target files, as `TestSummaryExternalFileRefusals`,
`TestSummaryExternalArtifactRefusesATamperedOrUnknownRecord`,
`TestSummaryExternalPlainTextMayStartWithABrace`, `TestSummaryOversizedFileNamesItsOwnSize` and
`TestSummaryContinueRefusesAnInvalidFileWithNothingWritten` pin. A `ccc-summary/v1` artifact is accepted
only when its own declaration holds: `origin` is `generated` or `external-file`, `style` is one of the
four declared values, and `body_bytes`/`body_sha256` are the body's own length and digest. A plain-text
file whose first character is `{` stays a plain-text summary unless it parses as a JSON object or names
`ccc-summary/v1`.

`--summary-max-bytes` bounds the body a target receives, never the artifact's provenance container:
`summaryFileContainerMaxBytes` (16 MiB) is the read's own safety cap, so the `ccc summarize --json`
output of a long session — a brief body inside a provenance array past the 65536-byte ceiling — is
carried instead of refused at every permitted budget. `TestSummaryArtifactContainerOutgrowsTheBodyBudget`
pins that round trip on a 1200-record session, and the same test pins both refusals: a decoded body
above the budget, and a container above the safety cap, each answered by name.

## 5. Native Codex load/resume (`scripts/codex-selected-native-check.py`)

Not a gate step. Real Codex CLI `0.175.0` on this host:

```text
$ python3 scripts/codex-selected-native-check.py --summary brief --summary-mode replace --summary-keep-recent 2 --json
...
PASS: the target harness's own loader opens the selected session — thread/resume -> <id> [legacy] path=<installed>
PASS: the target's own view lists the selected turns — 3 item(s) in the reply's own turn list
PASS: the target's own view shows the selected history: 'Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go.'
PASS: the target's own view omits the excluded marker: 'I will read the policy and the budget first.'
PASS: the target's own view carries the summary provenance marker
PASS: the summary totals reconcile with the disposition table — totals={'records_summarized': 6, 'records_replaced': 6, 'records_retained': 2, 'summary_bytes': 1218}, rows={'summarized_kept': 0, 'summarized_replaced': 6, 'retained': 2, 'omitted': 0}, summary_bytes=1218
PASS: the region lists spell the totals' own record counts — regions={'summarized': 6, 'replaced': 6, 'retained': 2}, totals={'records_summarized': 6, 'records_replaced': 6, 'records_retained': 2, 'summary_bytes': 1218}
PASS: the plan holds the summary record plus every carried record — planned={'records': 3, 'planned_emit': 3, 'planned_omit': 0, 'emitted': 3, 'omitted': 0}, expected=3
PASS: ccc summarize produces a ccc-summary/v1 artifact — rc=0, schema='ccc-summary/v1'
PASS: the target harness's own loader opens the artifact round trip
PASS: the artifact round trip's view carries the summary marker
PASS: the artifact round trip's view shows the handoff: 'Summarize the retry policy …'
PASS: the artifact round trip's view omits the replaced marker: 'I will read the policy and the budget first.'
PASS: the committed fixture tree is unchanged — identical
PASS: the converted source copy is unchanged — sha256 04aef7141f65cfc7…
49 check(s) passed, 0 failed, 0 skipped
```

The prepend arm (`--summary evidence --summary-mode prepend`) passed 47 checks, 0 failed, and the
explicit `--summary-file` arm passed 30 checks, 0 failed. The script's own report reading and file-style
reading are covered in the gate by `scripts/tests/test_codex_selected_native_check.py`
(`selftest`), which is why D5 has no Go citation row. A region list member with a trailing hyphen
(`1-`) is an open run the summary core never writes; `region_count` answers it as unreadable instead of
counting one ordinal, so a malformed report fails the region/totals reconciliation for its own reason
(`RegionCount` in that selftest module).

## 6. Verification transcript

```text
$ (cd ccc && env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...)
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	92.887s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	53.003s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	2.824s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	1.778s

$ env -u GOROOT python scripts/gate.py
GATE: PASS (partial: portability did not run — see reasons above)
```

The gate's required steps were `parity PASS`, `oraclelock PASS`, `citations PASS` (351 rows across 17
manifests, 55 of them this goal's) and `selftest PASS` (632 tests); `gofmt` (3695 files), `build`, `vet`,
`test` (4 packages) and `secrets` passed, and `portability` was disclosed as its own optional step (the
host cache is not a clean checkout of the pin). `git ls-files --eol` reports no `i/crlf` entry.
