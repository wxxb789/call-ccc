# Plan — 0010 — Compact selected conversation regions at different densities

Status: implemented by the 0010 implement stage (2026-12-09). Contract:
[`docs/goals/archive/0010-selective-compaction.md`](../goals/archive/0010-selective-compaction.md). Evidence:
[`docs/evidence/0010-selective-compaction.md`](../evidence/0010-selective-compaction.md).

## Shape

The transform is a pure function over the read's document, placed after the selection closure and before
any writer:

~~~text
read → binding (keepAll) → selection (--select or the whole read) → compaction plan → transform
     → (spans == 0 ? the ordinary path : a re-bound closed selection) → target writer → read-back
~~~

- **`internal/ccc/compaction.go`** — the request gate (`CheckCompactionRequest`, the three sentinels),
  the validated settings, the per-read plan (protected reasons, eligible set, not-applicable ordinals)
  and the public report types.
- **`internal/ccc/compaction_transform.go`** — the deterministic engine: normalization, UTF-8-safe
  head/tail and leading excerpts, the JSON condensation of large tool inputs, the marker, the span audit,
  the loss rows and the disposition merge.
- **`internal/ccc/compaction_selection.go`** — the post-read gate (characterized read, ordinal space) and
  the run: it builds the whole-read selection when `--select` was not given, applies the plan, and
  re-binds a compacted selection when anything changed.
- **`internal/ccc/compaction_rebind.go`** — re-mints the binding over the compacted document and remaps
  every record, unit and decision handle by position.
- **`ccc/internal/ccc/fixturegen`** — two new committed fixtures (Claude and Codex sources) with large,
  multi-byte, repeated-line evidence, a large tool argument object and a source compaction boundary.

## Decisions taken before implementation (and where they departed)

1. **A changed compaction lowers through the closed-selection writer.** Compaction depends on the
   closure's call↔result pairing and the active-line answers, so the writer that checks those (the
   0009d/0018–0021 lowerings) is the one that publishes a compacted document. A request that changes
   nothing takes the ordinary path instead, which is what keeps the all-protected/below-threshold edge
   byte-identical to an unflagged conversion. *Departed:* the plan originally expected every compacted
   run to use the selected writer; the zero-span fallback was added when the byte-identity acceptance
   clause was read against the all-protected edge case (Q-0010-01), and the disposition rows that
   fallback adds carry the identity pass's own `keep`/`kept` in the 0009d plan columns because no
   writer plan ran (Q-0010-06).
2. **No new writer or format work.** Compaction edits the `Conversation` values the existing writers
   already read (`dialogueOf`, `resultText`, `ToolCall.InputJSON`), so every route's own lowering,
   losses and structural read-back stay the authority. The tests assert each route's read-back verifies
   the post-compaction items.
3. **`--select` runs first.** `selectFrom` establishes the carried stream and its closure; the plan then
   names ordinals against the read's `OrdinalSpace` and acts only on delivered records. An ordinal the
   selection excluded is reported as non-applicable and never revived.
4. **The marker is on every modified value.** The goal's "every compacted text value uses an explicit,
   deterministic provenance marker" is read literally: normalization-only changes and excerpts carry
   `[ccc:compacted …]`; a folded repeated run also carries `[ccc:repeated count=K]`; a condensed tool
   input is the prescribed `_ccc_compacted` JSON object.
5. **Eligibility is per record; results are linked-only.** A record is eligible when it is carried, not
   protected and named by `--compact-regions` (or all carried records when omitted). Within it, only
   results the read *linked* to a call are bounded, and persisted-output placeholders or results whose
   content blocks cannot be represented as text are left untouched (Q-0010-04).
6. **Fixtures are generated and sanitized.** The Claude compaction fixture's tool result is recorded as
   an errored outcome because OpenCode's selected lowering requires a stated status word (the existing
   0020 contract), and the record chain is linear with unique uuids so every seam's own membership and
   reachability checks can answer (Q-0010-05).

## Verification map

| Contract | Where |
| --- | --- |
| D1 deterministic core, policies, protection, UTF-8, tool inputs | `compaction_test.go` |
| D2 request gate, pair gate, ordinal space, selection composition | `compaction_gate_test.go`, `cmd/ccc/compaction_route_test.go` |
| D3 audit, dispositions, losses, human block | `compaction_test.go`, `cmd/ccc/compaction_route_test.go` |
| D4 five routes, read-back, source immutability, byte ordering | `continue_compaction_test.go` |
| D5 Codex's own loader under both policies | `scripts/codex-selected-native-check.py --compaction light|dense` |
| D6 race, gate, citations | evidence record and `0010-citations.tsv` |

## Not done by design

No LLM summarization (0011), no redaction (0012), no reasoning-trace editing (0013), no Copilot CLI work
(0015), no edits to the carried tree, no new database or index, no plugin/DSL framework.
