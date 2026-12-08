# Evidence — 0021 — Fan the selection seam out to the Codex source direction

Branch `wxxb789/call-ccc-0021` at base `814f1eb` (0020's squash merge). Contract:
[`docs/goals/0021-codex-source-selection-seam.md`](../goals/archive/0021-codex-source-selection-seam.md); plan:
[`docs/plans/0021-codex-source-selection-seam.md`](../plans/0021-codex-source-selection-seam.md) (its
"where the implementation departed" section names the choices the accepted plan left open); citations:
[`0021-citations.tsv`](0021-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, Claude Code `2.1.337`, the carried
AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`. The Go steps ran with the WinLibs UCRT GCC
`C:\Users\lhan\AppData\Local\Microsoft\WinGet\Packages\BrechtSanders.WinLibs.POSIX.UCRT_Microsoft.Winget.Source_8wekyb3d8bbwe\mingw64\bin\gcc.exe`
on `PATH` and `CGO_ENABLED=1`; the toolchain is outside the repository and is not part of the increment.
Output is quoted verbatim; where a run's line is quoted in part, the cut is marked
`…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/binding.go`** — the Codex rollout is the second characterized source. A record's
  rows that share a non-empty id are one invocation, whose unit is the first row (the inherited reader
  projects one multi-file `apply_patch` into them); the record's folded `function_call_output` links to
  that unit, and only a result recorded elsewhere falls back to an id exactly one unit carries. This is
  the seam's `sourceResultPairs` relation under this tree's shape, resolved over the whole read before any
  reduction. The Claude transcript's unique-occurrence rule is unchanged, and no identity or branch
  membership is established for the Codex read because the carried reader states neither.
- **`ccc/internal/ccc/selection.go`** — the closure counts invocation units rather than projected rows
  (`invocationUnit`), so a call the reader projected into several rows is one call for
  `calls_undischarged` and the closed units. Nothing else in the selection or closure changes.
- **`ccc/internal/ccc/claude_selection.go`** (new) — `convertSelectedToClaudeTarget` and
  `ConvertSelectedToClaudeTranscript` lower a closed selection into the Claude Code transcript. The
  read's whole record stream is walked: only the closure's records write entries, an omitted record
  registers its place and writes nothing, and only the closure's results are written (the archive's
  derived summary is not). A delivered record the read establishes off the source's own line is omitted
  and counted (`inactive_branch_records`), its row planned `omit` with the lost category named, so it is
  never chained onto the place its raw relation resolves to — where that place is a compaction
  boundary's synthesized summary record. A delivered record whose own text has no truthful record
  refuses the whole selection by name; a closed unit recorded on a compaction boundary refuses; a
  selection whose every record places no item refuses rather than install an empty session.
- **`ccc/internal/ccc/claude_target.go`** — the writer gained its selected mode: `writeMessage` and
  `writeToolEvidence` take the closure's per-record result plan, the builder carries the selected flag,
  the off-line counter and the dropped-text answer, the builder construction is one shared function for
  both entries, and `selectionLosses` adds `inactive_branch_records` only on a selected conversion. The
  unflagged path's record rules and bytes are unchanged; every selected item carries its source record
  position.
- **`ccc/internal/ccc/claude_install.go`** — `VerifyClaudeTranscriptStructure` derives the plan check
  (`structure.selection`) from the items the round-trip comparison verified against the installed file.
- **`ccc/internal/ccc/targets.go`, `selection_gate.go`, `continue.go`, `cmd/ccc/main.go`** — the Claude
  route names the Codex rollout as its `SelectionSource` and sets `ConvertSelected`; the pair gate and
  both help surfaces name the five pairs (claude → Codex, Pi, OMP, OpenCode and codex → Claude) from the
  route table and refuse every other pair by name; the source refusal names both characterized reads.
- **`scripts/claude-native-check.py`** — `--selection SPEC`, `--marker` and `--excluded-marker`: the
  selected arm converts with `--select`, checks the report through the shared
  `native_check_common.check_selection_report`, and asserts the markers against the installed transcript's
  own decoded records; each excluded marker is also proved present in the copied source. The conversion
  and the `ccc inspect` read run against an archive isolated to the run's scratch tree
  (`AGENTSVIEW_DATA_DIR`), so a host archive of another data version cannot decide the verdict.
- **Tests** — `ccc/internal/ccc/claude_selection_test.go` (new; the ordinary lowering, the read's
  projection group, the broken-ancestry pairing, the off-line omission both ways, the text refusal and
  the boundary-unit refusal, and the characterization provenance), the pair-gate/route-table and CLI
  matrices over all five pairs, and the native check's selected-marker cases under `scripts/tests/`.
- **Documents** — this record, the citations manifest, the plan; `docs/runtime-invariants.md` (the 0021
  contract and scope), `docs/conventions.md` (the selected source direction's omission rule) and
  `docs/harness.md` (the selected Claude arm),
  `docs/goals/` (0020 archived at `814f1eb` with its links retargeted; 0021's prerequisite pointed at
  accepted 0009d/0009f and its status set to the branch),
  `docs/decisions/OPEN-QUESTIONS.md` Q-0021-01/02/03.

## 2. Offline checks — the full local gate

The final tree's gate, run from the repository root with the compiler above:

```
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0021
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3643 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin, and this run does not delete a directory it did not create: C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 563 tests in 56.212s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5829 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 (its symlink layer stores a link's target with backslashes, so the pin's target was folded to compare; git's own working-tree comparison of those links is the same spelling, and their index entries are still the pin's) | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: ag…
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 18 row(s) verified | docs/evidence/0009d-citations.tsv: 12 row(s) verified | docs/evidence/0009f-citations.tsv: 3 row(s) verified | docs/evidence/0018-citations.tsv: 13 row(s) verified | docs/evidence/0019-citations.tsv: 16 row(s) verified | docs/evidence/0020-citations.tsv: 19 row(s) verified | docs/evidence/0021-citations.tsv: 16 row(s) verified
  PASS     secrets     no leaks found in 257 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

`portability` is the disclosed network step; the cached checkout on this host is a different revision
and the step refuses to delete a directory it did not create. Every required step (`parity`,
`oraclelock`, `citations`, `selftest`) and every Go step passed.

## 3. The Claude Code native selected arm, against the installed harness

`scripts/claude-native-check.py --selection 0-2` (no `--resume-prompt`, so no model turn) ran against the
installed Claude Code binary. The selected conversion carried records 0–2 — the opening prompt, the shell
call with its folded output, and the first answer — and left the compaction boundary and the exchange
after it behind. The checks and their answers:

```
PASS: ccc builds with the flags upstream ships
PASS: the conversion reports carried evidence and a non-zero loss category — carried 2 message(s), 1 user message(s), 1 assistant message(s), 1 tool call(s), 1 tool result(s), 0 compaction boundary(ies), 2026 byte(s); non-zero loss categories: tool_result_sources=1, result_record_instants=1, tool_name_vocabulary=1, message_model_attribution=3
PASS: the session is installed under the project directory its working directory spells to — projects\Q---tools--temp-ccc-claude-native-check-rc5lm69k-workspace-example-api\fa128de8-ca1e-4768-939e-a9c41b307f83.jsonl [hard-link]
SKIP: the installed session is readable and writable only by its owner — this host reports no POSIX mode bits, so the owner-only request cannot be read back here (the request is the checkable half of the rule on such a host)
PASS: the target identity is new and is not the source's — fa128de8-ca1e-4768-939e-a9c41b307f83, not one of the 1 id(s) already in the home
PASS: the installed file is one JSON object per line — 2026 bytes (the target's own read of it is the load check)
PASS: the structural read-back of the installed file is verified — verified — the inherited AgentsView Claude reader over the installed session
PASS: the conversion reports the selection it performed — state=converted, spec='0-2'
PASS: the selection names the records it carried and the ones it left behind — included=3, excluded=3, necessities=0
PASS: the disposition table accounts for every record the read surfaced — 6 row(s) for the report's 6 record(s)
PASS: the disposition rows name the read's own order — positions 0,1,2,3,4,5
PASS: every planned-emit record was emitted with at least one target item — 3 planned-emit row(s)
PASS: every planned-omit record produced no target item — 3 planned-omit row(s)
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 6, "planned_emit": 3, "planned_omit": 3, "emitted": 3, "omitted": 3}
PASS: the installed transcript's own records hold the selected history: 'Where is the retry cap configured?'
PASS: the installed transcript's own records hold the selected history: 'It is set in internal/retry/config.go.'
PASS: the installed transcript's own records hold the selected history: 'internal/retry/config.go:41: maxBackoffSeconds = 30'
PASS: the installed transcript's own records omit the excluded history: 'And the attempt limit?'
PASS: the excluded marker is in the source the selection leaves behind: 'And the attempt limit?'
PASS: the installed transcript's own records omit the excluded history: 'Four attempts, in internal/retry/policy.go.'
PASS: the excluded marker is in the source the selection leaves behind: 'Four attempts, in internal/retry/policy.go.'
PASS: the installed transcript's own records omit the excluded history: 'Compacted: the retry cap question was answered'
PASS: the excluded marker is in the source the selection leaves behind: 'Compacted: the retry cap question was answered'
PASS: the inherited reader reads the installed file back as what was written — ccc inspect claude:fa128de8-ca1e-4768-939e-a9c41b307f83: {"messages": 4, "user_messages": 2, "assistant_messages": 2, "system_messages": 0, "tool_messages": 0, "system_records": 0, "sidechain_messages": 0, "compact_boundaries": 0, "tool_calls": 1, "tool_results": 1}; the conversion's own structure read-back: {"session_id": "fa128de8-ca1e-4768-939e-a9c41b307f83", "messages": 4, "user_messages": 2, "assistant_messages": 2, "tool_calls": 1, "tool_results": 1, "compaction_boundaries": 0}; carried: 1 tool call(s), 1 tool result(s), 0 compaction boundary(ies), 2 message(s)
PASS: the reported resume command names the binary, the session, the working directory and the data directory — resume_command="cd 'Q:\\.tools\\.temp\\ccc-claude-native-check-rc5lm69k\\workspace\\example-api' && CLAUDE_CONFIG_DIR='Q:\\.tools\\.temp\\ccc-claude-native-check-rc5lm69k\\claude-home' 'C:\\Users\\lhan\\AppData\\Local\\mise\\installs\\claude-code\\latest\\claude.EXE' --resume fa128de8-ca1e-4768-939e-a9c41b307f83" exec_resume_command="cd 'Q:\\.tools\\.temp\\ccc-claude-native-check-rc5lm69k\\workspace\\example-api' && CLAUDE_CONFIG_DIR='Q:\\.tools\\.temp\\ccc-claude-native-check-rc5lm69k\\claude-home' 'C:\\Users\\lhan\\AppData\\Local\\mise\\installs\\claude-code\\latest\\claude.EXE' -p --output-format json --resume fa128de8-ca1e-4768-939e-a9c41b307f83 -- '<prompt>'" environment={'CLAUDE_CONFIG_DIR': 'Q:\\.tools\\.temp\\ccc-claude-native-check-rc5lm69k\\claude-home'}

the target harness's own loader, as the conversion's own report words it:
    the harness's loader resolved the installed session and answered about it (subtype "success", terminal reason "api_error", result "Not logged in · Please run /login"); the same command with an unknown session id answered "No conversation found with session ID: 2035a47a-aca1-4ae6-b1b3-2db42df5d025". The check ran against a throw-away copy of the converted bytes (Q:\.tools\.temp\ccc-claude-load-695274025\projects\Q---tools--temp-ccc-claude-native-check-rc5lm69k-workspace-example-api\fa128de8-ca1e-4768-939e-a9c41b307f83.jsonl) with --bare and with ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN, ANTHROPIC_BASE_URL, ANTHROPIC_MODEL, ANTHROPIC_DEFAULT_HAIKU_MODEL, ANTHROPIC_DEFAULT_OPUS_MODEL, ANTHROPIC_DEFAULT_SONNET_MODEL, ANTHROPIC_SMALL_FAST_MODEL, CLAUDE_CODE_OAUTH_TOKEN, CLAUDE_CODE_USE_BEDROCK, CLAUDE_CODE_USE_VERTEX removed from the environment, so the loader read the session without a model turn, and the installed file is unchanged (273aa74ddbe8)
PASS: the target harness's own loader resolves the installed session — verified — the harness's loader resolved the installed session and answered about it (subtype "success", terminal reason "api_error", result "Not logged in · Please run /login"); the same command with an unknown session id answered "No conversation found with session ID: 2035a47a-aca1-4ae6-b1b3-2db42df5d025". The check ran against a throw-away copy of the converted bytes (Q:\.tools\.temp\ccc-claude-load-695274025\projects\Q---tools--temp-ccc-claude-native-check-rc5lm69k-workspace-example-api\fa128de8-ca1e-4768-939e-a9c41b307f83.jsonl) with --bare and with ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN, ANTHROPI
SKIP: a real turn continues from the installed session — not attempted: pass --resume-prompt to run one
PASS: the source session is unchanged — sha256 0529bd059de08a6a… (the scratch source root is identical)
PASS: the unrelated session in the target home is unchanged — sha256 ea0637aa72755a0b…
PASS: no pre-existing session in the target home changed — 0 pre-existing session file(s)

28 check(s) passed, 0 failed, 2 skipped
```

The load check's own report is the engine's: the loader resolved the installed session, and the same
command with an unknown id refused it. The model turn was not run (`--resume-prompt` absent), so no
claim is made about a real turn; the two skips are the host's POSIX mode bits and the unrequested turn.

The unflagged arm was re-run after the archive isolation was added as its control:

```
PASS: the inherited reader reads the installed file back as what was written — …[this record's elision]
PASS: the target harness's own loader resolves the installed session — verified — …[this record's elision]
SKIP: a real turn continues from the installed session — not attempted: pass --resume-prompt to run one

12 check(s) passed, 0 failed, 2 skipped
```

## 4. The three negative cases, red without / green with the carried disposition

The selected records are held fixed in both arms of each case; only the seam's answer moves.

| case | green (the carried disposition) | red (without it) | test |
| --- | --- | --- | --- |
| the read's projection group | the record's folded output links to the first row's invocation: one call, one result, `coalesced_tool_call_projections=1`, `calls_undischarged=0`, `unpaired_tool_results=0` | the same read without the dialect's facts has no unit: `unpaired_tool_results=1`, `calls_undischarged=2`, and the written transcript holds no output | `TestClaudeSelectedConversionPairsTheCodexProjectionGroupAsTheReadDid` |
| the broken ancestry | the window `2` carries the call at 0 as a necessity, writes the result under the read's call, and the result's `parentUuid` is the call's entry | the same spec without the link has no unit; the delivered record places nothing and the conversion refuses (`ErrUnrepresentableSelection`) | `TestClaudeSelectedConversionPairsAResultWhoseAncestryTheWindowLeftOut` |
| the off-path branch | the read's negative membership is carried: the delivered record is omitted, `inactive_branch_records=1`, its row is `omit` with that category, and the file holds no branch text | the same records and window without the carried answer write the record, and its `parentUuid` is the compaction boundary's synthesized summary record — the branch is re-parented onto the boundary | `TestClaudeSelectedConversionOmitsAnOffPathBranchRatherThanReparentItOntoTheBoundary` |

The projection row is also asserted on the committed `2026/05/06` Codex rollout: the carried reader
gives one `apply_patch` touching two files as two call rows on one record with the output folded there,
and the selected conversion writes one call and its output.

The off-path shape is synthetic and declared: the carried Codex reader surfaces no per-record identity,
parent relation or branch verdict, so a production Codex read cannot state the negative membership. The
shape, the wrapper that supplies the one answer and the code path it exercises are named in
`docs/decisions/OPEN-QUESTIONS.md` Q-0021-01; the carried reader's surface is described in §1. The
boundary-unit refusal is Q-0021-02; the projection group is Q-0021-03.

## 5. What this record does not claim

- **A real turn.** No `--resume-prompt` was run, so the selected session is proven loadable by the
  harness's own loader, not proven to answer a turn.
- **A production Codex read's off-line membership.** The carried reader states none; the omission rule is
  proved on the declared synthetic shape, not on a source file.
- **A boundary's counted tool ledger.** This route refuses a closed unit recorded on a boundary; the
  artifact has no record that could carry the count (Q-0021-02).
- **A source read that carries record identities.** The carried Codex reader surfaces none, so this
  route's production read writes a linear stream; the tree-target behaviour for a read with its own
  identities is the pre-existing writer's, not claimed here.
- **Any other route's selected bytes.** The Pi/OMP/OpenCode/Codex selected paths and their evidence are
  untouched; the shared keep-all receipt covers the default path of every route.
