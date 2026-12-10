#!/usr/bin/env python3
"""The CI matrix and the platform claim in ``docs/harness.md`` are one statement.

The workflow is the acceptance surface for what CI verifies: every workflow file GitHub reads from
``.github/workflows/`` and ``docs/harness.md``'s two live copies of the claim — the §Platform boundary
paragraph that says where each answer is verified, and §CI — describe one state of the world: the whole
gate runs on the runners the matrix names, and macOS has no leg (the owner decision of 2026-11-18), so a
macOS-shaped rule is answered only by the suite's own executed host simulations. This case reads the
shipped files and fails when either side moves alone: a matrix that grows or drops a leg (its ``os:``
list, an ``include:`` or ``exclude:`` entry), a job on a literal runner, a section naming a runner the
matrix does not hold, a trigger or step that narrows what §CI claims, or a section that drops the gap.

The reader fails closed, and its input is the document itself: ``yaml.compose_all()`` (PyYAML, the suite's
one test-only dependency) turns the file into the node tree GitHub's YAML reader sees, and the walk
reads that tree — the trigger block, the one matrix (its ``os:`` list with every
``include:``/``exclude:`` entry), each job's ``runs-on: ${{ matrix.os }}``, each job's steps, and every
step's own ``run:`` value — refusing, as a failing case naming the line the node starts on, every shape
it does not read exactly. Reading nodes rather than lines is what makes the pin's accepted surface
YAML's own: a quoted key, a flow or block collection, key order, an inline comment and an anchor with
its aliases are spellings of one node, not shapes this pin spells out; ``on:`` is read by the key's own
text, because PyYAML's YAML 1.1 resolver tags that bare key as a boolean. What the nodes then say is
read as GitHub's own documented semantics:

- **the matrix's legs are ``(os − exclude) ∪ include``, key order irrelevant.** ``exclude:`` entries
  remove the base ``os:`` labels they name, and every ``include:`` entry is processed *after* them (the
  workflow-syntax reference, ``strategy.matrix.exclude``: "All ``include`` combinations are processed
  after ``exclude``. This allows you to use ``include`` to add back combinations that were previously
  excluded."), so a label both excluded and included is a leg GitHub runs. A label named twice on the
  adding side — twice in ``os:``, or by an ``include:`` entry that is already a leg — is refused: the
  combination count GitHub schedules then no longer matches the set of runners this pin reads, and
  GitHub's merge rule for a repeated label has one spelling that adds no job and one that adds another.
- **``runs-on:``** is exactly the matrix reference, read as one scalar: a literal label, a list, an
  empty value or a block scalar is refused, because a job whose runner is spelled anywhere else
  bypasses the matrix the claim is read from.
- **each step's ``run:``** is its whole scalar, so the gate command is compared character for
  character.
- **the trigger block**: ``pull_request:`` bare, and ``push:`` whose ``branches:`` list holds the
  literal pattern ``main``. GitHub's branch patterns are ordered and globbed — "the order that you
  define patterns matters", and a ``!`` pattern after a positive match removes it — so a
  ``!``-prefixed pattern and a pattern with a glob character are refused rather than approximated;
  with only literal patterns, ``main``'s presence is exactly GitHub's answer.
- **a label is the scalar GitHub receives**: ``'ubuntu-latest'`` and ``ubuntu-latest`` are one label,
  and a scalar outside a label's spelling (a comma, a space, a quote) is refused rather than read as
  two. §CI's runner names are read as GitHub spells them — the ``ubuntu``/``windows``/``macos``
  families with a version, ``latest`` or ``slim``, and ``self-hosted`` — and a custom label string is
  not a spelling this pin reads (stated here, not hidden).
- **a value the pin interprets is one standard-tagged scalar**: a collection, a block scalar (``|``,
  ``>``) or a null where a scalar stands is refused by its line, and every node's tag must be one
  YAML's own resolver assigns — ``str``/``bool``/``int``/``float``/``timestamp``/``null`` for scalars,
  ``map``/``seq`` for collections — so a ``!``-tag, ``!!binary``, ``!!python/name:`` or a ``%TAG``
  remap is refused rather than read as its text. A null under a key that must hold a mapping or a list
  (``on:``, ``jobs:``, ``push:``, ``steps:`` …) is the empty mapping YAML spells, and each reader
  refuses it with the sentence for the thing it is missing.
- **the document is the parser's**: the whole file is one YAML document — a file the parser refuses
  fails by the line the parser stopped at, and a stream holding a second document is refused. No line
  between nodes is skipped, because every line the pin reads belongs to a node the parser placed.

Everything else it can meet is refused by name — a key repeated in one mapping, a key this pin does not
read at its position, a block-scalar key, a tag outside YAML's standard set, a merge key (``<<``), a
second job or ``matrix:``, a job-level or step-level ``if:``/``continue-on-error:``, a
``pull_request:`` filter, a ``push:`` key other than ``branches:``, a trigger it does not read, a
``!``-prefixed or glob branch pattern, a label outside the label spelling, and a file no YAML parser
can read. Reading past such a shape would pass this pin without holding the claim it exists for.

Two limits are the pin's own, stated rather than hidden. It reads the Markdown documents as raw text,
so it cannot see Markdown rendering: wrapping the claim paragraphs in an HTML comment satisfies every
case while the rendered document loses them. And nothing pins this module's own existence: the
``selftest`` step discovers ``test_*.py``, so deleting this file leaves the gate green (the increment's
record says why). It reads files only — no host probe, no tool, no platform answer.
"""

from __future__ import annotations

import re
import unittest
from dataclasses import dataclass
from pathlib import Path
from typing import NoReturn

try:
    import yaml
except ModuleNotFoundError as exc:
    raise RuntimeError(
        "scripts/tests/test_ci_matrix_claim.py reads .github/workflows/*.yml with PyYAML, the suite's "
        'one test-only dependency; install it with `python -m pip install "pyyaml>=6"`'
    ) from exc

ROOT = Path(__file__).resolve().parents[2]

#: The workflows directory: every file GitHub reads from it is read here too, so a job cannot run in a
#: file this pin never opened.
WORKFLOW_DIR = ROOT / ".github" / "workflows"

#: The gate workflow: the file §CI names, whose matrix is the claim's own.
WORKFLOW = WORKFLOW_DIR / "gate.yml"

HARNESS = ROOT / "docs" / "harness.md"

#: The job's own command: the same file the local gate runs (``docs/harness.md``, its first line). The
#: workflow spells the interpreter ``python``, the name every runner it runs on has. A step must run it
#: as that step's whole ``run:`` value: a line that merely contains the text is not a step that runs it.
GATE_COMMAND = "python scripts/gate.py"

#: The matrix's legs: every leg runs the whole gate. A change here is a change to the platform claim,
#: and both live copies of the claim (the platform rules and §CI) must move with it: this pin reads all
#: of them.
RUNNERS = ("ubuntu-latest", "windows-latest")

#: The value a job's ``runs-on:`` may hold: the matrix reference. Every other value — a literal label, an
#: empty value, a block sequence — is refused: it would make a job's runner a fact outside the matrix the
#: claim is read from.
MATRIX_REFERENCE = "${{ matrix.os }}"

#: The label the matrix no longer holds. The platform rules' paragraph may still name it — in a sentence
#: recording what the leg's failures forced — and this pin reads that mention as the history it is while
#: refusing every other runner outside the matrix.
RETIRED_RUNNER = "macos-latest"

#: The claim the two sections must hold while the matrix has no macOS leg: the sentence a reader needs
#: in order not to read a green run as macOS coverage. The sections state it in bold, so the phrase is
#: not their line.
NO_MACOS_RUNNER = "macOS is not verified on a runner"

#: A runner label, as GitHub's own docs spell one: a hosted family (``ubuntu``/``windows``/``macos``)
#: with a version, ``latest`` or ``slim``, or the ``self-hosted`` label class. A document sentence
#: naming a runner the matrix does not hold must be caught — ``macos-14`` as much as ``macos-latest`` —
#: so the check reads every family a matrix could name; a label spelled outside these (a custom label
#: string) is not a spelling this pin reads, and that boundary is stated in its docstring.
_RUNNER_LABEL = re.compile(r"\b(?:ubuntu|windows|macos)-(?:latest|slim|[0-9][0-9.]*)\b|\bself-hosted\b")

#: The markers a §Platform sentence naming a runner the matrix does not hold must carry: the mention is
#: then the history it is (a leg's own red at a past head, the repair it forced), not a present-tense
#: claim about CI. Presence alone is not enough — ``macos-latest is green again`` must fail.
_HISTORY_MARKER = re.compile(r"while the leg ran|as recorded history|head `[0-9a-f]{7,}`")

#: A runner label's own spelling: alphanumerics with ``.`` and ``-``. A token holding a comma, a space,
#: a quote or any other character is refused — a quoted scalar GitHub would take for one unrecognized
#: label must not be read as two, and ``windows-'latest'`` is a plain scalar's spelling, whose quotes are
#: literal characters of the label GitHub receives.
_LABEL_TOKEN = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]*")

#: The characters GitHub's branch-pattern globs use — ``*``, ``**``, ``?``, ``+``, ``[…]`` character
#: ranges, and ``\`` escapes (the workflow-syntax reference's filter-pattern cheat sheet). A pattern
#: holding one is refused: the pin's proof that a push to ``main`` runs the gate is the literal pattern
#: ``main``, and a glob would need GitHub's own matcher. A ``!``-prefixed pattern is refused beside
#: this, against GitHub's ordered rule ("The order that you define patterns matters").
_BRANCH_GLOB = re.compile(r"[*?\[\]+\\]")

#: The prefix YAML's own resolver gives every standard tag. A node is checked against the exact sets
#: below, never this prefix: ``!!binary``, ``!!python/name:`` and a ``%TAG`` remap all share the prefix
#: while typing a value as something this pin does not read.
_YAML_TAG = "tag:yaml.org,2002:"

#: The standard tags the pin reads at each position: one scalar tag among these six, and exactly the
#: mapping or sequence tag where a collection stands. A custom, explicit or remapped tag is refused.
_SCALAR_TAGS = frozenset(_YAML_TAG + name for name in ("str", "bool", "int", "float", "timestamp", "null"))
_NULL_TAG = _YAML_TAG + "null"
_MERGE_TAG = _YAML_TAG + "merge"
_MAP_TAGS = frozenset({_YAML_TAG + "map"})
_SEQ_TAGS = frozenset({_YAML_TAG + "seq"})

#: The scalar styles a block scalar is written in: a value the pin refuses wherever it interprets one,
#: because the text under such a key is folded or indented rather than written on the key's own line.
_BLOCK_STYLE = ("|", ">")

#: The pieces every case's document is written from, so a case that changes one of them writes the
#: changed piece and not a whole workflow.
TRIGGERS = "  pull_request:\n  push:\n    branches: [main]\n"
RULES = "permissions:\n  contents: read\n"
JOB_NAME = "    name: gate (${{ matrix.os }})\n"
RUNS_ON = "    runs-on: ${{ matrix.os }}\n"
STRATEGY = "    strategy:\n      fail-fast: false\n      matrix:\n"
OS = "        os: [ubuntu-latest, windows-latest]\n"
STEPS = "    steps:\n"
GATE_RUN = "        run: python scripts/gate.py\n"
STEP = "      - name: Gate\n" + GATE_RUN
JOB = "  gate:\n" + JOB_NAME + RUNS_ON + STRATEGY + OS + STEPS + STEP


def _line(marked: yaml.Node | yaml.tokens.Token) -> int:
    """The file line a node or directive token starts on, as the pin's refusals name it."""
    return marked.start_mark.line + 1


def _shape(node: yaml.Node) -> str:
    """One node's shape, for a refusal that names what the pin met instead of what it reads."""
    if isinstance(node, yaml.ScalarNode):
        return repr(node.value)
    return "a list" if isinstance(node, yaml.SequenceNode) else "a mapping"


def _is_null(node: yaml.Node) -> bool:
    """Whether a node is YAML's null: a key written with no value, or an explicit ``null``."""
    return isinstance(node, yaml.ScalarNode) and node.tag == _NULL_TAG


@dataclass(frozen=True)
class Entry:
    """One mapping entry the pin reads: its key's own text, its key node and its value node."""

    key: str
    key_node: yaml.ScalarNode
    value: yaml.Node


class UnreadableWorkflow(AssertionError):
    """A workflow shape this pin refuses to read around.

    Refusing fails the pin; guessing would pass it without holding the claim it exists for. The reader
    refuses every shape it cannot enumerate exactly — a repeated key, a key, tag or merge it does not
    read at its position, a block scalar or null where it reads one scalar, a negated or glob branch
    pattern, a ``runs-on`` or label spelled otherwise — and a document the parser refuses is refused by
    the line it stopped at. Every refusal names the line and the shape.
    """


@dataclass(frozen=True)
class Workflow:
    """What this pin reads out of one workflow file."""

    path: Path
    legs: tuple[str, ...]  # the matrix's effective legs: (os − exclude) ∪ include, in order
    runs: tuple[str, ...]  # every step's whole `run:` value, in the job's own order


def workflow_files() -> list[Path]:
    """Every workflow file GitHub reads from ``.github/workflows/``: ``*.yml`` and ``*.yaml``."""
    return sorted({*WORKFLOW_DIR.glob("*.yml"), *WORKFLOW_DIR.glob("*.yaml")})


class _WorkflowReader:
    """A node walk over one workflow, refusing every shape it cannot read exactly.

    ``yaml.compose_all`` is the walk's only reader: each document's node tree holds the shapes GitHub's
    workflow syntax defines, and each key's value node is handed to the reader that owns it. Every value
    the pin interprets is read through its own node type, so a shape the claim cannot be certified from
    — a repeated key, an unread key, a collection where one scalar stands, a block scalar, a
    ``!``-tagged node — is refused by the line its node starts on.
    """

    def __init__(self, path: Path) -> None:
        self.path = path

    def refuse(self, marked: yaml.Node | yaml.tokens.Token | None, message: str) -> NoReturn:
        line = _line(marked) if marked is not None else 1
        raise UnreadableWorkflow(f"{self.path}: line {line}: {message}")

    def document(self, text: str) -> yaml.Node:
        """The file's one YAML document, or a refusal naming the line the parser stopped at."""
        try:
            remaps = [token for token in yaml.scan(text, Loader=yaml.SafeLoader)
                      if isinstance(token, yaml.tokens.DirectiveToken) and token.name == "TAG"]
            documents = list(yaml.compose_all(text, Loader=yaml.SafeLoader))
        except yaml.YAMLError as exc:
            mark = getattr(exc, "problem_mark", None)
            problem = getattr(exc, "problem", None) or str(exc)
            line = mark.line + 1 if mark is not None else 1
            raise UnreadableWorkflow(
                f"{self.path}: line {line}: a workflow this pin cannot parse as YAML ({problem}) — "
                f"the pin reads the document PyYAML composes, and a file its parser refuses has no "
                f"shape it can certify") from exc
        if remaps:
            self.refuse(remaps[0], (
                "a `%TAG` directive — a remap can rename a tag into one this pin reads, so the pin reads "
                "the document's own tags instead of a handle table"))
        empty = "an empty workflow file — the pin reads the gate workflow, and a file with no keys is not one"
        if not documents:
            self.refuse(None, empty)
        if len(documents) > 1:
            self.refuse(documents[1], (
                "a second YAML document — the pin reads one workflow file's one document, and a stream "
                "GitHub would read as two workflows is refused"))
        if _is_null(documents[0]):
            self.refuse(documents[0], empty)
        return documents[0]

    def tag(self, node: yaml.Node, allowed: frozenset[str], what: str) -> None:
        """A node's tag must be one this position reads, by its full name rather than its prefix."""
        if node.tag not in allowed:
            self.refuse(node, (
                f"{what} carrying the tag `{node.tag}` — the pin reads YAML's standard tags only, and a "
                f"custom, explicit or `%TAG`-remapped tag types the value as something it cannot compare"))

    def key(self, key_node: yaml.Node, what: str) -> str:
        """A key's own text: one scalar, tagged the way YAML's resolver tags it, never a block scalar."""
        if not isinstance(key_node, yaml.ScalarNode):
            self.refuse(key_node, f"a complex key inside {what} — the pin reads `key: value` entries whose key is one scalar")
        if key_node.tag == _MERGE_TAG:
            self.refuse(key_node, (
                f"a merge key (`<<`) inside {what} — YAML's merge would splice in entries the pin cannot "
                f"attribute, and the pin reads the document's own keys"))
        self.tag(key_node, _SCALAR_TAGS, f"a key inside {what}")
        if key_node.style in _BLOCK_STYLE:
            self.refuse(key_node, f"a block-scalar key inside {what} — the pin reads `key: value` entries whose key is written on its own line")
        return key_node.value

    def entries(self, node: yaml.Node, what: str) -> list[Entry]:
        """A mapping's entries in file order, refusing a repeated key by its own line."""
        if not isinstance(node, yaml.MappingNode):
            self.refuse(node, f"{what} this pin cannot read ({_shape(node)}) — the pin reads a mapping")
        self.tag(node, _MAP_TAGS, what)
        found: set[str] = set()
        entries: list[Entry] = []
        for key_node, value_node in node.value:
            key = self.key(key_node, what)
            if key in found:
                self.refuse(key_node, (
                    f"a second `{key}:` inside {what} — a repeated key is refused: YAML and GitHub need "
                    f"not keep the same value, and the pin reads the entries it can see"))
            found.add(key)
            entries.append(Entry(key, key_node, value_node))
        return entries

    def mapping(self, node: yaml.Node, what: str) -> list[Entry]:
        """A key's mapping entries; YAML's null is the empty mapping, and anything else is refused."""
        return [] if _is_null(node) else self.entries(node, what)

    def sequence(self, node: yaml.Node, what: str) -> list[yaml.Node]:
        """A key's list items; YAML's null is the empty list, and anything else is refused."""
        if _is_null(node):
            return []
        if not isinstance(node, yaml.SequenceNode):
            self.refuse(node, f"{what} this pin cannot read ({_shape(node)}) — the pin reads a list")
        self.tag(node, _SEQ_TAGS, what)
        return node.value

    def scalar(self, node: yaml.Node, what: str) -> str:
        """One scalar's own text, refusing a collection, a null, a block scalar or a non-standard tag.

        ``runs-on: "${{ matrix.os }}"`` and ``runs-on: ${{ matrix.os }}`` are the same scalar here.
        """
        if not isinstance(node, yaml.ScalarNode):
            self.refuse(node, f"{what} this pin cannot read ({_shape(node)}) — the pin reads one scalar")
        self.tag(node, _SCALAR_TAGS, what)
        if node.tag == _NULL_TAG:
            self.refuse(node, f"{what} with no value — the pin reads one scalar, and a null names nothing")
        if node.style in _BLOCK_STYLE:
            self.refuse(node, f"{what} written as a block scalar (`{node.style}`) — the text under a block scalar is folded or indented under the key, and the pin reads one line's scalar")
        return node.value

    def label(self, node: yaml.Node, what: str) -> str:
        """A scalar as a runner label's own spelling, or a refusal naming the token."""
        token = self.scalar(node, what)
        if not _LABEL_TOKEN.fullmatch(token):
            self.refuse(node, (
                f"{what} this pin cannot read ({token!r}) — a scalar holding a comma, a space, a quote or "
                f"any other character outside a label's own spelling is refused: the pin has no answer "
                f"for what GitHub would name as the runner"))
        return token

    def read_runs_on(self, node: yaml.Node) -> None:
        """``runs-on:`` is exactly the matrix reference; a block scalar is refused by its own form."""
        if isinstance(node, yaml.ScalarNode) and node.style in _BLOCK_STYLE:
            self.refuse(node, f"a `runs-on:` written as a block scalar (`{node.style}`) — the text under a block scalar is folded or indented under the key, and the pin reads one line's scalar")
        if not isinstance(node, yaml.ScalarNode) or self.scalar(node, "a `runs-on:`") != MATRIX_REFERENCE:
            self.refuse(node, (
                f"a `runs-on:` that is not exactly `{MATRIX_REFERENCE}` ({_shape(node)}) — §CI's claim is "
                f"about the runners the matrix's legs name, and a job whose runner is spelled anywhere "
                f"else bypasses it"))

    def read(self, text: str) -> Workflow:
        """Read the workflow whole: its trigger block, its matrix's legs, its job's steps."""
        root = self.document(text)
        top = self.entries(root, "the workflow")
        keys = {entry.key: entry for entry in top}
        for required in ("on", "jobs"):
            if required not in keys:
                self.refuse(root, f"a workflow without `{required}:` — the pin reads the gate workflow's triggers and its job")
        legs: tuple[str, ...] = ()
        runs: tuple[str, ...] = ()
        for entry in top:
            if entry.key == "name":
                self.scalar(entry.value, "the workflow's `name:`")
            elif entry.key == "on":
                self.read_triggers(entry.value)
            elif entry.key == "permissions":
                self.read_permissions(entry.value)
            elif entry.key == "jobs":
                legs, runs = self.read_jobs(entry.value)
            else:
                self.refuse(entry.key_node, (
                    f"a top-level key this pin does not read (`{entry.key}:`) — the pin reads `name`, `on`, "
                    f"`permissions` and `jobs` and refuses one it cannot place"))
        return Workflow(self.path, legs, runs)

    def read_triggers(self, node: yaml.Node) -> None:
        """``on:`` — ``pull_request:`` bare and ``push:`` to ``main``: §CI's sentence as the trigger block."""
        entries = self.mapping(node, "the `on:` block")
        if not entries:
            self.refuse(node, "an `on:` with no trigger — §CI states what the workflow runs for, and the pin reads that statement")
        keys: dict[str, Entry] = {}
        for entry in entries:
            if entry.key not in ("pull_request", "push"):
                self.refuse(entry.key_node, (
                    f"a trigger this pin does not read (`{entry.key}:`) — §CI's sentence is about every pull "
                    f"request and every push to `main`, and the pin refuses a trigger it cannot place"))
            keys[entry.key] = entry
        for required in ("pull_request", "push"):
            if required not in keys:
                self.refuse(node, (
                    f"an `on:` without `{required}:` — §CI says the gate runs for every pull request and every "
                    f"push to `main`, and this pin holds that sentence to the trigger block"))
        if not _is_null(keys["pull_request"].value):
            self.refuse(keys["pull_request"].value, (
                "a `pull_request:` with a value or a block — a filter (`paths`, `paths-ignore`, "
                "`branches-ignore`, …) narrows §CI's 'every pull request', and the pin reads "
                "`pull_request:` bare rather than certifying the filter it cannot evaluate"))
        push = keys["push"]
        push_entries = self.mapping(push.value, "the `push:` block")
        if not push_entries:
            self.refuse(push.value, "a `push:` with no `branches:` — §CI says every push to `main`, and the pin reads that list")
        for entry in push_entries:
            if entry.key != "branches":
                self.refuse(entry.key_node, (
                    f"a `push:` key this pin does not read (`{entry.key}:`) — the pin reads `branches: [main, "
                    f"…]` and nothing else under `push:`"))
        branches = push_entries[0]
        patterns: list[str] = []
        for item in self.sequence(branches.value, "a `push:` `branches:` list"):
            pattern = self.scalar(item, "a `push:` branch pattern")
            if pattern.startswith("!"):
                self.refuse(item, (
                    f"a `!`-prefixed branch pattern ({pattern!r}) — GitHub's branch patterns are ordered "
                    f"and a negative pattern removes the match a positive one made (the workflow-syntax "
                    f"reference: \"The order that you define patterns matters\"); `branches: [main, '!main']` "
                    f"excludes `main` again, and the pin refuses a negation it would have to evaluate"))
            if _BRANCH_GLOB.search(pattern):
                self.refuse(item, (
                    f"a branch pattern with a glob character ({pattern!r}) — the pin's proof that a push to "
                    f"`main` runs the gate is the literal pattern `main`; GitHub's glob semantics (`*`, "
                    f"`**`, `?`, `+`, `[…]`, `\\` escapes) are refused rather than approximated"))
            patterns.append(pattern)
        if "main" not in patterns:
            self.refuse(branches.value, (
                f"a `push:` whose `branches:` list does not hold `main` ({patterns!r}) — §CI says every push "
                f"to `main` runs the gate, and this list does not cover it"))

    def read_permissions(self, node: yaml.Node) -> None:
        """``permissions:`` — its scopes as one scalar each; an empty block is refused."""
        entries = self.mapping(node, "the `permissions:` block")
        if not entries:
            self.refuse(node, "a `permissions:` with no scopes — the pin reads the block form, and an empty one is refused")
        for entry in entries:
            self.scalar(entry.value, f"a `permissions:` scope (`{entry.key}`)")

    def read_jobs(self, node: yaml.Node) -> tuple[tuple[str, ...], tuple[str, ...]]:
        """``jobs:`` — the one job that runs the matrix's legs, whose steps the pin reads."""
        entries = self.mapping(node, "the `jobs:` block")
        if not entries:
            self.refuse(node, "a `jobs:` block with no jobs")
        if len(entries) > 1:
            self.refuse(entries[1].key_node, (
                f"a second job (`{entries[1].key}:`) — a second `strategy.matrix` is a shape this pin "
                f"refuses: it reads one job and one matrix, and cannot say which one a job reaches"))
        return self.read_job(entries[0])

    def read_job(self, job: Entry) -> tuple[tuple[str, ...], tuple[str, ...]]:
        """One job: ``name``, ``runs-on: ${{ matrix.os }}``, ``strategy`` (with the matrix) and ``steps``."""
        what = f"the job `{job.key}`"
        keys: dict[str, Entry] = {}
        for entry in self.mapping(job.value, what):
            keys[entry.key] = entry
            if entry.key == "uses":
                self.refuse(entry.key_node, (
                    f"a `uses:` job (`{job.key}: uses: {_shape(entry.value)}`) — a called or remote "
                    f"workflow is not read here: the pin refuses instead of certifying a run it cannot see"))
            if entry.key == "if":
                self.refuse(entry.key_node, (
                    f"a job-level `if:` ({_shape(entry.value)}) — §CI's sentence is about every pull request "
                    f"and every push to `main`, and a job-level condition can skip a leg"))
            if entry.key == "continue-on-error":
                self.refuse(entry.key_node, (
                    f"a job-level `continue-on-error:` ({_shape(entry.value)}) — a leg that may fail without "
                    f"failing the run is not a leg that ran the gate"))
            if entry.key in ("os", "include", "exclude"):
                self.refuse(entry.key_node, (
                    f"an `{entry.key}:` outside the matrix — the pin reads the matrix's own `os:`, "
                    f"`include:` and `exclude:` and refuses one it cannot place"))
            if entry.key not in ("name", "runs-on", "strategy", "steps"):
                self.refuse(entry.key_node, (
                    f"a job key this pin does not read (`{entry.key}:`) in the job `{job.key}` — the pin reads "
                    f"`name`, `runs-on`, `strategy` and `steps`"))
        for required in ("runs-on", "strategy", "steps"):
            if required not in keys:
                self.refuse(job.value, (
                    f"a job without `{required}:` — the pin reads `runs-on: {MATRIX_REFERENCE}` and the "
                    f"`strategy.matrix` that answers it, and a job missing either runs on no leg it can certify"))
        if "name" in keys:
            self.scalar(keys["name"].value, f"the job `{job.key}`'s `name:`")
        self.read_runs_on(keys["runs-on"].value)
        return self.read_strategy(keys["strategy"].value), self.read_steps(keys["steps"].value)

    def read_strategy(self, node: yaml.Node) -> tuple[str, ...]:
        """``strategy:`` — ``fail-fast`` and the one ``matrix`` whose legs are the claim's."""
        keys: dict[str, Entry] = {}
        for entry in self.mapping(node, "`strategy:`"):
            keys[entry.key] = entry
            if entry.key == "fail-fast":
                self.scalar(entry.value, "`strategy.fail-fast:`")
            elif entry.key != "matrix":
                self.refuse(entry.key_node, (
                    f"a `strategy:` key this pin does not read (`{entry.key}:`) — the pin reads `fail-fast` "
                    f"and `matrix`"))
        if "matrix" not in keys:
            self.refuse(node, "a `strategy:` with no `matrix:` — the pin reads the legs from it")
        return self.read_matrix(keys["matrix"].value)

    def read_matrix(self, node: yaml.Node) -> tuple[str, ...]:
        """The legs in GitHub's order — ``exclude`` removes, then ``include`` adds back — with a repeat refused."""
        seen: set[str] = set()
        os_labels: list[str] = []
        includes: list[tuple[str, yaml.Node]] = []
        excludes: list[str] = []
        for entry in self.mapping(node, "the `matrix:` block"):
            seen.add(entry.key)
            if entry.key == "os":
                os_labels = self.read_os(entry.value)
            elif entry.key in ("include", "exclude"):
                labels = self.read_legs(entry)
                if entry.key == "include":
                    includes = labels
                else:
                    excludes = [label for label, _ in labels]
            else:
                self.refuse(entry.key_node, (
                    f"a key inside the matrix this pin does not read (`{entry.key}:`) — the pin reads `os:`, "
                    f"`include:` and `exclude:`"))
        if "os" not in seen:
            self.refuse(node, "a `matrix:` with no `os:` — the pin reads the legs from it and refuses one it cannot enumerate")
        legs = [label for label in os_labels if label not in excludes]
        for label, item in includes:
            if label in legs:
                self.refuse(item, (
                    f"an `include:` naming a runner that is already a leg ({label!r}) — GitHub merges a "
                    f"repeat like this into the combination it matches (adding no job) but an `include` "
                    f"combination is never a later `include` entry's merge target (adding another)"))
            legs.append(label)
        if not legs:
            self.refuse(node, (
                "a matrix whose effective legs are empty — an `exclude:` removed every leg the `os:` list "
                "names and no `include:` entry added one back"))
        return tuple(legs)

    def read_os(self, node: yaml.Node) -> list[str]:
        """An ``os:`` list's labels, each one once; refuses any other form."""
        labels: list[str] = []
        for item in self.sequence(node, "an `os:`"):
            label = self.label(item, "a runner label")
            if label in labels:
                self.refuse(item, (
                    f"an `os:` list naming a runner twice ({label!r}) — GitHub schedules one combination per "
                    f"occurrence, and the pin reads the legs as the runners: a repeat is refused"))
            labels.append(label)
        if not labels:
            self.refuse(node, "an `os:` list that holds no label — the pin reads the matrix's legs from it")
        return labels

    def read_legs(self, block: Entry) -> list[tuple[str, yaml.Node]]:
        """An ``include:``/``exclude:`` list's ``- os: <label>`` entries, each with its own node."""
        items = self.sequence(block.value, f"an `{block.key}:`")
        if not items:
            self.refuse(block.value, f"an `{block.key}:` block with no entries — the pin reads `- os: <label>` entries")
        return [(self.read_leg(item, block.key), item) for item in items]

    def read_leg(self, node: yaml.Node, block: str) -> str:
        """One ``- os: <label>`` entry: a mapping holding that single key and no nested value."""
        what = f"an `{block}:` entry"
        entries = self.entries(node, what) if isinstance(node, yaml.MappingNode) else []
        if len(entries) != 1 or entries[0].key != "os" or not isinstance(entries[0].value, yaml.ScalarNode):
            if any(entry.key == "os" for entry in entries):
                self.refuse(entries[0].key_node, (
                    f"{what} with a nested value — the pin reads `- os: <label>` and nothing else in the entry"))
            if entries:
                self.refuse(entries[0].key_node, (
                    f"{what} this pin cannot read (`{entries[0].key}:`) — the pin reads `- os: <label>` entries"))
            self.refuse(node, f"{what} this pin cannot read ({_shape(node)}) — the pin reads `- os: <label>` entries")
        return self.label(entries[0].value, f"an `{block}:` label")

    def read_steps(self, node: yaml.Node) -> tuple[str, ...]:
        """``steps:`` — every step's whole ``run:`` value, in order; each step read structurally."""
        items = self.sequence(node, "the `steps:` block")
        if not items:
            self.refuse(node, "a `steps:` block with no steps")
        runs: list[str] = []
        for item in items:
            runs.extend(self.read_step(item))
        return tuple(runs)

    def read_step(self, node: yaml.Node) -> tuple[str, ...]:
        """One step: ``name``, and exactly one of ``uses`` (with its ``with`` inputs) and ``run``.

        A ``run`` step's value is kept whole, and a step that could be skipped (``if:``) or ignored
        (``continue-on-error:``) is refused: §CI claims a run of the gate, and such a step is not one.
        """
        keys: dict[str, Entry] = {}
        runs: list[str] = []
        for entry in self.mapping(node, "a step"):
            keys[entry.key] = entry
            if entry.key in ("if", "continue-on-error"):
                self.refuse(entry.key_node, (
                    f"a step-level `{entry.key}:` ({_shape(entry.value)}) — a step that can be skipped or ignored "
                    f"is not a step that runs the gate"))
            if entry.key == "uses":
                target = self.scalar(entry.value, "a step's `uses:`")
                if ".github/workflows/" in target:
                    self.refuse(entry.key_node, (
                        f"a step whose `uses:` names a workflow file ({target}) — the pin reads steps whose run "
                        f"it can see and refuses one that hands it to another file"))
            elif entry.key == "run":
                runs.append(self.scalar(entry.value, "a step's `run:`"))
            elif entry.key == "name":
                self.scalar(entry.value, "a step's `name:`")
            elif entry.key == "with":
                inputs = self.mapping(entry.value, "a step's `with:` block")
                if not inputs:
                    self.refuse(entry.value, "a `with:` with no inputs")
                for input_ in inputs:
                    self.scalar(input_.value, f"a `with:` input (`{input_.key}`)")
            else:
                self.refuse(entry.key_node, (
                    f"a step key this pin does not read (`{entry.key}:`) — the pin reads `name`, `uses`, "
                    f"`run` and `with`"))
        has_uses, has_run = "uses" in keys, "run" in keys
        if has_uses == has_run:
            self.refuse(node, (
                f"a step that is {'both a `uses:` step and a `run:` step' if has_uses else 'neither a `uses:` nor a `run:` step'} "
                f"— a step is one or the other, and the pin refuses a shape whose command it cannot see"))
        return tuple(runs)


def read_workflow(path: Path, text: str) -> Workflow:
    """Read one workflow file: its matrix's effective legs and its steps' whole ``run:`` values."""
    return _WorkflowReader(path).read(text)


def section_body(harness: str, title: str) -> str:
    """``docs/harness.md``'s ``## <title>`` body: from its heading to the next ``## `` heading."""
    heading = re.search(rf"^## {re.escape(title)}[ \t]*$", harness, re.MULTILINE)
    if heading is None:
        raise AssertionError(f"docs/harness.md no longer has a `## {title}` section")
    rest = harness[heading.end():]
    following = re.search(r"^## ", rest, re.MULTILINE)
    return rest[:following.start()] if following else rest


def ci_section(harness: str) -> str:
    """``docs/harness.md``'s §CI body: the section the CI claim lives in."""
    return section_body(harness, "CI")


def platform_rules_paragraph(harness: str) -> str:
    """The §Platform boundary paragraph that states the gap — the claim's other live copy.

    §CI is not the claim's only live copy: the paragraph that says where each answer is verified states
    the same gap and the same runners, so a matrix change cannot leave either copy stating a state CI
    no longer has.
    """
    for paragraph in section_body(harness, "Platform boundary").split("\n\n"):
        if NO_MACOS_RUNNER in paragraph:
            return paragraph
    raise AssertionError(
        f"docs/harness.md §Platform boundary no longer states the gap ({NO_MACOS_RUNNER!r}): the "
        f"platform rules and the matrix are one claim, and this pin cannot read the rules without it")


def workflow_text(*, triggers: str | None = None, matrix: str | None = None,
                  steps: str | None = None) -> str:
    """A minimal workflow holding the shapes a case drives the reader with."""
    return (
        "name: gate\n"
        "on:\n"
        + (TRIGGERS if triggers is None else triggers)
        + RULES
        + "jobs:\n"
        + "  gate:\n"
        + JOB_NAME
        + RUNS_ON
        + STRATEGY
        + (OS if matrix is None else matrix)
        + STEPS
        + (STEP if steps is None else steps)
    )


class CiMatrixAndThePlatformClaim(unittest.TestCase):
    """§CI's claim and the matrix are read from the shipped files, so one cannot move alone."""

    def setUp(self) -> None:
        self.harness = HARNESS.read_text(encoding="utf-8")
        self.section = ci_section(self.harness)
        self.texts = {path: path.read_text(encoding="utf-8") for path in workflow_files()}
        self.workflows = {path: read_workflow(path, text) for path, text in self.texts.items()}
        self.assertIn(
            WORKFLOW, self.workflows,
            f"the gate workflow {WORKFLOW.relative_to(ROOT)} is not among the workflow files this pin "
            f"read (found: {sorted(str(path.relative_to(ROOT)) for path in self.workflows)})")

    def test_the_matrix_is_exactly_the_platforms_the_claim_names(self) -> None:
        """Every leg runs the whole gate; a leg added or dropped here is a changed platform claim."""
        self.assertEqual(
            list(self.workflows[WORKFLOW].legs), list(RUNNERS),
            "the matrix's legs are the platforms docs/harness.md §CI claims: the `os:` list with every "
            "`include:`/`exclude:` entry is read in GitHub's own order (`(os − exclude) ∪ include`: "
            "`exclude` removes, then `include` adds back), so the two files move in the same increment "
            "(owner decision 2026-11-18 removed the macOS leg), or this check and the "
            "docs/plans/harness-ci-matrix.md decision change together")
        for path, workflow in sorted(self.workflows.items()):
            if path == WORKFLOW:
                continue
            self.assertEqual(
                sorted(set(workflow.legs) - set(RUNNERS)), [],
                f"{path.relative_to(ROOT)} runs a matrix leg outside the runners the claim names "
                f"({RUNNERS!r}): every workflow file is read, not only the gate's")

    def test_the_gate_job_runs_the_gate_file_itself(self) -> None:
        """§CI claims CI runs the gate file: a step of the gate job must be that command, whole."""
        runs = self.workflows[WORKFLOW].runs
        self.assertIn(
            GATE_COMMAND, runs,
            f"the gate job has no step whose whole `run:` value is {GATE_COMMAND!r} (steps' run values: "
            f"{list(runs)!r}): §CI claims CI runs that file, and a commented-out command, a spelling the "
            f"Windows runner cannot run, a block scalar or a longer line that merely contains the text "
            f"is not a step that runs it")

    def test_the_claim_names_exactly_the_matrix_s_runners(self) -> None:
        """§CI names the runners the matrix holds — no runner it does not run, none left out."""
        named = set(_RUNNER_LABEL.findall(self.section))
        self.assertEqual(
            named, set(RUNNERS),
            "docs/harness.md §CI must name exactly the runners the workflow's matrix holds; a section "
            "naming a runner the matrix lacks (or omitting one it has) is a claim CI does not verify")

    def test_the_section_states_the_platform_the_matrix_does_not_cover(self) -> None:
        """A two-legged matrix leaves macOS unverified, and §CI must say so where a reader looks."""
        self.assertIn(
            NO_MACOS_RUNNER, self.section,
            "docs/harness.md §CI must state the gap while the matrix has no macOS leg: a green run "
            f"covers the runners above only, and the section has to say so ({NO_MACOS_RUNNER!r})")

    def test_the_platform_rules_state_the_gap_and_the_runners_too(self) -> None:
        """The platform rules' paragraph is the claim's other live copy, and it moves with the matrix.

        A runner outside the matrix may stay in that paragraph only in a sentence carrying a history
        marker — the leg's own red at a past head, the repair it forced: a present-tense mention is a
        claim about CI the matrix does not support, and presence alone must not pass.
        """
        paragraph = platform_rules_paragraph(self.harness)
        named = set(_RUNNER_LABEL.findall(paragraph))
        self.assertTrue(
            named - set(RUNNERS) <= {RETIRED_RUNNER},
            "docs/harness.md §Platform boundary's paragraph names a runner the matrix does not hold "
            f"(only the retired `{RETIRED_RUNNER}`, kept by a history sentence, may remain): a matrix "
            f"change cannot leave the platform rules stating a state CI no longer has")
        self.assertTrue(
            set(RUNNERS) <= named,
            "docs/harness.md §Platform boundary's paragraph must name every runner the matrix holds "
            "(the same list §CI names), so the claim's two live copies state one thing")
        for sentence in re.split(r"(?<=[.;])\s+", paragraph):
            foreign = set(_RUNNER_LABEL.findall(sentence)) - set(RUNNERS)
            if not foreign:
                continue
            self.assertTrue(
                _HISTORY_MARKER.search(sentence),
                f"docs/harness.md §Platform boundary names {sorted(foreign)} in a sentence with no "
                f"history marker ({sentence!r}): only a mention recording what a past run did (its red "
                f"at a past head, `while the leg ran`) may stay; a present-tense mention is a claim CI "
                f"does not verify")

    def test_the_trigger_key_is_read_by_its_text_not_its_yaml_type(self) -> None:
        """``on:`` is a YAML 1.1 boolean tag and a trigger here: the reader holds the key's own text.

        PyYAML resolves the bare key ``on:`` to ``tag:yaml.org,2002:bool``; a reader that wanted a
        string key would silently lose the trigger block. This case pins the composition the reader
        relies on, so a resolver change is a failure here rather than a matrix read as triggerless.
        """
        on_key = next(key for key, _ in yaml.compose(workflow_text()).value if key.value == "on")
        self.assertEqual(on_key.tag, _YAML_TAG + "bool")
        self.assertEqual(list(read_workflow(WORKFLOW, workflow_text()).legs), list(RUNNERS))

    def test_the_reader_reads_the_shapes_it_accepts(self) -> None:
        """The accepted shapes are exercised here, not only the refused ones: a case that only drives
        refusals would pass with its accepting branch disabled."""
        flow_job = ("  gate: {name: \"gate (${{ matrix.os }})\", runs-on: \"${{ matrix.os }}\", "
                    "strategy: {fail-fast: false, matrix: {os: [ubuntu-latest, windows-latest]}}, "
                    "steps: [{name: Gate, run: python scripts/gate.py}]}\n")
        included = "        include:\n          - os: macos-latest\n"
        excluded = "        exclude:\n          - os: ubuntu-latest\n"
        both = "        os: [ubuntu-latest, macos-latest, windows-latest]\n"
        macos_out, macos_in = "        exclude:\n          - os: macos-latest\n", "        include:\n          - os: macos-latest\n"
        accepted = {
            "`include:`/`exclude:` before `os:`": (workflow_text(matrix=included + excluded + OS), ("windows-latest", "macos-latest")),
            "the same blocks after `os:`": (workflow_text(matrix=OS + included + excluded), ("windows-latest", "macos-latest")),
            "a label both excluded and included (the include is processed after the exclude)":
                (workflow_text(matrix=both + macos_out + macos_in), ("ubuntu-latest", "windows-latest", "macos-latest")),
            "the same overlap with `include:` before `exclude:` (key order does not matter)":
                (workflow_text(matrix=macos_in + macos_out + both), ("ubuntu-latest", "windows-latest", "macos-latest")),
            "the `include:`/`exclude:` entries as flow lists":
                (workflow_text(matrix=OS + "        include: [{os: macos-latest}]\n        exclude: [{os: ubuntu-latest}]\n"),
                 ("windows-latest", "macos-latest")),
            "an `os:` written as a block list": (workflow_text(matrix="        os:\n          - ubuntu-latest\n          - windows-latest\n"), RUNNERS),
            "a quoted label list": (workflow_text(matrix="        os: ['ubuntu-latest', \"windows-latest\"]\n"), RUNNERS),
            "a `push:` `branches:` list holding `main` beside another branch":
                (workflow_text(triggers="  pull_request:\n  push:\n    branches: [release/x, main]\n"), RUNNERS),
            "a `push:` `branches:` list quoting `main`": (workflow_text(triggers="  pull_request:\n  push:\n    branches: ['main']\n"), RUNNERS),
            "a `push:` trigger written as a flow mapping": (workflow_text(triggers="  pull_request:\n  push: {branches: [main]}\n"), RUNNERS),
            "a `push:` `branches:` list written as a block list": (workflow_text(triggers="  pull_request:\n  push:\n    branches:\n      - main\n"), RUNNERS),
            "a `permissions:` flow mapping": (workflow_text().replace(RULES, "permissions: {contents: read}\n"), RUNNERS),
            "the `strategy:` block as a flow mapping":
                (workflow_text().replace(STRATEGY + OS, "    strategy: {fail-fast: false, matrix: {os: [ubuntu-latest, windows-latest]}}\n"), RUNNERS),
            "the `steps:` list as a flow list":
                (workflow_text().replace(STEPS + STEP, "    steps: [{name: Gate, run: python scripts/gate.py}]\n"), RUNNERS),
            "the whole job as a flow mapping": (workflow_text().replace(JOB, flow_job), RUNNERS),
            "a quoted key and a space before a key's colon": (workflow_text().replace(RUNS_ON, "    'runs-on' : ${{ matrix.os }}\n"), RUNNERS),
            "inline comments after the values the pin reads":
                (workflow_text().replace(RUNS_ON, RUNS_ON.rstrip("\n") + "  # the matrix's\n").replace(OS, OS.rstrip("\n") + "  # the claim's legs\n"), RUNNERS),
            "an anchored value and the alias that names it":
                (workflow_text().replace(JOB_NAME, "    name: &job-name gate (${{ matrix.os }})\n").replace(STEP, "      - name: *job-name\n" + GATE_RUN), RUNNERS),
            "the gate command as a fully quoted scalar": (workflow_text(steps="      - name: Gate\n        run: \"python scripts/gate.py\"\n"), RUNNERS),
            "the `runs-on:` reference as a fully quoted scalar": (workflow_text().replace(RUNS_ON, "    runs-on: \"${{ matrix.os }}\"\n"), RUNNERS),
            "a fully quoted workflow `name:`": (workflow_text().replace("name: gate\n", "name: \"gate\"\n"), RUNNERS),
            "a fully quoted `permissions:` scope": (workflow_text().replace("  contents: read\n", "  contents: \"read\"\n"), RUNNERS),
            "a `uses:` step with its `with:` block, beside the gate step":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          go-version-file: \"go.mod\"\n" + STEP), RUNNERS),
            "a `uses:` step whose `with:` is a flow mapping":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with: {go-version-file: go.mod}\n" + STEP), RUNNERS),
        }
        for shape, (text, legs) in accepted.items():
            with self.subTest(shape=shape):
                workflow = read_workflow(WORKFLOW, text)
                self.assertEqual(list(workflow.legs), list(legs),
                                 f"{shape}: legs read as {list(workflow.legs)!r}, want {list(legs)!r}")
                self.assertEqual(list(workflow.runs), [GATE_COMMAND],
                                 f"{shape}: the step's whole `run:` value must be read as the command")

    def test_the_reader_refuses_a_shape_it_cannot_certify(self) -> None:
        """A shape the pin cannot read is refused, never read past: the reader's own contract.

        One entry per refusing branch of the walk, so a mutation that disables a branch leaves a named
        case red here: a repeated key, an unread key, a collection or block scalar where one scalar
        stands, a tag outside YAML's standard set, a merge key, a null scalar and a stream no
        single-document reader can hold.
        """
        shapes = {
            "a second job (and with it a second `strategy.matrix`)": (workflow_text() + "  other:\n    runs-on: ${{ matrix.os }}\n", "a second job (`other:`)"),
            "a top-level key this pin does not read": (workflow_text() + "env:\n  FOO: bar\n", "a top-level key this pin does not read (`env:`)"),
            "a workflow whose root is a list": ("- name: stray\n- on: push\n", "the workflow this pin cannot read (a list)"),
            "a top-level key repeated": (workflow_text() + "on: push\n", "a second `on:` inside the workflow"),
            "a key repeated inside the job": (workflow_text().replace(RUNS_ON, RUNS_ON + RUNS_ON), "a second `runs-on:` inside the job `gate`"),
            "a workflow without `jobs:`": ("name: gate\non:\n" + TRIGGERS, "a workflow without `jobs:`"),
            "an empty workflow file": ("", "an empty workflow file"),
            "a file holding no YAML document": ("# only a comment\n", "an empty workflow file"),
            "a second YAML document": (workflow_text() + "---\nname: other\n", "a second YAML document"),
            "a workflow the YAML parser refuses": ("- name: stray\n" + workflow_text(), "a workflow this pin cannot parse as YAML"),
            "a line that is not part of a node": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main]\n      extra-branch\n"), "a workflow this pin cannot parse as YAML"),
            "an `on:` with no trigger": (workflow_text(triggers=""), "an `on:` with no trigger"),
            "an `on:` written as a list": (workflow_text().replace("on:\n" + TRIGGERS, "on: [pull_request, push]\n"), "the `on:` block this pin cannot read (a list)"),
            "an `on:` without `push:`": (workflow_text(triggers="  pull_request:\n"), "an `on:` without `push:`"),
            "a trigger this pin does not read": (workflow_text(triggers=TRIGGERS + "  schedule:\n    - cron: '0 0 * * *'\n"), "a trigger this pin does not read (`schedule:`)"),
            "a `pull_request:` with a block (a filter narrows 'every pull request')":
                (workflow_text(triggers="  pull_request:\n    paths-ignore: ['docs/**']\n  push:\n    branches: [main]\n"),
                 "a `pull_request:` with a value or a block"),
            "a `push:` with no `branches:`": (workflow_text(triggers="  pull_request:\n  push:\n"), "a `push:` with no `branches:`"),
            "a `push:` whose `branches:` list does not hold `main`": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [dev]\n"), "does not hold `main`"),
            "a `push:` `branches:` list taking `main` back with a `!` pattern": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main, '!main']\n"), "a `!`-prefixed branch pattern ('!main')"),
            "a `push:` `branches:` list holding a glob pattern": (workflow_text(triggers="  pull_request:\n  push:\n    branches: ['releases/**', main]\n"), "a branch pattern with a glob character ('releases/**')"),
            "a `push:` `branches:` value that is one scalar, not a list": (workflow_text(triggers="  pull_request:\n  push:\n    branches: main\n"), "a `push:` `branches:` list this pin cannot read ('main')"),
            "a `push:` key this pin does not read": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main]\n    tags: ['v*']\n"), "a `push:` key this pin does not read"),
            "a `permissions:` with no scopes": (workflow_text().replace(RULES, "permissions:\n"), "a `permissions:` with no scopes"),
            "a `permissions:` written as one scalar": (workflow_text().replace(RULES, "permissions: read-all\n"), "the `permissions:` block this pin cannot read ('read-all')"),
            "a job key this pin does not read": (workflow_text().replace(RUNS_ON, RUNS_ON + "    env:\n      FOO: bar\n"), "a job key this pin does not read (`env:`)"),
            "a job-level `if:`": (workflow_text().replace(RUNS_ON, RUNS_ON + "    if: github.event_name == 'push'\n"), "a job-level `if:`"),
            "a job-level `continue-on-error:`": (workflow_text().replace(RUNS_ON, RUNS_ON + "    continue-on-error: true\n"), "a job-level `continue-on-error:`"),
            "a `uses:` job": (workflow_text().replace(RUNS_ON, "    uses: ./.github/workflows/gate.yml\n"), "a `uses:` job"),
            "a job without `runs-on:`": (workflow_text().replace(RUNS_ON, ""), "a job without `runs-on:`"),
            "a job without `strategy:`": (workflow_text().replace(STRATEGY + OS, ""), "a job without `strategy:`"),
            "a job without `steps:`": (workflow_text().replace(STEPS + STEP, ""), "a job without `steps:`"),
            "a job defined as one scalar": (workflow_text().replace(JOB, "  gate: gate\n"), "the job `gate` this pin cannot read ('gate')"),
            "a `runs-on:` that is not exactly the matrix reference": (workflow_text().replace(RUNS_ON, "    runs-on: macos-latest\n"), "a `runs-on:` that is not exactly"),
            "a `runs-on:` written as a list": (workflow_text().replace(RUNS_ON, "    runs-on: [self-hosted, linux]\n"), "a `runs-on:` that is not exactly"),
            "a `runs-on:` written as a block scalar (its text would be the reference)": (workflow_text().replace(RUNS_ON, "    runs-on: >-\n      ${{ matrix.os }}\n"), "a `runs-on:` written as a block scalar"),
            "a `runs-on:` whose plain scalar continues on an indented line": (workflow_text().replace(RUNS_ON, RUNS_ON + "      extra-label\n"), "a `runs-on:` that is not exactly"),
            "a `strategy:` written as one scalar": (workflow_text().replace(STRATEGY + OS, "    strategy: 3\n"), "`strategy:` this pin cannot read ('3')"),
            "a `strategy:` key this pin does not read": (workflow_text().replace("      fail-fast: false\n", "      fail-fast: false\n      max-parallel: 2\n"), "a `strategy:` key this pin does not read (`max-parallel:`)"),
            "a `strategy:` with no `matrix:`": (workflow_text().replace("      matrix:\n" + OS, ""), "a `strategy:` with no `matrix:`"),
            "a `matrix:` written as one scalar": (workflow_text().replace("      matrix:\n" + OS, "      matrix: 3\n"), "the `matrix:` block this pin cannot read ('3')"),
            "a `matrix:` written as a list": (workflow_text().replace(OS, "        - os: ubuntu-latest\n"), "the `matrix:` block this pin cannot read (a list)"),
            "a matrix with no `os:`": (workflow_text(matrix="        include:\n          - os: ubuntu-latest\n"), "a `matrix:` with no `os:`"),
            "a key inside the matrix this pin does not read": (workflow_text(matrix="        os: [ubuntu-latest]\n        python: ['3.12']\n"), "a key inside the matrix this pin does not read (`python:`)"),
            "a second `os:` inside the matrix": (workflow_text(matrix="        os: [ubuntu-latest]\n        os: [windows-latest]\n"), "a second `os:` inside the `matrix:` block"),
            "an `os:` outside the matrix": (workflow_text().replace(RUNS_ON, RUNS_ON + "    os: [macos-latest]\n"), "an `os:` outside the matrix"),
            "an `os:` written as one scalar": (workflow_text(matrix="        os: ubuntu-latest\n"), "an `os:` this pin cannot read ('ubuntu-latest')"),
            "an `os:` list holding no label": (workflow_text(matrix="        os: []\n"), "an `os:` list that holds no label"),
            "a quoted scalar holding a comma read as one label": (workflow_text(matrix="        os: ['ubuntu-latest, windows-latest']\n"), "this pin cannot read ('ubuntu-latest, windows-latest')"),
            "an `os:` label whose quotes are literal characters of a plain scalar": (workflow_text(matrix="        os: [ubuntu-latest, windows-'latest']\n"),
                                                                                     "this pin cannot read (\"windows-'latest'\")"),
            "an `os:` list naming a runner twice": (workflow_text(matrix="        os: [ubuntu-latest, ubuntu-latest, windows-latest]\n"), "an `os:` list naming a runner twice ('ubuntu-latest')"),
            "an `include:` entry naming a runner that is already a leg": (workflow_text(matrix=OS + "        include:\n          - os: windows-latest\n"), "an `include:` naming a runner that is already a leg ('windows-latest')"),
            "an `include:` entry whose label only an earlier entry added":
                (workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - os: macos-latest\n          - os: macos-latest\n"),
                 "an `include:` naming a runner that is already a leg ('macos-latest')"),
            "an `include:` written as one scalar": (workflow_text(matrix=OS + "        include: macos-latest\n"), "an `include:` this pin cannot read ('macos-latest')"),
            "an `include:` block with no entries": (workflow_text(matrix=OS + "        include:\n"), "an `include:` block with no entries"),
            "an `include:` entry that is not `- os:`": (workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - python: '3.12'\n"), "an `include:` entry this pin cannot read (`python:`)"),
            "an `include:` entry with a nested value":
                (workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - os: macos-latest\n            python: '3.12'\n"),
                 "an `include:` entry with a nested value"),
            "a matrix whose effective legs are empty": (workflow_text(matrix="        os: [ubuntu-latest]\n        exclude:\n          - os: ubuntu-latest\n"),
                                                         "a matrix whose effective legs are empty"),
            "a `steps:` block written as a mapping": (workflow_text(steps="      name: Gate\n"), "the `steps:` block this pin cannot read (a mapping)"),
            "a `steps:` entry written as one scalar": (workflow_text(steps="      - Gate\n"), "a step this pin cannot read ('Gate')"),
            "a `steps:` block with no steps": (workflow_text().replace(STEPS + STEP, STEPS), "a `steps:` block with no steps"),
            "a step key this pin does not read": (workflow_text(steps=STEP + "        shell: bash\n"), "a step key this pin does not read (`shell:`)"),
            "a step-level `if:`": (workflow_text(steps="      - if: runner.os != 'Windows'\n" + GATE_RUN), "a step-level `if:`"),
            "a step-level `continue-on-error:`": (workflow_text(steps="      - continue-on-error: true\n" + GATE_RUN), "a step-level `continue-on-error:`"),
            "a block scalar `run:`": (workflow_text(steps="      - name: Gate\n        run: >-\n          python scripts/gate.py\n"), "a step's `run:` written as a block scalar"),
            "a `run:` carrying a tag YAML did not resolve": (workflow_text(steps="      - name: Gate\n        run: !gate python scripts/gate.py\n"), "a step's `run:` carrying the tag `!gate`"),
            "a step with both `uses:` and `run:`": (workflow_text(steps="      - uses: actions/checkout@v4\n" + GATE_RUN), "both a `uses:` step and a `run:` step"),
            "a step with neither `uses:` nor `run:`": (workflow_text(steps="      - name: Gate\n"), "neither a `uses:` nor a `run:` step"),
            "a step whose `uses:` names a workflow file": (workflow_text(steps="      - uses: ./.github/workflows/gate.yml\n"),
                                                           "a step whose `uses:` names a workflow file"),
            "a `with:` written as one scalar": (workflow_text(steps="      - uses: actions/setup-go@v5\n        with: go.mod\n"), "a step's `with:` block this pin cannot read ('go.mod')"),
            "a `with:` with no inputs": (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n"), "a `with:` with no inputs"),
            "a `with:` input with a block value":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          go-version-file:\n            file: go.mod\n"),
                 "a `with:` input (`go-version-file`) this pin cannot read (a mapping)"),
            "a merge key the pin refuses by name": (workflow_text().replace("  gate:\n", "  gate: &job\n").replace(GATE_RUN, "        <<: *job\n" + GATE_RUN), "a merge key (`<<`) inside a step"),
            "a `%TAG` directive that would rename a tag": ("%TAG ! tag:yaml.org,2002:\n---\n" + workflow_text(), "a `%TAG` directive"),
            "a custom tag on the workflow mapping": ("!workflow\n" + workflow_text(), "the workflow carrying the tag `!workflow`"),
            "a custom tag on the `steps:` list":
                (workflow_text().replace(STEPS + STEP, "    steps: !steps [{name: Gate, run: python scripts/gate.py}]\n"),
                 "the `steps:` block carrying the tag `!steps`"),
            "an explicit `!!binary` tag on a step's `run:`": (workflow_text(steps="      - name: Gate\n        run: !!binary cHl0aG9u\n"),
                                                             "a step's `run:` carrying the tag `tag:yaml.org,2002:binary`"),
            "a null where a step's `run:` is read": (workflow_text(steps="      - name: Gate\n        run:\n"), "a step's `run:` with no value"),
            "a null where a step's `uses:` is read": (workflow_text(steps="      - uses:\n        run: python scripts/gate.py\n"),
                                                     "a step's `uses:` with no value"),
            "a null where the job's `name:` is read": (workflow_text().replace(JOB_NAME, "    name:\n"), "the job `gate`'s `name:` with no value"),
            "a null where `strategy.fail-fast:` is read": (workflow_text().replace("      fail-fast: false\n", "      fail-fast:\n"), "`strategy.fail-fast:` with no value"),
            "a null where a `permissions:` scope is read": (workflow_text().replace("  contents: read\n", "  contents:\n"), "a `permissions:` scope (`contents`) with no value"),
            "a null `with:` input": (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          go-version-file:\n" + STEP),
                                     "a `with:` input (`go-version-file`) with no value"),
            "a null item in a `push:` `branches:` list": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main, null]\n"),
                                                         "a `push:` branch pattern with no value"),
            "a merge key inside `permissions:`": (workflow_text().replace(RULES, "permissions:\n  <<: {contents: read}\n"),
                                                  "a merge key (`<<`) inside the `permissions:` block"),
            "a merge key inside a step's `with:`":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          <<: {go-version-file: go.mod}\n" + STEP),
                 "a merge key (`<<`) inside a step's `with:` block"),
        }
        for shape, (text, reason) in shapes.items():
            with self.subTest(shape=shape):
                with self.assertRaises(UnreadableWorkflow) as refused:
                    read_workflow(WORKFLOW, text)
                self.assertIn(reason, str(refused.exception),
                              f"{shape}: refusal was {str(refused.exception)!r}")

    def test_a_refusal_names_the_line_the_shape_stands_on(self) -> None:
        """Every refusal carries the file line its node starts on, not the first line of the file."""
        text = workflow_text()
        duplicated = text.replace(RUNS_ON, RUNS_ON + RUNS_ON, 1)
        line = text.splitlines().index(RUNS_ON.rstrip("\n")) + 2
        with self.assertRaises(UnreadableWorkflow) as refused:
            read_workflow(WORKFLOW, duplicated)
        self.assertIn(f"{WORKFLOW}: line {line}: a second `runs-on:` inside the job `gate`", str(refused.exception))
        broken = workflow_text().replace(JOB_NAME, "    name: [gate\n", 1)
        with self.assertRaises(UnreadableWorkflow) as refused:
            read_workflow(WORKFLOW, broken)
        self.assertIn(f"{WORKFLOW}: line 11: a workflow this pin cannot parse as YAML", str(refused.exception))

    def test_a_refusal_names_the_offending_list_element(self) -> None:
        """An element's refusal names the element's line, not the header the list hangs under."""
        cases = (
            ("a glob branch pattern",
             workflow_text(triggers="  pull_request:\n  push:\n    branches:\n      - main\n      - 'releases/**'\n"),
             "      - 'releases/**'", "a branch pattern with a glob character ('releases/**')"),
            ("a duplicate `os:` label", workflow_text(matrix="        os:\n          - ubuntu-latest\n          - ubuntu-latest\n"),
             "          - ubuntu-latest", "an `os:` list naming a runner twice ('ubuntu-latest')"),
            ("a duplicate `include:` leg",
             workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - os: macos-latest\n          - os: macos-latest\n"),
             "          - os: macos-latest", "an `include:` naming a runner that is already a leg ('macos-latest')"),
        )
        for shape, text, needle, reason in cases:
            with self.subTest(shape=shape):
                lines = [number for number, line in enumerate(text.splitlines(), start=1) if line == needle]
                with self.assertRaises(UnreadableWorkflow) as refused:
                    read_workflow(WORKFLOW, text)
                self.assertIn(f"{WORKFLOW}: line {lines[-1]}: {reason}", str(refused.exception))


if __name__ == "__main__":
    unittest.main()
