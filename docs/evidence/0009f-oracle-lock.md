# Evidence — 0009f — The frozen oracle, mechanically enforced and reproducible

Branch `feat/0009f-oracle-lock` at base `df20848` (0009d's squash merge). Contract:
[`docs/goals/0009f-oracle-lock.md`](../goals/archive/0009f-oracle-lock.md); plan:
[`docs/plans/0009f-oracle-lock.md`](../plans/0009f-oracle-lock.md); citations:
[`0009f-citations.tsv`](0009f-citations.tsv).

## 1. The frozen bytes did not move

The four frozen paths' SHA-256, before the increment (measured at base) and after it (the lock's own
recording) — identical, which is the clause this increment's bounds put first:

| path | sha256 (before and after) |
| --- | --- |
| `ccc/internal/ccc/oracle_test.go` | `262a7232a806f24b104a4a6d8291b3f3bb986b5f2217b7b98a6aa97449ade556` |
| `ccc/internal/ccc/testdata/oracle/artifact.jsonl` | `bcf0d1f71426116687cb7ae0bbc94389126cb8ff86e95b370968d835e3fff9b4` |
| `ccc/internal/ccc/testdata/oracle/conversation.json` | `c54921d9e984fd5c704e3f2e7cfc50f64dc6dcd2ce67809fd89753aadc636cb9` |
| `ccc/internal/ccc/testdata/oracle/receipt.json` | `9ff4e81c41c1209b15b0792a166641112c476200bed36589b6eb8faf0ec26d57` |

## 2. The generator reproduces the baseline (D1/D2)

From `ccc/` on the implementation host (Windows, MinGW-w64 16.2.0 as the C compiler):

```text
$ CGO_ENABLED=1 GOFLAGS=-mod=mod go run ./internal/ccc/oraclegen -root <scratch>
wrote <scratch>\artifact.jsonl
wrote <scratch>\conversation.json
wrote <scratch>\receipt.json
rc=0

$ diff -r internal/ccc/testdata/oracle <scratch>
(no output)
```

The scratch digests are the receipt's own (`bcf0d1f7…`, `c54921d9…`, `9ff4e81c…`). The generator refuses
a second run into the same root (`oraclegen: refusing to overwrite the existing baseline <path>…`, exit 1,
and the tree's digests are unchanged) and refuses a missing `-root` (exit 2, `-root is required`); both
refusals are pinned by Go tests rather than quoted here alone.

```text
$ CGO_ENABLED=1 go test -count=1 -tags fts5 -run 'TestOracleGen|TestCodexContainerFactsMatchTheFrozenReceipt' -v ./internal/ccc
=== RUN   TestCodexContainerFactsMatchTheFrozenReceipt
--- PASS: TestCodexContainerFactsMatchTheFrozenReceipt (0.02s)
=== RUN   TestOracleGenReproducesTheFrozenTree
--- PASS: TestOracleGenReproducesTheFrozenTree (13.43s)
=== RUN   TestOracleGenRefusesToOverwriteTheBaseline
--- PASS: TestOracleGenRefusesToOverwriteTheBaseline (11.56s)
=== RUN   TestOracleGenRequiresAnExplicitRoot
--- PASS: TestOracleGenRequiresAnExplicitRoot (3.89s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	30.165s
```

`TestCodexContainerFactsMatchTheFrozenReceipt` is 0009a's frozen test, unedited and re-run: its green line
is the control that this increment did not weaken the oracle it locks.

## 3. The lock's receipt (D3/D4)

Hand run on a scratch copy of the frozen tree, one byte flipped at offset 1045 of `artifact.jsonl`:

```text
$ python <copy>/scripts/oracle-lock.py --root <copy>
oracle-lock: FAIL — the frozen 0009a oracle moved, or its lock no longer covers it
  moved: ccc/internal/ccc/testdata/oracle/artifact.jsonl recorded sha256 bcf0d1f71426116687cb7ae0bbc94389126cb8ff86e95b370968d835e3fff9b4, actual 80ce5d4d2d5ac254265f3fe6b7fa556f58e98a83bb898daef2ba16100a9d0ec0
  the frozen oracle is read-only for goal 0009 (docs/goals/archive/0009a-native-oracle.md); moving a byte is a deliberate, disclosed act that rewrites scripts/oracle-lock.txt in the same change
rc=1
```

The same copy with a frozen file replaced by a symlink to identical bytes (the case the checker exists to
refuse, because the freeze names files, not the bytes they happen to point at):

```text
$ python <copy>/scripts/oracle-lock.py --root <copy>
oracle-lock: FAIL — the frozen 0009a oracle moved, or its lock no longer covers it
  symlink: ccc/internal/ccc/testdata/oracle/artifact.jsonl must be a regular file, not a symlink
rc=1
```

The frozen *test file* replaced by a symlink to an external copy with the same bytes (the shape the
second Codex round found; the third symlink case is the artifact inside the directory):

```text
$ python <copy>/scripts/oracle-lock.py --root <copy>
oracle-lock: FAIL — the frozen 0009a oracle moved, or its lock no longer covers it
  symlink: ccc/internal/ccc/oracle_test.go must be a real path inside the tree, not a symlink
rc=1
```

A frozen *directory* replaced by a symlink to an external copy of the same three files:

```text
$ python <copy>/scripts/oracle-lock.py --root <copy>
oracle-lock: FAIL — the frozen 0009a oracle moved, or its lock no longer covers it
  symlink: ccc/internal/ccc/testdata/oracle must be a real path inside the tree, not a symlink
rc=1
```

The committed tree answers `oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt` (exit 0).
The suite (`scripts/tests/test_oracle_lock.py`, fifteen cases) turns each frozen shape red in a copy —
the artifact byte, a line appended to the frozen test, an added file under `testdata/oracle/`, a deleted
frozen file, a manifest entry outside the frozen set, a malformed entry, a duplicated entry, the manifest
removed, and a symlinked frozen test, artifact or directory — and requires the shipped gate's own `main()` over a mutated copy to print
`GATE: FAIL — oraclelock`, with the unmutated copy printing `GATE: PASS`. The step's own failure branch (a
checker that exists and refuses is a FAIL carrying its rc and receipt) is pinned separately in
`scripts/tests/test_gate.py` (`test_oraclelock_hook_that_fails_fails_the_gate`).

## 4. The lock is required, and what that rests on

`scripts/gate-required.txt` lists `oraclelock`, so a missing/failing lock can only be a gate failure, not
a partial pass. The limit is disclosed in the goal, `docs/harness.md` and the checker: a caller can move
the frozen bytes by editing the manifest, the checker, the gate's step or `scripts/gate-required.txt` in
the same change, so the lock makes a moved judge visible in review or in the gate's `partial` verdict, not
impossible; the production-churn conjunction stays the external conductor's rule (Q-0009f-02). The v3
remainder's gate/harness-portability subject is split out with its own recorded decision (Q-0009f-01).

## 5. The gate, over this tree

`python scripts/gate.py` on the implementation host (Windows; MinGW-w64 on `PATH` for CGO), run on the
tree at `8d24ea3`; the edits after it in this record are prose only:

```text
  PASS     gofmt       3637 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout … is not a clean checkout of the pin …
  PASS     selftest    Ran 510 tests in 72.505s (rc=0)
  PASS     parity      … files seen by git: 5809 … symlinks hashed by their link target: 4 …
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   … docs/evidence/0009f-citations.tsv: 3 row(s) verified
  PASS     secrets     no leaks found in 252 file(s) this repository owns …
GATE: PASS (partial: portability did not run — see reasons above)
```

The `portability` skip is the host boundary, not the tree: the host's cached pin checkout was at another
revision, and a fresh-cache retry (`CCC_UPSTREAM_CACHE=<new dir>`) answered `portability: INCOMPLETE — …
git checkout --detach 83195c8a… failed (rc=128): … Filename too long`, which is the Windows path-length
limit `docs/harness.md` already discloses for `windows-latest`. CI runs the same gate on `ubuntu-latest` and
`windows-latest`; this record quotes the local run it was produced on rather than claiming a full pass. All
three required steps present before this increment (`parity`, `citations`, `selftest`) passed, and so did
the new required step. The frozen test's own case is green inside the `test` step's 3 packages.

## 6. Measured size


`git diff --numstat df20848 386345c`: **1221 added / 33 removed** across 21 paths. By kind: 308 lines of
Go (the command and its test), 431 lines of Python and gate knobs (the checker, its suite, the gate's step
and the gate-suite cases), and 482 lines of docs/manifest. No change to the Codex writer, the frozen test's
assertions, the other fixtures, or any carried file. (The commit this record ships in carries this section
and these count lines after the measured tree; they are prose only.)

## 7. Cross-family review

Two read-only reviewers from families other than the implementer's read the committed diff
(`neon-reviewer`, `opus-reviewer`; six minutes each, run in parallel after the first gate run). Their
findings, and the fix round's answer to each:

| # | Severity | Finding | Answer |
| --- | --- | --- | --- |
| 1 | P1 | The lock's walk ignored symlinks: a dangling symlink added inside `testdata/oracle/`, or a frozen file replaced by a symlink to matching bytes, answered PASS. | `frozen_paths` now includes every entry (`is_file()` or `is_symlink()`), and a symlinked frozen path is refused with a `symlink:` receipt; traversal/backslash manifest paths are classified `outside:`. The hand probe above is the receipt. |
| 2 | P2 | `oraclegen`'s subprocess dropped the caller's `GOFLAGS`, so the gate's `-tags fts5` never reached it (a second cgo build) and a `-modfile` could not propagate. | The helper now inherits `GOFLAGS` and sets only `GOWORK=off`. The `-modfile` limit is stated in the plan and the decomposition: a command-line flag on the enclosing `go test` is not an environment variable, so `go run` rebuilds against the tree's own `replace`; parity holds the carries byte-identical. |
| 3 | P2 | A non-UTF-8 or unreadable manifest, or an unreadable frozen file, raised an uncaught exception: a traceback and no `oracle-lock:` line. | Read failures raise `LockError`, and `main()` prints `oracle-lock: FAIL — …` with exit 1; a malformed/dangling manifest has its own case. |
| 4 | P2 | `step_oraclelock` ran the checker without `--root`, so a checker reached through a symlink could check another tree than the gate's root. | The gate passes `--root <ROOT>` explicitly. |
| 5 | P2 | The must-fail suite did not pin `missing:`, `outside:`, malformed or duplicate receipts, and the gate cases could run a host `gitleaks`. | Five cases added (deleted file, outside entry, malformed entry, duplicate entry, traversal classification); the gate cases stub `gofmt` **and** `secrets`; the suite is twelve cases. |
| 6 | P3 | `oraclegen`'s turn-id pin replaced the first `"<id>"` on a line, while the frozen test replaces the exact `"turn_id":"<id>"` field; a value repeated in another field could diverge. | The generator now matches the same field, and refuses a rollout with no trailing line feed instead of silently dropping a line. |
| 7 | P3 | The refuse-existing preflight used `os.Stat`, which follows a dangling symlink and lets the write proceed. | `os.Lstat`. |
| 8 | P2 | The docs' limit sentence ("a caller can edit the manifest") understated how the lock is disarmed: editing the checker, the gate's step or `scripts/gate-required.txt` also moves the judge, and the last leaves a `partial` verdict rather than a failure. | The limit is now stated with those four surfaces in the goal, plan, harness doc, checker docstring and Q-0009f-02. |
| 9 | P3 | The receipt promise said every refusal names both digests; only `moved:` does. | The promise is now "the path — and, for a moved file, the recorded and actual digests". |
| 10 | P3 | The plan described a `gofmt`-dependent case that the suite skips; no such case exists. | The plan now says the gate cases stub `gofmt`/`secrets` and nothing skips outside the two guarded host runs. |
| 11 | P3 | `docs/harness.md` omitted `scripts/oracle-lock.py` from the standalone-checker list. | Added. |
| 12 | P3 | A `test_gate.py` docstring counted three absent hooks where four are absent. | Corrected to four. |
| 13 | P3 | The new `test_gate.py` case wrote `gate-required.txt`, which never decides its outcome (`oraclelock`'s non-zero is a FAIL regardless). | The write is gone and the docstring now names what the case proves: the step's own failure branch (rc + receipt), not its requiredness. |
| 14 | P3 | The checker carried a dead empty-tree guard, a list-returning `run()` and a truncation cap for a four-path set. | Dropped; `run()` returns the one-line summary. The digest-format check stays: a malformed entry must be named as such rather than reported as a moved file. |
| 15 | P3 | The generator's `ArtifactBytes` was the post-substitution length, where the frozen test also compares the raw writer length. | The receipt now takes `len(rollout.Data)`; the pin is length-preserving by construction, and the missing-trailing-line case is fatal, as in the frozen test. |
| 16 | P3 | The generator runs `go run` four times and adds a second subprocess convention beside `fixturegen`'s. | The binding is one helper for this generator; `fixturegen`'s subprocess is untouched by 0009f's bounds, and the decomposition note now says the wider per-subprocess binding stays with the portability remainder. The repeated `go run` calls are kept: a build-once helper buys ~20 s on this host and adds a binary-lifetime concern to three tests. |

## 8. The Codex review round (PR #31)

The repository's Codex review found two more issues on the pushed head; both are fixed in the same PR:

| # | Severity | Finding | Answer |
| --- | --- | --- | --- |
| 17 | P1 | The two new module docstrings (checker, test module) described behaviour, invocation and test inventory at length, against the repository's "brief why notes only" comment rule. | Both trimmed to a few lines: purpose, exit codes, and a pointer to `docs/harness.md`; the gate step's docstring is one line; the generator's package comment keeps only its build prerequisite. |
| 18 | P2 | A frozen *directory* replaced by a symlink to an external copy of the same files passed the lock: `is_dir()` follows the link and the per-file symlink check saw only regular children. | `symlinked_paths()` checks the frozen directories themselves and every entry beneath them before any digest, and a `symlink:` receipt is emitted; the digest loop skips symlinked paths. |
| 19 | P2 | The first fix still missed the top-level frozen test file: `symlinked_paths()` walked only `FROZEN_DIRS`, so `ccc/internal/ccc/oracle_test.go` as a symlink passed. | `symlinked_paths()` now starts from `(*FROZEN_FILES, *FROZEN_DIRS)`. Three suite cases pin the test file, the artifact and the directory in-process (a patched `Path.is_symlink`, because creating a symlink is privilege-dependent on some hosts and the suite may not add a skip); the hand probes above are the real-filesystem receipts. |

Post-fix verification: the generator's scratch tree is byte-identical to the committed oracle (`diff -r`,
no output), the four Go tests above are green again, `scripts/tests/test_oracle_lock.py` passes fifteen
cases, `scripts/tests/test_python_floor.py` passes, and the gate transcript in §5 is the pre-docstring-run
run; the post-review gate run is §9.

## 9. The gate after both Codex rounds

`python scripts/gate.py` on the branch's implementation tree immediately before this section was added
(prose-only difference from the committed tree):

```text
  PASS     gofmt       3637 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — … not a clean checkout of the pin …
  PASS     selftest    Ran 513 tests in 58.433s (rc=0)
  PASS     parity      … files seen by git: 5809 … symlinks hashed by their link target: 4 …
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   … docs/evidence/0009f-citations.tsv: 3 row(s) verified
  PASS     secrets     no leaks found in 253 file(s) this repository owns …
GATE: PASS (partial: portability did not run — see reasons above)
```

`portability` remains the disclosed Windows boundary (§5): the host cannot materialise the pin checkout
(`Filename too long` on `git checkout --detach`), and the gate names it in the verdict instead of claiming
a full pass. CI runs the same gate on both runners for this head; the PR's checks are that run.
