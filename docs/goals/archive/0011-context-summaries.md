# 0011 — Produce reusable, explicit conversation summaries

**Status:** Accepted: archived 2026-12-10 in its squash-merge PR onto `main` (implementation branch `wxxb789/call-ccc-0011`).  
**Prerequisite:** [0009d — Codex lowering and native acceptance](0009d-codex-lowering.md) and the four selection-seam route increments ([0018 Pi](0018-pi-selection-seam.md), [0019 OMP](0019-omp-selection-seam.md), [0020 OpenCode](0020-opencode-selection-seam.md), [0021 Codex source](0021-codex-source-selection-seam.md)) — all accepted on `main`. Independent of [0010](0010-selective-compaction.md).

## Intended advance

A caller can obtain a **deliberate, deterministic, reusable summary of recorded conversation context** that can be:

1. **Inspected or exported standalone** (`ccc summarize`) as a versioned, provenance-linked JSON or Markdown artifact without converting or installing any target session; or
2. **Carried into a target continuation** (`ccc continue --summary ...`) either as a deterministic handoff preamble generated offline from the selected/source conversation or as an explicitly supplied, validated summary artifact/file, producing a fresh, natively resumable target session whose summary record is unambiguously distinguished from original turns and historical tool evidence.

Summary generation is **pure, offline, deterministic, and strictly opt-in** (zero external LLM calls, zero network, zero model credentials, zero cost). External/caller-authored prose enters only when the caller explicitly passes a summary file via `--summary-file PATH`, and is still labeled with explicit provenance (`origin: "external-file"`, sha256, and marker) so it can never masquerade as original source history or fabricated tool evidence. When summary flags are absent, ordinary identity continuation, `--select`, and `--compact` remain byte-identical to their accepted baselines.

## Refinement decisions (settled for activation)

1. **Deterministic offline summaries first; external prose only via explicit file input:** Goal 0011 introduces no external LLM client, API key, model config, or network dependency. Built-in summary generation (`brief`, `evidence`, `decisions`) is a pure, deterministic extraction over the bound conversation document (`binding.go` / `dialogueOf` / `closedSelection`). Callers who already have a human- or model-authored summary can inject it explicitly via `--summary-file PATH`; call/ccc validates UTF-8, size bounds, and structure, stamps explicit provenance, and never mislabels external text as original turns or deterministic extraction.
2. **Two explicit surfaces, one shared core representation (`SummaryArtifact`):**
   - **Standalone inspection/export (`ccc summarize <provider>:<session-id-or-path>`):** reads through the inherited AgentsView reader (read-only), builds a deterministic `SummaryArtifact` in the requested style (`brief`, `evidence`, or `decisions`), and writes either structured JSON (`--json`, schema version `ccc-summary/v1`), deterministic Markdown (`--format markdown`, default), or writes the artifact to a file via `--output PATH` (exclusive/atomic, never overwriting an existing file without refusal). Works on every characterized source read (and optionally accepts `--select SPEC` / `--strict-selection` to summarize a closed subset).
   - **Target continuation (`ccc continue ... --summary ...` / `--summary-file PATH`):** carries the summary into the target session as an explicitly marked summary turn/preamble (`[ccc:summary ...]` block) whose source provenance is recorded in the target payload and in `conversion.summary`, while leaving all original source files and AgentsView archives strictly immutable.
3. **Scoped to the five selection-seam routes for `ccc continue`:** Because continuation summary generation, provenance ordinal mapping, and composition with `--select` / `--compact` depend on established call↔result pairing, occurrence handles, and active-line facts from the 0009/0018–0021 seam, `--summary*` flags on `ccc continue` are accepted **only** on the five characterized seam routes (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`) and only over a characterized source transcript read (`Fidelity.ReadFrom == "source"`). Every other pair and every archive projection is refused by name before reading or installing — never silently ignored. `ccc summarize` accepts the same characterized source providers (`claude`, `codex`) over source reads and refuses uncharacterized providers or archive projections by name.
4. **Honest composition with `--select` and `--compact`:**
   - Pipeline order on `ccc continue`: `read` → `select` (if `--select`) → `compact` (if `--compact`) → `summarize` (if `--summary` or `--summary-file`) → target lowering.
   - By default (`--summary-mode prepend`), the summary is placed as a clearly demarcated handoff record ahead of the carried (and optionally selected/compacted) stream so the resumed agent sees both the summary and the carried history. The one exception is a carried compaction boundary: a resumed harness rebuilds its model context from the last boundary it reads, so the handoff is placed immediately after that boundary instead (see the target-representation rule below).
   - Under `--summary-mode replace`, the summary **replaces** the summarized source records (or `--summary-regions SPEC`, defaulting to all carried records except `--summary-keep-recent N`, default `2`), keeping the recent tail verbatim as live turns while reducing earlier history to a single provenance-bearing summary record. Under `replace`, call↔result closure is enforced on the retained verbatim tail before lowering so no half-pair ever crosses into the target.
   - Summaries are **never** disguised as tool results, `IsCompactBoundary` source records the source did not emit, or original assistant/user dialogue without an explicit `[ccc:summary ...]` provenance header.
5. **Fresh identity & strict source immutability:** Summary generation and continuation operate solely on the transient `Conversation` / `closedSelection` document in memory. Source files, OpenCode/AgentsView databases, and existing target sessions are never modified.

## Summary Styles & Artifact Contract (`ccc-summary/v1`)

### Built-in deterministic styles (`--summary STYLE` on `ccc continue`; `--style STYLE` on `ccc summarize`)

All three built-in styles obey `dialogueOf` (`docs/runtime-invariants.md`) strictly — never stripping `[Thinking]…[/Thinking]` by inference, never inventing dialogue for `unresolved_dialogue` records, never fabricating tool results or remembered conclusions, and never including unrecorded reasoning. Every excerpt snaps to valid UTF-8 rune boundaries and is bounded by `--summary-max-bytes N` (default `4096`, minimum `256`, maximum `65536`).

1. **`brief` (handoff overview):**
   - Source identity header (`provider`, `session_id`, `cwd` if recorded, source boundary sha256/size when taken, covered ordinal regions, message/tool-call/tool-result/boundary counts).
   - Opening user intent (bounded UTF-8-safe excerpt of the first carried user dialogue record, with ordinal).
   - Distinct tool names observed (sorted, deduplicated, with invocation counts).
   - Latest carried exchange anchor (bounded UTF-8-safe excerpts of the last carried user prompt and last carried assistant dialogue with their ordinals).
   - Explicit disclosure line naming omitted/unprojected/unresolved categories if any were present in the summarized span.
2. **`evidence` (evidence-preserving recap):**
   - Everything in `brief`, plus an ordered chronological index of summarized turns:
     - Per-turn entries recording `ordinal`, `role`, bounded UTF-8-safe dialogue excerpt (when established), and linked tool-call invocations (`tool_use_id`, `name`, top-level JSON input keys when object, linked result status `completed`/`error`/`unrecorded`, result byte size, and pre-summary result sha256 prefix — never fabricating results for undischarged calls).
     - Preserved source compaction boundary markers (`IsCompactBoundary`) noted by ordinal without expanding pre-boundary inactive history.
3. **`decisions` (structured prompts, outcomes & open threads):**
   - Source identity & coverage header, followed by structured sections extracted deterministically from recorded evidence:
     - **Requests / prompts:** ordered list of carried user dialogue records (ordinal + bounded excerpt).
     - **Recorded actions:** ordered list of distinct tool invocations grouped by ordinal (`name`, file path or sorted top-level keys, linked outcome status/error flag — no speculative interpretation).
     - **Final recorded state:** latest carried assistant dialogue excerpt (with ordinal), any undischarged tool calls (by `tool_use_id` and ordinal), and any recorded error tool results (by `tool_use_id` and ordinal).

### Provenance header & explicit marker (target wire text)

Every summary text written into a target continuation opens with a deterministic, machine-parseable header block so resumed agents, target verifiers, and humans can unambiguously distinguish summarized context from original turns:

```text
[ccc:summary schema=ccc-summary/v1 origin=<generated|external-file> style=<brief|evidence|decisions|external> source=<provider>:<session_id> ordinals=<regions> source_sha256=<8-hex> summary_sha256=<8-hex>]
<deterministic markdown body or validated external summary body>
[/ccc:summary]
```

- When `origin=generated`, `source_sha256` is the 8-hex prefix of the canonical UTF-8 hash of the summarized source records' normalized payload digest (deterministic across runs and OSes; independent of host paths), and `summary_sha256` is the 8-hex prefix of the SHA-256 of the summary body bytes.
- When `origin=external-file`, `style` is `"external"` (or the `style` declared in a validated `ccc-summary/v1` JSON file), `summary_sha256` is the 8-hex prefix of the supplied file's body bytes, and the header explicitly declares `origin=external-file` so model- or human-authored statements are never attributed to deterministic extraction or original source turns.
- **Target representation:** Written as a single `user` handoff record (with `DialogueProjected: true`, role `user`, explicit `[ccc:summary ...]` envelope) using the session's monotonic clock and valid parent linkage on tree targets (`claude`, `pi`, `omp`) and linear targets (`codex`, `opencode`). It opens the stream when no delivered compaction boundary remains, and otherwise sits immediately after the last delivered boundary, with the record that carries the last kept record's line past that boundary hanging off the handoff: a resumed harness rebuilds its model context from that boundary, so a handoff placed ahead of it would be installed but never read. A boundary off that line keeps the handoff as a plain file-order predecessor instead, so no kept record changes branch. It is never written as a `tool_result`, never forged as an assistant turn, and never marked `IsCompactBoundary`.

### Reusable artifact schema (`SummaryArtifact`, `schema: "ccc-summary/v1"`)

Used both as the JSON output of `ccc summarize --json` and as an accepted structured input to `ccc continue --summary-file PATH`:

- `schema`: `"ccc-summary/v1"`
- `origin`: `"generated"` | `"external-file"`
- `style`: `"brief"` | `"evidence"` | `"decisions"` | `"external"`
- `source`: `{ provider, session_id, cwd (omitempty), read_from, boundary_sha256 (omitempty), ordinal_space }`
- `coverage`: `{ summarized_regions: []string, record_count: int, user_messages: int, assistant_messages: int, tool_calls: int, tool_results: int, compaction_boundaries: int, source_records_sha256: string }`
- `provenance`: `{ records: []SummaryRecordRef }` where each `SummaryRecordRef` holds `{ ordinal, position, role, dialogue_sha256 (omitempty), tool_use_ids: []string, has_unresolved_dialogue: bool, has_unprojected_dialogue: bool }` — never raw conversation bodies or secrets in provenance metadata
- `sections`: deterministic structured fields (`tool_names: []string`, `undischarged_calls: []string`, `error_results: []string`, `omissions: []string`)
- `body_markdown`: string (bounded, valid UTF-8, deterministic; empty string only on an empty session with explicit empty disclosure)
- `body_bytes`: int
- `body_sha256`: string (full 64-hex SHA-256 of `body_markdown`)
- `truncated`: bool (true if bounded by `--summary-max-bytes`)

All slice fields serialize as `[]` when empty, **never** `null`.

## CLI and Core API Surface

All summary capabilities live in `ccc/internal/ccc/` (zero CLI types, zero process-global state) with thin CLI surfaces in `ccc/cmd/ccc/`.

### 1. `ccc summarize` (standalone read-only command)

```text
ccc summarize <provider>:<session-id-or-path> [--style brief|evidence|decisions]
              [--format markdown|json] [--json] [--output PATH]
              [--select SPEC] [--strict-selection]
              [--summary-max-bytes N] [--data-dir DIR]
```

| CLI flag | `SummarizeOptions` field | Semantics |
| --- | --- | --- |
| `--style STYLE` | `Style string` | Summary style: `brief` (default), `evidence`, or `decisions` (case-sensitive). Unknown or empty value → `ErrBadSummary` (exit `2`). |
| `--format FMT` | (CLI presentation) | Output format: `markdown` (default) or `json`. `--json` is an alias for `--format json`; conflicting `--format markdown --json` → `ErrBadSummary` (exit `2`). |
| `--output PATH` | (CLI file writer) | Writes the rendered summary artifact exclusively to `PATH` (fails if `PATH` already exists; never overwrites; writes via temp + exclusive link/create, mode `0600`). When omitted, writes to stdout. |
| `--select SPEC` | `Selection *string` | Optional ordinal specification (same grammar as `ccc continue --select`) restricting which records are summarized (with call↔result closure). |
| `--strict-selection` | `StrictSelection *bool` | Strict arm of `--select`; requires `--select`. |
| `--summary-max-bytes N` | `MaxBytes *int` | Byte budget for the rendered summary body (`256 <= N <= 65536`; default `4096`). |
| `--data-dir DIR` | `ArchivePath` / `Config` | Data directory for AgentsView configuration (same as `inspect` / `continue`). |

### 2. `ccc continue` opt-in summary flags

| CLI flag | `ContinueOptions` field | Semantics |
| --- | --- | --- |
| `--summary STYLE` | `Summary *string` | Enables deterministic summary generation: `brief`, `evidence`, or `decisions` (case-sensitive). Empty or unknown value → `ErrBadSummary` (exit `2`). Mutually exclusive with `--summary-file`. |
| `--summary-file PATH` | `SummaryFile *string` | Supplies an external summary file to include in the continuation. Accepts either a valid `ccc-summary/v1` JSON artifact or a plain UTF-8 Markdown/text file (non-empty, valid UTF-8; plain text also `<= summary_max_bytes`, while an artifact is bounded by its decoded body and by a `16 MiB` container safety cap). Mutually exclusive with `--summary`. |
| `--summary-mode MODE` | `SummaryMode *string` | Placement mode: `prepend` (default — inserts the summary record ahead of the carried stream, or after the last delivered compaction boundary when one remains) or `replace` (replaces eligible summarized records with the summary record while preserving `--summary-keep-recent` tail records verbatim). Requires `--summary` or `--summary-file`. |
| `--summary-regions SPEC` | `SummaryRegions *string` | Optional ordinal specification (same grammar as `--select`) naming which carried ordinals are summarized (and replaced when `--summary-mode replace`). Omitted means all carried records (under `prepend`) or all carried records outside `--summary-keep-recent` (under `replace`). Requires `--summary` or `--summary-file`. |
| `--summary-keep-recent N` | `SummaryKeepRecent *int` | Optional non-negative integer (`N >= 0`) naming how many trailing carried records remain verbatim when `--summary-mode replace` is active (default `2`; `0` allows summary-only continuation). Refused if supplied with `--summary-mode prepend` or without `--summary`/`--summary-file` (`ErrBadSummary`, exit `2`). |
| `--summary-max-bytes N` | `SummaryMaxBytes *int` | Optional byte budget (`256 <= N <= 65536`, default `4096`) for the generated summary body, the accepted plain-text `--summary-file` content, or a `ccc-summary/v1` artifact's decoded body. Requires `--summary` or `--summary-file`. |

### Request-gating rules (checked before opening any source or target home)

Sentinel errors (mirroring `selection_gate.go` and `compaction.go`):

- `ErrBadSummary`: malformed flags, unknown/empty style or mode, mutually exclusive `--summary` and `--summary-file`, dependent flag without `--summary`/`--summary-file`, `--summary-keep-recent` with `prepend`, out-of-range `--summary-max-bytes` (`< 256` or `> 65536`), negative `--summary-keep-recent`, malformed/overlapping `--summary-regions` spec, or out-of-range ordinals → CLI usage exit code `2`.
- `ErrSummaryUnsupported`: any `--summary*` flag on a `ccc continue` pair outside the five seam routes (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`), or `ccc summarize` on an uncharacterized source provider → CLI usage exit code `2` (pair/provider checked **before** dependent-flag grammar, matching `CheckSelectionRequest` and `CheckCompactionRequest`).
- `ErrSummarySourceUnsupported`: post-read refusal when the read is not a characterized source read (e.g., archive fallback `read_from == "archive"`) → CLI failure exit code `1`.
- `ErrSummaryInputInvalid`: missing, unreadable, directory-typed, empty/whitespace-only, non-UTF-8, oversized (plain text above `summary_max_bytes`, an artifact's body above `summary_max_bytes`, or any file above the `16 MiB` container safety cap), or schema-invalid JSON (`schema != "ccc-summary/v1"`, an `origin`/`style` outside the declared values, a `body_bytes`/`body_sha256` that disagrees with its own body, or mismatched `source.provider`/`source.session_id` when a `ccc-summary/v1` JSON artifact names a different session than the converted source) `--summary-file` → CLI failure exit code `1` (validated before installing any target session; zero files written).
- `IsSummaryRefusal(err error) bool`: returns `true` for `ErrBadSummary` and `ErrSummaryUnsupported` (exit `2`); deliberately excludes post-read/input errors (`ErrSummarySourceUnsupported`, `ErrSummaryInputInvalid`, `ErrStrictSelection`, `ErrUnrepresentableOrder`, `ErrUnrepresentableSelection`) which exit `1`.
- **Zero-impact default:** When all six summary pointer fields on `ContinueOptions` are `nil`, the summary pipeline does not run; unflagged conversions, `--select`-only conversions, and `--compact`-only conversions stay byte-identical to their accepted baselines (including the frozen 0009a Codex oracle).
- **Composition with `--select` and `--compact`:**
  - `--select` runs first, establishing the carried stream (and refusing strict splits via `--strict-selection` before compaction or summarization).
  - `--compact` runs second (if requested) on the carried stream.
  - Summary runs third:
    - In `prepend` mode: summarizes the carried records (or `--summary-regions` subset of carried records; ordinals named in `--summary-regions` that `--select` excluded are reported in `summary.not_applicable_regions`, never revived) and places the marked summary record ahead of the carried/compacted records — immediately after the last delivered compaction boundary when the carried stream still holds one, since a resumed harness rebuilds its model context from that boundary and would never read a handoff ahead of it.
    - In `replace` mode: summarizes the eligible carried records (outside `--summary-keep-recent` tail), replaces those records with the single marked summary record, and preserves the retained verbatim tail with call↔result closure intact (if `--summary-keep-recent` would bisect a call↔result pair across the replaced/retained boundary, the linked call/result record is pulled into the retained verbatim tail and recorded in `summary.retained_closure_regions` — or refused under `--strict-selection`, never emitting a half-pair). A retained boundary outside the replaced prefix keeps the same placement rule as `prepend`.

## Provenance, Audit Reporting & Losses

1. **Structured JSON report (`conversion.summary`, omitted when unflagged):**
   - `schema`: `"ccc-summary/v1"`
   - `origin`: `"generated"` | `"external-file"`
   - `style`: `"brief"` | `"evidence"` | `"decisions"` | `"external"`
   - `mode`: `"prepend"` | `"replace"`
   - `max_bytes`: effective byte budget applied
   - `keep_recent`: effective `N` (populated when `mode == "replace"`; `0` otherwise)
   - `summarized_regions`: `[]string` (ordinal regions summarized; `[]` when empty, never `null`)
   - `replaced_regions`: `[]string` (ordinal regions replaced under `replace` mode; `[]` under `prepend`, never `null`)
   - `retained_regions`: `[]string` (ordinal regions kept verbatim after summary; `[]` if none, never `null`)
   - `retained_closure_regions`: `[]string` (ordinals pulled into retained tail to preserve call↔result closure under `replace`; `[]` if none, never `null`)
   - `not_applicable_regions`: `*SelectionClass` (`omitempty`, present when `--summary-regions` named ordinals excluded by `--select`)
   - `source_records_sha256`: full 64-hex SHA-256 of the summarized records' canonical digest
   - `summary_sha256`: full 64-hex SHA-256 of the emitted summary body bytes
   - `summary_bytes`: int (byte length of emitted summary record text)
   - `input_file`: string (`omitempty`, clean path basename or caller-supplied path label when `origin == "external-file"`, never leaking file body)
   - `truncated`: bool
   - `totals`: `{ records_summarized, records_replaced, records_retained, summary_bytes }`
   - `detail`: string (`omitempty`, e.g. empty-session or external-file note)
   - **Never** logs raw conversation bodies, tool arguments, external summary prose, or secrets in `conversion.summary` (matching Core Design §7).
2. **Per-record dispositions (`conversion.record_dispositions[]`):**
   - Every summarized continuation emits `record_dispositions` covering all source records (extending the 0009d/0010 table with `summary` column, `omitempty` when unflagged), with values:
     - `"summarized_kept"` (record contributed to summary and also crossed verbatim/compacted under `prepend`)
     - `"summarized_replaced"` (record was replaced by the summary record under `replace`)
     - `"retained"` (record stayed verbatim outside the summarized/replaced region)
     - `"omitted"` (record was excluded before summary, e.g., by `--select`)
3. **Conversion losses (`conversion.losses[]`):**
   - Uses existing disposition vocabulary (`narrowed`, `carried-with-caveat`):
     - `summary_context_added` (disposition: `carried-with-caveat`, count: `1` when a summary record is injected — discloses that synthetic/external summary prose was added to the target session alongside or in place of original turns).
     - `summarized_records_replaced` (disposition: `narrowed`, count: number of source records replaced under `--summary-mode replace`; omitted or `0` under `prepend`).
     - `summary_truncated` (disposition: `narrowed`, count: `1` when `--summary-max-bytes` truncated the generated summary body).
   - All existing route loss categories remain accurate and never claim losslessness.
4. **Human CLI output (`ccc continue` without `--json`):**
   - Prints a concise `summary:` block (in `ccc/cmd/ccc/report.go` beside `writeSelection` / `writeCompaction`) naming origin, style, mode, summarized/replaced/retained regions, summary bytes, and `summary_sha256` prefix — without printing raw message bodies.
5. **Target structural read-back:**
   - Every supported route's structural read-back verifies the installed target artifact against the planned items **including** the emitted `[ccc:summary ...]` record and any retained/carried records, preserving full structural verification for `codex`, `claude`, `pi`, `omp`, and `opencode` without weakening unflagged, `--select`, or `--compact` verification.

## Edge Cases (Required Behavior)

| Case | Required outcome |
| --- | --- |
| **Empty session** (0 messages) | `ccc summarize` emits a valid `ccc-summary/v1` artifact with `record_count: 0`, `summarized_regions: []`, `provenance.records: []`, `sections` slices all `[]`, explicit empty-session body disclosure, and no panic. `ccc continue --summary <style>` without `--summary-regions` produces a valid summary record / audit with `summarized_regions: []`, `records_summarized: 0`; supplying `--summary-regions` on an empty session is refused (`ErrBadSummary`, exit `2`, empty ordinal space). |
| **Single-turn session** (1 user prompt or 1 user + 1 assistant exchange) | `brief`, `evidence`, and `decisions` produce deterministic, non-empty summaries with accurate ordinal coverage; under `--summary-mode replace` with default `--summary-keep-recent 2`, all carried records stay in `retained_regions` (`records_replaced: 0`), while `--summary-keep-recent 0` replaces them cleanly with the summary record. |
| **Multi-byte UTF-8 content** (CJK, emoji, combining marks) | Excerpting and `--summary-max-bytes` bounding never split a UTF-8 rune; output is always valid UTF-8, and invalid raw source bytes are sanitized to valid UTF-8 while `source_records_sha256` still hashes the source's own bytes. |
| **Invalid / conflicting flags** | Refused before opening any source (proven by zero-reader-call test) with `ErrBadSummary` and exit code `2`: unknown/empty/whitespace-padded `--summary` or `--style`, `--summary` + `--summary-file` together, unknown `--summary-mode`, dependent flag without `--summary`/`--summary-file`, `--summary-keep-recent` with `prepend`, negative `--summary-keep-recent`, `--summary-max-bytes < 256` or `> 65536`, malformed/overlapping `--summary-regions`, `--format markdown --json`. |
| **Unsupported route or archive fallback** | Unsupported `ccc continue` pair refused before read (`ErrSummaryUnsupported`, exit `2`, answered before dependent-flag grammar); uncharacterized `ccc summarize` provider refused before read (`ErrSummaryUnsupported`, exit `2`); archive read refused after read (`ErrSummarySourceUnsupported`, exit `1`); zero target files written. |
| **Missing / malformed / mismatched `--summary-file`** | Missing file, directory path, empty/whitespace-only file, invalid UTF-8 bytes, plain text or an artifact body above `--summary-max-bytes`, any file above the `16 MiB` container safety cap, malformed JSON when `.json` or the text names `ccc-summary/v1`, a `{...}` text that parses as a JSON object but does not state the schema, or a `ccc-summary/v1` JSON artifact whose `origin`/`style`/`body_bytes`/`body_sha256` disagrees with its own declaration or whose `source.provider`/`source.session_id` does not match the converted session → refused with `ErrSummaryInputInvalid` (exit `1`), zero target files written. Plain text that merely starts with `{` and parses as no JSON object stays a plain-text summary. A well-formed artifact whose container is larger than the body budget but below the safety cap is accepted, so `ccc summarize --json` output of a long session round-trips through `--summary-file`. |
| **Tool-call↔result split at `replace` / `keep-recent` boundary** | If `--summary-keep-recent N` would leave a tool result without its call (or call without its result), the counterpart is pulled into `retained_regions` (recorded in `retained_closure_regions`) so call↔result closure holds on all five routes; under `--strict-selection`, a split boundary is refused before installation (`ErrStrictSelection`, exit `1`). |
| **Composition with `--select` and `--compact`** | `--select` + `--summary`, `--compact` + `--summary`, and `--select` + `--compact` + `--summary` all compose deterministically: excluded ordinals are never revived (reported in `not_applicable_regions` if named in `--summary-regions`), compaction runs before summary generation, and both `conversion.compaction` and `conversion.summary` reconcile against `conversion.record_dispositions[]`. |
| **Determinism across repeated runs** | Identical source bytes + options (fixed `SessionID`/`Now`) produce bit-for-bit identical `SummaryArtifact` JSON/Markdown, `source_records_sha256`, `summary_sha256`, target bytes, and `conversion.summary` audit across runs and OSes. |
| **Multi-target consistency** | The same source conversation and summary options produce structurally verified, natively loadable target sessions across all five seam routes (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`), with identical `source_records_sha256`, `summary_sha256`, and `records_summarized` across the four Claude targets, and source files remain byte-identical. |
| **Unflagged baseline byte-identity** | Zero diff on unflagged, `--select`-only, and `--compact`-only conversions across all fixtures and frozen 0009a Codex oracle (`scripts/oracle-lock.py` untouched). |
| **Standalone `--output PATH` non-destructive rule** | `ccc summarize --output PATH` refuses to overwrite an existing file (`ErrTargetExists` / exit `1`), writes atomically with `0600` mode, and leaves source files unchanged. |

## Non-Goals (Explicit Exclusions)

- **No LLM / external model calls, API keys, or network dependencies** — summaries are deterministic offline extractions or explicitly supplied `--summary-file` inputs; no model provider SDK or prompt orchestration is added.
- **No sensitive-data / secret / PII redaction** — belongs to [0012](../0012-minimal-content-redaction.md), which remains untouched.
- **No editing or synthesis of persisted reasoning traces (`Message.Thinking`)** — belongs to [0013](../0013-persisted-reasoning-traces.md), which remains untouched.
- **No GitHub Copilot CLI work** — [0015](../0015-github-copilot-cli-continuation.md) remains deferred and untouched.
- **No edits to carried `agentsview/` files** — upstream parity (`scripts/upstream-parity.py`) remains strictly unmodified.
- **No general-purpose agent memory service, cross-session chaining, or second persistent index** — Core Design §2, §4, §6, §7.
- **No expansion of selection/summary seam to uncharacterized source providers** (`pi`, `omp`, `opencode`, `dsh`, `vscode-copilot`, `visualstudio-copilot` sources stay refused by name until their own binding increments exist).

## Done when

- **D1 — Pure, deterministic summary core & `ccc-summary/v1` artifact (`ccc/internal/ccc/`):** Given the same bound/closed conversation and summary options, `brief`, `evidence`, and `decisions` produce distinct, deterministic, valid UTF-8 `SummaryArtifact` values and Markdown renderings; repeated runs are bit-for-bit identical; `dialogueOf` provenance rules are respected (no inferred thinking stripping, no fabricated tool results); multi-byte UTF-8 truncation never splits a rune; empty and single-turn sessions work cleanly; external summary files (both `ccc-summary/v1` JSON and plain UTF-8 Markdown/text) are validated strictly and stamped with `origin: "external-file"`; and every JSON slice serializes as `[]` rather than `null`.
- **D2 — Strict opt-in CLI, standalone `ccc summarize`, & pre-read gating (`ccc/cmd/ccc/`, `ccc/internal/ccc/`):**
  - `ccc summarize` is wired with `--style`, `--format`, `--json`, `--output`, `--select`, `--strict-selection`, `--summary-max-bytes`, and `--data-dir`, refusing existing `--output` targets without overwrite.
  - `ccc continue` exposes `--summary`, `--summary-file`, `--summary-mode`, `--summary-regions`, `--summary-keep-recent`, and `--summary-max-bytes` with clear help text.
  - Malformed/conflicting flags, invalid thresholds, dependent flags without `--summary`/`--summary-file`, and unsupported pairs/providers are refused before opening any source (proven by zero-reader-call tests) with exit code `2`; archive reads and invalid `--summary-file` inputs are refused with exit code `1` and zero files written; unflagged / `--select`-only / `--compact`-only behavior is byte-identical to baseline (proven by regression tests and untouched `oraclelock`).
- **D3 — Verifiable provenance, composition & audit report:** Both `--json` (`conversion.summary`, `conversion.record_dispositions`, `conversion.losses`) and human output accurately report origin, style, mode, summarized/replaced/retained/closure/not-applicable regions, full digests (`source_records_sha256`, `summary_sha256`), and reconciled counts without leaking raw conversation bodies; emitted target summary records carry the explicit `[ccc:summary ...]` provenance envelope; and composition with `--select` (including `--strict-selection`) and `--compact` works deterministically.
- **D4 — Multi-target lowering & structural read-back across all five seam routes:** On committed evidence-rich fixtures (including multi-turn dialogue, tool calls/results, compaction boundary, and multi-byte UTF-8), `claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, and `codex → claude` lower generated summaries (`prepend` and `replace` modes) and validated `--summary-file` inputs, place the handoff after the last delivered compaction boundary on the leaf's own branch so a resumed harness reads it, preserve call↔result closure across the `replace`/`keep-recent` boundary, pass structural read-back verification against planned items (including the summary record), keep source files byte-identical, and produce identical summary digests across the four Claude targets.
- **D5 — Native load/resume verification on reference route:** Using a re-runnable native check arm (extending `scripts/codex-selected-native-check.py` with `--summary` / `--summary-mode` / `--summary-file` flags, with corresponding stdlib unit tests in `scripts/tests/`), Codex's real loader (`thread/resume` + `thread/read`) accepts sessions produced in both `prepend` and `replace` modes (and with a `ccc-summary/v1` artifact round-tripped from `ccc summarize`), confirming the `[ccc:summary ...]` marker and expected retained turns appear in Codex's own view while replaced turns are absent under `replace` and original source fixtures remain unchanged.
- **D6 — Full verification, hygiene & acceptance artifacts:**
  - `env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...` (in `ccc/`) passes with zero race findings.
  - `env -u GOROOT python scripts/gate.py` passes (`GATE: PASS`, with all required steps `parity`, `oraclelock`, `citations`, `selftest` green).
  - `git ls-files --eol` shows zero `i/crlf` tracked files; zero-comment discipline (`AGENTS.md` / `docs/runtime-invariants.md`) is followed across all touched code.
  - Obligation citation manifest `docs/evidence/0011-citations.tsv` and evidence record `docs/evidence/0011-context-summaries.md` pair every discrete decision in D1–D5 with gate-runnable Go tests and recorded command transcripts.

## Acceptance surface

- `docs/evidence/0011-citations.tsv` — one row per gate-runnable Go test discharging D1–D4 (and header disclosures for D5 native-check and D6 race/gate transcripts, per `docs/conventions.md`).
- `docs/evidence/0011-context-summaries.md` — real command outputs, standalone `ccc summarize` JSON/Markdown examples, `prepend` vs `replace` vs baseline measurements across the five seam routes, `--summary-file` round-trip proof, native loader verification output, and gate transcript.

## Stop and report

Stop if a target harness's native loader rejects the `[ccc:summary ...]` opening record (for example, strict schema, role ordering, or turn-structure constraints on any of the five seam routes) — report the exact measured harness error rather than weakening verification or inventing unverified workarounds. Stop on missing user-only authority, upstream parity violations, or a contractive-review breach; otherwise use reversible defaults, record them in `docs/decisions/OPEN-QUESTIONS.md`, and pair every `Done when` clause with direct evidence.
