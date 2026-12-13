# call/ccc — numbered outcome goals

This series follows the **define-goal** convention: a goal states a user-visible or independently verifiable outcome, not an implementation checklist. All goals inherit [the Core Design](../core-design/README.md). The sequence is an evolving set of commitments, not a scheduler, build plan or promise that every distant idea will ship.

The normal feedback window is approximately 12 hours of agent work. If a goal proves larger, preserve its intended acceptance and split it into smaller useful outcomes rather than claiming an incomplete feature is done.

| File | Outcome | Prerequisite | Status |
| --- | --- | --- | --- |
| [0001](archive/0001-agentsview-parity-and-inspection.md) | Unmodified upstream source/archive, usable session inspection | None | Accepted: merged onto `main` as `ef6a61c`; archived |
| [0002](archive/0002-claude-to-codex-continuation.md) | Claude Code history continues in Codex | 0001 | Accepted: merged onto `main` as `8e1c502`; archived |
| [0003](archive/0003-codex-to-claude-continuation.md) | Codex history continues in Claude Code | 0002 | Accepted: merged onto `main` as `18d50b2`; archived |
| [0004](archive/0004-repeatable-evolving-session-handoffs.md) | Repeat conversion as a source session grows | 0002 | Accepted: merged onto `main` as `8a8265a`; archived |
| [0005](archive/0005-pi-continuation.md) | Native two-way Pi continuation | 0003 | Accepted: merged onto `main` as `731dd1d`; archived |
| [0006](archive/0006-omp-continuation.md) | Native two-way Oh My Pi continuation | 0005 | Accepted: merged onto `main` as `338df94`; archived |
| [0007](archive/0007-opencode-target-continuation.md) | Continue existing conversations in OpenCode | 0002 | Accepted: merged onto `main` as `e68f18a`; archived |
| [0008](archive/0008-opencode-source-continuation.md) | Continue OpenCode history in other agents | 0007 and 0003 | Accepted: merged onto `main` as `9f17535`; archived |
| [0009](archive/0009-selective-context.md) | Select which source history travels (umbrella contract; reference route Claude Code → Codex) | 0003 | **Decomposed 2026-11-21 into 0009a–0009d** (fork A2: one increment per proof obligation, the native oracle frozen first), with 0009f re-cutting 0009a's remainder (owner decision 2026-11-30); all increments (`0009a`–`0009d`, `0009f`) accepted and archived; umbrella archived |
| [0009a](archive/0009a-native-oracle.md) | Freeze the Codex container fact before anything judges it | 0003 | Accepted: merged onto `main` as `20ff43f`; archived (re-cut v3: the freeze only). The v3 remainder — the `oraclegen` command and the oracle lock's mechanical enforcement — is re-cut into goal **0009f** (owner decision 2026-11-30; see [`docs/plans/0009-decomposition.md`](../plans/0009-decomposition.md)) |
| [0009b](archive/0009b-source-binding.md) | Materialise the read's established cross-record facts once; isolate the routes | 0009a | **Accepted: merged onto `main` as `0e32b01`; archived** (re-cut 2026-12-03: established-only, on two converging consults) |
| [0009c](archive/0009c-selection-closure.md) | Selection and closure by construction, pure and offline | 0009b | Accepted: merged onto `main` as `5dad1c9`; archived |
| [0009d](archive/0009d-codex-lowering.md) | Lower closed units to Codex; prove native acceptance | 0009c | Accepted: merged onto `main` as `df20848`; archived |
| [0009f](archive/0009f-oracle-lock.md) | Make the frozen oracle mechanically enforced, and give it one reproducing generator | 0009a | Accepted: merged onto `main` as `0075078`; archived |
| [0010](archive/0010-selective-compaction.md) | Compress selected regions while protecting others | 0009d and 0018–0021 (all accepted) | Accepted: archived 2026-12-09 in its squash-merge PR onto `main`; [evidence](../evidence/0010-selective-compaction.md) |
| [0011](archive/0011-context-summaries.md) | Produce explicit reusable summaries | 0009d and 0018–0021 (all accepted) | Accepted: archived 2026-12-10 in its squash-merge PR onto `main`; [evidence](../evidence/0011-context-summaries.md) |
| [0012](archive/0012-minimal-content-redaction.md) | Minimal opt-in redaction with visible changes | 0009d and 0018–0021 (all accepted) | Accepted: archived 2026-12-10 in its squash-merge PR onto `main`; [evidence](../evidence/0012-minimal-content-redaction.md) |
| [0013](archive/0013-persisted-reasoning-traces.md) | Controlled transformation of persisted reasoning traces | 0009d and 0018–0021 (all accepted) | Accepted: archived 2026-12-10 in its squash-merge PR onto `main`; [evidence](../evidence/0013-persisted-reasoning-traces.md) |
| [0014](archive/0014-deepseek-harness-continuation.md) | Native two-way DeepSeek Harness continuation | 0002 | Accepted: merged onto `main` as `6bea9f6`; archived |
| [0015](archive/0015-github-copilot-cli-continuation.md) | Native two-way GitHub Copilot CLI continuation | 0002 | Accepted: Opus 5.5 Stage 3 re-review approved `7c02dc0`; PR pending merge; archived (GitHub Copilot CLI 1.0.125; [evidence](../evidence/0015-github-copilot-cli-continuation.md)) |
| [0016](archive/0016-vscode-copilot-source-continuation.md) | Continue VS Code Copilot history in another harness | 0002 | Accepted: merged onto `main` as `5b1bd819`; archived |
| [0017](archive/0017-visual-studio-copilot-source-continuation.md) | Continue available Visual Studio Copilot trace history elsewhere | 0002 | Accepted: merged onto `main` as `40db1af`; archived |
| [0018](archive/0018-pi-selection-seam.md) | Fan the selection seam out to Pi | 0009d | Accepted: merged onto `main` as `6371db25`; archived |
| [0019](archive/0019-omp-selection-seam.md) | Fan the selection seam out to Oh My Pi | 0009d | Accepted: merged onto `main` as `0fd4a16`; archived |
| [0020](archive/0020-opencode-selection-seam.md) | Fan the selection seam out to OpenCode | 0009d | Accepted: merged onto `main` as `814f1eb`; archived |
| [0021](archive/0021-codex-source-selection-seam.md) | Fan the selection seam out to the Codex source direction | 0009d | Accepted: merged onto `main` as `82ec5df`; archived |

**Relationship rules:** 0004 and 0007 extend a previously verified route without replacing it. 0005/0006 share a format family but may not collapse product-specific resume semantics. 0008 supplies the opposite direction of 0007. 0009–0013 are mutually compatible *possibilities*, not preauthorized defaults: no future transformation may alter the ordinary identity-conversion behavior. Per the 2026-11-20 fork-A decision ([Q-0009-01](../decisions/OPEN-QUESTIONS.md)), **the four follow-up route increments that carry 0009's selection seam to its other routes come before 0010–0013**: 0009's acceptance alone does not make those four goals ready, and their prerequisite column says so. Goals 0014–0017 were added after the initial series; their **higher numbers do not mean they must wait for 0009–0013**. **0015–0017 leave the unattended chain (owner, 2026-11-21)** — the table above names each reason — so the chain's **last** increment is now **0014** — 0018–0021 come before it as the registry stands, and 0010–0013 precede it once they are refined, activated and inserted into the chain; their texts and `Done when` clauses are unchanged, and this is a scheduling deferral rather than a scope change. 0014 can begin once 0002 is accepted. 0014 and 0015 seek native two-way continuation; 0016 and 0017 deliberately establish source-side continuation only, because AgentsView reader support is not evidence of a safe editor-side writer or native resume. If trustworthy inbound IDE support emerges, describe it as a distinct future outcome. Revisit provisional goals against real evidence before activating them.

A goal whose implementation is on a branch reads **Implemented on `<branch>`; awaiting operator
acceptance** until it is merged; it then moves to `docs/goals/archive/`.

A **ready** goal can start once its prerequisite outcome is accepted. A goal with no prerequisite may start now. A **provisional** goal must be refined before activation against accepted prior results and current user priorities. A **refined** goal has that refinement done and its decisions recorded; it can start once its prerequisite outcome is accepted, like a ready one. Archive completed goals under docs/goals/archive/ when they are accepted; leave uncompleted goals in this numbered series. Creating these files does **not** start their execution.

Upstream's decision to accept a future AgentsView PR is external and is not treated as an acceptance gate for this project's own goals.
