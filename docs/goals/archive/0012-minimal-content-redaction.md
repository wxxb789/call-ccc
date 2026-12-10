# 0012 — Minimize unnecessary sensitive details in transferable context

**Status:** Accepted: archived 2026-12-10 in its squash-merge PR onto `main` (implementation branch `wxxb789/call-ccc-0012`).  
**Prerequisite:** [0009d — Codex lowering and native acceptance](0009d-codex-lowering.md) and the four selection-seam route increments ([0018 Pi](0018-pi-selection-seam.md), [0019 OMP](0019-omp-selection-seam.md), [0020 OpenCode](0020-opencode-selection-seam.md), [0021 Codex source](0021-codex-source-selection-seam.md)) — all accepted on `main`. Independent of [0010](0010-selective-compaction.md) and [0011](0011-context-summaries.md).

## Intended advance

A caller can ask `ccc continue` to perform **minimal, deterministic, inspectable redaction** of sensitive details (secrets, PII, and caller-supplied patterns) in transferable conversation context, producing a fresh, natively resumable target session with a **zero-leak** machine-readable and human audit trail of every redacted span.

Redaction is **pure, offline, deterministic, and strictly opt-in** (zero external LLM calls, zero network, zero model credentials, zero cost). It preserves surrounding task context, valid UTF-8, valid JSON tool inputs/outputs, and call↔result closure — never turning redaction into indiscriminate censorship, never fabricating tool results, never mutating original source history, and never leaking redacted plaintext into reports, logs, warnings, or error messages. When redaction flags are absent, ordinary identity continuation, `--select`, `--compact`, and `--summary`/`--summary-file` remain byte-identical to their accepted baselines.

## Refinement decisions (settled for activation)

1. **Deterministic offline rules first; zero LLM / network dependencies:** Goal 0012 operates purely on the bound, closed conversation document (`binding.go` / `dialogueOf` / `closedSelection`) using Go standard-library RE2 (`regexp`) and deterministic structural JSON rewriting. No external model call, API key, network dependency, plugin framework, or policy DSL is introduced.
2. **Scoped to the five selection-seam routes:** Because redaction depends on established call↔result pairing, occurrence handles, `invocationUnit` coalescing (including Codex multi-file `apply_patch`), active-line facts, and `record_dispositions` from the 0009/0018–0021 seam, redaction flags on `ccc continue` are accepted **only** on the five characterized seam routes (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`) and only over a characterized source transcript read (`Fidelity.ReadFrom == "source"`). Every other pair and every archive projection is refused by name before reading or installing — never silently ignored.
3. **Zero-leak audit guarantee (hard invariant):** Neither `--json` stdout, human stdout, stderr warnings, nor error messages may **ever** contain any redacted plaintext substring, raw secret, raw PII value, matched literal, or unredacted surrounding snippet. Audit rows report only ordinal, position, span kind, `tool_use_id` (when applicable), category, rule id, byte length, replacement marker, and the full SHA-256 hex digest of the redacted span's raw UTF-8 bytes — never the plaintext bytes themselves.
4. **Pipeline order prevents redaction bypass:** On `ccc continue`, the transform pipeline runs in strict order:
   `read` → `select` (if `--select`) → **`redact` (if `--redact` / `--redact-pattern`)** → `compact` (if `--compact`) → `summarize` (if `--summary` or `--summary-file`) → target lowering.
   Running redaction **before** compaction and summarization guarantees that:
   - Compaction excerpts (`[ccc:compacted ...]`) and condensed JSON tool inputs can never preserve raw secrets/PII from a redacted span or leak pre-redaction text into compacted head/tail windows.
   - Generated summaries (`brief`, `evidence`, `decisions`) and their excerpts/hashes are derived strictly from the **post-redaction** stream, so summary bodies cannot smuggle redacted plaintext past redaction.
   - When `--summary-file PATH` is supplied alongside redaction, the validated external summary body is **also** passed through the exact same redaction pass (and audited under span kind `summary_body`) before the `[ccc:summary ...]` envelope is emitted, so an external summary file cannot bypass active redaction rules either.
   - When redaction matches zero spans on a standalone `--redact` run (with no `--select`, `--compact`, or `--summary`), the conversion takes the ordinary identity path (matching Goal 0010's zero-span fallback) so output stays byte-identical to an unflagged conversion while still emitting the empty `conversion.redaction` audit and `record_dispositions`.
5. **Minimal, context-preserving, structurally valid markers:** Every matched span is replaced in place with a deterministic minimal marker `[ccc:redacted category=<category> sha256=<8-hex>]` (never dropping surrounding prose, never turning a non-empty dialogue or tool result into empty/whitespace-only text, never splitting a UTF-8 rune, and never breaking JSON syntax when redacting inside JSON-encoded tool inputs or tool results).
6. **Fresh identity & strict source immutability:** Redaction acts solely on the transient `Conversation` / `closedSelection` document in memory. Source files, OpenCode/AgentsView databases, and existing target sessions are never modified.
7. **Material bounds (Core Design §6):** Redaction does not promise to bypass downstream provider safety/moderation filters, does not falsify tool outcomes or status words (`completed`/`error`/unrecorded), and does not silently strip or rewrite `Message.Thinking` (which belongs to [0013](../0013-persisted-reasoning-traces.md); persisted reasoning traces stay untouched by Goal 0012 and any unredacted reasoning carried by a target writer is explicitly disclosed in `conversion.redaction.detail` when present).

## Built-in Redaction Categories & Rules

All built-in categories are case-sensitive enum values accepted by `--redact`. Multiple categories may be supplied as a comma-separated list without duplicates or empty segments (e.g., `--redact secrets`, `--redact secrets,pii`, `--redact all`).

| Category | Scope & deterministic offline matchers (Go RE2) |
| --- | --- |
| `secrets` | High-signal credentials and key material: PEM private key blocks (`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----` … `-----END [A-Z0-9 ]*PRIVATE KEY-----`), GitHub tokens (`gh[pousr]_[A-Za-z0-9_]{36,}`, `github_pat_[A-Za-z0-9_]{22,}`), OpenAI/Anthropic/Stripe-style API keys (`sk-(?:proj-|ant-[A-Za-z0-9_-]+-)?[A-Za-z0-9_-]{20,}`, `sk_(?:live|test)_[A-Za-z0-9]{16,}`), AWS access key IDs (`(?:AKIA|ASIA)[0-9A-Z]{16}`), Slack tokens (`xox[baprs]-[A-Za-z0-9-]{10,}`), Google API keys (`AIza[0-9A-Za-z_-]{35}`), HTTP `Authorization` header credentials (`Bearer <token>=*` / `Basic <base64>` where only the credential value is redacted while keeping the `Authorization: Bearer ` prefix intact for task context), JWT compact tokens (`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), URL embedded userinfo passwords (`://[^/\s:@]+:<password>@` where only `<password>` is replaced), and explicit high-confidence secret assignments (`(?:api[_-]?key|secret[_-]?key|access[_-]?token|auth[_-]?token|private[_-]?key|client[_-]?secret|password|passwd|db_pass)\s*[:=]\s*["']?<value>["']?`, redacting only `<value>` when `<value>` is at least 8 non-placeholder characters and not already a `[ccc:redacted ...]` marker). |
| `pii` | Direct personal identifiers: email addresses (RFC-style local@domain with TLD), US Social Security Numbers (`\b\d{3}-\d{2}-\d{4}\b`), international/NANP phone numbers in explicit phone-number form (formatted with country/area separators so bare dates, ports, and commit SHAs are not false-matched), and payment card numbers matching 13–19 digits (with optional single spaces/hyphens) that **pass the Luhn checksum** (eliminating arbitrary numeric IDs/timestamps). |
| `all` | Shorthand expanding deterministically to `secrets,pii` (cannot be combined redundantly with `secrets` or `pii` in the same `--redact` list; duplicates are refused as `ErrBadRedaction`). |

### Custom patterns (`--redact-pattern REGEX`)

- Callers may supply one or more `--redact-pattern REGEX` flags (repeatable flag; maximum `16` patterns per invocation, each pattern `<= 512` bytes, compiled with Go `regexp.Compile` — RE2 linear-time guarantee, zero catastrophic backtracking).
- Empty pattern, invalid RE2 syntax, or a pattern that can match the empty string (`re.MatchString("") == true`, which would cause infinite/nonsensical zero-width insertions) is refused before opening any source with `ErrBadRedaction` (exit `2`).
- Custom matches are recorded under category `custom` with rule id `custom:<1-based-index>` (e.g., `custom:1`).
- Custom patterns are standalone-capable: a caller may supply `--redact-pattern` alone (without `--redact`), or combine `--redact <cats>` with `--redact-pattern <regex>`.
- **Zero-leak rule for custom patterns:** Error messages for invalid `--redact-pattern` syntax report only the pattern index and the RE2 error class/message without echoing raw literal values when redacting; audit reports record `rule_id: "custom:N"` and `pattern_sha256` (never echoing raw pattern text in `conversion.redaction`, because a caller's custom pattern may itself contain a literal secret!).

### Replacement marker, span precedence, and structural validity

- **Marker format:** `[ccc:redacted category=<category> sha256=<8-hex>]` where `<category>` is `secrets`, `pii`, or `custom`, and `<8-hex>` is the first 8 lowercase hex characters of `SHA-256(raw_matched_utf8_bytes)`.
- **Leftmost-longest deterministic overlap resolution:** When multiple rules match overlapping byte ranges in the same string, candidates are resolved deterministically: leftmost start wins; ties break by longest span; remaining ties break by fixed category priority (`secrets` > `pii` > `custom`) and then rule order. Already-emitted `[ccc:redacted ...]` markers are never double-redacted.
- **JSON-aware tool input & tool result handling:**
  - For `ToolCall.InputJSON`: if the raw string is valid JSON, redaction walks every JSON string leaf (preserving all object keys, structure, numbers, booleans, arrays, and valid JSON escaping), redacts decoded string values, and re-encodes valid JSON (preserving key order where possible via deterministic JSON token/value traversal, or canonical valid JSON) — guaranteeing that JSON-escaped secrets (e.g., `Bearer\u0020tok...`, `\"sk-...\"`, `\n` inside PEM keys) are caught **and** the resulting `InputJSON` is guaranteed valid JSON for Codex, Claude, Pi, OMP, and OpenCode wire schemas. If `InputJSON` is not valid JSON (raw text input such as raw Codex `apply_patch`), redaction runs on the text directly and produces valid UTF-8.
  - For Codex multi-file `apply_patch` invocation units: mirrors Goal 0010 (`invocationUnit(bound, index).Call != index`) so coalesced projection rows are not double-counted or diverged; the unit head carries the redacted input and any later projection rows of the same unit stay consistent without duplicate audit spans.
  - For `ToolResult`: obeys `PersistedOutputUnresolved` (never rewriting side-file placeholder text as though it were tool output) and linked-result closure (`facts.Linked`). Decodes via `resultText(*result)` (handling JSON-encoded content blocks/strings cleanly), redacts the decoded text, and writes back with `ContentDecoded = true`, `ContentSize = len(next)`, ensuring valid UTF-8 and valid wire serialization on all five targets.
- **Dialogue provenance (`dialogueOf`):** Obeys `dialogueOf` (`docs/runtime-invariants.md`) strictly — redacts established/unprojected dialogue text via `dialogueOf` and writes back through the same authority slot (`Dialogue` when projected/non-empty, else `Content`), never stripping `[Thinking]…[/Thinking]` by inference and never fabricating dialogue for `unresolved_dialogue` records.
- **Multi-byte UTF-8 safety:** All scanning and slicing operate on valid UTF-8 (sanitizing invalid raw bytes with `strings.ToValidUTF8` only on modified strings while hashing the matched bytes deterministically), never splitting a multi-byte rune.
- **Non-empty guarantee:** Because every match is replaced by a non-empty `[ccc:redacted ...]` marker, redaction never turns a non-empty dialogue or writable tool result into empty/whitespace-only text.

## CLI and Core API Surface

All redaction options are strictly opt-in and live on `ccc continue` and `ccc.ContinueOptions` (zero CLI types in `internal/ccc`, zero process-global state):

| CLI flag | `ContinueOptions` field | Semantics |
| --- | --- | --- |
| `--redact CATEGORIES` | `Redact *string` | Comma-separated built-in categories to redact: `secrets`, `pii`, or `all` (case-sensitive, no empty segments, no duplicates, no redundant combination with `all`). Presence with empty or unknown value → `ErrBadRedaction` (exit `2`). |
| `--redact-pattern REGEX` | `RedactPatterns []string` | Repeatable flag supplying custom RE2 regex patterns (up to 16 patterns, each `<= 512` bytes, non-empty, non-empty-matching). Presence with empty, invalid, empty-matching, or oversized pattern → `ErrBadRedaction` (exit `2`). |
| `--redact-regions SPEC` | `RedactRegions *string` | Optional ordinal specification (same grammar as `--select`: comma-separated `n`, `n-m`, `n-`, no overlaps/duplicates) limiting redaction to named ordinals. Omitted means all carried records are scanned. Requires `--redact` or `--redact-pattern`. |
| `--redact-preserve SPEC` | `RedactPreserve *string` | Optional ordinal specification (same grammar as `--select`) naming ordinals explicitly excluded from redaction (e.g., a known safe fixture ordinal). Explicit overlap with `--redact-regions` is refused (`ErrBadRedaction`, exit `2`). Requires `--redact` or `--redact-pattern`. |

### Request-gating rules (checked before opening any source or target home)

Sentinel errors (mirroring `selection_gate.go`, `compaction.go`, and `summary.go`):

- `ErrBadRedaction`: malformed flags, empty/unknown/duplicate/non-case-matching `--redact` category, empty/invalid/empty-matching/oversized/>16 `--redact-pattern`, dependent flag (`--redact-regions` or `--redact-preserve`) without `--redact` or `--redact-pattern`, malformed/inverted/overlapping `--redact-regions` or `--redact-preserve` spec, syntactic overlap between `--redact-regions` and `--redact-preserve`, or out-of-range ordinals against `OrdinalSpace` → CLI usage exit code `2`.
- `ErrRedactionUnsupported`: any `--redact*` flag on a `ccc continue` pair outside the five seam routes (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`) → CLI usage exit code `2`. **Pair support is checked BEFORE dependent-flag grammar and pattern compilation**, matching `CheckSelectionRequest`, `CheckCompactionRequest`, and `CheckSummaryRequest`.
- `ErrRedactionSourceUnsupported`: post-read refusal when the read is not a characterized source read (e.g., archive fallback `read_from == "archive"`) → CLI failure exit code `1`.
- `IsRedactionRefusal(err error) bool`: returns `true` for `ErrBadRedaction` and `ErrRedactionUnsupported` (exit `2`); deliberately excludes post-read refusals (`ErrRedactionSourceUnsupported`, `ErrStrictSelection`, `ErrUnrepresentableOrder`, `ErrUnrepresentableSelection`) which exit `1`.
- **Gate ordering in `Continue` and `runContinue`:** `CheckSelectionRequest` → `CheckRedactionRequest` → `CheckCompactionRequest` → `CheckSummaryRequest` → `CheckVerifyOptions` (before loading config, resolving target home, or calling `Reader.Read`).
- **Zero-impact default:** When `Redact == nil`, `len(RedactPatterns) == 0`, `RedactRegions == nil`, and `RedactPreserve == nil`, redaction does not run; unflagged, `--select`-only, `--compact`-only, and `--summary`-only conversions stay byte-identical to their accepted baselines (including the frozen 0009a Codex oracle).

## Composition with `--select`, `--compact`, and `--summary` / `--summary-file`

1. **`--select` (and `--strict-selection`) runs first:** Establishes the carried stream and call↔result closure. `--redact-regions` / `--redact-preserve` ordinals are validated against the read's `OrdinalSpace` and act only on carried records; ordinals named in `--redact-regions` that `--select` excluded are reported in `redaction.not_applicable_regions` (never revived).
2. **`--redact` / `--redact-pattern` runs second:** Rewrites matched spans in place on the carried stream (preserving record count, order, roles, timestamps, parent UUIDs, `ToolUseID`, `Name`, and call↔result closure) and rebinds the `closedSelection` cleanly (reusing `rebindSelection` semantics).
3. **`--compact` (Goal 0010) runs third:** Compacts the **post-redaction** stream, so compacted excerpts and condensed JSON inputs never see or retain pre-redaction secrets/PII, and `[ccc:redacted ...]` markers are preserved intact when within budget.
4. **`--summary` / `--summary-file` (Goal 0011) runs fourth:**
   - Generated summaries (`brief`, `evidence`, `decisions`) read exclusively from the **post-redaction** (and post-compaction, if also requested) stream, so summary excerpts and `source_records_sha256` never leak redacted plaintext.
   - External summaries (`--summary-file PATH`) have their validated body passed through the same redaction matcher before envelope rendering (recording any matches as `kind: "summary_body"` with `ordinal: -1`, `position: -1` in `conversion.redaction`), so `--summary-file` cannot bypass active redaction.
5. **Reconciled dispositions:** `conversion.record_dispositions[]` carries the existing columns plus `redaction` (`omitempty` when unflagged) with values `"redacted"`, `"preserved"`, `"unchanged"`, or `"omitted"`, reconciling alongside `compaction` and `summary` columns on every combined run.

## Provenance, Audit Reporting & Losses

1. **Structured JSON report (`conversion.redaction`, omitted when unflagged):**
   - `categories`: `[]string` (canonical sorted active built-in categories, e.g. `["pii","secrets"]`, plus `"custom"` when `--redact-pattern` was supplied; never `null`)
   - `custom_pattern_count`: `int` (number of `--redact-pattern` expressions active; `0` when none)
   - `custom_pattern_sha256`: `[]string` (ordered SHA-256 hex digests of each supplied custom pattern — never the raw pattern text; `[]` when empty, never `null`)
   - `eligible_regions`: `[]string` (ordinal regions scanned; `[]` when empty, never `null`)
   - `preserved_regions`: `SelectionClass` (ordinals excluded via `--redact-preserve`; `regions: []` when empty, never `null`)
   - `not_applicable_regions`: `*SelectionClass` (`omitempty`, present when `--redact-regions` named ordinals excluded by `--select`)
   - `category_counts`: `map[string]int` (per-category span counts, e.g. `{"secrets": 2, "pii": 1}`; empty object `{}` when zero matches)
   - `redacted_spans`: `[]RedactionSpan` (ordered list of redacted spans; `[]` when empty, never `null`), each recording:
     - `ordinal`: `int` (`-1` for `summary_body`)
     - `position`: `int` (`-1` for `summary_body`)
     - `kind`: `"dialogue"` | `"tool_call_input"` | `"tool_result"` | `"summary_body"`
     - `tool_use_id`: `string` (`omitempty`)
     - `category`: `"secrets"` | `"pii"` | `"custom"`
     - `rule_id`: `string` (e.g., `"secrets:github_token"`, `"secrets:bearer_token"`, `"pii:email"`, `"custom:1"`)
     - `original_bytes`: `int` (byte length of the redacted span)
     - `replacement_bytes`: `int` (byte length of the `[ccc:redacted ...]` marker)
     - `redacted_sha256`: `string` (full 64-hex SHA-256 of the redacted span's raw UTF-8 bytes)
     - `marker`: `string` (exact `[ccc:redacted category=... sha256=...]` marker written)
   - `affected_ordinals`: `[]string` (canonical ordinal runs of source records with `>= 1` redacted span; `[]` when empty, never `null`)
   - `totals`: `{ records_inspected, records_preserved, records_redacted, records_unchanged, spans_redacted, original_bytes, replacement_bytes }` (reconciled exactly against `redacted_spans[]` and `category_counts`)
   - `detail`: `string` (`omitempty`, e.g., zero-match note or disclosure that `Message.Thinking` traces are out of scope for Goal 0012 and remain untouched)
   - **Zero-leak invariant:** No field anywhere in `ContinueResult`, `ConversionReport`, `RedactionReport`, `Warnings`, or error text may contain any matched plaintext secret, PII value, raw custom pattern text, or raw message body.
   - **Bounded diagnostics:** Every slice/map is bounded by the session's own records; if a single record contains an extreme number of matches, spans remain deterministic and never log raw bodies; `custom_pattern_count` is capped at `16`.
2. **Conversion losses (`conversion.losses[]`):**
   - Uses existing disposition `narrowed`:
     - `redacted_dialogue` (count of dialogue bodies modified by redaction)
     - `redacted_tool_inputs` (count of tool-call input JSON objects/strings modified by redaction)
     - `redacted_tool_results` (count of tool-result payloads modified by redaction)
     - `redacted_summary_body` (count of external summary bodies modified by redaction, `0`/omitted when none)
   - When `spans_redacted == 0`, zero redaction losses are emitted and a warning/detail notes that no spans matched the active rules.
3. **Human CLI output (`ccc continue` without `--json`):**
   - Prints a concise `redaction:` block (in `ccc/cmd/ccc/report.go` beside `writeSelection`, `writeCompaction`, `writeSummary`) naming active categories, custom pattern count, eligible/preserved regions, affected ordinals, per-category span counts, and total redacted spans/bytes — **strictly zero redacted plaintext or raw pattern text**.
4. **Target structural read-back:**
   - Every supported route's structural read-back verifies the installed target artifact against the **post-redaction** planned items across `codex`, `claude`, `pi`, `omp`, and `opencode` without weakening unflagged, `--select`, `--compact`, or `--summary` verification.

## Edge Cases (Required Behavior)

| Case | Required outcome |
| --- | --- |
| **Empty session** (0 messages) | Valid no-op redaction (`redacted_spans: []`, `affected_ordinals: []`, `spans_redacted: 0`, `category_counts: {}`, zero redaction losses); no panic when `--redact-regions`/`--redact-preserve` are omitted. Supplying `--redact-regions` or `--redact-preserve` on an empty session is refused (`ErrBadRedaction`, exit `2`, empty ordinal space). |
| **Zero-match identity fallback** | When active rules match 0 spans and no `--select`/`--compact`/`--summary` transformed the stream, the conversion falls back to the ordinary identity lowering (output byte-identical modulo fresh session ID/timestamps), emits `redacted_spans: []`, `spans_redacted: 0`, zero redaction losses, `record_dispositions` with `keep`/`kept` + `unchanged`/`preserved`, and a zero-match detail/warning. |
| **Invalid / conflicting flags** | Refused before opening any source (proven by zero-reader-call test) with `ErrBadRedaction` and exit code `2`: empty/unknown/case-mismatched/duplicate `--redact` category (`Secrets`, `secrets,secrets`, `all,pii`, `secrets,`), dependent `--redact-regions` or `--redact-preserve` without `--redact` or `--redact-pattern`, malformed/overlapping ordinal spec, syntactic overlap between `--redact-regions` and `--redact-preserve`. |
| **Invalid / hostile `--redact-pattern`** | Empty string, invalid RE2 syntax (`[unclosed`), empty-matching regex (`.*`, `a*`, `^`, `foo|`), pattern `> 512` bytes, or `> 16` patterns → refused before opening any source with `ErrBadRedaction` (exit `2`); zero reader calls, zero files written. |
| **Unsupported route or archive fallback** | Unsupported `ccc continue` pair refused before read with `ErrRedactionUnsupported` (exit `2`), checked **before** dependent-flag grammar or pattern validation; archive read (`read_from == "archive"`) refused after read with `ErrRedactionSourceUnsupported` (exit `1`); zero target files written. |
| **Multi-byte UTF-8 surrounding sensitive spans** | Secrets/PII/custom patterns adjacent to CJK, emoji, or combining marks are replaced cleanly at exact UTF-8 byte offsets without splitting any rune; surrounding multi-byte context stays intact and output is valid UTF-8. |
| **JSON-escaped strings inside tool inputs & results** | Secrets/PII inside JSON tool inputs (including `\u0020`, `\"`, `\n`-escaped PEM blocks, nested objects/arrays) and JSON-encoded tool results are matched on decoded string values, replaced cleanly, and serialized back as valid JSON (passing `json.Valid` and all five target wire schemas). |
| **Codex multi-file `apply_patch` invocation units** | A Codex rollout `apply_patch` projected across multiple file call rows by the inherited reader is redacted once per invocation unit (`invocationUnit(bound, index).Call == index`) with no duplicate audit spans and intact call↔result pairing on `codex → claude`. |
| **False-positive resistance (minimality)** | Non-Luhn 16-digit numbers, git SHAs, timestamps, localhost/port strings, and short non-secret assignments are NOT redacted by built-in rules; surrounding command names, file paths, error codes, and `Authorization: Bearer ` headers remain legible. |
| **Composition with `--select`, `--compact`, `--summary`, `--summary-file`** | `--select` + `--redact`, `--redact` + `--compact`, `--redact` + `--summary`, `--redact` + `--summary-file`, and all four together run in `select → redact → compact → summarize` order; excluded ordinals are never revived (`not_applicable_regions`); zero redacted plaintext appears in compacted excerpts, generated summary bodies, redacted `--summary-file` bodies, or any target wire record. |
| **Zero-leak audit check (JSON & human)** | Automated negative-assertion tests confirm that **none** of the fixture secrets, PII values, or literal custom-pattern strings appear anywhere in `--json` stdout, human stdout, stderr warnings, or refusal error output. |
| **Multi-target consistency & source immutability** | The same source conversation and redaction options produce structurally verified, natively loadable target sessions across all five seam routes (`claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, `codex → claude`), with identical `redacted_spans` digests/counts across the four Claude targets, and source files remain byte-identical (or `session export`-identical). |
| **Unflagged baseline byte-identity** | Zero diff on unflagged, `--select`-only, `--compact`-only, and `--summary`-only conversions across all fixtures and frozen 0009a Codex oracle (`scripts/oracle-lock.py` untouched). |

## Non-Goals (Explicit Exclusions)

- **No editing, redaction, or synthesis of persisted reasoning traces (`Message.Thinking`)** — belongs to [0013](../0013-persisted-reasoning-traces.md), which remains untouched.
- **No GitHub Copilot CLI work** — [0015](../0015-github-copilot-cli-continuation.md) remains deferred and untouched.
- **No LLM / external model calls, network calls, or ML/NER classifiers** — redaction is pure, deterministic, offline Go standard-library RE2 + JSON structural rewriting.
- **No promise to bypass downstream provider safety/moderation controls** — Core Design §6.
- **No edits to carried `agentsview/` files** — upstream parity (`scripts/upstream-parity.py`) remains strictly unmodified.
- **No plugin framework, policy DSL, interactive prompt, or second persistent database/index** — Core Design §2, §5, §6, §7.
- **No expansion of the selection/redaction seam to uncharacterized source providers** (`pi`, `omp`, `opencode`, `dsh`, `vscode-copilot`, `visualstudio-copilot` sources stay refused by name until their own binding increments exist).

## Done when

- **D1 — Pure, deterministic redaction core (`ccc/internal/ccc/`):** Given the same bound/closed conversation and redaction options, built-in `secrets`, `pii`, `all`, and custom `--redact-pattern` rules deterministically replace matched spans with `[ccc:redacted category=... sha256=...]` markers while preserving surrounding context, valid UTF-8, valid JSON tool inputs/results, Codex multi-file `apply_patch` unit coalescing, `dialogueOf` provenance, and call↔result closure; repeated runs are bit-for-bit identical; Luhn validation and high-signal rules avoid false positives on SHAs/timestamps/ports; and edge cases (empty session, zero-match identity fallback, multi-byte UTF-8, JSON-escaped strings, overlapping matches) are covered by table/property tests.
- **D2 — Strict opt-in CLI & pre-read request gating (`ccc/cmd/ccc/`, `ccc/internal/ccc/`):** `--redact`, `--redact-pattern`, `--redact-regions`, and `--redact-preserve` are exposed on `ccc continue` with clear help text; unsupported pairs are refused first (`ErrRedactionUnsupported`, exit `2`), followed by malformed/conflicting flags and invalid/empty-matching/oversized/`>16` regex patterns (`ErrBadRedaction`, exit `2`), all before opening any source (proven by zero-reader-call tests); archive reads are refused after read (`ErrRedactionSourceUnsupported`, exit `1`) with zero target files written; and unflagged / `--select`-only / `--compact`-only / `--summary`-only conversions stay byte-identical to baseline (proven by regression tests and untouched `oraclelock`).
- **D3 — Zero-leak audit report & pipeline composition:** Both `--json` (`conversion.redaction`, `conversion.record_dispositions`, `conversion.losses`) and human output report categories, custom pattern counts/digests, eligible/preserved/not-applicable regions, affected ordinals, per-category counts, redacted spans (`ordinal`, `position`, `kind`, `tool_use_id`, `category`, `rule_id`, `original_bytes`, `replacement_bytes`, `redacted_sha256`, `marker`), and reconciled totals with non-null empty JSON arrays `[]` and **zero leakage of redacted plaintext or raw custom pattern strings** (proven by negative-assertion tests on JSON stdout, human stdout, stderr, and errors). Pipeline composition (`select → redact → compact → summarize`, including redacting `--summary-file` bodies) prevents redacted plaintext from surviving into compacted excerpts or summaries.
- **D4 — Multi-target lowering & structural read-back across all five seam routes:** On committed sanitized fixtures containing synthetic secret/PII/multi-byte/JSON-escaped/apply_patch test shapes (never real credentials, matching `docs/conventions.md` and `scripts/gate.py` secret-scan rules), `claude → codex`, `claude → pi`, `claude → omp`, `claude → opencode`, and `codex → claude` each lower redacted sessions, pass structural read-back verification against post-redaction planned items, contain zero original synthetic secret/PII strings in the emitted target bytes, keep source files byte-identical, and report identical redaction digests across the four Claude targets.
- **D5 — Native load/resume verification on reference route:** Using a re-runnable native check arm (extending `scripts/codex-selected-native-check.py` with `--redact` / `--redact-pattern` flags, with stdlib unit tests in `scripts/tests/`), Codex's real loader (`thread/resume` + `thread/read`) accepts a redacted session, confirming `[ccc:redacted ...]` markers and intact surrounding context appear in Codex's own view while redacted synthetic secrets/PII are absent from both the loader's view and the conversion report, and original source fixtures remain unchanged.
- **D6 — Full verification, hygiene & acceptance artifacts:**
  - `env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...` (in `ccc/`) passes with zero race findings.
  - `env -u GOROOT python scripts/gate.py` passes (`GATE: PASS`, with all required steps `parity`, `oraclelock`, `citations`, `selftest` green — note: committed synthetic test fixtures must respect the gate's `secrets` scanner by using deterministic fixture construction or sanitized shapes that do not trip false-positive leak blocks).
  - `git ls-files --eol` shows zero `i/crlf` tracked files; zero-comment discipline (`AGENTS.md` / `docs/runtime-invariants.md`) is followed across all touched code.
  - Obligation citation manifest `docs/evidence/0012-citations.tsv` and evidence record `docs/evidence/0012-minimal-content-redaction.md` pair every discrete decision in D1–D5 with gate-runnable Go tests and recorded command transcripts.

## Acceptance surface

- `docs/evidence/0012-citations.tsv` — one row per gate-runnable Go test discharging D1–D4 (and header disclosures for D5 native-check and D6 race/gate transcripts, per `docs/conventions.md`).
- `docs/evidence/0012-minimal-content-redaction.md` — real command outputs, zero-leak verification proof on JSON and human output, `select → redact → compact → summarize` composition evidence, five-route measurements, native loader verification output, and gate transcript.

## Stop and report

Stop if a target harness's native loader rejects redacted payloads (for example, strict schema constraints on rewritten JSON tool inputs or marker strings), or if synthetic redaction test fixtures conflict with the gate's `secrets` scanner without a clean in-memory/programmatic fixture construction path — report the exact measured error rather than weakening verification or disabling the leak scanner. Stop on missing user-only authority, upstream parity violations, or a contractive-review breach; otherwise use reversible defaults, record them in `docs/decisions/OPEN-QUESTIONS.md`, and pair every `Done when` clause with direct evidence.
