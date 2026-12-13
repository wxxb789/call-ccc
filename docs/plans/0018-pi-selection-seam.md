# Plan — 0018 — Fan the selection seam out to Pi

Contract: [`docs/goals/archive/0018-pi-selection-seam.md`](../goals/archive/0018-pi-selection-seam.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Reference-route implementation this fans out: [`docs/plans/0009d-codex-lowering.md`](0009d-codex-lowering.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
carries D1–D7 and the seam's carried-disposition set (D6); this increment proves D1–D5 and D6 on the Pi
route only, and re-opens no settled decision.

## Order and dependency

This is the first of the four route increments (`0018`–`0021`). It is dispatched after 0009d and 0009f are
accepted; the other three routes stay refused by name until their own increments.

## What this increment must not touch

- The selection and closure rules (`selection.go`), the binding (`binding.go`) and the frozen 0009a oracle
  (`oracle_test.go`, `testdata/oracle/`, `scripts/oracle-lock.txt`). The seam is consumed, not widened.
- The unflagged Pi and OMP writer's bytes: the default path is proven unchanged by the keep-all
  before/after receipts.
- `scripts/codex-native-check.py` and `scripts/codex-selected-native-check.py`; the selected Pi arm is added
  to `scripts/pi-native-check.py` as its own flag, so the unflagged runs it makes are unchanged.
- The other three routes (0019–0021).

## The Pi route's own surface

- **The closed product is the writer's input.** `ConvertSelectedToPiSession` builds the family's own
  builder from the selection's binding (the same identity, clock, tree and record shapes the unflagged
  path uses) and walks the read's records in order: delivered records are written through the one
  record-walk cell the unflagged writer uses (`writeMessage`'s body, now told a per-record plan), omitted
  records register their place and write nothing. No second selector pass, no reduced-document walk.
- **The tree is the source's own.** Because the omitted records are walked, each entry hangs off the
  entry of the record the source named as its parent, resolved through the records this conversion did
  write — the same place the unflagged writer gives an omitted record. That is D6(e) on this format:
  a child never falls back to the entry before it on the reduced stream.
- **The plan is the whole pairing.** `writeToolEvidence` writes only the results a closed unit names and
  skips the archive's derived summary entirely on the selected path. An id-less result is never paired by
  `solePendingCall` inference under selection: the binding links only recorded ids, so an id-less result
  is the selection's own unpaired result and is omitted and counted.
- **The leaf is the seam's answer.** The target's loader walks from the file's last entry, so the record
  that entry stands for is asked of `binding.onSourceLine`: a read that establishes it off the source's
  line refuses the whole selection (`ErrUnrepresentableLeaf`), and membership the read did not establish
  is never reconstructed from the unflagged line walk.
- **A compaction boundary's tool evidence is counted, not lost.** Pi's compaction entry carries a summary
  and no call or result. A selected conversion counts the boundary's calls and the planned results it
  accounts for (`compaction_record_tool_evidence`), the record's disposition row names the category, and
  a closed unit with one side on the boundary and the other outside it refuses rather than split. The
  shape is synthetic: no carried reader emits a `ConversationMessage` carrying `CompactionBoundary`
  today (the receipts are `CompactionLine` lines), so the negative case exercises the writer's contract
  input rather than a harness document, and the evidence and Q-0018-01 say so.
- **A delivered record the target tree cannot place refuses.** A linear-parse read states no source keys,
  and the conversation may be a projection rather than the document's whole tree: a record's final entry
  can land off the walk from the last written entry through `Entry.Parent`. The writer walks that chain
  once per conversion (the keyed-read case is two map tests per record) and refuses with
  `ErrUnrepresentableLeaf` when a delivered record is off it and the read stated no source line; on a
  keyed read the walk projects the read's own answer and establishes nothing new.
- **Every delivered record is accounted for.** After each record the writer checks that every recorded
  call was written or counted (coalesced projections included), every planned result was written or
  counted, and the record placed at least one item; otherwise the whole selection refuses by name before
  installation. `verifyItemsBelongToSelection` independently checks every item's value against the
  closure, and the structural read-back's plan check (`structure.selection`) proves the installed file
  matches the disposition table.
- **The pair gate.** `targetRoute`'s `ReferenceSource` becomes `SelectionSource`: a route carries a
  lowering exactly when it names the characterized source read, the gate accepts those pairs and refuses
  every other by name (goals 0019–0021), and the refusal names the pairs from the route table itself.

## Evidence

`docs/evidence/0018-citations.tsv` — one row per discrete decision a gate-runnable Go test discharges,
with the Pi native-load arm named in the header as deliberately not covered (the citations form holds Go
tests only) and recorded verbatim in `docs/evidence/0018-pi-selection-seam.md`. D4's default-path evidence
is the keep-all before/after receipts (`TestKeepAllConversionsMatchTheBeforeArmReceipts`, gate-runnable)
plus the throw-away probe's verbatim output for this increment's own tree.

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → PR → CI → machine review → merge`. A
round that grows the reviewed diff or trips the contractive breaker is an **abstraction-boundary failure
to report**, never a budget to raise.

## Where the implementation departed from this plan

Written at implementation time; the accepted plan leaves the plumbing open and these are the choices
taken, all inside the contract's clauses.

- **The text rule is the Pi writer's per-record accounting, not a copy of Codex's policy.** The reference
  route refuses a delivered record whose own text the writer cannot place, even when the same record also
  emits tool evidence, as its selected-path rule. The Pi route's selected rule is "every record-owned
  occurrence is written or named in the row's `lost` list": the Pi writer already counts every text
  omission in its own vocabulary (`system_records`, `unresolved_dialogue`, `non_dialogue_content`,
  `whitespace_only_dialogue`, …), so such a record travels as `emitted` with those categories in `lost`.
  What refuses is a record that placed **no item at all** — a sidechain turn, or a trace-only record
  whose block the item ledger does not carry (the reference route refuses the same shape). Both rules
  satisfy D1's "emitted, refused, or lost with a reason"; they are not interchangeable, and neither
  route's rule was weakened to share machinery.
- **Tool-evidence accounting is per record and mechanical.** The per-record check reads the writer's own
  counters (`coalesced_tool_call_projections`, the boundary categories) plus the item ledger, so a
  recorded call or a planned result that produced neither is a named refusal rather than a silent count.
  A closed unit with one side on a compaction boundary and the other outside it refuses, because both
  sides are counted whole only when both stand on the boundary.
- **`ItemReasoning` was not added.** A reasoning-only record has a Pi entry (its `thinking` block) but no
  item, and the item ledger is what the plan check derives from; a new item kind would need its own
  round-trip comparison, which this increment's bound does not cover. The record is refused by name, as
  the reference route refuses it.
- **The selected arm lives in the existing Pi script.** `scripts/pi-native-check.py` gains
  `--selection`/`--marker`/`--excluded-marker`; the unflagged path it already runs is unchanged, and the
  selected arm's native expectation is the harness's own `get_messages` answer rather than the file walk
  the unflagged arm compares against.
- **The leaf rule names the record by its handle, and the item check compares a call's id.** The first
  review round found the leaf rule recovering a record from its identity string — silent for an
  unattributed or repeated identity, and a lookup the 0009b handle discipline forbids — so the walk now
  answers the handle whose entry it wrote last. The same round found `ItemToolCall` matched by name and
  argument object alone, so the check now compares the recorded id where the source stated one. The
  boundary-split unit rule runs before anything is written, so both directions answer the same refusal
  rather than one of them hitting a per-record counter first.
- **The shared item check compares a call's argument input canonically.** The routes spell one recorded
  object differently — Codex writes the record's own bytes, Pi and Claude write them compacted — so the
  membership check canonicalises both sides: an object by its compact bytes, any other input by its
  trimmed bytes, with the empty object the object-requiring writers substitute for a non-object (and
  count) accepted for that record. The recorded id is compared where the source stated one. The first
  native Pi run found the spelling half: the check rejected the fixture's call before it was
  canonicalised.
