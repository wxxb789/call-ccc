# Plan — 0009b — Source binding and route isolation

Contract: [`docs/goals/0009b-source-binding.md`](../goals/0009b-source-binding.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal file [`docs/goals/0009-selective-context.md`](../goals/0009-selective-context.md)
still carries the increment's `Done when` clauses D1–D7 and the seam's carried-disposition set (D6); this
increment proves the subset named in its own contract, and nothing here re-opens a settled decision (the
reference route, the refusal surface, the ID-less deferral).

## Order and dependency

This is increment **b of 4** of the goal-0009 decomposition. It is dispatched only after its
prerequisite is accepted; the four are strictly ordered because each one removes a class of defect from every
diff that follows it.

## What this increment must not touch

Selection semantics (0009c); any target writer's lowering (0009d).

## Evidence

`docs/evidence/0009b-citations.tsv` — discrete decisions plus the keep-all byte-identity probe. The manifest carries **discrete decisions plus this increment's native-load check** — not a
∀-shaped claim proved by example (owner Q1 = C, 2026-11-20).

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → commit → push → PR → CI → machine review
→ merge`. The conductor blocks on a convergence signal (executable-surface churn, a rising P0/P1 count
conjoined with executable churn, or the oracle lock — a round that moves a gate/checker script alongside
production code) and on the absolute review budget; a trip is an **abstraction-boundary failure to report**,
never a budget to raise.

## Where the implementation departed from this plan

- **The selection flags' own behaviour in this increment is keep-all, and it is disclosed rather than
  silent.** The plan's contract says the flags are gated to the reference pair *under a keep-all pass* and
  that this increment has no selection semantics; a request on the reference pair is therefore carried
  through the pass unchanged, and the run warns with the specification's own text that nothing was
  excluded (`keepAllWarning`) — in the human report and in `--json`. Refusing every specification on the
  reference pair was the alternative and was rejected: it would leave the pair gate's own
  "refuses the pair, never the flag" arm unprovable, and D1's keep-all selection would have no reachable
  form. A request that names nothing (`--select ""` supplied, `--strict-selection` alone) is refused
  before anything is read. The default is recorded in `docs/decisions/OPEN-QUESTIONS.md`
  (`Q-0009b-01`) with its reversal.
- **The pairing and lifecycle facts are materialised and consumed by the reference route's writer when it
  lowers closed units (0009d); the writers that consume the binding in *this* increment are every route's
  line answers.** The contract's second clause asks the binding to *carry* every occurrence identity,
  ownership link, lifecycle state and active-line fact the read can answer — the rows D2a–D2f pin that —
  and its bounds allow no writer change beyond consuming the bound representation. What a writer can
  consume byte-identically today is the line/leaf answer it used to re-walk
  (`TestTheCarriedBindingIsWhatTheWritersConsumeNotAFreshWalk`); none of the non-reference routes carries
  a reduced stream during goal 0009 (the flags are refused there), so their own pairing readings are not
  replaced here — 0018–0021 own that fan-out. The one predicate OpenCode duplicated
  (`openCodeResultStatesAnOutcome`) moved to the binding's own `resultStatesAnOutcome`.
- **"The three non-reference targets" are the three non-reference format families: Claude
  (`claude_target.go`), the Pi family whose writer Pi and Oh My Pi share (`pi_target.go`), and OpenCode
  (`opencode_target.go`)** — each now consumes the binding's line/leaf answer. Oh My Pi's own
  `omp_target.go` carried no reconstruction (`ConvertToOMPSession` delegates to the shared family writer)
  and needed no edit; the reference target's `codex_target.go` takes the same one-line consumption.
- **Mutation probes reached the worktree through a hard-link copy.** The probes were applied in a
  `/tmp` copy made with `cp -al`; `open(…, "w")` writes through a hard link, so the five touched files in
  this worktree carried the mutations and then their exact reversals. Every reversal was verified three
  ways — no `MUTATION` marker anywhere, the full narrowed Go suites green, and a re-run of the D1 probe
  printing byte-identical output to the run taken before the cycle — but no sha256 of those files was
  recorded before the cycle, so the restoration is established behaviourally rather than by a
  pre-recorded hash. Disclosed here and in the evidence record.
- **A reader seam was added (`SourceReads`).** The zero-reader-call assertion D3 asks for is only
  observable at the reader, so `ContinueOptions.Reader` became an interface (the shape the superseded
  narrower attempt had verified) and the two answers the concrete reader carries — its configuration and a
  provider's line-record declaration — are asked through a type assertion, read conservatively when the
  injected reader carries neither.

