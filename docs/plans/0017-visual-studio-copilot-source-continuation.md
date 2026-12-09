# Plan — 0017: Continue available Visual Studio Copilot trace history elsewhere

Contract: [`docs/goals/archive/0017-visual-studio-copilot-source-continuation.md`](../goals/archive/0017-visual-studio-copilot-source-continuation.md).
Evidence: [`docs/evidence/0017-visual-studio-copilot-source-continuation.md`](../evidence/0017-visual-studio-copilot-source-continuation.md).
Citations: [`docs/evidence/0017-citations.tsv`](../evidence/0017-citations.tsv).

Host: `win32 x64`, Codex `0.174.0`. Probed before the plan was written: the carried pin already reads
Visual Studio Copilot's OpenTelemetry JSONL traces (`*_VSGitHubCopilot_traces.jsonl`) through its
`visualstudio-copilot` provider, whose registry entry (display name `Visual Studio Copilot`, root var
`VISUALSTUDIO_COPILOT_DIR`, config key `visualstudio_copilot_dirs`) is distinct from `vscode-copilot` and
the Copilot CLI's `copilot`. A trace whose spans carry `gen_ai.input.messages`/`gen_ai.output.messages`
reads as an ordinary conversation; a trace whose spans carry token usage and no message reads as no
session at all (`skipped: no session at this source`). No Visual Studio is installed on this host and
none is needed: the source side is the trace the extension writes, not the IDE.

## What already exists (and is not touched)

- The carried provider discovers one source per conversation across a trace directory, deduplicates
  conversations across sibling/rotated trace files by newest mtime, pairs a chat span's `tool_call` part
  with the `execute_tool` span that carries its id, and answers each execute_tool span's result as a
  completed event on the call. A chat step's `gen_ai.input.messages` yields the user prompt (keyed by
  `copilot_chat.root_request_id` so a multi-step turn records it once), and its `gen_ai.output.messages`
  yields the assistant text and/or tool calls. A trace records no working directory.
- `internal/ccc` reads any enabled provider's session through `SourceReader`; goal 0016's source direction
  shows the shape of a source-only increment (fixture, read, conversion, native arm), and its Codex
  `session_cwd` rule is reused unchanged for a source that records none.
- No Visual Studio writer, importer or IDE integration is written or claimed.

## The one new core answer: a source that holds no conversation

The goal's contrasting case is a trace that records only usage: token counts, a model id, span timing.
The reader answers it (correctly) as no session -- `ResultSetComplete`, no results, no source errors --
and `SourceReader.Read` used to report that shape as "session not found: … produced no session", which
reads like absence rather than a property of the source. The increment adds:

- `ErrNoTransferableConversation` ("no transferable conversation") in `reader.go`, wrapped *with*
  `ErrNotFound` only when the source resolved and the complete parse produced no result and no source
  error. Wrapping `ErrNotFound` keeps an archive fallback reachable: an archive may hold a session an
  earlier read stored, and the refusal must not hide it.
- `inspect` names the answer in its warning instead of "no readable source session".
- `ccc continue --json` writes a small refusal document -- `state:
  "no-transferable-conversation"`, the provider and session id, and the reader's own sentence -- before
  exiting 1. A non-JSON run prints the same sentence on stderr. No target file is written.

The rule is the reader's own answer, not a per-dialect inference: `ccc` never inspects span attributes to
decide what is transferable. A trace whose spans do record messages (however partial) is converted as the
reader answers it, and every gap is counted by the existing loss rows.

## Fixtures

`internal/ccc/fixturegen` writes two sanitized traces directly under
`testdata/fixtures/visualstudio-copilot/` (the provider's trace root):

- **conversation trace** — one two-turn agent conversation: each turn has a chat step that records a tool
  call and text, the `execute_tool` span that ran the call and recorded its result, and a chat step that
  answers once the tool returned. The calls are a file read and a terminal test run; every prompt, answer,
  argument and result is a committed sanitized string, and no host path appears.
- **usage-only trace** — one conversation's span records with token counts and a model id and no
  `gen_ai.input.messages`, `gen_ai.output.messages` or tool attributes. Its spans are named so the carried
  parser builds no fallback summary from them: the trace is genuinely non-conversational.

Both fixtures go through the same generator and are pinned by `TestFixturesMatchTheirGenerator`.

## Increment

1. `ccc/internal/ccc/reader.go`, `inspect.go`: `ErrNoTransferableConversation`, the resolved-source arm, and
   the inspection warning. No carried file changes.
2. `ccc/cmd/ccc/main.go`: help text for `visualstudio-copilot` (what the trace is, the usage-only answer,
   the three Copilot sources' distinctness, no Visual Studio target), the example, and the JSON refusal.
3. Fixture generator + committed traces; `fixtures_test.go` points the provider at them.
4. Tests: the read's identity, project, no cwd, counts, calls and results; traceability of every text-only
   record to a span's recorded messages and of every result to its execute_tool span; the three Copilot
   sources' distinct labels and no target; path and id resolution; the Codex conversion's carried counts,
   `session_cwd`, `unresolved_dialogue`, `unprojected_dialogue`, installed-file records and source
   immutability; the usage-only refusal through the reader, `inspect` and `Continue`; the no-cwd refusal;
   CLI human/JSON output, the usage-only refusal document and the unsupported target; readeroracle cases
   for the same answers.
5. Native arm: `scripts/visualstudio-copilot-native-check.py` builds `ccc` and
   `internal/ccc/readeroracle`, copies both committed traces into a scratch trace root, takes every source
   expectation from the inherited reader's own answer for the copy (no span decoded in Python), converts
   into a scratch `CODEX_HOME`, reads the installed rollout back through `ccc inspect` and the inherited
   reader, drives Codex's app server (`thread/resume` + `thread/read`), runs one real turn with
   `--resume-prompt`, proves both user prompts and both agent answers appear in the harness's own view,
   and proves the usage-only trace yields the refusal with no target session written. Source and fixture
   digests are compared before and after.
6. Documents: this plan, the evidence record, the citation manifest, the goal's status row, archive accepted
   goal 0016, and the source rules in `docs/runtime-invariants.md`, `docs/conventions.md`,
   `docs/harness.md`, `AGENTS.md`, and decisions Q-0017-01/Q-0017-02.

## Family discipline

The inherited parser, discovery and archive code stay untouched (`parity`); the trace's own container
boundary is disclosed as `not-taken` because a virtual member's bytes are not a file, and the source check
is `not-verified` for the same reason (the OpenCode container rule). Earlier routes keep their bytes: the
change to `reader.go` adds a refusal for the shape that previously read as absence, and every other
provider's answer is unchanged. No second source index, no IDE-side write, no telemetry or Visual Studio
setting touched.
