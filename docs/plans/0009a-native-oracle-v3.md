# Plan — 0009a — Freeze the Codex container fact (re-cut v3)

Contract: [`docs/goals/0009a-native-oracle.md`](../goals/0009a-native-oracle.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. This file re-cuts increment **A2-1** of the goal-0009 decomposition after the
first two attempts were closed unmerged (the closed head is tag `archive/0009a-native-oracle-v2-r12b`:
+6,147/−293, 0 lines of Go product change, 10 review rounds, 0 clean). The operator's cross-family consult
and its adjudication classified that design as an **abstraction-boundary failure with an unbounded bound**
and recommended the Go-first fork adopted here: the surviving purpose of A2-1 — a frozen judge of the Codex
artifact that later increments cannot co-mutate — moves to the side of the Go/Python boundary where the
artifact itself is produced, and nothing else is built.

## What proves what

- **The container fact has one Go producer** (`ccc/internal/ccc/oracle_test.go`): the bytes
  `ConvertToCodexRollout` returns for the committed conversation fixture
  (`ccc/internal/ccc/testdata/oracle/conversation.json`) are valid UTF-8, a sequence of whole
  LF-terminated JSONL lines (no CR, no trailing partial line, no empty trailing element), one JSON object
  per line, and they carry the frozen byte count, whole-file SHA-256 and per-line SHA-256 anchors of
  `testdata/oracle/receipt.json`.
- **The expectation is frozen data, not a second reader**: `testdata/oracle/artifact.jsonl` is the artifact
  the writer produced for the fixture and `testdata/oracle/receipt.json` holds the replay inputs
  (session id, instant, provider) and the container anchors. The test replays the frozen conversion and
  compares the writer's bytes against the committed files; it derives no expectation from the writer.
- **The frozen data is reproducible**: `internal/ccc/oraclegen` — a command of its own, so `fixturegen`
  keeps its cgo-free build — writes the whole oracle tree (it calls the writer for the artifact and digests
  what it wrote), and the existing generator pin test (`TestFixturesMatchTheirGenerator`) re-runs it into a
  scratch root and covers the tree, so the committed bytes have one documented origin.
- **The oracle lock now names the Go file** (owner instrument, `docs/plans/0009-decomposition.md`): a round
  that moves `ccc/internal/ccc/oracle_test.go` or its frozen expectation alongside production code blocks
  the series.

## Acceptance surface

`docs/evidence/0009a-citations.tsv` — rows for the goal's D1–D5/B1–B2 id spaces that a gate-runnable Go
test discharges — and `docs/evidence/0009a-native-oracle-v3.md` (commands with exit codes, the D3 mutation
probes and their outcomes, the D4 verbatim acceptance output, the LOC counts).

## Mutation probes (D3, run from the operator's side, then restored byte-identically)

Each container clause is broken by a small temporary patch to `ConvertToCodexRollout`'s own output and the
named test is run to observe the failure: an invalid UTF-8 byte; CRLF line endings; a truncated final line;
an appended blank line; one line turned into a JSON array; one whole extra record; a same-length in-place
byte flip; plus a mutated committed receipt for D2. Each probe's restore is proved by a sha256 comparison
of the writer file before and after.

## Budget

The dispatch's aim: ≤350 lines of net-new Go (the test and the oracle writer); ≤400 lines of net-new
prose and docs (goal, this plan, evidence, citations); nothing outside `ccc/internal/ccc/` plus this
increment's own plan/evidence/citations files and the goal file; **zero Python changes** (this branch's base
has nothing to delete). The aim was dispatch-side, not a measured estimate; the honest increment does not
fit it, and the owner kept the increment and accepted the overrun (2026-11-29, decision option 1).

Measured on the final tree, uncommitted changes included: the file-by-file `git diff --numstat origin/main`
table and the totals are stated once, in [`docs/evidence/0009a-native-oracle-v3.md`](../evidence/0009a-native-oracle-v3.md)
§6. Both aims were overrun; the delta is fix-round and consolidation cost, not a dispatch estimate error.

## Stage order

`implement → verify (gate) → report`. The authoring agent does not commit, push or open a PR; the operator
does the mechanical git work.

## Where the implementation departed from this plan

One thing the plan did not foresee: a conversion's turn identity is generated fresh (uuid v7) on every
call, so the artifact is **not** byte-reproducible as written — measured: two generator runs differed in
exactly the `turn_context` line's `turn_id`. The frozen artifact therefore pins that one member to a fixed
value named in the receipt, while every other byte is the writer's own; the test pins the writer's fresh
identity the same way before comparing. This is disclosed in the goal's "What is frozen" and in the
receipt's pinned value, not hidden.
