"""Credential-safe OMP ``models.yml`` / ``config.yml`` textual reader and scratch-home seeder.

Used by ``.harness/omp-native-check.py`` to seed an isolated scratch OMP home with loopback-only
provider definitions (replacing ``apiKey`` values with ``SANDBOX_KEY`` and dropping ``headers``
sub-blocks) while refusing any YAML construct this line-oriented reader cannot decode safely.
"""

from __future__ import annotations

import json
import os
import re
from pathlib import Path
from urllib.parse import urlsplit

from native_check_common import credential_free_url

OMP_HOME_ENV = "PI_CODING_AGENT_DIR"
SANDBOX_KEY = "ccc-native-check"
LOOPBACK_HOSTS = ("localhost", "127.0.0.1", "::1")

SEEDED_KEY_FIELD = "apiKey"
SEEDED_DROPPED_FIELDS = ("headers",)
_SEEDED_KEY_FIELD_LOWER = SEEDED_KEY_FIELD.lower()
_SEEDED_DROPPED_FIELDS = tuple(field.lower() for field in SEEDED_DROPPED_FIELDS)

_QUOTED_SCALAR = re.compile(r"\"(?:[^\"\\]|\\.)*\"|'(?:[^']|'')*'")
_FLOW_DEFAULT = re.compile(r"(?:^|[,{]\s*)[\"']?default[\"']?\s*:")


class _UnseedableBlock(Exception):
    """A provider block contains YAML syntax this textual reader refuses to copy unread."""


def host_omp_home() -> Path:
    configured = os.environ.get(OMP_HOME_ENV)
    if configured:
        return Path(configured)
    return Path.home() / ".omp" / "agent"


def yaml_scalar(value: str) -> str:
    """Double-quoted YAML scalar (JSON encoding) so values like ``123``/``null``/``yes`` stay strings."""
    return json.dumps(value)


def _scalar(text: str) -> str:
    """Decode one plain or single-line quoted YAML scalar, or raise ``_UnseedableBlock``."""
    value = text.strip()
    if not value:
        return value
    if value[:1] in "'\"":
        token = _QUOTED_SCALAR.match(value)
        if token is None:
            raise _UnseedableBlock(
                "it spells a quoted value that does not close on its own line, so this seeder's reader "
                "cannot decode it")
        if value[token.end():].strip():
            raise _UnseedableBlock(
                "it spells a quoted value with content after its closing quote, which this seeder's "
                "reader cannot follow")
        quoted = token.group(0)
        if quoted[0] == "'":
            return quoted[1:-1].replace("''", "'")
        try:
            return json.loads(quoted)
        except json.JSONDecodeError:
            raise _UnseedableBlock(
                "it spells a quoted value with escapes this seeder's reader cannot decode")
    if value[:1] in "{[&*!|>" or (value[:1] in "?-" and value[1:2] in ("", " ", "\t")):
        raise _UnseedableBlock(
            "it spells a value in a form (a flow collection, a tagged or anchored node, a block scalar "
            "or a nested block structure) this seeder's reader cannot follow")
    return value


def _require_readable_value(value: str) -> None:
    _scalar(value)


def _mapping_entry(line: str) -> tuple[str, str, int, int] | None:
    """Parse one YAML mapping line as ``(key, value, colon_index, key_column)`` or None.

    Raises ``_UnseedableBlock`` for YAML forms this reader cannot decode safely (explicit ``?`` keys,
    flow mappings/sequences, tags/anchors/aliases, nested sequences, unclosed/invalid quoted keys).
    """
    offset = len(line) - len(line.lstrip(" \t"))
    rest = line[offset:]
    if rest[:1] == "-" and rest[1:2] in ("", " ", "\t"):
        step = 1 if rest[1:2] == "" else 2
        offset += step
        rest = rest[step:]
        leading = len(rest) - len(rest.lstrip(" \t"))
        offset += leading
        rest = rest[leading:]
    if not rest or rest.startswith("#"):
        return None
    if rest[:1] == "?" and rest[1:2] in ("", " ", "\t"):
        raise _UnseedableBlock(
            "it spells a key with YAML's explicit `?` form, which this seeder's reader cannot follow")
    if rest[:1] in "{[":
        raise _UnseedableBlock(
            "it spells an entry in YAML's flow form, whose own keys this seeder's reader cannot follow")
    if rest[:1] in "&*!":
        raise _UnseedableBlock(
            "it spells a node with a tag, an anchor or an alias, which this seeder's reader cannot "
            "follow")
    if rest[:1] == "-" and rest[1:2] in ("", " ", "\t"):
        raise _UnseedableBlock(
            "it opens a nested sequence, whose own entries this seeder's reader cannot follow")
    if rest[:1] in "\"'":
        token = _QUOTED_SCALAR.match(rest)
        if token is None:
            raise _UnseedableBlock(
                "it opens a quoted key that does not close on its own line, so this seeder's reader "
                "cannot tell a key from a value")
        after = rest[token.end():]
        separator = re.match(r"[ \t]*:", after)
        if separator is None:
            return None
        quoted = token.group(0)
        try:
            key = json.loads(quoted) if quoted[0] == '"' else quoted[1:-1].replace("''", "'")
        except json.JSONDecodeError:
            raise _UnseedableBlock(
                "it spells a quoted key with escapes this seeder's reader cannot decode")
        return key, after[separator.end():], offset + token.end() + separator.end() - 1, offset
    for index, character in enumerate(rest):
        if character == ":" and (index + 1 == len(rest) or rest[index + 1] in " \t"):
            key = rest[:index].strip()
            if not key:
                raise _UnseedableBlock(
                    "it opens a mapping entry with an empty key, which this seeder's reader cannot "
                    "name")
            return key, rest[index + 1:], offset + index, offset
    return None


def _sequence_item(line: str) -> str | None:
    offset = len(line) - len(line.lstrip(" \t"))
    rest = line[offset:]
    if not rest.startswith("-") or rest[1:2] not in ("", " ", "\t"):
        return None
    return rest[1:].strip()


def provider_blocks(text: str) -> dict[str, list[str]]:
    """Slice ``providers:`` entries from one OMP ``models.yml`` text into raw line blocks."""
    lines = text.splitlines()
    start = None
    for index, line in enumerate(lines):
        if line.strip().rstrip(":") == "providers" and not line[:1].isspace():
            start = index + 1
            break
    if start is None:
        return {}
    blocks: dict[str, list[str]] = {}
    name_indent: int | None = None
    current: str | None = None
    for line in lines[start:]:
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            if current is not None:
                blocks[current].append(line)
            continue
        indent = len(line) - len(line.lstrip(" "))
        if name_indent is None:
            if indent == 0:
                break
            name_indent = indent
        if indent < name_indent:
            break
        if indent == name_indent:
            if not stripped.endswith(":"):
                current = None
                continue
            try:
                current = _scalar(stripped[:-1])
            except _UnseedableBlock:
                # Keep unreadable key raw so only this block fails during seeding.
                current = stripped[:-1]
            blocks[current] = [line]
        elif current is not None:
            blocks[current].append(line)
    return blocks


def _first_field(lines: list[str], key: str) -> str:
    wanted = key.strip().lower()
    for line in lines:
        entry = _mapping_entry(line)
        if entry is not None and entry[0].strip().lower() == wanted:
            return _scalar(entry[1])
    return ""


def _model_ids(lines: list[str]) -> list[str]:
    ids: list[str] = []
    in_models = False
    models_indent = 0
    for line in lines:
        stripped = line.strip()
        if not stripped:
            continue
        indent = len(line) - len(line.lstrip(" "))
        entry = _mapping_entry(line)
        if not in_models:
            if (entry is not None and entry[0].strip().lower() == "models"
                    and not entry[1].strip()):
                in_models = True
                models_indent = indent
            continue
        if indent <= models_indent and not stripped.startswith("-"):
            break
        if (stripped.startswith("-") and entry is not None
                and entry[0].strip().lower() == "id"):
            ids.append(_scalar(entry[1]))
    return ids


def loopback_url(url: str) -> bool:
    if not url or not credential_free_url(url):
        return False
    try:
        parts = urlsplit(url)
    except ValueError:
        return False
    return (parts.hostname or "").lower() in LOOPBACK_HOSTS


def block_has_credential_endpoint(lines: list[str]) -> bool:
    """Whether any ``baseUrl`` line at any depth in a provider block carries a credential."""
    for line in lines:
        entry = _mapping_entry(line)
        if entry is None:
            continue
        if entry[0].strip().lower() == "baseurl" and not credential_free_url(_scalar(entry[1])):
            return True
    return False


def _seed_block(lines: list[str], placeholder: str) -> list[str]:
    """Scrub one provider block: replace ``apiKey`` values, drop ``headers`` sub-blocks, refuse unread forms."""
    kept: list[str] = []
    drop_deeper_than: int | None = None
    replaced = False
    insert_at: int | None = None
    scalar_above: int | None = None
    for line in lines:
        stripped = line.strip()
        indent = len(line) - len(line.lstrip(" "))
        if drop_deeper_than is not None:
            if not stripped or indent > drop_deeper_than:
                continue
            drop_deeper_than = None
        if not stripped or stripped.startswith("#"):
            kept.append(line)
            continue
        if scalar_above is not None:
            if indent > scalar_above:
                raise _UnseedableBlock(
                    "it continues a plain scalar on a later line -- a multi-line value this seeder's "
                    "reader does not reconstruct -- so the value is not one this reader can read")
            scalar_above = None
        entry = _mapping_entry(line)
        if entry is not None:
            key, value, colon, key_column = entry
            name = key.strip().lower()
            if name in _SEEDED_DROPPED_FIELDS:
                drop_deeper_than = indent
                continue
            if name == _SEEDED_KEY_FIELD_LOWER:
                kept.append(line[:colon + 1] + f" {placeholder}")
                replaced = True
                drop_deeper_than = indent
                continue
            _require_readable_value(value)
            if value.strip():
                scalar_above = key_column
        else:
            item = _sequence_item(line)
            if item is None:
                raise _UnseedableBlock(
                    "it is a line this seeder's reader cannot attribute to a field: it opens no entry "
                    "and no sequence item, so a value it carries -- an endpoint URL among them -- would "
                    "be copied unread")
            if item:
                _require_readable_value(item)
                scalar_above = indent
        kept.append(line)
        if insert_at is None and entry is not None and entry[0].strip().lower() in ("baseurl", "api"):
            insert_at = len(kept)
    if not replaced:
        position = insert_at if insert_at is not None else 1
        kept.insert(min(position, len(kept)), " " * 4 + f"{SEEDED_KEY_FIELD}: {placeholder}")
    return kept


def _generated_block(name: str, base_url: str, model_id: str) -> list[str]:
    return [
        f"  {yaml_scalar(name)}:",
        f"    baseUrl: {base_url}",
        "    api: openai-completions",
        f"    apiKey: {SANDBOX_KEY}",
        "    models:",
        f"    - id: {yaml_scalar(model_id)}",
        f"      name: {yaml_scalar(model_id)}",
        "      reasoning: false",
        "      input: [text]",
        "      contextWindow: 1000",
        "      maxTokens: 100",
    ]


def _flow_role(text: str) -> str:
    match = _FLOW_DEFAULT.search(text)
    if match is None:
        return ""
    rest = text[match.end():].lstrip()
    if not rest:
        return ""
    if rest[:1] in "\"'":
        token = _QUOTED_SCALAR.match(rest)
        return _scalar(token.group(0)) if token is not None else ""
    end = len(rest)
    for index, character in enumerate(rest):
        if character in ",}":
            end = index
            break
    return _scalar(rest[:end])


def configured_default_role(home: Path) -> str:
    """Read ``modelRoles.default`` (block or flow mapping) from ``home/config.yml``, or ``""``."""
    config = home / "config.yml"
    if not config.is_file():
        return ""
    try:
        lines = config.read_text(encoding="utf-8").splitlines()
    except OSError:
        return ""
    in_roles = False
    roles_indent = 0
    try:
        for line in lines:
            stripped = line.strip()
            if not stripped or stripped.startswith("#"):
                continue
            indent = len(line) - len(line.lstrip(" "))
            entry = _mapping_entry(line)
            if not in_roles:
                if entry is not None and entry[0].strip().lower() == "modelroles":
                    if entry[1].strip():
                        return _flow_role(entry[1])
                    in_roles = True
                    roles_indent = indent
                continue
            if indent <= roles_indent:
                break
            if entry is not None and entry[0].strip().lower() == "default":
                return _scalar(entry[1])
    except _UnseedableBlock:
        return ""
    return ""


def seed_omp_home(home: Path, host_home: Path, preferred_model: str, provider_base_url: str):
    """Seed one scratch OMP home with loopback-only scrubbed providers and a default model role."""
    seeded: dict[str, list[str]] = {}
    left_out: list[str] = []
    text = ""
    models_path = host_home / "models.yml"
    if models_path.is_file():
        try:
            text = models_path.read_text(encoding="utf-8")
        except OSError:
            text = ""
    for name, lines in provider_blocks(text).items():
        try:
            base_url = _first_field(lines, "baseUrl")
            if not base_url:
                left_out.append(f"{name} (it names no baseUrl)")
                continue
            if block_has_credential_endpoint(lines):
                left_out.append(f"{name} (an endpoint URL in its definition carries a credential)")
                continue
            if not loopback_url(base_url):
                left_out.append(f"{name} (its endpoint {base_url} is not loopback: this run writes no "
                                f"credential for a remote endpoint into a file)")
                continue
            seeded[name] = _seed_block(lines, SANDBOX_KEY)
        except _UnseedableBlock as refusal:
            left_out.append(f"{name} ({refusal})")
            continue

    caller_provider = preferred_model.partition("/")[0]
    if provider_base_url and caller_provider:
        if not credential_free_url(provider_base_url):
            left_out.append(f"{caller_provider} (--provider-base-url carries a credential)")
        elif not loopback_url(provider_base_url):
            left_out.append(f"{caller_provider} (--provider-base-url {provider_base_url} is not "
                            f"loopback: this run writes no credential for a remote endpoint into a file)")
        elif caller_provider not in seeded:
            seeded[caller_provider] = _generated_block(
                caller_provider, provider_base_url, preferred_model.partition("/")[2] or "ccc-model")

    if seeded:
        body = "\n".join("\n".join(lines) for lines in seeded.values())
        (home / "models.yml").write_text("providers:\n" + body + "\n", encoding="utf-8")

    candidates: list[str] = []
    if caller_provider and caller_provider in seeded and preferred_model:
        candidates.append(preferred_model)
    host_role = configured_default_role(host_home)
    if host_role and host_role.partition("/")[0] in seeded:
        candidates.append(host_role)
    for name, lines in seeded.items():
        ids = _model_ids(lines)
        if ids:
            candidates.append(f"{name}/{ids[0]}")
    default_role = candidates[0] if candidates else ""
    if default_role:
        (home / "config.yml").write_text(
            f"modelRoles:\n  default: {yaml_scalar(default_role)}\n", encoding="utf-8")
    else:
        (home / "config.yml").write_text("", encoding="utf-8")
    return sorted(seeded), left_out, default_role
