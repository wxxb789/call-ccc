# Plan — 0009f — The frozen oracle, mechanically enforced and reproducible

Contract: [`docs/goals/0009f-oracle-lock.md`](../goals/archive/0009f-oracle-lock.md).
Rationale, the decomposition and the v3 remainder: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. Goal 0009a's freeze is policy; this increment gives it a producer and a
machine. The v3 attempt (`archive/0009a-native-oracle-v3-r5`) is the starting point for the generator; the
lock is new, because the v3 plan deferred "the oracle lock's mechanical enforcement" to a conductor that is
not part of this tree.

## What proves what

- **One producer, safe CLI** (`ccc/internal/ccc/oraclegen/main.go`): the three frozen files are re-derived
  from the fixture logic the generator carries, into a root the caller names with `-root`; no default root,
  and an existing baseline is refused before anything is created. The frozen bytes are not edited.
- **Reproduction is gate-runnable** (`ccc/internal/ccc/oraclegen_test.go`): the command runs into a scratch
  root, the generated tree is compared with the committed one by file set and SHA-256, and the committed
  tree is re-hashed to prove the run did not write it. The generator subprocess is bound to this module
  (`GOWORK=off`, the package's own working directory, the caller's `GOFLAGS` inherited so the gate's build
  tags and module flags reach it), so an ambient workspace cannot substitute another module's code. One
  limit is disclosed: a `-modfile` given to the enclosing `go test` is a command-line flag, not an
  environment variable, so `go run` does not inherit it; under `portability.py` the generator is rebuilt
  against the tree's own `replace`, and the bytes it produces are still compared with the frozen baseline.
- **The freeze is enforced** (`scripts/oracle-lock.py`, `scripts/oracle-lock.txt`): every frozen path's
  digest is recorded beside the gate, and the checker answers a receipt per moved/missing/uncovered path.
  The gate runs it as the required `oraclelock` step, in the gate's own order and vocabulary.
- **The lock's failure is proved** (`scripts/tests/test_oracle_lock.py`, one case in
  `scripts/tests/test_gate.py`): a mutated artifact, a mutated frozen test, an added file, a deleted
  frozen file, a manifest entry outside the frozen set, a malformed entry, a duplicated entry and a
  missing manifest each answer FAIL with the receipt; the unmutated copy passes; the shipped gate over a
  mutated copy prints `GATE: FAIL` naming `oraclelock`; and the step's own failure branch answers FAIL
  with the checker's rc rather than PASS or the absent-hook N/A.

## The lock's shape, and why

A manifest of SHA-256 digests plus a pure file check is the same shape as `upstream-parity.py`: offline,
auditable, and cheap enough to be required. The alternative — hashing the frozen files inside the gate
itself — would put the expectation in executable code: a later round can edit code as easily as data, and
the repo's existing convention is that expectations are committed data beside the check. The manifest is a
separate, reviewable diff, and the checker's receipt names exactly what moved.

The limit is stated in the goal and in the checker's docstring: a caller can edit the manifest in the same
change, so the lock makes a move visible and attributable rather than impossible. That is what the
decomposition's "rejection receipt for a round that moves the frozen test together with production code"
needs from the tree: an answer the conductor and the operator can read. The conjunction with production
churn stays the conductor's rule; this increment does not pretend to implement a review loop in the gate.

## Mutation probes (D4, from the test suite and by hand)

- One byte flipped in `artifact.jsonl` → `moved: …` with the recorded and actual digests.
- One line appended to `oracle_test.go` → `moved: ccc/internal/ccc/oracle_test.go …`.
- One extra file under `testdata/oracle/` → `uncovered: …/extra.json`.
- A frozen file deleted → `missing: …/receipt.json`.
- A manifest entry outside the frozen set → `outside: docs/README.md`.
- A malformed and a duplicated manifest entry → `is not a SHA-256 digest` / `is listed twice`.
- The manifest removed → `oracle-lock.txt is missing`.
- A symlinked frozen file, or a symlinked frozen directory → `symlink: … must be a real path inside the
  tree, not a symlink`.
- The whole gate over the mutated copy → `GATE: FAIL` whose failing-step list names `oraclelock`, with the
  checker's receipt in the step detail.

The suite's HostCase re-runs everything with an empty `PATH`. The two gate cases drive the shipped
`main()` in-process and stub its host-dependent `gofmt` and `secrets` steps, so no case looks a tool up
and nothing in the suite skips outside the two guarded host runs.

## Budget

Bounded: one new command (~180 lines of Go), one Go test file (~90 lines), one checker (~150 lines of
Python), one test module, a manifest, and the docs the growth policy names (`docs/harness.md`, `AGENTS.md`,
the goal/plan/evidence/citations, one decomposition note, one OPEN-QUESTIONS entry). No writer change, no
schema, no network, no new dependency.

## Stage order

`implement → verify (gate) → simplify (report only) → apply → review → fix → gate → PR`. The dispatch
authorizes the PR and the squash merge; the branch is `feat/0009f-oracle-lock`.

## Where the implementation departed from this plan

None recorded at authoring time. Any change made by the review/fix stages is listed in
`docs/evidence/0009f-oracle-lock.md` rather than here.
