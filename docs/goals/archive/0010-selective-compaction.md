# 0010 — Compact selected conversation regions at different densities

**Status:** Accepted: archived 2026-12-09 in its squash-merge PR onto `main` (implementation branch `wxxb789/call-ccc-0010`).  
**Prerequisite:** [0009d — Codex lowering and native acceptance](0009d-codex-lowering.md) and the four selection-seam route increments ([0018 Pi](0018-pi-selection-seam.md), [0019 OMP](0019-omp-selection-seam.md), [0020 OpenCode](0020-opencode-selection-seam.md), [0021 Codex source](0021-codex-source-selection-seam.md)) — all accepted on `main`.

## Intended advance

A caller can ask `ccc continue` to **deterministically compact** selected regions of a recorded conversation at a chosen density while **protecting** named regions verbatim, producing a fresh, natively resumable target session with a machine-readable audit trail of every compacted span and every preserved region.

Compaction is **pure, offline, deterministic, and strictly opt-in** (zero LLM calls, zero network, zero model credentials, zero cost). When compaction flags are absent, ordinary identity continuation and `--select` continuation remain byte-identical to their accepted baselines.

## Refinement decisions (settled for activation)

1. **Deterministic structural compaction, no LLM:** Goal 0010 operates purely on the bound, closed conversation document (`binding.go` → `selection.go` → deterministic compaction transform → target lowering). No external model call, API key, or network dependency is introduced; LLM-authored narrative summaries remain [0011](../0011-context-summaries.md).
2. **Scoped to the five selection-seam routes:** Because compaction depends on established call↔result pairing, occurrence handles, and active-line facts from the 0009/0018–0021 seam, compaction is accepted **only** on the five characterized routes that carry that seam (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`) and only over a characterized source transcript read (`Fidelity.ReadFrom == "source"`). Every other pair and every archive projection is refused by name before reading or installing — never silently ignored.
3. **Fresh identity & strict source immutability:** Compaction acts solely on the transient `Conversation` / `closedSelection` document in memory. Source files, OpenCode/AgentsView databases, and existing target sessions are never modified.
4. **Clear provenance distinction:** Every compacted payload carries an explicit deterministic marker distinguishing compacted/excerpted evidence from verbatim original evidence (never masquerading as untouched original bytes or fabricated tool output), and every compacted span is audited in the conversion report (`conversion.compaction` and `conversion.losses[]`).

## CLI and Core API Surface

All compaction options are strictly opt-in and live on `ccc continue` and `ccc.ContinueOptions` (zero CLI types in `internal/ccc`, zero process-global state):

| CLI flag | `ContinueOptions` field | Semantics |
| --- | --- | --- |
| `--compact POLICY` | `Compact *string` | Enables deterministic selective compaction using `POLICY`: `light` or `dense`. Presence with an empty or unknown value is refused (`ErrBadCompaction`, CLI usage exit code `2`). |
| `--compact-regions SPEC` | `CompactRegions *string` | Optional ordinal specification (same grammar as `--select`: comma-separated `n`, `n-m`, `n-`, no overlaps/duplicates) naming which ordinals are eligible for compaction. Omitted means all non-protected carried ordinals are eligible. Requires `--compact`. |
| `--protect SPEC` | `Protect *string` | Optional ordinal specification (same grammar as `--select`) naming ordinals explicitly protected verbatim. Requires `--compact`. |
| `--protect-recent N` | `ProtectRecent *int` | Optional non-negative integer (`N >= 0`) protecting the last `N` carried records (by source order) verbatim. Default when `--compact` is set and `--protect-recent` is omitted: `2` (the trailing exchange). Explicit `0` disables tail protection. Requires `--compact`. |
| `--compact-max-bytes N` | `CompactMaxBytes *int` | Optional positive byte threshold (`N >= 64`) for deterministic truncation of large tool-result outputs and dialogue bodies under `light` / `dense` (overrides policy default). Requires `--compact`. |

### Request-gating rules (checked before opening any source or target home)

- **Zero-impact default:** When none of `--compact`, `--compact-regions`, `--protect`, `--protect-recent`, `--compact-max-bytes` are supplied (all pointer fields `nil`), the compaction pipeline does not run; unflagged conversions and `--select`-only conversions stay byte-identical to pre-0010 behavior (including the frozen 0009a Codex oracle).
- **Dependent flags require `--compact`:** Supplying any of `--compact-regions`, `--protect`, `--protect-recent`, or `--compact-max-bytes` without `--compact` is refused before any read (`ErrBadCompaction`, exit code `2`).
- **Pair gate:** Supplying any compaction flag on a source/target pair without a selection lowering (e.g., `dsh`, `vscode-copilot`, `visualstudio-copilot`, `pi → claude`, `omp → claude`, `opencode → codex`) is refused by name (`ErrCompactionUnsupported`, exit code `2`) before reading the source or resolving target home — mirroring `CheckSelectionRequest` (`selection_gate.go`).
- **Grammar & value validation (before read):**
  - Unknown or empty `--compact` value (anything other than `light` or `dense`, case-sensitive) → `ErrBadCompaction` (exit `2`).
  - Malformed, inverted, empty, or overlapping `--compact-regions` or `--protect` spec → `ErrBadCompaction` (exit `2`).
  - Negative `--protect-recent` (`< 0`) or non-integer → `ErrBadCompaction` (exit `2`).
  - `--compact-max-bytes < 64` or non-integer → `ErrBadCompaction` (exit `2`).
  - Explicit conflict: an ordinal named in **both** `--compact-regions` and `--protect` (region overlap checked syntactically before read) → `ErrBadCompaction` (exit `2`) naming the conflicting regions. Do not silently resolve explicit user contradictions.
- **Post-read validation (before conversion/install):**
  - Non-characterized read (e.g., archive fallback `read_from == "archive"`) → `ErrCompactionSourceUnsupported` (exit `1`).
  - Out-of-range ordinals in `--compact-regions` or `--protect` against the read's `OrdinalSpace` → `ErrBadCompaction` (exit `2`), naming the space's actual ordinal runs.
  - Composition with `--select`: `--select` runs first (with closure and `--strict-selection`), establishing the carried stream; `--compact-regions` / `--protect` ordinals are validated against the read's `OrdinalSpace` and act only on carried records. An ordinal named in `--compact-regions` that `--select` excluded is reported as non-applicable in the compaction audit (never revived).

## Protected Regions (Verbatim Preservation)

A record is **protected** (preserved byte-for-byte in its dialogue, tool calls, and linked tool results, subject only to existing target format limits) if **any** of the following hold:

1. **Explicitly protected (`explicit_protect`):** its ordinal is named by `--protect SPEC`.
2. **Recent-tail protected (`recent_tail`):** it is among the last `N` carried records (`--protect-recent`, default `2`, `0` disables).
3. **Compaction-boundary protected (`compact_boundary`):** `Message.IsCompactBoundary == true` (existing source compaction summaries/boundaries are never re-compacted or rewritten).
4. **System-context protected (`system_record`):** `Message.IsSystem == true` (system-flagged records follow their existing target-route rules untouched; never mutated by compaction).
5. **Structural tool-pair integrity (invariant, not an override):**
   - Tool call **identity and pairing** (`ToolUseID`, `Name`, call↔result linkage from `closedSelection.units`) are **always protected structurally**: compaction **never** drops one half of a closed call↔result pair, never invents a tool result, never changes a result's status (`completed`/`error`/unrecorded), and never breaks `verifyItemsBelongToSelection` / `ErrUnrepresentableOrder` / `--strict-selection` invariants.
   - If a call record is protected, its linked tool-result record's pairing identity remains intact; its result body is protected verbatim if the result record itself is protected (or if `--protect` covers it), and may only be compacted according to policy when the result record is in a compactable region.

## Density Policies (Deterministic Rules)

Compaction transforms only **eligible, non-protected** carried records (records whose ordinal is in `--compact-regions`, or all non-protected carried records when `--compact-regions` is omitted), preserving record order, roles, timestamps, source parent relations, and tool-call↔result closure.

Every compacted text value uses an explicit, deterministic provenance marker — `[ccc:compacted policy=<policy> orig_bytes=<B> sha256=<8-hex>]` — so callers, verifiers, and resumed agents can unambiguously distinguish compacted text from verbatim source text:

### Policy `light` (noise reduction; preserves conversational flow and call arguments)

- **Whitespace & repetition normalization** on eligible dialogue text and eligible tool-result text:
  - Collapse consecutive blank lines (`>= 3` `\n` → `\n\n`), trim trailing horizontal whitespace per line.
  - Deduplicate consecutive identical non-empty lines (`>= 4` identical lines → first line + `[ccc:repeated count=<K>]`).
- **Large tool-result bounding:** if an eligible linked tool result's decoded output exceeds the byte limit (default `1024` bytes, or `--compact-max-bytes`), retain a deterministic UTF-8-safe head+tail excerpt (`70%` head / `30%` tail budget, snapping to valid UTF-8 rune boundaries) joined by `\n[ccc:compacted policy=light orig_bytes=<B> sha256=<8-hex>]\n`.
- **Dialogue & tool-call inputs:** eligible dialogue text is normalized (not truncated unless exceeding `--compact-max-bytes` when explicitly set, default unlimited under `light`); tool-call `Name` and `InputJSON` are preserved verbatim.
- **Unprojected / unresolved dialogue:** obeys `dialogueOf` (`docs/runtime-invariants.md`) strictly — never strips `[Thinking]…[/Thinking]` by inference, never writes `unresolved_dialogue`.

### Policy `dense` (high-density structural compression; preserves decisions, call graph, and provenance)

- Applies `light` normalization first, then:
- **Tool-result condensation:** every eligible linked tool result whose decoded text exceeds the byte limit (default `256` bytes, or `--compact-max-bytes`) is condensed to a deterministic UTF-8-safe leading excerpt (within budget) followed by `\n[ccc:compacted policy=dense orig_bytes=<B> sha256=<8-hex>]`. Shorter tool results stay intact (counted as unchanged, not compacted).
- **Dialogue condensation:** every eligible user or assistant dialogue text exceeding the byte limit (default `256` bytes, or `--compact-max-bytes`) is condensed to a deterministic UTF-8-safe leading excerpt (within budget, snapping to rune boundaries) followed by `\n[ccc:compacted policy=dense orig_bytes=<B> sha256=<8-hex>]`.
- **Tool-call input condensation:** if an eligible tool call's `InputJSON` exceeds `256` bytes (or `--compact-max-bytes`), replace with a valid JSON object preserving deterministic provenance without forging tool semantics: `{"_ccc_compacted":true,"policy":"dense","tool":"<name>","orig_bytes":<B>,"sha256":"<8-hex>","keys":[...sorted top-level JSON keys if object...]}` (guaranteed valid JSON for Codex/Claude/Pi/OMP/OpenCode wire schemas). Calls within budget keep their exact `InputJSON`.
- **Non-empty guarantee:** compaction never reduces a non-empty dialogue or writable tool result to empty/whitespace-only text (which would trigger target writer omission or refusal); the provenance marker alone guarantees valid non-empty UTF-8 text.

### Determinism invariant

Given identical source bytes, `ContinueOptions` (same policy, regions, thresholds), and fixed `SessionID`/`Now`, the compaction transform produces **bit-for-bit identical** transformed content, hashes, target payloads, and compaction audit reports across runs and across OSes (Linux/macOS/Windows).

## Provenance, Audit Reporting & Losses

1. **Structured JSON report (`conversion.compaction`, omitted when unflagged):**
   - `policy`: `"light"` | `"dense"`
   - `max_bytes`: effective byte limit applied
   - `protect_recent`: effective `N`
   - `eligible_regions`: ordinal regions eligible for compaction (same grammar as `SelectionClass.Regions`)
   - `protected_regions`: ordinal regions preserved verbatim, with per-reason breakdown (`explicit_protect`, `recent_tail`, `compact_boundary`, `system_record`)
   - `compacted_spans[]`: ordered list of actually modified spans, each recording:
     - `ordinal`, `position`, `kind` (`dialogue` | `tool_call_input` | `tool_result`), `tool_use_id` (when applicable)
     - `original_bytes`, `compacted_bytes`, `original_sha256` (full hex digest of pre-compaction UTF-8 bytes)
     - `action` (`normalized` | `excerpted` | `condensed_json`)
   - `totals`: `records_inspected`, `records_protected`, `records_compacted`, `records_unchanged`, `original_bytes`, `compacted_bytes`, `bytes_saved` (reconciled exactly against `compacted_spans[]`; never reports uncompacted records as compacted).
   - Never logs raw conversation bodies, tool arguments, or secrets in the report (matching Core Design §7).
2. **Per-record dispositions (`conversion.record_dispositions[]`):**
   - Every compacted run emits `record_dispositions` covering all source records (reusing the 0009d table), with each row stating its compaction disposition (`protected`, `compacted`, `unchanged`, or `omitted`) so a caller can reconcile every source ordinal in one pass.
3. **Conversion losses (`conversion.losses[]`):**
   - Adds explicit loss categories using existing disposition `narrowed`:
     - `compacted_dialogue` (count of dialogue bodies modified by compaction)
     - `compacted_tool_results` (count of tool-result payloads modified by compaction)
     - `compacted_tool_inputs` (count of tool-call input JSON objects condensed by compaction)
   - Zero-count categories are handled consistently with existing route loss tables; when `compacted_spans` is empty (e.g., all records protected or below threshold), zero compaction losses are reported and a warning/detail notes that no spans required compaction.
4. **Human CLI output (`ccc continue` without `--json`):**
   - Prints a concise `compaction:` summary block naming policy, protected regions, compacted span count, and byte totals (`original -> compacted`, bytes saved), matching the formatting conventions of `writeSelection` in `ccc/cmd/ccc/main.go`.
5. **Target structural read-back:**
   - Every supported route's structural read-back verifies the installed target artifact against the **post-compaction** planned items (preserving full structural verification for `codex`, `claude`, `pi`, `omp`, and `opencode`) without weakening unflagged or `--select`-only verification.

## Edge Cases (Required Behavior)

| Case | Required outcome |
| --- | --- |
| **Empty session** (0 messages) | Valid no-op compaction (`compacted_spans: []`, `bytes_saved: 0`), handled identically to existing route empty-session rules; no panic or out-of-range error when `--compact-regions` / `--protect` are omitted. Supplying `--compact-regions` or `--protect` on an empty session is refused (`ErrBadCompaction`, exit `2`, empty ordinal space). |
| **All-protected session** (e.g. `len <= protect-recent`, or `--protect` covers all carried ordinals) | Succeeds cleanly with `records_compacted: 0`, `compacted_spans: []`, `bytes_saved: 0`, output byte-identical (modulo fresh session ID/timestamps) to uncompacted conversion; reports all records under `protected_regions`. |
| **Records below byte threshold** | Eligible non-protected records that need neither normalization nor truncation remain untouched, counted in `records_unchanged` (not `records_compacted`), with no marker injected. |
| **Invalid/malformed flags or thresholds** | Refused before source read with `ErrBadCompaction` and exit code `2` (unknown policy, `--protect-recent -1`, `--compact-max-bytes 10`, overlapping `--compact-regions`/`--protect`, dependent flag without `--compact`). |
| **Unsupported route or archive fallback** | Unsupported pair refused before read (`ErrCompactionUnsupported`, exit `2`); archive read refused after read (`ErrCompactionSourceUnsupported`, exit `1`); zero files written. |
| **Multi-byte UTF-8 truncation boundary** | Truncation never splits a UTF-8 rune (verified on CJK/emoji/multi-byte fixtures); output is always valid UTF-8. |
| **Tool-call↔result split across protected/compacted boundary** | Pairing, `ToolUseID`, `Name`, and call↔result closure survive intact on all five routes; `--strict-selection` + `--compact` still refuses split selections before compaction runs. |
| **Existing source compaction boundary (`IsCompactBoundary`)** | Protected automatically (`compact_boundary`); never double-compacted; pre-boundary history rules per target route remain unchanged. |
| **Multi-target consistency** | The same source conversation and compaction spec (`light` vs `dense`, with protected regions) produces valid, structurally verified, natively loadable sessions across the supported targets (`codex`, `pi`, `omp`, `opencode` for Claude source; `claude` for Codex source), with identical compaction audit counts for the same source document. |
| **Unflagged baseline preservation** | Zero diff on unflagged conversions across all fixtures and frozen 0009a Codex oracle (`scripts/oracle-lock.py` untouched). |

## Non-Goals (Explicit Exclusions)

- **No LLM / model-backed summarization** — belongs to [0011](../0011-context-summaries.md).
- **No sensitive-data / secret / PII redaction** — belongs to [0012](../0012-minimal-content-redaction.md).
- **No editing or synthesis of persisted reasoning traces (`Message.Thinking`)** — belongs to [0013](../0013-persisted-reasoning-traces.md); reasoning traces keep their existing route handling.
- **No GitHub Copilot CLI work** — [0015](../0015-github-copilot-cli-continuation.md) remains deferred and untouched.
- **No edits to carried `agentsview/` files** — upstream parity (`scripts/upstream-parity.py`) remains strictly unmodified.
- **No plugin framework, policy DSL, or new persistent database/index** — Core Design §2, §6, §7.
- **No expansion of selection/compaction seam to uncharacterized source providers** (`pi`, `omp`, `opencode`, `dsh`, `vscode-copilot`, `visualstudio-copilot` sources stay refused by name until their own binding increments exist).

## Done when

- **D1 — Pure, deterministic compaction core (`ccc/internal/ccc/`):** Given the same bound/closed conversation and compaction options, `light` and `dense` produce distinct, deterministic, valid UTF-8 compacted documents; repeated runs are bit-for-bit identical; protected regions (`--protect`, `--protect-recent`, `IsCompactBoundary`, `IsSystem`) remain verbatim intact; and call↔result closure invariants hold by construction (including property/table tests across edge cases: empty session, all-protected, below-threshold, multi-byte UTF-8, boundary splits).
- **D2 — Strict opt-in CLI & request gating (`ccc/cmd/ccc/`, `ccc/internal/ccc/`):** `--compact`, `--compact-regions`, `--protect`, `--protect-recent`, and `--compact-max-bytes` are exposed on `ccc continue` with clear help text; malformed flags, invalid thresholds, `--compact-regions`/`--protect` conflicts, dependent flags without `--compact`, and unsupported pairs are refused before opening any source (proven by zero-reader-call tests) with exit code `2`; archive reads are refused with exit code `1`; and unflagged / `--select`-only behavior is byte-identical to baseline (proven by before/after regression and untouched `oraclelock`).
- **D3 — Verifiable provenance & audit report:** Both `--json` (`conversion.compaction`, `conversion.record_dispositions`, `conversion.losses`) and human output accurately report policy, protected regions with reasons, every compacted span (`original_bytes`, `compacted_bytes`, `original_sha256`, `action`), and exact byte/record totals without leaking raw message bodies; compacted payloads carry the explicit `[ccc:compacted ...]` marker (or `_ccc_compacted` JSON object for condensed tool inputs).
- **D4 — Multi-target lowering & structural read-back across all five seam routes:** On evidence-rich committed fixtures (including multi-turn dialogue + large tool outputs + multi-byte UTF-8), `claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, and `codex → claude` each lower `light` and `dense` policies with protected regions intact, pass structural read-back verification against post-compaction items, keep source files byte-identical (or `session export`-identical), and produce meaningfully different target sizes under `light` vs `dense` vs uncompacted baseline.
- **D5 — Native load/resume verification on reference route:** Using a re-runnable native check arm (extending or complementing `scripts/codex-selected-native-check.py` / `scripts/codex-native-check.py`), Codex's real loader (`thread/resume` + `thread/read`) accepts compacted sessions under both `light` and `dense` policies, confirming protected markers appear verbatim and compacted spans carry the explicit provenance marker, while original source fixtures remain unchanged.
- **D6 — Full verification & acceptance artifacts:**
  - `go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...` (in `ccc/`) passes with zero race findings.
  - `python scripts/gate.py` passes (`GATE: PASS`, with all required steps `parity`, `oraclelock`, `citations`, `selftest` green).
  - Obligation citation manifest `docs/evidence/0010-citations.tsv` and evidence record `docs/evidence/0010-selective-compaction.md` pair every discrete decision in D1–D5 with gate-runnable Go tests and recorded command transcripts.

## Acceptance surface

- `docs/evidence/0010-citations.tsv` — one row per gate-runnable Go test discharging D1–D4 (and D5/D6 header disclosures for native-check and race runs, per `docs/conventions.md`).
- `docs/evidence/0010-selective-compaction.md` — real command outputs, `light` vs `dense` vs baseline byte/item measurements on committed fixtures, native loader verification output, and gate transcript.

## Stop and report

Stop if a target harness's native loader rejects compacted payloads (for example, strict JSON-schema validation on condensed tool inputs or length/marker constraints) — report the exact measured harness error rather than weakening verification or inventing unverified workarounds. Stop on missing user-only authority, upstream parity violations, or a contractive-review breach; otherwise use reversible defaults, record them in `docs/decisions/OPEN-QUESTIONS.md`, and pair every `Done when` clause with direct evidence.
