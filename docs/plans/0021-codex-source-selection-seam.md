# Plan — 0021 — Fan the selection seam out to the Codex source direction

Contract: [`docs/goals/0021-codex-source-selection-seam.md`](../goals/archive/0021-codex-source-selection-seam.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
The fan-out this one follows: [`docs/plans/0020-opencode-selection-seam.md`](0020-opencode-selection-seam.md).
Reference-route implementation: [`docs/plans/0009d-codex-lowering.md`](0009d-codex-lowering.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
carries D1–D7 and the seam's carried-disposition set (D6); this increment proves D1–D5 and D6 on the
Codex source direction only, and re-opens no settled decision.

## Order and dependency

This is the fourth and last of the four route increments (`0018`–`0021`). It is dispatched after 0009d,
0009f, 0018, 0019 and 0020 are accepted. The three earlier fan-outs carried the seam to a **target**: the
characterized Claude Code transcript read, written as Pi, OMP or OpenCode. This one carries it to the
**read**: the source is a Codex rollout, and the target is the Claude Code transcript the Codex → Claude
route established in goal 0003. The route table gains the fifth and last selection pair
(`codex:… --to claude`); after it, every supported direction that has a seam-aware writer also has a
selection lowering.

## What this increment must not touch

- The selection and closure rules (`selection.go`), the binding's established-only contract, and the
  frozen 0009a oracle (`oracle_test.go`, `testdata/oracle/`, `scripts/oracle-lock.txt`). The Codex source
  characterization is added at the read boundary, not inside a writer or a second reader.
- The unflagged Claude Code writer's bytes and report: the default path is proven unchanged by the
  before/after receipts, and the selected arm consumes the same record cells.
- The Pi/OMP/OpenCode/Codex selected paths and their evidence.
- The carried Codex reader. No second parser, no branch inference from record shapes, no rewrite of the
  source-side format.

## The Codex source's own surface

- **A characterized read.** `characterizedRead` accepts the Codex rollout read from its own transcript
  (`Fidelity.ReadFrom` "source"); an archive projection of the same session and every other provider stay
  unestablished, exactly as for the Claude Code transcript.
- **The read's occurrence pairing (`sourceResultPairs`) is carried once.** The inherited Codex reader folds a
  `function_call_output` onto the record that carries the call, and projects one multi-file
  `apply_patch` into one call row per file it names on that record. The seam groups the rows of one
  non-empty id on one record into one invocation (the first row is its unit), links the record's output
  to that unit, and only a result recorded elsewhere falls back to an id exactly one unit carries. The
  closure's units, its `calls_undischarged` count and the writer's coalescing all read that one answer;
  a window that leaves the call's record out still carries the call as the counterpart the read paired.
- **No identity or membership is invented.** A Codex read records no per-message identity and no parent
  relation, and its reader states no branch verdict; every such fact stays `unestablished`. The source
  direction's off-path case is therefore exercised through a declared synthetic shape
  (`docs/decisions/OPEN-QUESTIONS.md`, Q-0021-01), not through a production Codex read.

## The Claude Code route's selected surface

- **The read's whole record stream is walked.** Only the closure's records write entries; an omitted
  record registers its place and writes nothing, so each delivered entry hangs off the entry of the
  record the source named as its parent, resolved through the records this conversion wrote. A record
  the read establishes off the source's own line is omitted and counted
  (`inactive_branch_records`), with its disposition row planned `omit` and its lost category named:
  writing it would chain it to the place its raw relation resolves to -- where that place is the
  compaction boundary's synthesized summary record, the abandoned branch would read as post-compaction
  history. The record is never re-parented onto that node.
- **The closure's results are the only results written.** The archive-derived summary is not written on
  a selected conversion; a result the read links to no call is the selection's explicit omission and is
  counted by the selection, not paired by this writer. A closed unit recorded on a compaction boundary
  refuses: the transcript's boundary pair carries the summary and has no tool part, so the unit has no
  truthful place and the whole selection refuses by name rather than publish half of it.
- **A delivered record whose text has no truthful record refuses.** System/other-role text, an
  unestablished projection, non-dialogue content and whitespace-only text refuse the whole selection
  before installation, naming the record, the target and the writer's categories -- the same rule the
  reference route applies.
- **The plan check is the artifact's.** Every written item carries its source record position, and the
  structural read-back derives `structure.selection` from the items the round-trip comparison verified
  against the installed transcript. The disposition table has one row per surfaced record.
- **The pair gate and both help surfaces** name the five pairs (`claude:…` to Codex, Pi, OMP and
  OpenCode, and `codex:…` to Claude) from the route table itself, and refuse every other pair by name.
- **The native check is this route's.** `scripts/claude-native-check.py --selection SPEC` converts the
  Codex fixture with `--select`, checks the report's selection block, disposition table and plan check
  through the shared report reader, and asserts the markers against the installed transcript's own
  decoded records; excluded markers are proved present in the copied source so the exclusion claim
  cannot pass vacuously. The check's `ccc inspect` read and its conversion run against an archive
  isolated to the run's scratch directory, so a host archive of another data version cannot decide the
  result (the Codex check seeds the same variable for the same reason).

## Evidence

`docs/evidence/0021-citations.tsv` -- one row per discrete decision a gate-runnable Go test discharges,
with the native selected arm named in the header as deliberately not covered (the citations form holds
Go tests only) and recorded verbatim in `docs/evidence/0021-codex-source-selection-seam.md`. The selected
arm's Python cases live under `scripts/tests/` (selftest). D4's default-path evidence is the shared
keep-all before/after receipt (`TestKeepAllConversionsMatchTheBeforeArmReceipts`, gate-runnable).

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → PR → CI → machine review → merge`. A
round that grows the reviewed diff or trips the contractive breaker is an **abstraction-boundary failure
to report**, never a budget to raise.

## Where the implementation departed from this plan

Written at implementation time; these are the choices the accepted plan left open.

- **The call unit is a Codex-dialect fact, not a writer-only rule.** The binding groups one record's rows
  that share a non-empty id, because the carried Codex reader is what projected one invocation into
  them. A repeated id across records stays ambiguous (unlinked), and the Claude transcript's own pairing
  rule is unchanged; the grouping is not applied to another provider. Q-0021-03 records the decision.
- **The off-line shape is synthetic and declared.** The carried Codex reader states no per-record branch
  membership, so the production read never supplies the negative answer the omission rule asks for. The
  case supplies it through a wrapper over the real closure's binding and records the shape as synthetic
  (Q-0021-01), following 0018's synthetic boundary shape and 0020's flat-target refusal.
- **A closed unit on a boundary refuses rather than counting a ledger.** The Claude transcript's
  compaction pair carries the summary alone; there is no tool part or message to hold the boundary's
  calls and results. 0018 and 0020 count the boundary's evidence under a writer category because their
  formats have a message that can carry the count; this route's artifact cannot, so the selection
  refuses by name instead of dropping evidence. No carried Codex read records a call or result on a
  `compacted` record (the reader skips `replacement_history`), so the refusal is exercised by a synthetic
  shape and named in Q-0021-02.
- **The native check's archive is isolated.** The Claude check now sets `AGENTSVIEW_DATA_DIR` to its
  scratch tree for the conversion and the `ccc inspect` read. Without it, a host archive whose data
  version this build cannot read fails the read-back for a reason unrelated to the conversion; the Codex
  check already seeds the same variable.
