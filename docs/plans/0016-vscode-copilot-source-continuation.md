# Plan — 0016: Continue VS Code Copilot history in another harness

Contract: [`docs/goals/archive/0016-vscode-copilot-source-continuation.md`](../goals/archive/0016-vscode-copilot-source-continuation.md).
Evidence: [`docs/evidence/0016-vscode-copilot-source-continuation.md`](../evidence/0016-vscode-copilot-source-continuation.md).
Citations: [`docs/evidence/0016-citations.tsv`](../evidence/0016-citations.tsv).

Host: `win32 x64`, Codex `0.174.0`. Probed before the plan was written: the carried pin already reads a
VS Code chat-session file, and a converted rollout of it was refused by Codex's own loader
(`rollout … does not start with session metadata`). The refusal is not about VS Code: the writer omits
`session_meta.cwd` when the source records none, and Codex 0.174.0 requires the field to deserialize its
own metadata record. A source with a recorded working directory (Claude Code, Codex, Pi, OMP, DSH) never
produced it.

## What already exists (and is not touched)

- The carried AgentsView `vscode-copilot` provider discovers `workspaceStorage/<hash>/chatSessions/*.json`
  and `*.jsonl`, `globalStorage/emptyWindowChatSessions`, `transferredChatSessions`; it reconstructs the
  JSONL operation log (kind 0/1/2/3), dedupes a hidden invocation against the visible invocation that
  shares its `toolCallId`, and reports an invocation's persisted display text as the call's input. Its
  registry entry (`vscode-copilot`, display name `VSCode Copilot`) is distinct from the Copilot CLI
  (`copilot`) and Visual Studio Copilot (`visualstudio-copilot`) entries.
- `internal/ccc` reads any enabled provider's session through `SourceReader`; the source direction of
  goal 0008 shows the shape of a source-only increment.
- No VS Code importer is written or claimed: the goal's destination is Codex only.

## The one writer defect this source exposes

Codex's rollout `session_meta` must record a working directory. When the source records none (a VS Code
chat session records a workspace name, not a cwd) the writer must either refuse or write one and say so.
Refusing would make every VS Code source unconvertible, so the route writes the directory the conversion
runs from — a fact this run observed, not the source's — and reports it:

- `CodexTargetOptions.FallbackCwd` (from `ContinueOptions.WorkingDir`, the CLI's process directory) is
  written only when the source recorded none.
- `conversion.losses[]` gains `session_cwd` (carried-with-caveat, count 1) and the route's format limits
  state the rule; with a recorded source cwd the bytes are byte-identical to today's output.
- Neither directory supplied: `ErrNoTargetCwd`, before a file exists.

Repeated tool identity: the read answers one call per `toolCallId` within a record, but the same id can
appear on two records. Both calls are written, in the read's order, under the source's own id; the second
and later occurrences are counted (`repeated_tool_ids`, carried-with-caveat), because a result that names
only the id cannot say which call it answers.

## Increment

1. `ccc/internal/ccc/codex_target.go`, `codex_losses.go`, `targets.go`, `continue.go`,
   `codex_selection.go`: the cwd rule, the repeated-id count, and the plumbing.
2. `ccc/cmd/ccc/main.go`: the process directory as the fallback, the source's own display name in the
   human block, and usage text naming `vscode-copilot`.
3. Fixture: `internal/ccc/fixturegen` writes
   `testdata/fixtures/vscode-copilot/workspaceStorage/0a1b2c3d4e5f/{workspace.json,chatSessions/<uuid>.json}`
   — three requests, a hidden invocation sharing its id with the visible one, an `inlineReference`
   between text parts, a repeated `toolCallId` on the third request, and a plain second answer.
4. Tests: the source read (identity, counts, the deduped hidden invocation, the reader's unprojected
   dialogue), a temp JSONL op log built from the same document (the growing form), the Codex conversion
   (carried counts, `session_cwd`, `unresolved_dialogue` for the tool-bearing answer, `repeated_tool_ids`,
   the installed file's own records), source immutability, and the Codex writer's cwd cases.
5. Native arm: `scripts/vscode-copilot-native-check.py` builds `ccc` and `internal/ccc/readeroracle`, copies
   the fixture into a scratch VS Code root, takes every source expectation from the inherited reader's own
   answer for that copy (the oracle decodes no format; it prints `SourceReader`'s conversation), converts
   it into a scratch `CODEX_HOME`, reads it back, drives Codex's app server (`thread/resume` +
   `thread/read`) and, with `--resume-prompt`, runs one real turn.
6. Documents: this plan, the evidence record, the citation manifest, the goal's status row, and the
   binding rule in `docs/runtime-invariants.md`.

## Family discipline

The inherited parser, discovery and archive code stay untouched (`parity`). Earlier routes keep their
bytes: the Codex cwd rule only adds a field where none was written, and every other writer's refusal of a
cwd-less source is unchanged. No second source index, no editor-side write.
