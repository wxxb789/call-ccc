# Evidence — 0011 Context Summaries

**Goal:** [`docs/goals/0011-context-summaries.md`](../goals/0011-context-summaries.md)  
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
    "source_records_sha256": "89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042"
  },
  "provenance_count": 8,
  "sections": {
    "tool_names": ["Read"],
    "undischarged_calls": [],
    "error_results": ["toolu_01Compaction00000000000001@3"],
    "omissions": []
  },
  "body_bytes": 1853,
  "body_sha256": "a5091f2eab07a33eb386eeb92efdd9dcf1f08c74086217fcddaa167e6714d205",
  "truncated": false
}
```

Every slice above is a JSON array (`[]` when empty). The default Markdown export is the
machine-parseable envelope, so it can be inspected and pasted into a continuation with its provenance:

```text
$ ccc summarize claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --style brief | head -12
[ccc:summary schema=ccc-summary/v1 origin=generated style=brief source=claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 ordinals=0-7 source_sha256=89124af7 summary_sha256=be67037f]
# Conversation summary (brief)

- source: claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58
- cwd: /home/user/code/compaction
- records: 8 (3 user, 5 assistant, 1 tool call(s), 1 tool result(s), 1 compaction boundary(ies))
- ordinals: 0-7
- source boundary sha256: 04aef7141f65cfc72087a87668c86497089df4db2b31bde2e14ba161d6ac0725
- source_records_sha256: 89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042

## Opening user intent

- ordinal 0: Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go.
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
    "source_records_sha256": "8445bedb68946cc2688c27328fb6e13460b091c3ade8f285a526656329e03c3f",
    "summary_sha256": "d78e643c9476aada1981bfa7a45bcfc81b9742f0187404203aedfe06aa914722",
    "summary_bytes": 2002,
    "truncated": false,
    "totals": {"records_summarized": 6, "records_replaced": 6, "records_retained": 2, "summary_bytes": 2002}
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
`summarized_records_replaced` (narrowed, 6). A split call/result pair is pulled into the retained tail
when no strict arm is requested:

```text
$ ccc continue ... --summary evidence --summary-mode replace --summary-keep-recent 5 --json
"summarized_regions": ["0-1"],
"replaced_regions": ["0-1"],
"retained_regions": ["2-7"],
"retained_closure_regions": ["2"],
"totals": {"records_summarized": 2, "records_replaced": 2, "records_retained": 6, ...}
```

Under `--strict-selection` the same boundary refuses before installation (`ErrStrictSelection`,
exit `1`, zero files under the target home), as `TestSummaryContinueStrictRefusesASplitBoundary` pins.

## 3. Prepend vs replace vs baseline across the seam routes

Installed-artifact byte counts on the same source, `--verify none`:

| Route | Baseline bytes | Prepend bytes | Replace bytes | Prepend `summary_bytes` | Replace `summary_bytes` |
| --- | ---: | ---: | ---: | ---: | ---: |
| claude → codex | 5367 | 7691 | 3657 | 912 | 1018 |
| claude → pi | 5072 | 6156 | 1962 | 912 | 1018 |
| claude → omp | 5328 | 6412 | 2218 | 912 | 1018 |
| claude → opencode | store-backed | store-backed | store-backed | 912 | 1018 |
| codex → claude | 5370 | 6609 | 2085 | 880 | 923 |

The OpenCode rows were measured against the real `opencode` importer (`--target-binary opencode`,
isolated `XDG_DATA_HOME`); the other four are file artifacts. All five were structurally verified
(`verification.structure.state: verified`). The last two columns are the run's own
`conversion.summary.summary_bytes` — the emitted summary record's length, computed from the source
records and the options, so it does not depend on the target. The same source/options produce the same
summary digests across the four Claude targets:

```text
codex    89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042 be67037f489c2f437cbe4366f50e3e43d2359f3fe40f4a1f7b20e4b3773708a5
pi       89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042 be67037f489c2f437cbe4366f50e3e43d2359f3fe40f4a1f7b20e4b3773708a5
omp      89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042 be67037f489c2f437cbe4366f50e3e43d2359f3fe40f4a1f7b20e4b3773708a5
opencode 89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042 be67037f489c2f437cbe4366f50e3e43d2359f3fe40f4a1f7b20e4b3773708a5
```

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
  "source_records_sha256": "89124af7838478be9554c6482809fd10d1deb0bdda18af98bb12baaae1f5c042",
  "structure": {"records": 9, "planned_emit": 9, "planned_omit": 0, "emitted": 9, "omitted": 0}
}
```

The body is emitted under `origin=external-file` and the declared style; a plain UTF-8 text file is
stamped `external`. Missing, directory-typed, empty, whitespace-only, non-UTF-8, oversized, malformed
JSON and source-mismatched files all answer `ErrSummaryInputInvalid` (exit `1`) with zero target files,
as `TestSummaryExternalFileRefusals` and `TestSummaryContinueRefusesAnInvalidFileWithNothingWritten`
pin.

## 5. Native Codex load/resume (`scripts/codex-selected-native-check.py`)

Not a gate step. Real Codex CLI `0.175.0` on this host:

```text
$ python3 scripts/codex-selected-native-check.py --summary brief --summary-mode replace --summary-keep-recent 2 --json
...
PASS: the target harness's own loader opens the selected session — thread/resume -> <id> [full] path=<installed>
PASS: the target's own view lists the selected turns — 3 item(s) in the reply's own turn list
PASS: the target's own view shows the selected history: 'Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go.'
PASS: the target's own view omits the excluded marker: 'I will read the policy and the budget first.'
PASS: the target's own view carries the summary provenance marker
PASS: ccc summarize produces a ccc-summary/v1 artifact — rc=0, schema='ccc-summary/v1'
PASS: the target harness's own loader opens the artifact round trip
PASS: the artifact round trip's view carries the summary marker
PASS: the artifact round trip's view shows the handoff: 'Summarize the retry policy …'
PASS: the artifact round trip's view omits the replaced marker: 'I will read the policy and the budget first.'
PASS: the committed fixture tree is unchanged — identical
PASS: the converted source copy is unchanged — sha256 04aef7141f65cfc7…
45 check(s) passed, 0 failed, 0 skipped
```

The prepend arm (`--summary evidence --summary-mode prepend`) passed 43 checks, 0 failed, and the
explicit `--summary-file` arm passed 27 checks, 0 failed. The script's own report reading and file-style
reading are covered in the gate by `scripts/tests/test_codex_selected_native_check.py`
(`selftest`), which is why D5 has no Go citation row.

## 6. Verification transcript

```text
$ (cd ccc && env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...)
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	105.608s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	58.974s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	2.999s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	1.906s

$ env -u GOROOT python scripts/gate.py
GATE: PASS (partial: portability did not run — see reasons above)
```

The gate's required steps were `parity PASS`, `oraclelock PASS`, `citations PASS` (325 rows across 17
manifests) and `selftest PASS` (623 tests); `gofmt` (3694 files), `build`, `vet`, `test` and `secrets`
passed, and `portability` was disclosed as its own optional step (the host cache is not a clean checkout
of the pin). `git ls-files --eol` reports no `i/crlf` entry.
