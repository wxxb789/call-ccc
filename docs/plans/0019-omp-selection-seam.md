# Plan — 0019 — Fan the selection seam out to Oh My Pi (OMP)

Contract: [`docs/goals/archive/0019-omp-selection-seam.md`](../goals/archive/0019-omp-selection-seam.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
The fan-out this one follows: [`docs/plans/0018-pi-selection-seam.md`](0018-pi-selection-seam.md).
Reference-route implementation: [`docs/plans/0009d-codex-lowering.md`](0009d-codex-lowering.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
carries D1–D7 and the seam's carried-disposition set (D6); this increment proves D1–D5 and D6 on the OMP
route only, and re-opens no settled decision.

## Order and dependency

This is the second of the four route increments (`0018`–`0021`). It is dispatched after 0009d, 0009f and
0018 are accepted; the remaining two routes stay refused by name until their own increments. OMP shares a
format family with Pi; it does not share Pi's resume contract, and this increment may not treat the family
as permission to collapse either route into the other.

## What this increment must not touch

- The selection and closure rules (`selection.go`), the binding (`binding.go`) and the frozen 0009a oracle
  (`oracle_test.go`, `testdata/oracle/`, `scripts/oracle-lock.txt`). The seam is consumed, not widened.
- The unflagged Pi and OMP writers' bytes: the default path is proven unchanged by the keep-all
  before/after receipts.
- The Pi selected path's semantics. A helper shared with 0018 may move, but the Pi route's refusals,
  accounting and bytes must stay what its own evidence recorded (except that a route-independent report
  reader may be shared by the two native checks).
- `scripts/pi-native-check.py`'s unflagged arm, `scripts/codex-native-check.py` and
  `scripts/codex-selected-native-check.py`.
- The other two routes (0020–0021).

## The OMP route's own surface

- **The family walk, with OMP's shape.** `ConvertSelectedToOMPSession` runs the one family lowering the Pi
  route established (`convertSelectedToFamilySession`) with `ompFamilyConversion`: the read's whole record
  stream is walked, only the closure's records produce entries, omitted records register their place, and
  the source's own relations place each entry. The difference from Pi is OMP's own and is exactly the
  route's resume contract: the 256-byte title slot, a `model_change` binding carrying the target home's
  `<provider>/<model>` answer, and the target home's provider and model on every assistant record.
- **The target's own projection satisfies the format's pair requirement.** The provider every assistant
  record states is the target home's answer (`ompFacts` → `OMPTargetOptions` → `piFamilyShape`), never the
  source's session label. The model is the source message's where it recorded one and the target's
  configured id where it recorded none. The entries the writer synthesizes for carried calls take the same
  projection. Nothing imports a value onto a record the source did not write beyond that projection.
- **Selection refusals name the route.** The shared lowering takes the route's display name, so an
  `ErrUnrepresentableSelection` on this path says `OMP`, not `Pi`. The leaf and reachability refusals
  (`ErrUnrepresentableLeaf`) name the record, its ordinal and its place and are deliberately route-neutral,
  as they already were on Pi.
- **The verifier is the route's own.** `VerifyOMPSessionStructure` reads the installed file back through
  the inherited OMP reader and, only after the round-trip comparison verified the written items, derives
  the plan check (`structure.selection`) from the dispositions — the same rule the Pi and Codex read-backs
  apply, run on this route's reader.
- **The pair gate and both help surfaces.** `ompRoute` names the characterized Claude Code transcript and
  its `ConvertSelected`; `selectionPairNames` therefore accepts the pair from the route table, and the
  refusal of every other pair is spelled from that table. Both help surfaces name the three pairs and
  goals 0020–0021.
- **The native check is OMP's own.** `scripts/omp-native-check.py --selection SPEC` (with `--marker` /
  `--excluded-marker`) converts a copy of the committed Claude Code fixture with `--select SPEC` and
  asserts the report's selection block, disposition table and plan check; it asserts the markers against
  the harness's own `get_messages` answer, never against a walk re-derived from the file, and it asserts
  every assistant record's provider equals the file's session binding (the target's own answer) and is
  never the source's label. `scripts/native_check_common.py` carries the report reader both selected arms
  use, one implementation rather than two that can drift.

## Evidence

`docs/evidence/0019-citations.tsv` — one row per discrete decision a gate-runnable Go test discharges,
with the OMP native-load arm named in the header as deliberately not covered (the citations form holds Go
tests only) and recorded verbatim in `docs/evidence/0019-omp-selection-seam.md`. D4's default-path evidence
is the keep-all before/after receipts (`TestKeepAllConversionsMatchTheBeforeArmReceipts`, gate-runnable)
plus the throw-away probe's verbatim output for this increment's own tree.

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → PR → CI → machine review → merge`. A
round that grows the reviewed diff or trips the contractive breaker is an **abstraction-boundary failure
to report**, never a budget to raise.

## Where the implementation departed from this plan

Written at implementation time; the accepted plan leaves the plumbing open and these are the choices
taken, all inside the contract's clauses.

- **One lowering entry, two family conversions.** `ConvertSelectedToPiSession` and
  `ConvertSelectedToOMPSession` both call `convertSelectedToFamilySession`; `piFamilyConversion` gained a
  `RouteName` so the refusal sentences stay route-specific. The Pi path's own bytes and its refusal
  sentences are unchanged (`RouteName: "Pi"` reproduces the previous literal), which the Pi suites hold.
- **`ompTargetAsPi` names the option translation both OMP paths use.** The unflagged OMP conversion
  already translated `OMPTargetOptions` into `PiTargetOptions` inline; the selected entry needs the same
  translation, so it is one function rather than a second copy.
- **The report reader moved to `native_check_common.check_selection_report`.** The JSON document's
  selection block, disposition table and plan check are route-independent; Pi's `_check_selection` and
  OMP's delegate to it. The Pi script's own test suite drives its `_check_selection` unchanged, so the move
  is proven behaviour-preserving on that route.
- **The native provider assertion reads the binding, not a literal.** The check compares every assistant
  record's provider with the provider the file's own `model_change` record names (the target's answer),
  so a seeded home whose provider differs from the fixture's still verifies for the right reason. A second
  record asserts the source's label (`claude`) never appears as an assistant record's provider.
- **The selected-arm markers are asserted through a decoded-value walk.** Both scripts walk the decoded
  `get_messages` value for strings instead of searching a serialized copy, so a marker holding a quote or a
  line break cannot pass or fail for a JSON-escaping reason; OMP keeps its own `_json_strings` because the
  two scripts' loader answers have different shapes around it.
- **The truncated-prefix rule keys on whether a source entry was written.** The shared `parentFor` branch
  asked `priorEntry() == nil`, which a family preamble makes false; on OMP that made the branch dead and
  charged the cut relation as invented while Pi charged nothing. It now asks `lastEntryID == nil` and
  answers `priorEntry()` (nil on Pi, the binding entry on OMP), so both routes agree on the count and the
  OMP binding stays on the loader's walk. The review round found this; the flags' other paths never set
  `truncatedPrefix`, so no unflagged byte moved.
- **The native selected arm trusts the loader's answers, not its own fallbacks.** The provider claim reads
  the `model_change` record directly (`session_binding`'s message-pair fallback would read a stamped value
  back as the answer that produced it), both provider claims require at least one assistant record, and a
  `get_messages` answer that failed or holds no messages is its own failing check before the
  marker/exclusion claims run, with `get_state`'s count required to agree with that list. The excluded
  marker's source-presence claim searches decoded records, so an escaping difference cannot hide it. The
  `get_state` comparison in this arm takes the loader's identity and counts rather than this script's role
  walk, so the selected arm relies on no mirror.
