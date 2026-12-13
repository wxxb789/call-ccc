# Plan — 0020 — Fan the selection seam out to OpenCode

Contract: [`docs/goals/archive/0020-opencode-selection-seam.md`](../goals/archive/0020-opencode-selection-seam.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
The fan-out this one follows: [`docs/plans/0019-omp-selection-seam.md`](0019-omp-selection-seam.md).
Reference-route implementation: [`docs/plans/0009d-codex-lowering.md`](0009d-codex-lowering.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
carries D1–D7 and the seam's carried-disposition set (D6); this increment proves D1–D5 and D6 on the
OpenCode route only, and re-opens no settled decision.

## Order and dependency

This is the third of the four route increments (`0018`–`0021`). It is dispatched after 0009d, 0009f and
0018/0019 are accepted; the remaining source-direction route stays refused by name until its own
increment. OpenCode is the linear database-backed target: it shares no format family with the file-backed
routes, and its installation is the harness's own importer, so the writer's product is the harness's own
import document, not a file.

## What this increment must not touch

- The selection and closure rules (`selection.go`), the binding (`binding.go`) and the frozen 0009a oracle
  (`oracle_test.go`, `testdata/oracle/`, `scripts/oracle-lock.txt`). The seam is consumed, not widened.
- The unflagged OpenCode writer's bytes and the keep-all receipts: the default path is proven unchanged by
  the before/after receipts.
- The Pi/OMP/Codex selected paths and their evidence. A route-independent report reader may be shared.
- The other routes (0021).

## The OpenCode route's own surface

- **A flat walk of the closure's records.** `ConvertSelectedToOpenCodeSession` walks the read's whole record
  stream, writes a message only for a record the closure carries, and records one disposition row per
  surfaced record (position, ordinal, requirement, plan, disposition, attributed items, narrowed
  categories). An omitted record writes nothing.
- **The tool part is the call's single outcome slot.** A closed unit's result is written only inside its
  call's part: the importer accepts `completed` (non-empty text) and `error`, and no state for a call that
  has not finished. A closed unit whose result has no truthfully writable text/status refuses the whole
  selection by name before installation; it is never published under an invented state, and an undischarged
  call on a delivered record is omitted and counted (`unpaired_tool_calls`) rather than completed.
- **One occurrence may cross on another record's message.** The harness's part lives in the call's
  assistant message while the result occurrence was read on the result's record. The writer attributes the
  call item to the call's record and the result item to the result's record, so D1's per-record accounting
  is exact and the plan check (`structure.selection`) counts each occurrence where the read found it.
- **`time.completed` is the importer's own required member.** Every assistant message — a source answer's
  and the writer's synthesized carried-call message alike — carries `time.completed`, measured on 2.2.5: an
  assistant record whose `time` carries `created` alone is accepted and silently dropped.
- **The compaction message cannot hold tool evidence.** A delivered boundary record publishes the boundary
  alone and counts the calls and planned results it accounts for (`compaction_record_tool_evidence`), named
  again in the record's disposition row; a closed unit with one side on the boundary and the other outside
  it refuses.
- **A flat conversation has no branch to hold an off-line record.** A delivered record the read established
  off the source's line refuses (`ErrUnrepresentableLeaf`); a membership the read did not establish is not
  reconstructed.
- **The verifier is the route's own.** `VerifyOpenCodeSessionStructure` derives the plan check from the
  items the round-trip comparison verified against the installed store.
- **The pair gate and both help surfaces.** `openCodeRoute` names the characterized Claude Code transcript
  and its `ConvertSelected`; the pair gate and both help surfaces spell the four pairs and goal 0021.
- **The native check is OpenCode's own.** `scripts/opencode-native-check.py --selection SPEC` (with
  `--marker`/`--excluded-marker`) converts a copy of the committed Claude fixture with `--select`, checks
  the report's selection block, disposition table and plan check through the shared report reader, asserts
  the markers against the harness's own `session export --standalone` answer, asserts every exported
  assistant record carries `time.completed`, compares the store's tool evidence with the source's own bytes
  for the carried parts, and proves the excluded markers present in the copied source's decoded records.
  **Source immutability is measured on `session export` records**, never the database file's bytes: the
  installed session's document is exported twice around the reads and must be identical, because the store
  moves with the harness's own WAL handling.
- **Subprocess isolation.** The native check already gives each harness command the run's own data root and
  pins `OPENCODE_DB` beside it (`replace_env` where a name must be removed), and every command carries
  `--standalone` immediately after its subcommand; this increment keeps those rules for the selected arm.

## Evidence

`docs/evidence/0020-citations.tsv` — one row per discrete decision a gate-runnable Go test discharges,
with the OpenCode native-load arm named in the header as deliberately not covered (the citations form holds
Go tests only) and recorded verbatim in `docs/evidence/0020-opencode-selection-seam.md`. The selected
arm's Python cases live under `scripts/tests/` (selftest). D4's default-path evidence is the keep-all
before/after receipt (`TestKeepAllConversionsMatchTheBeforeArmReceipts`, gate-runnable).

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → PR → CI → machine review → merge`. A
round that grows the reviewed diff or trips the contractive breaker is an **abstraction-boundary failure
to report**, never a budget to raise.

## Where the implementation departed from this plan

Written at implementation time; these are the choices the accepted plan left open.

- **The selected plan is built from units, not the tool-evidence pass.** The unflagged two-pass plan pairs
  every recorded result with a call; the selected pass plans only the closure's units, so a result the
  selection left behind can never answer a carried call. A call the source itself left undischarged is
  planned without an outcome, written nowhere, and counted.
- **A result item is attributed to the record it was read on.** Attribution is by occurrence, not by the
  message that happens to hold the part, so a result-only record's row is `emitted` with the item counted
  even though the harness holds the text inside the call's message.
- **A unit the importer cannot hold is refused while planning, before any message is written.** The plan
  asks the read's own facts for each unit's result (a stated status word, an outcome rather than progress,
  a word the importer can state, non-empty text) and names the writer's own category where one exists
  (`tool_result_statuses`, `nonterminal_tool_events`, `empty_tool_results`,
  `whitespace_only_tool_results`). No carrier loss window is consulted, so a refusal cannot borrow the
  carrier record's unrelated categories. A unit whose call and result are both read on a compaction
  boundary is exempt: that message writes no tool part, so the unit is counted by the boundary's evidence
  category and no outcome word is required of it.
- **The read-back compares the part's outcome word on a selected conversion.** The round-trip reader gains
  `resultStatus` only when the session carries dispositions: the intended result item states
  `completed`/`errored`, and the store's own reader answers the same word from the part's state. An
  unflagged item list claims no outcome word and keeps the text-only comparison it had; the difference
  report names the word beside the text's digest, so the digest stays the text's own.
- **`openCodeSelectedRecordDialogue` is the item check's rendering.** The harness's reader joins a text
  part and its wrapped reasoning trace with line feeds, so the selected assistant item is that rendering;
  `verifyItemsBelongToSelectionWithDialogue` takes the route's own rendering while the Pi/Codex routes keep
  the source projection.
- **A coalesced duplicate is filtered at the walk.** Two calls sharing an id are one part; the later
  projection is counted (`coalesced_tool_call_projections`), the boundary's call counter is charged the
  filtered list (so nothing is counted twice), and a unit whose call was the dropped projection cannot be
  written — the closure-wide unit check refuses rather than split the unit.
