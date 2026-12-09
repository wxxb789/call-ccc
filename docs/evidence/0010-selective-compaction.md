# Evidence — 0010 — Compact selected conversation regions at different densities

Branch `wxxb789/call-ccc-0010` at base `be0ff14` (the goal's `Ready` refinement). Contract:
[`docs/goals/archive/0010-selective-compaction.md`](../goals/archive/0010-selective-compaction.md); plan:
[`docs/plans/0010-selective-compaction.md`](../plans/0010-selective-compaction.md) (its "where the
implementation departed" section names the choices the implement stage took); citations:
[`0010-citations.tsv`](0010-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, Codex `codex-cli 0.175.0`, the
carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584` (`v0.47.0-181-g83195c8a`). The Go
steps ran with the WinLibs UCRT GCC on `PATH` and `CGO_ENABLED=1`; the toolchain is outside the
repository and is not part of the increment. Output is quoted verbatim; where a run's line is quoted in
part, the cut is marked `…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/compaction.go`** — the request gate (`CheckCompactionRequest`,
  `ErrBadCompaction`/`ErrCompactionUnsupported`/`ErrCompactionSourceUnsupported`,
  `IsCompactionRefusal`), the validated settings, the per-read plan (protected reasons, eligible set,
  not-applicable ordinals) and the public audit types.
- **`ccc/internal/ccc/compaction_transform.go`** — the deterministic engine: newline-run collapse,
  trailing-whitespace trim, repeated-line folding, UTF-8-safe head/tail and leading excerpts, the
  `_ccc_compacted` JSON condensation of large tool inputs, the `[ccc:compacted …]` marker, span
  accounting, the three narrowed loss rows and the disposition merge.
- **`ccc/internal/ccc/compaction_selection.go`** — the post-read gate (characterized read, ordinal
  space) and the run: the whole-read selection when `--select` was not given, the transform, and a
  re-bound compacted selection when at least one span exists.
- **`ccc/internal/ccc/compaction_rebind.go`** — re-mints the keep-all binding over the compacted
  document and remaps every record, unit and decision handle by position.
- **`ccc/internal/ccc/continue.go`, `continue_report.go`, `writer_shared.go`** — `ContinueOptions`'
  five pointer fields, the post-read placement, the conversion switch (zero spans: ordinary path;
  otherwise the compacted selection), `conversion.compaction`, the `compaction` column on the 0009d
  disposition rows and the `narrowed` disposition.
- **`ccc/cmd/ccc/main.go`, `ccc/cmd/ccc/report.go`** — the five flags with presence tracking,
  `takesValue`, the help text, the request gate before configuration and the usage/failure exit mapping
  in `main.go`; the human `compaction:` block beside the report lines the CLI already printed, now in
  `report.go`.
- **`ccc/internal/ccc/fixturegen`** — a Claude and a Codex compaction fixture: large tool output with
  multi-byte text, trailing whitespace and a repeated run; a large argument object; a source compaction
  boundary; a linear unique-uuid chain.
- **`scripts/codex-selected-native-check.py`** — `--compaction POLICY` (light/dense),
  `--compaction-protect`, `--compaction-protect-recent`, the compaction audit reading
  (`compaction_checks`) and the loader-side marker/protected-text assertions.
- **`scripts/tests/test_codex_selected_native_check.py`** — the audit reading's red arms.

## 2. D1 — the deterministic engine

The engine's own cases (contract rows in [`0010-citations.tsv`](0010-citations.tsv)):

~~~text
$ cd ccc && env -u GOROOT CGO_ENABLED=1 go test -tags fts5 -count=1 -run 'TestCompaction' ./internal/ccc
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.677s
~~~

What the cases pin, re-derived by the gate's `citations` step: two runs of one request answer a
byte-identical compacted document and span audit; `light` and `dense` answer different documents; every
protected reason (`explicit_protect`, `recent_tail`, `compact_boundary`, `system_record`) keeps its
bytes; the default tail protects the last two carried records; a clean short document is untouched with
no marker; an all-protected stream is an exact no-op; CJK/emoji truncation at a 64-byte threshold never
splits a rune; a large tool input becomes the prescribed valid JSON with sorted keys; every span carries
a full pre-compaction sha256 and the totals reconcile; an empty session is a no-op without ordinal flags
and a named refusal with one.

## 3. D2 — the request gate before any read

Every refusal below exits `2` before the configured source is opened (the CLI cases assert a counting
reader answered zero calls and the target home holds no file):

~~~text
$ ccc continue claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --to codex --compact-regions 0
ccc: the compaction request cannot be honoured: --compact-regions is refused without --compact: the policy is what enables the transform, and every other compaction flag is one of its settings
exit=2

$ ccc continue claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --to dsh --compact light
ccc: compaction is not performed on this pair by this build: --compact is refused on this pair (this run reads "claude" and writes "dsh"). Compaction is performed on the pairs with a selection lowering (claude:… --to codex, codex:… --to claude, claude:… --to pi, claude:… --to omp and claude:… --to opencode), and every other pair is refused by name
exit=2

$ ccc continue claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --to codex --compact light --compact-regions 0-2 --protect 2-4
ccc: the compaction request cannot be honoured: --compact-regions region "0-2" and --protect region "2-4" name a common ordinal; an explicit conflict is refused rather than resolved
exit=2

$ ccc continue claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58 --to codex --compact dense --compact-max-bytes 10
ccc: the compaction request cannot be honoured: --compact-max-bytes names 10; the threshold is at least 64 bytes
exit=2
~~~

The post-read half is separate: an archive projection answers `ErrCompactionSourceUnsupported` (a failed
conversion, exit `1`), an ordinal outside the read's own values is `ErrBadCompaction` naming the space
(`the read returned 3 record(s) at ordinals 3-4,6`), and an ordinal the selection excluded is reported
in `not_applicable_regions` and its bytes stay untouched.

The pair is answered before the flags' grammar, exactly as `--select`'s pair is: `--protect 0` on
`--to dsh` is `ErrCompactionUnsupported` (the pair's own refusal, flagged by `errors.Is` and by the CLI
case), not the dependent-flag `ErrBadCompaction` it would be on a seam pair. The policy token is matched
exactly, so `--compact " light "` is `ErrBadCompaction` naming the value and the case-sensitive
vocabulary rather than being trimmed into `light`.

## 4. D3 — the audit on both surfaces

`ccc continue … --compact light --json`, one Codex-route run over the committed Claude compaction
fixture (fields cut to the audit; nothing here holds a message body or a tool argument):

~~~json
{
  "policy": "light",
  "max_bytes": 1024,
  "protect_recent": 2,
  "eligible_regions": ["0-4"],
  "protected_regions": {
    "explicit_protect": {"count": 0, "regions": []},
    "recent_tail": {"count": 2, "regions": ["6-7"]},
    "compact_boundary": {"count": 1, "regions": ["5"]},
    "system_record": {"count": 1, "regions": ["5"]}
  },
  "totals": {
    "records_inspected": 8, "records_protected": 3, "records_compacted": 2,
    "records_unchanged": 3, "original_bytes": 1770, "compacted_bytes": 706,
    "bytes_saved": 1064
  },
  "compacted_spans": [
    {"ordinal": 3, "position": 3, "kind": "tool_result",
     "tool_use_id": "toolu_01Compaction00000000000001",
     "original_bytes": 1475, "compacted_bytes": 356, "action": "normalized",
     "original_sha256": "c9b2765ff49a…"},
    {"ordinal": 4, "position": 4, "kind": "dialogue", "tool_use_id": null,
     "original_bytes": 295, "compacted_bytes": 350, "action": "normalized",
     "original_sha256": "e825458f5d79…"}
  ]
}
~~~

The narrowed losses beside it: `compacted_dialogue ×1`, `compacted_tool_results ×1`,
`compacted_tool_inputs ×0` (all three categories are present; the JSON above omits them for width).
Every source record has one disposition row with its compaction state — `compacted` at positions 3–4,
`protected` at 5–7 (5 for both boundary and system reason, 6–7 for the tail), `unchanged` at 0–2.

The human block reads:

~~~text
  converted:    codex-rollout-jsonl, 4336 bytes: 5 message(s), 1 tool call(s), 1 tool result(s), 1 boundary(ies), 2 turn(s)
  compaction:   policy light, max bytes 1024, protect-recent 2, eligible 0-4, 2 span(s)
  protected:    explicit 0 [], recent-tail 2 [6-7], boundary 1 [5], system 1 [5]
  compacted:    dialogue 1, tool-result 1, tool-input 0; 1770 -> 706 bytes, 1064 saved
~~~

and the dense run of the same document:

~~~text
  compaction:   policy dense, max bytes 256, protect-recent 2, eligible 0-4, 3 span(s)
  protected:    explicit 0 [], recent-tail 2 [6-7], boundary 1 [5], system 1 [5]
  compacted:    dialogue 1, tool-result 1, tool-input 1; 2165 -> 770 bytes, 1395 saved
~~~

Its three spans are the condensed tool input (395 → 137 bytes, `condensed_json`), the excerpted tool
result (1475 → 317, `excerpted`) and the excerpted dialogue (295 → 316, `excerpted`). The first
generated artifact carries the marker verbatim, e.g.:

~~~text
[ccc:compacted policy=dense orig_bytes=295 sha256=e825458f]
~~~

Every collection in that block is the array the goal's edges name — `eligible_regions` and each
protected class answer `[]` when empty, never `null` a caller iterating them reads as "no answer"
(`TestCompactionOfAnAllProtectedStreamIsANoOp`, `TestCompactionEmptySessionIsANoOpOrARefusedOrdinalSpec`).
A run that rewrites nothing reports the goal's zero-span edge as its own answer: no `compacted_*` loss
row, `eligible_regions` as `[]`, a `detail` — and the human report's warning — saying no carried record
required compaction, and `keep`/`kept` in the 0009d plan columns, which is what the identity pass did
rather than an emission count no writer reported (Q-0010-06;
`TestCompactionZeroSpanRunReportsNoLossAndNamesEachRowsPlan`). A region the caller named that `--select`
excluded is printed on the human block as its own `not-applicable:` line beside the `protected:` classes,
and its JSON form is `not_applicable_regions`
(`TestCompactionReportsRegionsTheSelectionExcludedOnBothSurfaces`).

## 5. D4 — the five seam routes

Each row is one `ccc continue … --dry-run --verify none --json` over the committed fixture, reading
`conversion.carried.bytes` (the artifact the route wrote) and the audit's span count:

| Route | Unflagged bytes | `light` bytes (spans) | `dense` bytes (spans) | Structure |
| --- | --- | --- | --- | --- |
| `claude:… --to codex` | 5367 | 4336 (2) | 3984 (3) | verified |
| `claude:… --to pi` | 5072 | 3987 (2) | 3655 (3) | verified |
| `claude:… --to omp` | 5328 | 4243 (2) | 3911 (3) | verified |
| `claude:… --to opencode` | 4158 | 3073 (2) | 2738 (3) | verified |
| `codex:… --to claude` | 5370 | 4287 (2) | 4019 (3) | verified |

The OpenCode row ran against a scratch copy of the fixture whose recorded working directory was
rewritten mechanically to an existing scratch directory (this route's importer refuses a directory the
host does not have; the conventions' fixture-copy rule), so its three byte counts include a longer
recorded path than the committed file. The Go case `TestCompactionLowersEverySeamRouteAndKeepsTheSourceIntact`
runs all five routes in-process with the route's importer stub, asserts the same dense < light <
unflagged ordering, asserts identical audit counts for the four Claude-target routes, asserts each
installed artifact verifies, and hashes the source file before and after.

The protected half is measured on a real artifact too: `--protect 0` keeps the multi-byte prompt
`Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go.` in the installed
Codex rollout verbatim while the compacted values carry the marker
(`TestCompactionKeepsAProtectedRecordVerbatimInTheInstalledArtifact`). A request that protects every
carried record publishes the ordinary conversion's bytes, compared through the 0009b canonicaliser on
both directions (`TestCompactionThatChangesNothingKeepsTheUnflaggedBytes`).

## 6. D5 — Codex's own loader under both policies

`scripts/codex-selected-native-check.py --compaction light` (25 checks, 0 failed):

~~~text
repo:        Q:\wd\orca\workspaces\call-ccc\call-ccc-0010
codex:       C:\Users\lhan\AppData\Local\mise\installs\codex\latest\bin\codex.EXE
source:      ccc\internal\ccc\testdata\fixtures\claude\-home-user-code-compaction\d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58.jsonl
selection:   0-
compaction:  light (protect '0-1', recent 0)

PASS: the conversion reports the compaction it performed — policy='light', spans=2, totals={'records_inspected': 8, 'records_protected': 3, 'records_compacted': 2, 'records_unchanged': 3, 'original_bytes': 1770, 'compacted_bytes': 706, 'bytes_saved': 1064}
PASS: the audit's totals are the spans' own sums — spans 1770 -> 706, totals 1770 -> 706
PASS: every span names its full pre-compaction digest — 2 span(s)
PASS: every source record carries its compaction disposition — 8 row(s) for 8 record(s)
PASS: every compaction loss category is reported as narrowed — compacted_dialogue=1, compacted_tool_results=1, compacted_tool_inputs=0
PASS: the audit names the protected regions — explicit=2 regions=['0-1']
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 8, "planned_emit": 8, "planned_omit": 0, "emitted": 8, "omitted": 0}
PASS: the target harness's own loader opens the selected session — thread/resume -> 01a25a38-ebf4-708c-b4ef-313e84ea4232 [legacy] path=\\?\Q:\.tools\.temp\ccc-selected-native-check-8qz25l0e\codex-home\sessions\2026\05\07\rollout-2026-05-07T10-00-00-01a25a38-ebf4-708c-b4ef-313e84ea4232.jsonl

the target harness's own view of the selected session:
    thread 01a25a38-ebf4-708c-b4ef-313e84ea4232 [legacy] provider=custom
      turn rollout-2
        userMessage: Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go.
        agentMessage: I will read the policy and the budget first.
        agentMessage: The retry policy allows four attempts. 每次会话的重试预算为 120 秒，退避间隔上限 30 秒.

Read internal/retry/policy.go for the attempt limit and internal/retry/budget.go for the per-session budget; exponential backoff starts at one second and doubles each attempt. 🚀
[ccc:compacted policy=light orig_bytes=295 sha256=e825458f]
      turn rollout-11
        userMessage: Now name the file that holds the attempt limit.
        agentMessage: internal/retry/policy.go.
PASS: the target's own view carries the compaction provenance marker — 697 characters of view
PASS: the committed fixture tree is unchanged — identical
PASS: the converted source copy is unchanged — sha256 04aef7141f65cfc7…
…
25 check(s) passed, 0 failed, 0 skipped
~~~

`--compaction dense` (25 checks, 0 failed) reads the dense marker and the same protected prompt from the
loader's own view:

~~~text
PASS: the conversion reports the compaction it performed — policy='dense', spans=3, totals={'records_inspected': 8, 'records_protected': 3, 'records_compacted': 3, 'records_unchanged': 2, 'original_bytes': 2165, 'compacted_bytes': 770, 'bytes_saved': 1395}
PASS: the target harness's own loader opens the selected session — thread/resume -> 01a25a39-16b1-7880-a419-3336c88de4f8 [legacy] path=\\?\Q:\.tools\.temp\ccc-selected-native-check-531k03rd\codex-home\sessions\2026\05\07\rollout-2026-05-07T10-00-00-01a25a39-16b1-7880-a419-3336c88de4f8.jsonl

        agentMessage: The retry policy allows four attempts. 每次会话的重试预算为 120 秒，退避间隔上限 30 秒.

Read internal/retry/policy.go for the attempt limit and internal/retry/budget.go for the per-session budget; exponential backoff starts at one sec
[ccc:compacted policy=dense orig_bytes=295 sha256=e825458f]
PASS: the target's own view carries the compaction provenance marker — 666 characters of view
PASS: the target's own view shows the protected text verbatim: 'Summarize the retry policy for the 重试预算 🚀, then ' — 666 characters of view
PASS: the committed fixture tree is unchanged — identical
25 check(s) passed, 0 failed, 0 skipped
~~~

Neither run changed the committed fixture tree or its converted copy; the marker and the protected
prompt are read from `thread/read`, not from the file alone.

## 7. D6 — full verification

~~~text
$ cd ccc && env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	167.692s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	73.566s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	3.564s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	1.937s
~~~

The gate over this tree (its one optional network step disclosed, not passed):

~~~text
$ env -u GOROOT python scripts/gate.py
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0010
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3684 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin…[this record's elision]
  PASS     selftest    Ran 611 tests in 70.986s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5899 …[this record's elision]
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | … | docs/evidence/0010-citations.tsv: 33 row(s) verified | …[this record's elision]
  PASS     secrets     no leaks found in 327 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
~~~

All four required steps (`parity`, `oraclelock`, `citations`, `selftest`) are `PASS`, and the 0010
manifest's 33 rows were the 33 tests that stage cited (§10 adds the round-2 case, for 34).
`portability` is the gate's one optional, networked step; it refused to delete a cached checkout it did
not create (that cache is at `f5020ef6…`, not the pin), so the verdict names it rather than passing or
failing it. `gofmt` covers the whole tracked tree (3 684 files), `test` runs the four packages the knob
covers, and `secrets` scans this repository's own 327 files. `scripts/oracle-lock.py` and its manifest
are untouched by this increment: the frozen 0009a oracle's digests are unchanged, and `oraclelock` is a
required step.

Both transcripts are from the tree with every fix in this increment applied; the commit that records
them adds only this record's own text on top, and the gate was re-run over that commit and answered the
same verdict.

A fresh `portability` attempt with an empty cache (`CCC_UPSTREAM_CACHE=Q:/.scratch/call-ccc/upstream-cache
python3 scripts/portability.py`) answered `INCOMPLETE` (exit `2`) before any build: the pin's corpus holds
one directory name longer than this host's fresh-clone limit
(`internal/parser/testdata/data-version-corpus/cowork/ws/local_50000000-…/…/subagents`: `Filename too
long`), so no clean checkout of the pin can be materialised here. That is the Windows platform boundary
`docs/harness.md` already declares for the optional step, and the gate names it rather than passing it;
the required steps above do not depend on it.

## 8. Disclosures and defaults taken

- **The zero-span fallback** (Q-0010-01): a request that changes nothing runs the ordinary identity
  path, so the all-protected and below-threshold edges are byte-identical to an unflagged conversion.
  A run with at least one span lowers through the selected writer; if the seam refuses the document,
  the run refuses by name rather than publishing a stream it cannot account for.
- **The marker is on every modified value** (Q-0010-02), normalization included; a folded line run
  keeps its own `[ccc:repeated count=K]` beside it.
- **A condensed tool input keeps only its top-level keys** (Q-0010-03), exactly the goal's object.
- **Only read-linked results are bounded** (Q-0010-04); persisted-output placeholders and results with
  unrepresentable content blocks stay whole.
- **The fixtures are linear, unique-uuid reads and record an errored tool result** (Q-0010-05); the
  OpenCode lowering's stated-outcome requirement is the existing 0020 contract, not a compaction rule.
- **Light truncates dialogue only when `--compact-max-bytes` is explicit**, as the goal states; the
  report's `dialogue_max_bytes` names the limit it applied (omitted when light leaves dialogue
  unbounded).
- The transform is offline and deterministic: no model call, no network, no key, no clock, no
  process-global state. `--select` still runs first; the closure and `--strict-selection` are unchanged.
- **A zero-span run's plan columns state `keep`/`kept`** (Q-0010-06): the identity path executed no
  writer plan, so the 0009d columns say what that pass did instead of claiming an `emit` no writer
  reported; the compaction column the goal requires is unchanged.

## 9. Stage 4 review round 1 — the findings and their fixes

The independent SOTA review's first round named two P1, three P2 and two P3 findings; each is fixed
here, and every fix carries a test that fails on the reviewed tree.

| Finding | Fix | Pinned by |
| --- | --- | --- |
| P1 — a Codex multi-file `apply_patch` counted one tool input per projection row | `compactRecord` asks the binding for the invocation unit each recorded row stands for and compacts only its head, so the one call the writer coalesces is one span and one loss count | `TestCompactionCountsOneCodexApplyPatchProjectionAsOneToolInputSpan` |
| P1 — `limit*70` overflowed signed `int` near `MaxInt`, and excerpts passed invalid bytes through | `compactionHeadBudget` divides first (byte-identical to the goal's 70% for every budget the settings accept), `utf8Prefix`/`utf8Suffix` answer nothing for a non-positive budget, and `compactionValidText` turns arbitrary source bytes into valid UTF-8 | `TestCompactionExcerptBudgetCannotOverflowOrPanic`, `TestCompactionSanitizesArbitrarySourceBytesToValidUTF8` |
| P2 — `--compact " light "` was trimmed into a policy | the token is matched exactly, as the goal's case-sensitive vocabulary states | `TestCompactionRequestMatrixRefusesBeforeAnyRead` (`padded-policy`), `TestTheSeamPairsRefuseABadCompactionRequestBeforeTheSourceIsOpened` |
| P2 — zero-span runs reported three zero loss rows and empty plan columns | the zero-span edge reports no compaction loss, and each row names the identity pass (`keep`/`kept`, Q-0010-06) | `TestCompactionOfAnAllProtectedStreamIsANoOp`, `TestCompactionZeroSpanRunReportsNoLossAndNamesEachRowsPlan` |
| P2 — a dependent flag on an unsupported pair answered `ErrBadCompaction` | the pair is answered first, as `CheckSelectionRequest` answers it | `TestCompactionPairIsAnsweredBeforeTheDependentFlag`, `TestCompactionFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened` |
| P3 — `eligible_regions` serialised as `null` | it is an empty array when empty, as `compacted_spans` already was | `TestCompactionOfAnAllProtectedStreamIsANoOp`, `TestCompactionEmptySessionIsANoOpOrARefusedOrdinalSpec` |
| P3 — the human block hid not-applicable regions and repeated span-kind literals | the block prints the class when non-empty and reads the exported span-kind constants | `TestCompactionReportsRegionsTheSelectionExcludedOnBothSurfaces` |

## 10. PR review round 2 — PR #42's two findings

`@codex review` on PR #42 (`c08bb1de29`) answered one P1 and one P2 finding against this increment; both
are fixed here, and neither changes the transform's behavior on a value with no leading or trailing
whitespace.

| Finding | Fix | Pinned by |
| --- | --- | --- |
| P1 — the new compaction files carried doc comments that restate their own declarations, against `AGENTS.md`'s zero-comment rule | the declaration-restating comments are gone from `compaction.go`, `compaction_transform.go`, `compaction_selection.go` and `compaction_rebind.go`, and from the new test helpers and the fixture generator; each note that remains states a hazard, a contract or an external quirk | the gate's `gofmt`/`vet` steps over the whole tracked tree |
| P2 — `compactRecord` measured `strings.TrimSpace(call.InputJSON)`, so a dense tool-input span, the condensed `_ccc_compacted` object and `bytes_saved` described trimmed bytes instead of the bound source input (the Codex `apply_patch` argument text ends in `\n`) | the bound `call.InputJSON` is what the threshold, `newCompactionSpan`, the condensed `orig_bytes`/`sha256` and the byte totals read; no trimmed copy reaches provenance, and JSON inspection needs none | `TestCompactionToolInputProvenanceMeasuresTheBoundInputVerbatim` |

The P2 case is load-bearing rather than illustrative: on the reviewed tree it answers `OriginalBytes:449`,
digest `f99c91d1…` and `BytesSaved:351` for a 450-byte input, and on this tree 450, `dbba7b73…` and 352 —
the four claims the finding names (`original_bytes`, `original_sha256`, the condensed `orig_bytes`/`sha256`
pair, and the saved-byte total) fail together when the trim returns.

~~~text
$ cd ccc && env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	101.265s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	70.133s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	2.980s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	1.828s
~~~

~~~text
$ env -u GOROOT python scripts/gate.py
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0010
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3684 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin…[this record's elision]
  PASS     selftest    Ran 611 tests in 86.024s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5899 …[this record's elision]
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | … | docs/evidence/0010-citations.tsv: 34 row(s) verified | …[this record's elision]
  PASS     secrets     no leaks found in 327 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
~~~

`citations` verifies this round's added row, so the manifest's 34 rows are the 34 tests the two stages
cite. The optional `portability` step answers the same `INCOMPLETE` §7 discloses, for the same reason (the
host's cached checkout is not the pin, and this host's clone limit cannot materialise one); the required
four steps are `PASS`. `git ls-files --eol` reports no `i/crlf` line.
