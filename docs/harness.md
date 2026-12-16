# Harness — call/ccc

One command decides whether a tree is acceptable:

```bash
python3 .harness/gate.py     # must print GATE: PASS; CI runs this same file
```

Historical per-goal measurements, platform repair logs, and detailed native-check internals are
archived in [`docs/evidence/harness-history.md`](evidence/harness-history.md).

## What the gate does

| Step | Tool | What it proves |
| --- | --- | --- |
| `gofmt` | `gofmt -l` over the tree's `*.go` (bounded batches) | formatting is not drifting |
| `build` | `go build <flags> <targets>` with `CGO_ENABLED=1`, **in `ccc/`** | the module compiles with the inherited SQLite driver |
| `vet` | `go vet <flags> <targets>`, in `ccc/` | no obvious static defects |
| `test` | `go test -count=1 <flags> <targets>`, in `ccc/` | the tests actually run and pass |
| `portability` | `.harness/portability.py` (optional, network) | `ccc/` builds and tests against a *pristine* checkout of the pin |
| `selftest` | `python3 -m unittest discover -s .harness/tests` (required) | the harness's own rules still hold |
| `parity` | `.harness/upstream-parity.py` (required) | every carried AgentsView file still matches the pinned revision |
| `oraclelock` | `.harness/oracle-lock.py` (required) | the frozen 0009a oracle's bytes still match `.harness/oracle-lock.txt` |
| `citations` | `.harness/obligation-citations.py` (required) | every row of every `docs/evidence/*-citations.tsv` cites a Go test that runs and passes |
| `secrets` | `gitleaks detect --no-git --source <scope>` when available | no credentials in the files this repository owns |
| `hygiene` | `.harness/gate.py` (`step_hygiene`, required) | no corporate package mirrors (Azure/MS internal feeds) or legacy `sha1-` / non-public lockfile registries in owned files |
| `loc` | `.harness/hygiene_checks.py` (`check_source_loc`, required) | tracked owned hand-written source files (`*.go`, `*.py`, CI/Docker, etc.; skips `agentsview/` via `upstream-manifest.txt`) stay `<= 1,000` LOC |
| `eol` | `.harness/hygiene_checks.py` (`check_eol_hygiene`, required) | tracked owned text files are LF-only (`git ls-files --eol` `i/lf` + zero CR bytes; skips `agentsview/` via `upstream-manifest.txt`) |
| `ruff` | `ruff check --isolated --select E,F,W --ignore E501` on `.harness/*.py` and `.harness/lib/*.py` | static Python lint clean on shipped harness scripts (required under `CI=true`; `SKIP` locally when `ruff`/`uv` absent) |

- **Module discovery:** `upstream_manifest.detect_layout` detects `ccc/` from `go.mod` files and
  runs `build`/`vet`/`test` there (printing `...(in ccc)`). `gofmt` stays whole-tree.
- **`gofmt` batching & paths:** uses `git ls-files '*.go'` (or a tree walk skipping `.git/` and
  top-level `vendor/`), normalized to POSIX-form relative paths, dispatched in bounded batches
  (`GOFMT_BATCH_CHARS = 8000`) to stay inside Windows's 32,767-char command-line limit.
- **`selftest` isolation, Python floor & imports:** runs under `sys.executable`, Python >= 3.11, with
  `pyyaml>=6` installed for `.harness/tests/test_ci_matrix_claim.py` — the suite's one test-only
  dependency, installed by the gate workflow, which a local gate run must install too; the shipped
  `.harness/*.py` stay standard library only.
  `.harness/tests/test_python_floor.py` enforces the 3.11 AST + PEP 701 f-string floor across
  `.harness/**/*.py` and that import boundary. Two self-check cases (`CALLCCC_SUITE_SELFCHECK`) re-run
  the suite in child processes with an empty `PATH` and a simulated Windows-without-compiler probe so
  host-dependent tests fail locally. Failures enumerate every failing test name (`failing_tests()`)
  ahead of the tail.

## `parity`: the carried tree against its pin

`.harness/upstream-parity.py` (required) verifies offline that `agentsview/` matches
`.harness/upstream-manifest.txt` and `docs/upstream.md`:

1. `layout` matches the tree's `go.mod` files, and `docs/upstream.md` and `ccc/cmd/ccc/pin.go` agree
   on the pinned revision.
2. Every carried path matches git's index (`git ls-files -s`) and its working-tree bytes, shape
   (symlinks via `symlink_target`, folding `/` → `\` only on Windows), and owner-executable bit
   (`S_IXUSR`, skipped with disclosure on Windows).
3. No carried path is gitignored, and nothing git would add sits outside the manifest and the
   `agentsview/` ownership boundary.
4. Declared deviations still hold their declared state and stored bytes (checked in both index and
   working tree, including mode bits).
5. `agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz` matches the SHA-256 pinned by
   `agentsview/internal/pricing/cmd/litellm-snapshot` and is present in git's index.

All git probes are required (partial git failure → `FAIL`). A tree git cannot enumerate exits `2`
(`parity: INCOMPLETE`), which fails the gate because `parity` is required. Behavioural parity
against a pristine checkout is checked separately by `.harness/upstream-compare.py` (not a gate step).

## `portability`: this module against a pristine carry

`.harness/portability.py` (optional, network) re-aims `ccc/go.mod`'s `replace` at a clean checkout of
the upstream pin via `-modfile` in an out-of-tree scratch directory (`platform_scratch_bases()`,
refusing relative `TMPDIR` so scratch never leaks into the repo) and runs `go build` / `go test`
with the gate's targets and flags.

```bash
python3 .harness/portability.py                 # fetch into cache if needed
python3 .harness/portability.py --upstream DIR  # use an existing clean checkout of the pin
```

Environment overrides: `CCC_UPSTREAM_DIR`, `CCC_UPSTREAM_CACHE`. Exit `2` (cannot fetch/checkout)
is disclosed by the gate as `SKIP` (`GATE: PASS (partial: portability did not run — …)`).

## `oraclelock`: the frozen oracle against its lock

`.harness/oracle-lock.py` (required) re-derives the SHA-256 of every path goal 0009a froze as read-only
for goal 0009 — `ccc/internal/ccc/oracle_test.go` and every file under
`ccc/internal/ccc/testdata/oracle/` — and compares it with `.harness/oracle-lock.txt`. A changed, missing,
added, symlinked or uncovered file, a manifest entry outside the frozen set, and a missing or malformed
manifest all answer `oracle-lock: FAIL` with a receipt naming the path — and, for a moved file, the
recorded and actual digests; the gate then fails on its required step. The lock is a manifest rather than
code for the same reason the carry's pin is: an expectation is data beside the check, and moving it is a
separate, reviewable diff. **Its limit is disclosed:** a caller can move the bytes by editing the manifest,
the checker, the gate's step or `.harness/gate-required.txt` in the same change, so the lock makes a moved
judge visible in review or in the gate's `partial` verdict, not impossible. Moving the frozen bytes is a
deliberate act — regenerate into a new directory with `go run ./internal/ccc/oraclegen -root <dir>` from
`ccc/`, diff, then update the corpus and `.harness/oracle-lock.txt` together.

## `citations`: the obligation manifests

`.harness/obligation-citations.py` (required) discovers `docs/evidence/*-citations.tsv` in sorted
order, validates the 4-column schema (`rule_id`, `test`, `package`, `artifact`; non-empty, unique
`rule_id` per file, non-empty file), statically verifies each `TestXxx` exists under a package
covered by `.harness/gate-targets.txt`, and runs one batched `go test -count=1 -v -run` per package
with `.harness/gate-goflags.txt` under bounded timeouts (`GO_TIMEOUT=1800s`, `TOTAL_TIMEOUT=3600s`,
`CITATIONS_TIMEOUT=3900s`). Exit codes: `0` PASS, `1` FAIL, `2` SKIP (fails gate because required),
`3` BOUNDARY (Windows without C compiler).

## `secrets`: what it scans, and what it does not

Runs `gitleaks detect --no-git` over a staged copy of project-owned files only (everything outside
`agentsview/`). Carried upstream files are excluded (verified by `parity`; upstream contains test
secret corpora). Reports the exact scope and file count.

## Knobs (all in-repo, all auditable)

- `.harness/gate-targets.txt` — Go package patterns for `build`/`vet`/`test` inside `ccc/` (absent → `./...`).
- `.harness/gate-goflags.txt` — extra Go flags (`-tags fts5`, required for inherited SQLite FTS5).
- `.harness/gate-required.txt` — steps that must `PASS`: `parity`, `oraclelock`, `citations`, `selftest`, `hygiene`, `loc`, `eol`.
- `.harness/upstream-parity.py`, `.harness/portability.py`, `.harness/oracle-lock.py`, `.harness/obligation-citations.py` — standalone checkers invoked by `gate.py`.
- `.harness/oracle-lock.txt` — the frozen 0009a oracle's digests, one `<sha256>  <path>` line per
  file; checked by the required `oraclelock` step above.
- `.harness/tests/` — regression suite for the gate, parity, importer, citations, the oracle lock,
  native checks, Python 3.11 floor and import boundary, evidence/transcript claims
  (`test_evidence_claims.py`, `test_gate_transcript_claims.py`), and CI matrix claims
  (`test_ci_matrix_claim.py`, which reads its workflow with the suite's one test-only dependency,
  `pyyaml`).
- `CALLCCC_GATE_ROOT` — run `gate.py` against an alternate tree (used by `.harness/tests/`).
- `.harness/{codex,claude,pi,omp,opencode,dsh,copilot,vscode-copilot,visualstudio-copilot}-native-check.py`, `.harness/codex-selected-native-check.py`
  (goal 0009d's selected Codex arm, goal 0010's `--compaction light|dense` arms, which also ask the
  loader's own view for the provenance marker and the protected texts, and goal 0011's `--summary`
  arms, including the `ccc summarize` artifact round trip, and goal 0012's `--redact` arm, which asks
  the loader's view for the redaction markers and their surrounding prose, and goal 0013's
  `--reasoning drop|note` arm, which asks the loader's view for the demoted note envelopes or the
  absence of every dropped trace), `.harness/pi-native-check.py --selection` (goal 0018's selected Pi
  arm), `.harness/omp-native-check.py --selection` (goal 0019's selected OMP arm) and
  `.harness/opencode-native-check.py --selection` (goal 0020's selected OpenCode arm), and
  `.harness/claude-native-check.py --selection` (goal 0021's selected Claude Code arm, whose markers are
  read from the installed transcript's own decoded records and whose conversion and `ccc inspect` read
  isolate `AGENTSVIEW_DATA_DIR` to the run's scratch tree), and `.harness/dsh-native-check.py` (goal
  0014's DeepSeek Harness load and fresh-turn arm, which drives the harness's own ACP profile —
  `session/resume`, then `session/prompt` — with telemetry off and an isolated `DSH_HOME`), and
  `.harness/copilot-native-check.py` (goal 0015's two GitHub Copilot CLI directions: a Claude Code
  fixture into the CLI's own session-state with an ACP `session/load` and a fresh CLI turn, and the
  committed CLI fixture into Codex with its app-server load and turn). The
  Pi/OMP/OpenCode selected arms read
  their marker expectations from the harness's own loader answer (`get_messages`, or OpenCode's
  `session export`) through `.harness/native_check_common.py`, and every selected arm reads the report
  through the shared `check_selection_report`. These are target-side native verification harnesses
  (**deliberately not gate steps**; need target binaries and optional model access). Missing harnesses
  exit `2` (`INCOMPLETE`). See
  [`docs/evidence/harness-history.md`](evidence/harness-history.md#detailed-native-check-implementation-notes)
  for per-script details.

## Why the Go steps target a subset

`.harness/gate-targets.txt` is `./cmd/ccc/... ./internal/ccc/...` (in `ccc/`), disclosed rather than
hidden. Measured on the import host (4 cores, 7 GB, Ubuntu) against `agentsview/`:

| Inherited suite | Result |
| --- | --- |
| `go test -tags fts5 ./internal/parser` | PASS, 156 s |
| `go test -tags fts5 ./internal/db` | build fails: `sqlite-vec` cgo binding needs `sqlite3.h` staged by upstream's `Makefile` |
| `go test -tags fts5 ./internal/sync` | exceeds 10-minute default timeout |
| PostgreSQL / ClickHouse / DuckDB lanes | start containers; owned by upstream CI |

Compiling `ccc/` still compiles the inherited `agentsview/internal/{parser,db,sync}` packages it
imports; upstream's own tests remain covered by `parity` and `.harness/upstream-compare.py`.

## Platform boundary

Linux, macOS, and Windows are the intended platforms, subject to native harness availability. On
Linux and macOS, a missing Go toolchain or C compiler is a **failure**. On Windows, a missing C
compiler is a disclosed **boundary** (the gate runs what it can and reports `BOUNDARY` / partial).

Where each answer is *verified* is narrower than where it applies. `ubuntu-latest` and
`windows-latest` run the gate on real runners — every step on Linux, and on the Windows runner every
step that runner's own checkout can establish, with any step that did not run named in the verdict
line (§CI states the measured per-runner verdicts); **macOS is not verified on a runner** — the
workflow's matrix has no macOS leg, by the owner decision of 2026-11-18
([`docs/plans/harness-ci-matrix.md`](plans/harness-ci-matrix.md)). A macOS host running
`.harness/gate.py` still enforces the failure rules above, and macOS-shaped rules are pinned on every
host by the suite's executed host simulations and seams (empty-`PATH` child, simulated
Windows-without-compiler probe, `platform_name`, `symlink_target`, path-flavour cases). Historical
`macos-latest` failures recorded while the leg ran are archived in
[`docs/evidence/harness-history.md`](evidence/harness-history.md).

Key cross-platform test & checker rules (historical incidents in `harness-history.md`):
- **POSIX mode bits**: absent on Windows; `parity` discloses skipping working-tree `S_IXUSR` (index
  mode still checked), and Go tests check requested mode on Windows and actual bits on POSIX.
- **Windows `FileNotFoundError`**: omits filename; `gate.py` reports `rc=127` naming the command.
- **Symlink separators**: Git for Windows rewrites `/` → `\` in link targets; `parity` folds
  separators only for carried links on Windows and reports the count.
- **Shell quoting & path flavours**: resume commands quote shell-unsafe words (including Windows
  backslashes); tests use space-holding homes (`shellUnsafeHome`), resolve scratch roots once before
  deriving paths (`pathutil.ResolveAbsolute`), test both host `Path` and `PureWindowsPath`, and use
  host-absolute paths (never POSIX `/opt/…` literals on Windows).

## CI

`.github/workflows/gate.yml` runs the same `.harness/gate.py` on `ubuntu-latest` and `windows-latest`
for every pull request, every push to `main`, and a manual `workflow_dispatch`. Pull-request runs are
grouped by PR number (or ref) and cancelled when superseded; a push to `main` is never cancelled, and
the job is bounded by `timeout-minutes: 25`. **macOS is not verified on a runner**: the matrix has no
macOS leg (owner decision 2026-11-18), so macOS-shaped rules are verified in CI only via the
`selftest` host simulations. Only a runner executing every step prints unqualified `GATE: PASS`;
`windows-latest` currently discloses `portability` as `SKIP` when `git checkout --detach` hits
Windows's path-length limit (see `harness-history.md`).

`.harness/tests/test_ci_matrix_claim.py` holds `.github/workflows/*.yml`, §Platform boundary, and
this section together as one statement:
- The runners named here must match the workflow matrix `(os − exclude) ∪ include` exactly, every
  job must run `uv run --with pyyaml==6.0.3 --with ruff==0.15.6 python .harness/gate.py` as a whole step command without
  `if:`/`continue-on-error:`, triggers must cover `pull_request` (unfiltered), `push` to literal
  `main`, and a bare `workflow_dispatch:`, and the macOS gap sentence must remain while the matrix
  has no macOS leg.
- The reader composes the file with PyYAML (the suite's test-only dependency) and fails closed on
  unrecognized node shapes, naming the line each node starts on; it applies to all
  `.github/workflows/` files. Limits: it reads the Markdown documents as raw text (not rendered) and
  does not pin its own file existence.
- CI runs the gate through `uv`, which supplies the suite's PyYAML at its pin (`6.0.3`) and the
  `python` name (`windows-latest` lacks `python3`); it uses `go-version-file: ccc/go.mod` (matched to
  `agentsview/go.mod` by `test_upstream_parity.py`) and installs `gitleaks` from source.

## Growth policy

The gate grows by **adding a step to `.harness/gate.py` and (when it must always run) a line to
`.harness/gate-required.txt`** — not by adding a second script that CI calls separately or a local-only
check. When a new check is introduced, this file and `AGENTS.md` are updated in the same increment.
