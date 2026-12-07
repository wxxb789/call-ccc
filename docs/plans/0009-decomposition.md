# Goal 0009 — decomposition (fork A2, owner decision 2026-11-21)

**Decided.** Goal 0009 is decomposed into four ordered increments, the native oracle frozen first. Two blind
cross-family consults converged (`proposals/0009-consult-2-gpt62.md`, `…-carbon.md`).

## What the consults converged on

1. **Still the gain > 1 class, not a benign test tail.** Carbon's three *non-byte* signals: (a) direct
   self-excitation — round 1's fix added ~133 lines to `scripts/codex-native-check.py` and round 2 filed two
   findings **inside that script**; (b) **severity inversion** — 1 P1 → 2 P1s across a fix round; (c) reviewer
   saturation — `7 → 6` over 311 → 392 KiB is two readings at the detector's emission horizon, not a
   draining pool. GPT: enough to stop, and names the evidence that would settle it (replay the adjudicated
   findings against both revisions and classify each as self-inflicted / displaced / uncovered baseline).
2. **The new root cause both name: the verifier is co-mutated with the implementation.**
   `scripts/codex-native-check.py` is a **second consumer** that re-derives stream invariants in Python, and
   the fix round edited it **in the same increment** as the Go emitter — so each round moves *both sides* of
   `Impl ⊨ Oracle`. In carbon's words: *if the judge must move to pass, escalate rather than iterate.* GPT
   reaches it from the other side: *a writer and its read-back can agree about a rollout that omitted the
   wrong result.*
3. **GPT's sharper D6 gap:** the handoff back from the writer says which **kinds of items** a source record
   produced. *"This record produced history" cannot prove "this pair survived."* A record can yield dialogue
   while the exact result that made it necessary is omitted.
4. **Both: keep the breaker's verdict, replace its formula** — bytes alone both false-positives (a clean
   increment adding table tests) and false-negatives (production churn under a net threshold).
5. **Both: no new parser, index or framework.** GPT states it explicitly; carbon's sum-typed AST is a larger
   design than the evidence requires. Adopted instead: a typed per-occurrence triple carried in the existing
   transient boundary, plus a **manifest receipt** the external checkers consume.

## The decomposition (four ordered increments, each inside single-pass audit)

| # | Increment | What it proves that the others cannot | Touches |
|---|---|---|---|
| **A2-1** *(superseded 2026-11-30 — the freeze moved into Go; see “A2-1 re-cut, reduced” below)* | **Freeze the native oracle** — `scripts/codex-native-check.py` + its tests + synthetic Codex fixtures, **zero Go changes** | The validator is sound on its own, and it is then **read-only for the rest of goal 0009** → the `Impl ⊨ Oracle` co-mutation loop is deleted as a class | `scripts/codex-native-check.py`, `scripts/tests/test_codex_native_check.py`, fixtures |
| **A2-2** | **Source binding + route isolation** — materialise the read's established cross-record facts once, wire the route table and CLI gating under a keep-all pass *(re-cut 2026-12-03: see “A2-2 re-cut, reduced” below)* | Binding extraction over arbitrary Claude logs carries what the read establishes and marks the rest `unestablished`, and is behaviour-preserving across all five routes; `targets.go` / `route_shared.go` / the other three targets leave every later diff, and `main.go` freezes its **route-gating and refusal** surface only (A2-4 adds the selection acceptance there) | `internal/ccc/conversation.go`, `route_shared.go`, `targets.go`, `pi/omp/opencode` targets, `cmd/ccc/main.go` |
| **A2-3** | **Selection + closure, pure and offline** — the selector, its refusal surface, and **closure by construction** before any writer sees the stream | Every post-selection stream is closed and well-formed by construction; the closure obligation names **both occurrences** (`this call` + `this result`), not the records that contain them | `internal/ccc/selection.go`, `selection_test.go` |
| **A2-4** | **Codex lowering + native acceptance** — the writer lowers each closed unit locally, validated by this increment's own read-back (the frozen 0009a baseline protects the **unflagged** path and takes no installed artifact) | `codex_target.go` is a stateless local homomorphism from closed units to Codex records, and Codex really opens the intended artifact | `internal/ccc/codex_target.go`, `codex_install.go`, `cmd/ccc/main.go` |

**Carried through all four:** the unflagged baseline stays a separate regression obligation; the flags are not
exposed before A2-4 — refused by name on **every** pair until then, with the reference pair's refusal naming
that the capability arrives at A2-4 (clarified by the A2-2 re-cut, 2026-12-03: 0009d's own Bounds state that
the flags are exposed at that increment, so A2-2 accepts nothing and filters nothing).

## The instrument change (both consults; operator-owned, reported not asked)

**As implemented (instrument v2, 2026-11-21):** the predicates that actually block a run are
`conductor.py:contractive_breach` — whole-diff growth past its threshold **and** its 128 KiB floor; executable
surface (implementation + gate/checker scripts, tests discounted) past 25 % **and** 30 KiB; a P0/P1 rise
conjoined with ≥ 16 KiB of executable churn; the oracle lock on checker growth **> 50 % and ≥ 4 KiB with no
production prerequisite**; a harness-only increment's checker against its own lower floor — plus the absolute
review budget. Two candidate additions (the raw finding-count trend and "self-excitation") were measured over
the series' 124 recorded rounds and rejected: both fire on histories that landed
(`probes/self-excitation-probe.py`).

**The original design sketch, for the record** (kept because it names the intent; where it differs from the
implemented predicates above, the implementation governs):

1. **Round-0 non-test entry ceiling** — refuse to enter the review loop when the initial **non-test** diff
   exceeds single-pass audit capacity (a saturated reviewer spends rounds, it does not converge).
2. **Non-test churn breaker** — growth and round-over-round churn computed on **non-test executable files
   only**; test/fixture growth gets its own, much higher runaway ceiling.
3. **Oracle lock** — block when a fix round moves a gate/checker script alongside production code: if the
   judge must change to pass, that is an escalation, not an iteration. *As implemented the production-code
   prerequisite was dropped and replaced by the checker's own growth threshold, so a checker-only round can
   trip it.*
4. **Severity monotonicity** — block on **any rise in P0/P1 count** (this catches PR #16 with zero dependence
   on bytes) and on a hunk-overlap defect yield ≥ findings retired. *As implemented the byte-free form was
   conjoined with executable churn, because the byte-free form misfires on this series' healthy histories
   (`pr3` r3, `pr4` r3, `pr9` r9, `pr15` r2 — all P0/P1 rises that converged).*

## What the owner decided, and what superseded what

- **PR #14** (the wide attempt) was closed unmerged after 19 zero-clean rounds; its head is tag
  `archive/0009-pr14-pre-forkA` and its review log is the negative-case corpus.
- **PR #16** (the first narrowing) was closed unmerged after the breaker tripped at round 2; its head is tag
  `archive/0009-pr16-pre-forkA2`. The oracle work it contains is the starting point for **A2-1**.
- **Instrument**: the convergence formula was replaced (not the verdict semantics) and calibrated against this
  series' own 11 recorded review histories — see `probes/contractive-instrument-v2-probe.py`, whose assertions
  separate the two non-contractive runs from the nine that converged.
- Goal **0009** itself is no longer a runnable id; it survives as the umbrella contract. The route fan-out
  (0018–0021) now depends on **0009d**.

## A2-1 re-cut, reduced (2026-11-30, owner decision)

The v3 form of A2-1 (`feat/0009a-native-oracle-v3`, PR #23) stopped at review round 5 — findings 6 → 2 → 2 →
2 → 5, a severity rise, non-contractive — and was re-decomposed rather than re-budgeted. What lands is the
**freeze only**: `ccc/internal/ccc/oracle_test.go` plus its frozen `ccc/internal/ccc/testdata/oracle/`, both
**read-only for the rest of goal 0009** — that rule is live policy, and 0009f made it mechanical: the gate's
required `oraclelock` step (`scripts/oracle-lock.py` over `scripts/oracle-lock.txt`) refuses a moved byte,
and `ccc/internal/ccc/oraclegen` is the frozen tree's only producer (goal 0009a's live contract). The v3 remainder moves
to goal **0009f** (owner-approved 2026-11-30): the `oraclegen`
command and its hardening (an explicit output directory; refusing to overwrite an existing baseline); the
oracle lock's mechanical conductor enforcement (a rejection receipt for a round that moves the frozen test
together with production code); the pristine-module binding for any generator subprocess; and the
gate/harness-portability work (retiring the nested full-suite self-run and the exact skip inventory). PR #23
stays open for that record; this note is the decomposition's account of the move. *(2026-12-07: the
generator and the in-repo lock landed as 0009f; the conductor's own enforcement and the portability subject
remain — Q-0009f-01 records that the latter needs its own bounded re-cut; the generator subprocess 0009f
binds is `oraclegen`'s against ambient workspaces (`GOWORK=off`) with the caller's `GOFLAGS` inherited,
while the wider per-subprocess binding, `-modfile` propagation included, stays with that remainder.)* *(2026-12-03: PR #23 was
closed and its head tag `archive/0009a-native-oracle-v3-r5` created, so the repository holds no open PR and
the single-writer guard is released — that closure is what let A2-2's re-cut start.)*

## A2-2 re-cut, reduced (2026-12-03, operator decision on the consults' verdict)

The first form of A2-2 (`feat/0009b-source-binding`, PR #25, head tag
`archive/0009b-source-binding-r2`) tripped the bounded-review rule and was re-decomposed rather than
re-budgeted. Series: internal review 3 findings (3×P2) → PR round 1 **7** (5×P2 + 2×P3, reviewed diff
142 574 B) → fix round → PR round 2 **7** (5×P2 + 2×P3, 253 725 B, +78.0 %). Never a strict decrease; zero
P0/P1 throughout; gate PASS and CI green at every head. `gdd`'s per-stage fix cap then blocked the loop.

Two cross-family consults, independent and converging — a **tools** lane (`gemini-4-carbon`, read-only,
cwd = repo) and a **closed-book** lane (`grok-4.6`), neither from the reviewer's family
(`gpt-6.2-sol`) — classified it as an **abstraction-boundary failure, unbounded within the review cap**.
The finding classes *migrated* instead of retiring: finality from non-outcome evidence (archive summary →
`completed`, then Copilot's pairing-only row overwriting `failed`); projected membership presented as
established (an unresolved parent guessed `holds`, then Pi's visible-ancestor projection recorded
`assumed=false`), and the fix round added two defects of its own (a position-indexed answer set cached beside
exported mutable messages, and regressions that pass on a hard-coded call index). Their shared account of the
root: the increment asked the binding for **closed-world** cross-record answers across the whole inherited
parser set, while the read boundary had already flattened the structural facts — so the binding became a
second reader adjudicating what it could not establish. Both lanes named the same remedy: **scope the claim to
what the read can establish, and never add another per-dialect inference.** Dossier, question, both answers
and the claim→verdict→evidence adjudication: `~/claw/tasks/2026-12-03/call-ccc-0009b/consult/`.

What lands as A2-2 now: the read→binding seam with an **established-only** contract scoped to the
characterized source's **surfaced document** (a Claude Code transcript as the carried reader returns it), the
refusal surface for the five routes — **refused by name
on every pair, including the reference one**, with both help surfaces stating that this build performs no
selection and naming where the capability arrives — and route isolation, with the positional cache retired and
the unflagged writer's line-walk named as a separate concept. Two contract points the re-cut settled, because
the first attempt's papers disagreed with each other: the flag rollout (0009d's Bounds expose the flags, so
A2-2 accepts nothing; `cmd/ccc/main.go`'s refusal surface is frozen here while 0009d adds the acceptance
surface its contract names) and the review-bound readings. What does **not** land anywhere in 0009: the
per-dialect inferences (they are answered by the contract's `unestablished` state, and the dialects get their
own goals in 0018–0021). One harness item rides the increment rather than being applied by hand: the
`AGENTS.md` review-bound clause is synced to the instrument, because **both of its raw readings fire on this
series' own landed histories** — "findings fail to decrease strictly" would have blocked `pr9` at round 4 of 13
(counts `8 → 7 → 4 → 4 → 2 → 2 → 2 → 2 → 3 → …`, a rise at round 9) and PR #9 merged on 2026-11-19 — and a
candidate mechanical replacement (a finding on a line the previous fix round added) was measured over all 124
recorded rounds and rejected: on production paths conjoined with "the count did not strictly decrease" it fires
on `pr7`, `pr8`, `pr9` and `pr12`; a two-hit threshold narrows it to `pr7` and `pr9`
(`probes/self-excitation-probe.py` and its output). The class-level signal is semantic and stays with the
operator, who decides it on a cross-family consult; what stops a stalled loop mechanically is `gdd`'s
per-stage cap plus the instrument's churn, severity and oracle rules.
