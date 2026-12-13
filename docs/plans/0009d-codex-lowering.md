# Plan — 0009d — Codex lowering and native acceptance

Contract: [`docs/goals/0009d-codex-lowering.md`](../goals/archive/0009d-codex-lowering.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal file [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
still carries the increment's `Done when` clauses D1–D7 and the seam's carried-disposition set (D6); this
increment proves the subset named in its own contract, and nothing here re-opens a settled decision (the
reference route, the refusal surface, the ID-less deferral).

## Order and dependency

This is increment **d of 4** of the goal-0009 decomposition. It is dispatched only after its
prerequisite is accepted; the four are strictly ordered because each one removes a class of defect from every
diff that follows it.

## What this increment must not touch

The other three target routes; any edit to `scripts/codex-native-check.py`.

## Evidence

`docs/evidence/0009d-citations.tsv` — discrete decisions plus the Codex native-load check. The manifest carries **discrete decisions plus this increment's native-load check** — not a
∀-shaped claim proved by example (owner Q1 = C, 2026-11-20).

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → commit → push → PR → CI → machine review
→ merge`. The conductor blocks on a convergence signal (executable-surface churn, a rising P0/P1 count
conjoined with executable churn, or the oracle lock — a round that moves a gate/checker script alongside
production code) and on the absolute review budget; a trip is an **abstraction-boundary failure to report**,
never a budget to raise.

## Where the implementation departed from this plan

None yet.

Written at implementation time; the accepted plan leaves the plumbing open and these are the choices
taken, all inside the contract's clauses.

### The acceptance surface and the pair gate

- **The flags are performed only on the reference pair.** `CheckSelectionRequest` now accepts a request
  whose target route designates the read's source as its reference (the route table's own fact) and
  refuses every other pair by name, naming goals 0018–0021. The gate also owns the request's syntax:
  `--strict-selection` without `--select`, an empty specification and a malformed one are answered
  before any read, and the check now runs before `CheckVerifyOptions` on both seams (Q-0009b-06).
- **The closure is established only over the characterized read.** After the read, `Continue` refuses a
  selection over an archive projection or any provider other than the characterized Claude Code
  transcript. Selecting under facts the binding never established would let a split pair cross as two
  unrelated records; the refusal names the read instead. `characterizedRead` is one predicate shared by
  the binding and this acceptance, so the two cannot drift.
- **The route table carries the lowering entry.** `targetRoute.ConvertSelected` is set only on the
  Codex route; `convertSelected` repeats the refusal for an embedder that reaches a writer directly. A
  selected conversion never runs the unflagged `Convert`, so no second conversion (and no second
  identity) is built and discarded.

### The lowering

- **The closed product is the writer's input.** `ConvertSelectedToCodexRollout` walks the closure's
  `closedRecord`s in the read's order and the `closedUnit`s for result membership; the builder's record
  shapes, turn handling, clock and metadata are the unflagged ones through one shared constructor. The
  selected walk asks the closure's binding for each record's **established** membership
  (`onSourceLine`): a record the read established as off its selected line is refused, never revived,
  while membership the read did not establish (a linear fallback, a joined read) is not reconstructed
  from the unflagged writer's line walk and does not refuse the record. It writes only the results a
  unit closed and skips the archive's derived summary (it is not an occurrence the triple planned).
- **D1 is "the planned evidence or a refusal".** After each delivered record the walk asks what the
  writer produced: every recorded call, every planned result, at least one item, and no dropped
  record-owned text. A record that fails any of those checks refuses the whole selection with
  `ErrUnrepresentableSelection`, naming the ordinal, its position, the counterpart's ordinal when it was
  pulled in, and the writer categories whose counts moved (the writer's own answer, from `losses()`
  snapshots, not a second category list).
  A record whose own text has no truthful target record -- a system or other-role message, an
  unestablished rendering, non-dialogue or whitespace-only text -- is refused even when the same record
  also produced tool evidence, so the same evidence cannot be refused on one record and silently
  dropped on another. A closed unit's required result the writer cannot hold (no output text, whitespace
  only) refuses through the same error instead of leaving a half-unit. A selection whose every record is
  an empty container refuses rather than installing an empty session.
  The refusal happens in conversion, before the installer runs. It is a rule about the closure's
  `planEmit` occurrences: 0009c's own `planOmit` (an unlinked result, an empty container) is the
  selector's explicit disposition, counted by its report, not a lowering that failed. Declared format
  limits that are not a record-owned occurrence -- this target's plaintext reasoning trace, a result's
  unpaired status -- travel as narrowed evidence and are named in the row's `lost` list, so an
  `emitted` row does not overstate an unconditional carry.
- **The report's table is per record, and the plan check is on the artifact.** `ConvertSelectedToCodex`
  returns one `SelectionDisposition` per source record (position, ordinal, requirement, plan,
  disposition, item count); `Continue` copies it into `conversion.record_dispositions` beside 0009c's
  `conversion.selection`. `TargetItem` gained an unserialized `SourceOrdinal`/`SourcePosition`, so
  `VerifyCodexRolloutStructure` can derive, from the items the round-trip comparison already proved the
  installed file holds, whether every planned-emit row contributed an item and every planned-omit row
  none (`structure.selection`). Ordinals may repeat in a source's own numbering, which is why the plan
  check keys on the read position and the table carries both.
- **`SourceOrdinal` is zero on unflagged items.** Their comparison never reads it, and the frozen
  0009a oracle's bytes are untouched; the full suite re-runs it unchanged.

### Native acceptance (D3)

- **A new re-runnable arm, not an edit to the baseline.** `scripts/codex-selected-native-check.py`
  converts a copied fixture with `--select`, reads the report and the installed file back through a
  second `ccc inspect`, and drives Codex's own app server (`thread/resume`, `thread/read`). It imports
  `scripts/codex-native-check.py` by file location for the app-server client, the credential-free
  configuration seeding and the fixture-copy rule, so the unflagged check is not co-mutated and the two
  arms cannot drift on the protocol or the credential policy.
- **The script's own loader is the native check.** It converts with `--verify none` and then drives the
  app server itself, so the claim is made by the same session that reads the harness's view. A Windows
  loader answers a verbatim (`\\?\…`) path for the file it opened; the script normalizes that spelling
  before comparing it with the installed path. The archive is isolated to the scratch directory
  (`AGENTSVIEW_DATA_DIR`), so a host archive of another data version cannot mask the read-back.
