"""Strict PyYAML node-tree reader for `.github/workflows/*.yml` used by CI-parity tests."""

from __future__ import annotations

import re
from dataclasses import dataclass
from pathlib import Path
from typing import NoReturn

try:
    import yaml
except ModuleNotFoundError as exc:
    raise RuntimeError(
        ".harness/tests/workflow_reader.py reads .github/workflows/*.yml with PyYAML, the suite's "
        'one test-only dependency; install it with `python -m pip install "pyyaml>=6"`'
    ) from exc

ROOT = Path(__file__).resolve().parents[2]

#: The workflows directory: every file GitHub reads from it is read here too, so a job cannot run in a
#: file this pin never opened.
WORKFLOW_DIR = ROOT / ".github" / "workflows"

#: The gate workflow: the file §CI names, whose matrix is the claim's own.
WORKFLOW = WORKFLOW_DIR / "gate.yml"

HARNESS = ROOT / "docs" / "harness.md"

#: The job's own command: the same file the local gate runs (``docs/harness.md``, its first line), wrapped
#: in ``uv run --with pyyaml==6.0.3 --with ruff==0.15.6`` so the suite's test-only PyYAML and the gate's
#: ruff step run at pinned versions. The interpreter is spelled ``python``: the name every runner it runs
#: on has. A step must run it as that step's whole ``run:`` value: a line that merely contains the text is
#: not a step that runs it.
GATE_COMMAND = "uv run --with pyyaml==6.0.3 --with ruff==0.15.6 python .harness/gate.py"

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
GATE_RUN = f"        run: {GATE_COMMAND}\n"
STEP = "      - name: Gate\n" + GATE_RUN
JOB = "  gate:\n" + JOB_NAME + RUNS_ON + STRATEGY + OS + STEPS + STEP


def _line(marked: yaml.Node | yaml.tokens.Token) -> int:
    return marked.start_mark.line + 1


def _shape(node: yaml.Node) -> str:
    if isinstance(node, yaml.ScalarNode):
        return repr(node.value)
    return "a list" if isinstance(node, yaml.SequenceNode) else "a mapping"


def _is_null(node: yaml.Node) -> bool:
    return isinstance(node, yaml.ScalarNode) and node.tag == _NULL_TAG


@dataclass(frozen=True)
class Entry:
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
class Concurrency:
    """The workflow-level ``concurrency:`` block: its group and its cancellation expression."""

    group: str
    cancel_in_progress: str | None = None


@dataclass(frozen=True)
class Workflow:
    """What this pin reads out of one workflow file."""

    path: Path
    legs: tuple[str, ...]  # the matrix's effective legs: (os − exclude) ∪ include, in order
    runs: tuple[str, ...]  # every step's whole `run:` value, in the job's own order
    uses: tuple[str, ...] = ()  # every step's `uses:` value, in the job's own order
    triggers: tuple[str, ...] = ()  # the `on:` keys, in the file's order
    concurrency: Concurrency | None = None  # the workflow-level block, when one is declared
    timeout_minutes: int | None = None  # the job's bound, when one is declared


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
        """Read the workflow whole: its triggers, concurrency, matrix's legs, steps and job bound."""
        root = self.document(text)
        top = self.entries(root, "the workflow")
        keys = {entry.key: entry for entry in top}
        for required in ("on", "jobs"):
            if required not in keys:
                self.refuse(root, f"a workflow without `{required}:` — the pin reads the gate workflow's triggers and its job")
        legs: tuple[str, ...] = ()
        runs: tuple[str, ...] = ()
        uses: tuple[str, ...] = ()
        triggers: tuple[str, ...] = ()
        concurrency: Concurrency | None = None
        timeout_minutes: int | None = None
        for entry in top:
            if entry.key == "name":
                self.scalar(entry.value, "the workflow's `name:`")
            elif entry.key == "on":
                triggers = self.read_triggers(entry.value)
            elif entry.key == "permissions":
                self.read_permissions(entry.value)
            elif entry.key == "concurrency":
                concurrency = self.read_concurrency(entry.value)
            elif entry.key == "jobs":
                legs, runs, uses, timeout_minutes = self.read_jobs(entry.value)
            else:
                self.refuse(entry.key_node, (
                    f"a top-level key this pin does not read (`{entry.key}:`) — the pin reads `name`, `on`, "
                    f"`permissions`, `concurrency` and `jobs` and refuses one it cannot place"))
        return Workflow(self.path, legs, runs, uses, triggers, concurrency, timeout_minutes)

    def read_triggers(self, node: yaml.Node) -> tuple[str, ...]:
        """``on:`` — bare ``pull_request:``, ``push:`` to ``main`` and a bare ``workflow_dispatch:``."""
        entries = self.mapping(node, "the `on:` block")
        if not entries:
            self.refuse(node, "an `on:` with no trigger — §CI states what the workflow runs for, and the pin reads that statement")
        keys: dict[str, Entry] = {}
        for entry in entries:
            if entry.key not in ("pull_request", "push", "workflow_dispatch"):
                self.refuse(entry.key_node, (
                    f"a trigger this pin does not read (`{entry.key}:`) — §CI's sentence is about every pull "
                    f"request, every push to `main` and a manual dispatch, and the pin refuses a trigger it "
                    f"cannot place"))
            keys[entry.key] = entry
        for required in ("pull_request", "push"):
            if required not in keys:
                self.refuse(node, (
                    f"an `on:` without `{required}:` — §CI says the gate runs for every pull request and every "
                    f"push to `main`, and this pin holds that sentence to the trigger block"))
        if "workflow_dispatch" in keys and not _is_null(keys["workflow_dispatch"].value):
            self.refuse(keys["workflow_dispatch"].value, (
                "a `workflow_dispatch:` with a value or a block — §CI states the manual trigger bare, and "
                "the pin reads no dispatch inputs it cannot evaluate"))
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
        return tuple(keys)

    def read_permissions(self, node: yaml.Node) -> None:
        """``permissions:`` — its scopes as one scalar each; an empty block is refused."""
        entries = self.mapping(node, "the `permissions:` block")
        if not entries:
            self.refuse(node, "a `permissions:` with no scopes — the pin reads the block form, and an empty one is refused")
        for entry in entries:
            self.scalar(entry.value, f"a `permissions:` scope (`{entry.key}`)")

    def read_concurrency(self, node: yaml.Node) -> Concurrency:
        """``concurrency:`` — one ``group`` scalar and an optional ``cancel-in-progress`` scalar."""
        entries = self.mapping(node, "the `concurrency:` block")
        if not entries:
            self.refuse(node, "a `concurrency:` with no keys — the pin reads a `group`, and an empty block states no concurrency")
        group: str | None = None
        cancel_in_progress: str | None = None
        for entry in entries:
            if entry.key == "group":
                group = self.scalar(entry.value, "`concurrency.group:`")
            elif entry.key == "cancel-in-progress":
                cancel_in_progress = self.scalar(entry.value, "`concurrency.cancel-in-progress:`")
            else:
                self.refuse(entry.key_node, (
                    f"a `concurrency:` key this pin does not read (`{entry.key}:`) — the pin reads `group` "
                    f"and `cancel-in-progress`"))
        if group is None:
            self.refuse(node, (
                "a `concurrency:` block without `group:` — a group is what GitHub cancels runs by, and a "
                "block the pin cannot read a group from states no concurrency"))
        return Concurrency(group, cancel_in_progress)

    def read_jobs(self, node: yaml.Node) -> tuple[tuple[str, ...], tuple[str, ...], tuple[str, ...], int | None]:
        """``jobs:`` — the one job that runs the matrix's legs, whose steps the pin reads."""
        entries = self.mapping(node, "the `jobs:` block")
        if not entries:
            self.refuse(node, "a `jobs:` block with no jobs")
        if len(entries) > 1:
            self.refuse(entries[1].key_node, (
                f"a second job (`{entries[1].key}:`) — a second `strategy.matrix` is a shape this pin "
                f"refuses: it reads one job and one matrix, and cannot say which one a job reaches"))
        return self.read_job(entries[0])

    def read_job(self, job: Entry) -> tuple[tuple[str, ...], tuple[str, ...], tuple[str, ...], int | None]:
        """One job: ``name``, ``runs-on: ${{ matrix.os }}``, ``strategy`` (with the matrix), ``steps`` and
        the optional ``timeout-minutes``."""
        what = f"the job `{job.key}`"
        keys: dict[str, Entry] = {}
        timeout_minutes: int | None = None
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
            if entry.key == "timeout-minutes":
                timeout_minutes = self.read_timeout(entry.value)
            elif entry.key not in ("name", "runs-on", "strategy", "steps"):
                self.refuse(entry.key_node, (
                    f"a job key this pin does not read (`{entry.key}:`) in the job `{job.key}` — the pin reads "
                    f"`name`, `runs-on`, `strategy`, `steps` and `timeout-minutes`"))
        for required in ("runs-on", "strategy", "steps"):
            if required not in keys:
                self.refuse(job.value, (
                    f"a job without `{required}:` — the pin reads `runs-on: {MATRIX_REFERENCE}` and the "
                    f"`strategy.matrix` that answers it, and a job missing either runs on no leg it can certify"))
        if "name" in keys:
            self.scalar(keys["name"].value, f"the job `{job.key}`'s `name:`")
        self.read_runs_on(keys["runs-on"].value)
        runs, uses = self.read_steps(keys["steps"].value)
        return self.read_strategy(keys["strategy"].value), runs, uses, timeout_minutes

    def read_timeout(self, node: yaml.Node) -> int:
        """``timeout-minutes:`` — one positive integer: no job inherits GitHub's 360-minute default."""
        value = self.scalar(node, "a `timeout-minutes:`")
        if node.tag != _YAML_TAG + "int" or not value.isdigit() or int(value) <= 0:
            self.refuse(node, (
                f"a `timeout-minutes:` this pin cannot read ({value!r}) — the pin reads one positive "
                f"integer, the bound the job cannot run past"))
        return int(value)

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

    def read_steps(self, node: yaml.Node) -> tuple[tuple[str, ...], tuple[str, ...]]:
        """``steps:`` — every step's whole ``run:`` and ``uses:`` values, in order."""
        items = self.sequence(node, "the `steps:` block")
        if not items:
            self.refuse(node, "a `steps:` block with no steps")
        runs: list[str] = []
        uses: list[str] = []
        for item in items:
            step_runs, step_uses = self.read_step(item)
            runs.extend(step_runs)
            uses.extend(step_uses)
        return tuple(runs), tuple(uses)

    def read_step(self, node: yaml.Node) -> tuple[tuple[str, ...], tuple[str, ...]]:
        """One step: ``name``, and exactly one of ``uses`` (with its ``with`` inputs) and ``run``.

        A ``run`` step's value is kept whole, and a step that could be skipped (``if:``) or ignored
        (``continue-on-error:``) is refused: §CI claims a run of the gate, and such a step is not one.
        """
        keys: dict[str, Entry] = {}
        runs: list[str] = []
        uses: list[str] = []
        for entry in self.mapping(node, "a step"):
            keys[entry.key] = entry
            if entry.key in ("if", "continue-on-error"):
                self.refuse(entry.key_node, (
                    f"a step-level `{entry.key}:` ({_shape(entry.value)}) — a step that can be skipped or ignored "
                    f"is not a step that runs the gate"))
            if entry.key == "uses":
                target = self.scalar(entry.value, "a step's `uses:`")
                uses.append(target)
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
        return tuple(runs), tuple(uses)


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

