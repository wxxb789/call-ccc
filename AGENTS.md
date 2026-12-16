# AGENTS.md — call/ccc

**call/ccc** (*call-with-current-conversation-continuation*) lets a conversation recorded by one
AI-agent harness continue as a new, natively resumable session of another harness.

## Read Order

1. `AGENTS.md` (this file)
2. [`docs/core-design/README.md`](docs/core-design/README.md) — binding product & engineering boundaries
3. Active goal in [`docs/goals/README.md`](docs/goals/README.md) — increment acceptance (`Done when`), `Bounds`, `Stop and report`
4. [`docs/conventions.md`](docs/conventions.md) — stack, layout, citation schema, test rules
5. [`docs/upstream.md`](docs/upstream.md) — carried AgentsView pin, deviations, update procedure
6. [`docs/harness.md`](docs/harness.md) — gate steps, knobs, platform boundary, CI matrix
7. [`docs/runtime-invariants.md`](docs/runtime-invariants.md) — per-harness writer, dialogue, OpenCode, snapshot, and 0009 selection/binding contracts

Increment records live in [`docs/plans/`](docs/plans/) (pre-implementation plan) and
[`docs/evidence/`](docs/evidence/) (run output + `<goal>-citations.tsv`).

## Commands & Gate

- **Local gate (same file CI runs):** `python3 .harness/gate.py` (or `python .harness/gate.py` on Windows) — must print `GATE: PASS`.
- **Required steps** (`.harness/gate-required.txt`): `parity`, `oraclelock`, `citations`, `selftest`, `hygiene`, `loc`, `eol`.
- **Go module scope:** `ccc/` (`./cmd/ccc/... ./internal/ccc/...`, `-tags fts5`, `CGO_ENABLED=1`); narrowed by disclosure in [`docs/harness.md#why-the-go-steps-target-a-subset`](docs/harness.md#why-the-go-steps-target-a-subset).
- **Portability check (optional, network):** `python3 .harness/portability.py` verifies `ccc/` builds and tests against a pristine checkout of the upstream pin.
- **Native harness checks (not gate steps):** `.harness/{codex,claude,pi,omp,opencode,dsh,copilot,vscode-copilot,visualstudio-copilot}-native-check.py` and `.harness/codex-selected-native-check.py` (whose `--summary*` arms are goal 0011's) (exit `2` / `INCOMPLETE` when target harness is absent).
- Never skip or narrow a gate step to get green; missing prerequisites are disclosed (`GATE: PASS (partial: …)`), and required steps fail closed.

## Repository Layout

- `agentsview/` — **upstream AgentsView carry**, byte-identical to the pin in `.harness/upstream-manifest.txt` (verified by `.harness/upstream-parity.py`). Never edit carried files locally; fix upstream and bump the pin.
- `ccc/` — this repository's Go module (`go.kenn.io/agentsview/ccc`, single `replace` to `../agentsview`):
  - `ccc/cmd/ccc/` — thin CLI (argument handling and presentation only).
  - `ccc/internal/ccc/` — continuation core, route table (`targets.go`), shared machinery (`writer_shared.go`, `source_tree.go`, `route_shared.go`, `pi_rpc.go`), selection/closure (`selection.go`), binding (`binding.go`), dialogue provenance (`dialogue_provenance.go`), selective compaction (`compaction.go`, `compaction_transform.go`, `compaction_selection.go`, `compaction_rebind.go`), explicit summaries (`summary.go`, `summary_selection.go`, `summary_stream.go`, `summary_report.go`, `summary_artifact.go`, `summary_render.go`, `summary_file.go`, `summarize.go`), minimal redaction (`redaction.go`, `redaction_rules.go`, `redaction_json.go`, `redaction_apply.go`), persisted reasoning traces (`reasoning.go`, `reasoning_transform.go`, `reasoning_report.go`), target writers/wire/losses/installers/verifiers,
  `opencodefixture/`, the frozen Codex oracle's producer (`oraclegen/`), the native checks' reader oracle
  (`readeroracle/`, the inherited reader's answer for one session printed as JSON), and `testdata/{fixtures,growth,oracle}/` (the last frozen by `.harness/oracle-lock.txt`).
- `.harness/` — gate, knobs (`gate-*.txt`), upstream importer/parity/compare, citation runner,
  native checks, and `.harness/tests/` (Python >= 3.11, standard library only outside the suite's
  declared `pyyaml` test dependency).
- `docs/` — core design, goals (archived to `docs/goals/archive/` upon merge), plans, evidence, decisions (`docs/decisions/OPEN-QUESTIONS.md`).

## Non-Negotiable Invariants

- **One owner per half:** AgentsView reads (`n → 1`, carried verbatim); `ccc/` writes (`1 → n`). Never re-implement a foreign format's decoder, schema, or replay state machine—run the real binary or cite the carried reader. Any temporary local judgment is declared debt in `docs/core-design/README.md` §2 and `docs/decisions/OPEN-QUESTIONS.md`.
- **Precision over apparent completeness:** Never fabricate tool results, reasoning, roles, resume identities, or success results. Report `converted`, `installed`, and `natively resumable` separately; name every omission/narrowing in `conversion.losses[]`.
- **Fresh identity & non-destructive:** Every conversion is a snapshot at a stated source boundary written as a fresh target session. Never mutate sources, replace existing target sessions, copy credentials/login stores, or invent an unnamed target data directory.
- **Dialogue provenance (`dialogueOf`):** Use source projections when present; never strip thinking blocks from `Content` by inference. Disclose unprojected (`unprojected_dialogue`) and omit unresolved (`unresolved_dialogue`) dialogue cleanly.
- **Selection & binding (0009):** `binding.go` freezes surfaced read facts behind unforgeable handles and never upgrades `unestablished` facts or adds per-dialect inference; `selection.go` enforces call↔result closure by construction before writers run. Legacy unflagged line-walk is separate writer lowering.
- **Target-specific contracts** (tree/leaf rules, OpenCode SQLite importer & container-member boundary, Pi/OMP/Codex/Claude model/provider/cwd bindings, contractive review bound, comment & host-independent test rules): see [`docs/runtime-invariants.md`](docs/runtime-invariants.md).
- **Out of scope by design:** Git/worktree management, process/environment migration, credentials, fleet orchestration, and any second archive session index.

## Workflow & Hygiene

- **Increment stages:** implement → verify (`gate.py`) → simplify (report only) → apply → review (report only) → fix → gate → PR. Report stages do not edit the tree.
- **Branching & PRs:** One goal ≈ one branch ≈ one squash-merged PR on linear `main`. Do not commit, push, or open a PR unless dispatched to do so. Archive merged goals to `docs/goals/archive/` and update links in the same increment.
- **Owner-only decisions:** Never block unattended work; take the most reversible default, disclose it in the report, and append to [`docs/decisions/OPEN-QUESTIONS.md`](docs/decisions/OPEN-QUESTIONS.md).
- **Comments:** Zero by default; keep only brief *why* notes for hazards, external quirks, contracts, or build directives.
- **Ephemeral worktrees & scratch:** Keep this repo clean of untracked worktrees/scratch dirs (the `parity` step fails on unexplained tracked/untracked files outside `agentsview/`). Follow HOA `workspace.yaml` placement: use sibling `.wt/call-ccc/<slug>` for worktrees and `$TEMP` (never a repo-relative `TMPDIR`) for scratch files.
- **Keep this file lean:** Update `AGENTS.md` in the same increment when layout, commands, gate steps, read order, or top-level rules change; put detailed per-harness or per-goal mechanics in `docs/runtime-invariants.md` or topic docs so `AGENTS.md` stays concise.
