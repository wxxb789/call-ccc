# 0009b — Source binding and route isolation (re-cut: established-only)

**Status:** Ready 2026-11-21 (owner fork A2: goal 0009 decomposed into four ordered increments — the
native oracle frozen first, so the verifier can never again be co-mutated with the implementation it judges).
**Re-cut 2026-12-03** — the first attempt (`feat/0009b-source-binding`, head tag
`archive/0009b-source-binding-r2`) tripped the bounded-review rule at round 2 and was re-decomposed instead
of re-budgeted; the account is in [`docs/plans/0009-decomposition.md`](../plans/0009-decomposition.md),
"A2-2 re-cut, reduced".
**Context:** the umbrella contract is [`docs/goals/0009-selective-context.md`](0009-selective-context.md); the
decomposition's rationale, the two cross-family consults it came from, and the per-increment proof obligations
are in [`docs/plans/0009-decomposition.md`](../plans/0009-decomposition.md).

**Prerequisite:** [0009a](0009a-native-oracle.md) (its freeze is read-only for the rest of goal 0009).

## Intended advance

The read's **cross-record facts are materialised once**, into a bound source representation that carries
**only what the read established**, and the route table plus the CLI gate the selection flags to the
reference pair under a **keep-all** pass — behaviour preserving for every route, so nothing downstream has
to reconstruct what the read already knew.

## Bounds

No selection semantics in this increment: the keep-all pass must be indistinguishable from today's
unflagged conversion. No writer change beyond consuming the bound representation. **No per-dialect
inference**: a provider whose records do not state a fact contributes `unknown` for it, permanently, until
its own route increment characterizes it.

## Done when

- **D1 — Keep-all is byte-identical.** A keep-all selection produces the same target bytes as the
  unflagged conversion, on every route, proven by a before/after probe (D4 of 0009, inherited). The
  comparison must be **structural**: canonicalising the minted identifiers one-to-one and preserving the
  references between them, so that changing a parent edge in a synthetic target turns the comparison red.
  A normalisation that maps two different parent edges to the same bytes does not establish this clause.
- **D2 — The binding carries only what the read established.** For the source whose semantics this
  increment characterizes — the **Claude Code transcript** — every cross-record fact the read states is
  carried once: the occurrence identity a record names, a result's link to a call through that call's own
  recorded id, the lifecycle state a result's own status field states, and the active-line membership that
  follows from named parent links. Every fact the read does **not** establish is carried as
  *unknown*/*unestablished* and may not be upgraded anywhere downstream: an id-less event, an ambiguous or
  duplicated id, a parent a reader projected through a visible-ancestor rule, an archived summary with no
  recorded outcome, and a statusless carrier row a parser emits for pairing. Any other provider dialect is
  `unestablished` by contract until 0018–0021 characterize it — **a finding that names one more parser's
  quirk is answered by this clause, not by a new branch, field or inference.**
- **D2b — Legacy writer behaviour is named and separate.** The pre-existing line-walk the unflagged writers
  use (its fallback on a missing parent, its chain-through-a-tool-result rule) stays, for D1 byte identity,
  and is **named as unflagged writer lowering** — it is not established source truth and no other consumer
  reads it. The two concepts may not share one structure whose fields claim one thing and mean another.
- **D2c — No positional cache beside mutable messages.** No per-slice-index answer set is cached beside
  exported, mutable messages; a writer answers over the document it was handed, or rebinding is explicit.
  There must be no reachable path where mutating the document after a read panics a writer or applies stale
  membership decisions.
- **D3 — The flags are refused on every other pair before the source is opened**, asserted as **zero reader
  calls** and pinned before configuration load (a configuration that cannot be read must not mask the named
  refusal). On the reference pair the request is accepted under the keep-all pass — the decomposition
  exempts that pair from refusal — and **both help surfaces must state precisely what this build does**:
  that the specification is recorded and disclosed, and that nothing is filtered in this build. Both
  surfaces are pinned by tests.
- **D4 — Route isolation is provable from the file list:** this increment's changed paths include
  `targets.go`, `route_shared.go`, `cmd/ccc/main.go` and the three non-reference targets, and no later
  increment of goal 0009 may touch them.

## Declared limits (not defects, never re-reviewed)

- Facts the source never recorded — an archive summary with no outcome, a pairing-only carrier row, a
  projected parent edge, an id-less event — **cannot be established by `ccc`**. Carrying them as
  `unknown`/`unestablished` is the complete answer here; a later increment may only establish them by
  characterizing the dialect that dropped them, in its own goal.
- The higher-level property the umbrella contract states (`No target writer and no read-back verifier may
  infer a cross-record fact from the reduced stream`) is enforced by inspection and review until 0009c's
  closure makes it structural.

## Rules this increment must carry into `AGENTS.md`

`AGENTS.md` is this project's control file and grows with it. This increment records there:

1. the **established-only binding rule** above, including that a per-dialect inference is an
   abstraction-boundary failure to report rather than a fix, and that the Claude Code transcript is the one
   source this increment characterizes;
2. the **named-and-separate** status of the unflagged writer's line-walk;
3. the **review-bound rule re-measured** (see the plan): the raw readings it states — ">25 % of the whole
   reviewed diff" and "findings fail to decrease strictly" — are retired, because they fire on this series'
   own converged histories, and what is measured instead is the instrument's records; the class-level signal
   that decides a stalled loop is semantic and stays with the operator.

## Non-scope

Selection semantics (0009c); any target writer's lowering (0009d).

## Acceptance surface

`docs/evidence/0009b-citations.tsv` — discrete decisions plus the keep-all byte-identity probe (kept as an
artefact, not a gate test), and the refusal matrix driven from the route table rather than hand-enumerated.

## Stop and report

If the conductor's convergence signal fires, or a source read cannot establish a region a caller named,
report the gap — do not invent a recovered region or a raised bound. Stop on missing user-only authority or
irreversible changes; otherwise use reversible defaults and end with evidence paired to every clause above.
