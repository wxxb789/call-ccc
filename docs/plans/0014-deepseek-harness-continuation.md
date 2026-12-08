# Plan — 0014: DeepSeek Harness continuation (both directions)

Contract: [`docs/goals/archive/0014-deepseek-harness-continuation.md`](../goals/archive/0014-deepseek-harness-continuation.md).
Evidence: [`docs/evidence/0014-deepseek-harness-continuation.md`](../evidence/0014-deepseek-harness-continuation.md).
Citations: [`docs/evidence/0014-citations.tsv`](../evidence/0014-citations.tsv).

Tested runtime: **DSH 0.1.2-alpha.4**, the checkout at the host's DSH repository, whose own `--version`
prints `0.1.2-alpha.4`. That release writes format generation 0 (`session.jsonl[.zstd]`, header
`version: 0`); generations 1–4 exist in the inherited reader's vocabulary but are not this increment's
write target.

## What already exists (and is not touched)

- The carried AgentsView DeepSeek Harness provider reads the harness's JSONL source
  (`deepseek-harness:<id>`), including the compressed container, and archives it through the unchanged
  SQLite path. Goal 0014's source direction is therefore a read through `internal/ccc`'s normal reader.
- The target-side write vocabulary is DSH's own: `turn/start`, `step/start`, `user/message`,
  `assistant/message`, `tool/call`, `tool/result`, `step/end`, `turn/end`, with the header alone in the
  first Zstandard frame and events in later frames.

## Source direction (DSH → Codex)

1. Commit two native fixtures under `ccc/internal/ccc/testdata/fixtures/dsh/`: a generation-0 log and a
   generation-4 log (both sanitized; the generator writes them).
2. Read both through the inherited provider; assert identity, cwd, dialogue, model, call/result.
3. Convert the generation-0 fixture to Codex with the existing writer; install; read back through the
   inherited Codex reader; assert the source bytes do not move.
4. Native arm: install the Codex rollout into a scratch `CODEX_HOME`, ask Codex's own app server to
   `thread/resume` it, and read its own `thread/read` view for the semantic comparison.

## Target direction (Claude Code → DSH)

1. `dsh_target.go`: a writer that emits generation 0 only. Each source user prompt opens a turn; each
   assistant record is one step; a call and its recorded result live in that step. Losses follow the
   existing categories (reasoning, system records, sidechains, unpaired calls/results, compaction
   pre-history, model attribution) plus DSH's own limits.
2. `dsh_install.go`: home resolution (`$DSH_HOME`, else `~/.dsh`), the harness's project-directory and
   id-segment spellings, exclusive install of `sessions/<project>/<id>/session.jsonl.zstd`, and a
   structural read-back through the inherited DSH reader.
3. `dsh_verify.go`: probe (`--version`), an ACP stdio client, a load arm (`session/resume` against a
   throw-away copy with model variables removed, plus an unknown-id control), and a resume arm
   (`session/resume` + `session/prompt`) whose output is the harness's own turn.
4. Route registration, CLI text, and `scripts/dsh-native-check.py` (not a gate step).
5. ACP is the native resume interface: 0.1.2-alpha.4 ships no profile with a resume flag. The printed
   invocation starts that profile; a format limit states the protocol step, and a report notice says it
   out loud.

## Family discipline

The writer writes generation 0 without copying generation-4 events, and a test reads a generation-4
source and asserts the written header stays 0 and only generation-0 event kinds appear. The generation-4
read is converted through the same route as any other source.

## Verification

- `go test -tags fts5 ./cmd/ccc ./internal/ccc`
- `python3 scripts/gate.py` → `GATE: PASS`
- `python3 scripts/dsh-native-check.py --dsh <dsh> --resume-prompt …` (mock model endpoint on this host)
- DSH → Codex: `ccc continue deepseek-harness:<fixture> --to codex --verify load`, then Codex's
  `thread/resume`/`thread/read` over its app server.

## Bounds carried

No change to the carried tree, the archive schema, the frozen oracle, or the selection seam. DSH is not
given a selection lowering; the flags are refused on its pairs by the existing gate.
