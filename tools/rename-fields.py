#!/usr/bin/env -S uv run --script --quiet
# /// script
# requires-python = ">=3.11"
# ///
"""rename-fields: Example Secrets' fields renamed as phase 1 names them (docs/design/phase-1.md 1.2.4 to 1.2.6).

    tools/rename-fields.py --dry-run   says each label it would change, and changes nothing
    tools/rename-fields.py             changes them
    tools/rename-fields.py --reverse   changes them back (add --dry-run to see how)

No value ever reaches a command line or the screen. A field is renamed in the item's JSON, which op item
get prints into this process and op item edit reads back on its standard input. An attachment is never
renamed through that JSON: kit proved a template edit keeps attachments as they are (kit's notes, slice
4), not that it renames one. So an attachment is attached again under its new name, from the file kit
writes it to, a path on op's command line, then the old one is deleted, and the new one read back and
compared. Where the old and new names share their label, as npmrc and npm/npmrc do, op couldn't tell the
two apart by name, so the old one is deleted first. Before anything changes, every such file is compared
byte for byte with 1Password's copy, so a refusal changes nothing. Run kit secret sync first, so each
file is 1Password's copy. Each copy read for that is read into a folder in your home folder that only
you can read, never the temporary folder, which may be on a volume FileVault doesn't encrypt.

Harvest's credentials are copied in from Homelab's Mini/harvest, which keeps its own until the cleanup.
Every label in Example Secrets must be unique once renamed, as kit-config names each field by its label
alone: a rename that would make two the same is refused before anything changes. Running it again
skips what's renamed already.
"""

from __future__ import annotations

import argparse
import copy
from dataclasses import dataclass
import json
import os
import secrets
import subprocess
import sys
import tempfile
from pathlib import Path

VAULT = "vault"
ITEM = "Example Secrets"
HOMELAB = "Homelab"
# The section 1Password gives a field or attachment that has none.
NO_SECTION = "add more"


@dataclass(frozen=True)
class Rename:
    """A field or attachment's old name and new, each Section/label, or a label alone for one in no
    section; and the file kit writes it to, which an attachment is attached again from."""
    old: str
    new: str
    source: str | None = None

    def reversed(self) -> Rename:
        return Rename(self.new, self.old, self.source)


RENAMES = [
    Rename("GitHub/gh-cli-pat", "GitHub/cli-token"),
    Rename("GitHub/composer-pat", "GitHub/composer-token"),
    Rename("GitHub/homebrew-pat", "GitHub/homebrew-token"),
    Rename("GitHub/release-dispatch-pat", "GitHub/release-dispatch-token"),
    Rename("Apple/developer-id-p12-password", "Apple/signing-password"),
    Rename("MCP/refero-api-key", "Refero/api-key"),
    Rename("MCP/resend-api-key-alpha", "Resend/alpha-api-key"),
    Rename("MCP/resend-api-key-beta", "Resend/beta-api-key"),
    Rename("MCP/resend-api-key-gamma", "Resend/gamma-api-key"),
    Rename("N8N/dev-api-key", "Acme/n8n-dev-api-key"),
    Rename("N8N/runway-api-key", "Acme/n8n-rwy-api-key"),
    Rename("N8N/prod-api-key", "Acme/n8n-prod-api-key"),
    Rename("Workflows/credentials", "OpenAI/ledger-credentials.json", "~/.config/ledger/credentials.json"),
    Rename("npmrc", "npm/npmrc", "~/.npmrc"),
    Rename("composer-auth", "Composer/auth.json", "~/.composer/auth.json"),
    Rename("TablePlus/connections", "TablePlus/connections.tableplusconnection",
           "~/.config/tableplus/connections.tableplusconnection"),
    Rename("GPG/key", "GPG/secret-key.asc", "~/.gnupg/secret-key.asc"),
]
# Homelab's Mini/harvest, copied into Example Secrets.
HARVEST = Rename("Mini/harvest", "Harvest/credentials.json", "~/.config/homelab/creds/harvest.json")


class Refused(Exception):
    """Nothing can go ahead, and why."""


# ---------------------------------------------------------------------------
# An item's JSON, as op item get prints it.


def split(name: str) -> tuple[str | None, str]:
    section, _, label = name.rpartition("/")
    return section or None, label


def section_of(doc: dict, entry: dict) -> str | None:
    """The label of the section a field or attachment is in, or None for none."""
    ref = entry.get("section") or {}
    if ref.get("label"):
        return ref["label"]
    if not ref.get("id") or ref["id"] == NO_SECTION:
        return None
    return next((s.get("label") for s in doc.get("sections") or [] if s.get("id") == ref["id"]), None)


def entries(doc: dict) -> list[tuple[str, dict, str]]:
    """Each of the item's fields and attachments, as (kind, entry, label), the notes field left out."""
    found = [("field", f, f.get("label", "")) for f in doc.get("fields") or [] if f.get("purpose") != "NOTES"]
    return found + [("file", f, f.get("name", "")) for f in doc.get("files") or []]


def locate(doc: dict, name: str) -> tuple[str, dict] | None:
    """The field or attachment called name, Section/label or a label in no section, as (kind, entry)."""
    section, label = split(name)
    found = [(kind, e) for kind, e, called in entries(doc) if called == label and section_of(doc, e) == section]
    if len(found) > 1:
        raise Refused(f"{name} names {len(found)} fields or attachments: make it one, then run again")
    return found[0] if found else None


def labels(doc: dict) -> list[str]:
    return [called for _, _, called in entries(doc)]


def doubled(names: list[str]) -> list[str]:
    """The labels op read can't tell apart: it finds a label in any case."""
    folded = [n.casefold() for n in names]
    return sorted({n for n in names if folded.count(n.casefold()) > 1})


# ---------------------------------------------------------------------------
# The plan: what each rename comes to, decided before anything changes.


@dataclass(frozen=True)
class Step:
    kind: str  # field, file, attach, copy-field, copy-file, uncopy, done
    rename: Rename

    def says(self) -> str:
        r = self.rename
        return {
            "field": f"field   {r.old} → {r.new}",
            "file": f"file    {r.old} → {r.new}, attached again from {r.source}",
            "attach": f"file    {r.new}, in neither name: attached from {r.source}",
            "copy-field": f"copy    {HOMELAB} {r.old} → {r.new}, a field",
            "copy-file": f"copy    {HOMELAB} {r.old} → {r.new}, attached from {r.source}",
            "uncopy": f"delete  {r.old}, the copy of {HOMELAB} {r.new}",
            "done": f"done    {r.new}, renamed already",
        }[self.kind]


def plan(doc: dict, homelab: dict, reverse: bool = False) -> list[Step]:
    renames = [r.reversed() for r in RENAMES] if reverse else RENAMES
    steps = [rename_step(doc, r) for r in renames]
    steps.append(uncopy_step(doc, homelab) if reverse else copy_step(doc, homelab))
    after = after_labels(doc, steps)
    if twice := doubled(after):
        raise Refused(f"once renamed, Example Secrets would hold {', '.join(twice)} more than once, and kit-config names each "
                      "field by its label alone: rename one of each, then run again")
    return steps


def rename_step(doc: dict, r: Rename) -> Step:
    at_old, at_new = locate(doc, r.old), locate(doc, r.new)
    if at_old and at_new:
        raise Refused(f"Example Secrets holds both {r.old} and {r.new}: delete one, then run again")
    if at_new:
        return Step("done", r)
    if at_old:
        return Step(at_old[0], r)
    if r.source and expand(r.source).is_file():
        return Step("attach", r)
    raise Refused(f"Example Secrets holds neither {r.old} nor {r.new}")


def copy_step(doc: dict, homelab: dict) -> Step:
    if locate(doc, HARVEST.new):
        return Step("done", HARVEST)
    found = locate(homelab, HARVEST.old)
    if not found:
        raise Refused(f"{HOMELAB} holds no {HARVEST.old} to copy, and Example Secrets no {HARVEST.new}")
    return Step("copy-" + found[0], HARVEST)


def uncopy_step(doc: dict, homelab: dict) -> Step:
    undo = HARVEST.reversed()
    if not locate(doc, HARVEST.new):
        return Step("done", undo)
    if not locate(homelab, HARVEST.old):
        raise Refused(f"{HOMELAB} holds no {HARVEST.old}, so Example Secrets' {HARVEST.new} is the only copy: it's kept")
    return Step("uncopy", undo)


def after_labels(doc: dict, steps: list[Step]) -> list[str]:
    """Example Secrets' labels once every step has run."""
    names = labels(doc)
    for s in steps:
        if s.kind in ("field", "file"):
            names.remove(split(s.rename.old)[1])
        if s.kind in ("field", "file", "attach", "copy-field", "copy-file"):
            names.append(split(s.rename.new)[1])
        if s.kind == "uncopy":
            names.remove(split(s.rename.old)[1])
    return names


# ---------------------------------------------------------------------------
# The fields, renamed in the JSON.


def new_id() -> str:
    """An id for a new field or section, as 1Password's are: 26 lower-case letters and digits."""
    return secrets.token_hex(13)


def section_ref(doc: dict, label: str | None) -> dict | None:
    """The reference a field takes to be in the section called label, the section made where there's none."""
    if label is None:
        return None
    for s in doc.setdefault("sections", []):
        if s.get("label") == label:
            return {"id": s["id"], "label": label}
    made = {"id": new_id(), "label": label}
    doc["sections"].append(made)
    return dict(made)


def place(doc: dict, entry: dict, name: str):
    section, label = split(name)
    entry["label"] = label
    ref = section_ref(doc, section)
    if ref:
        entry["section"] = ref
    else:
        entry.pop("section", None)


def transform(doc: dict, homelab: dict, steps: list[Step]) -> dict:
    """The item's JSON with each field step's field renamed, or copied in from Homelab, and a section
    each emptied left out. Attachments are left as they are."""
    edited = copy.deepcopy(doc)
    emptied = set()
    for s in steps:
        if s.kind == "field":
            _, entry = locate(edited, s.rename.old)
            emptied.add(section_of(edited, entry))
            place(edited, entry, s.rename.new)
        elif s.kind == "copy-field":
            _, theirs = locate(homelab, s.rename.old)
            mine = {"id": new_id(), "type": theirs.get("type", "CONCEALED"), "value": theirs.get("value", "")}
            place(edited, mine, s.rename.new)
            edited.setdefault("fields", []).append(mine)
    used = {section_of(edited, e) for _, e, _ in entries(edited)}
    edited["sections"] = [sec for sec in edited.get("sections") or [] if sec.get("label") not in emptied - used]
    return edited


# ---------------------------------------------------------------------------
# 1Password, through op. Values pass through its standard input and output alone.


def expand(path: str) -> Path:
    return Path(os.path.expanduser(path))


def assigned(name: str) -> str:
    """A name as op's assignments take it: each period, equals sign and backslash escaped, as op reads a
    period as a section's end; a section's name, then its own, as section.name."""
    def escape(part: str) -> str:
        return part.replace("\\", "\\\\").replace(".", "\\.").replace("=", "\\=")

    section, label = split(name)
    return (escape(section) + "." if section else "") + escape(label)


class Failed(Exception):
    """op failed, and how."""


class Op:
    def __init__(self, run=subprocess.run):
        self.run = run

    def op(self, args: list, input: str | None = None) -> str:
        done = self.run(["op", *args], input=input, capture_output=True, text=True,
                        stdin=None if input is not None else subprocess.DEVNULL)
        if done.returncode != 0:
            said = (done.stderr or "").strip().splitlines()
            raise Failed(f"op {args[0]} {args[1] if len(args) > 1 else ''} failed: {said[-1] if said else f'it exited {done.returncode}'}")
        return done.stdout

    def get(self, item: str) -> dict:
        return json.loads(self.op(["item", "get", item, "--vault", VAULT, "--format", "json"]))

    def edit(self, item: str, doc: dict):
        self.op(["item", "edit", item, "--vault", VAULT], input=json.dumps(doc))

    def attach(self, item: str, name: str, path: Path):
        self.op(["item", "edit", item, "--vault", VAULT, f"{assigned(name)}[file]={path}"])

    def delete(self, item: str, name: str):
        self.op(["item", "edit", item, "--vault", VAULT, f"{assigned(name)}[delete]"])

    def read(self, item: str, name: str, into: Path) -> bytes:
        self.op(["read", "--force", "--file-mode", "0600", "--out-file", str(into), f"op://vault/{item}/{name}"])
        return into.read_bytes()


def same_as(op: Op, item: str, name: str, path: Path, scratch: Path) -> bool:
    """Whether 1Password's name in item holds exactly what the file at path does."""
    into = scratch / "read"
    try:
        return op.read(item, name, into) == path.read_bytes()
    finally:
        into.unlink(missing_ok=True)


ATTACHING = ("file", "attach", "copy-file")


def carry_out(op: Op, doc: dict, homelab: dict, steps: list[Step], say=print):
    # mkdtemp makes the folder only you can read; in the home folder, it's on FileVault's volume.
    with tempfile.TemporaryDirectory(prefix=".rename-fields-", dir=Path.home()) as name:
        scratch = Path(name)
        for s in steps:
            if s.kind in ATTACHING:
                check_source(op, s, scratch)
        in_json = [s for s in steps if s.kind in ("field", "copy-field")]
        if in_json:
            op.edit(ITEM, transform(doc, homelab, in_json))
            for s in in_json:
                say(s.says())
        for s in steps:
            if s.kind in ATTACHING:
                attach_again(op, s, scratch)
                say(s.says())
            elif s.kind == "uncopy":
                op.delete(ITEM, s.rename.old)
                say(s.says())
    check_done(op.get(ITEM), steps)


def check_source(op: Op, s: Step, scratch: Path):
    """Refuses, before anything changes, an attachment whose file is missing or isn't 1Password's copy."""
    r = s.rename
    source = expand(r.source)
    if not source.is_file():
        raise Refused(f"there's no {r.source} to attach {r.new} from: kit secret sync writes it")
    if s.kind != "attach":
        item = HOMELAB if s.kind == "copy-file" else ITEM
        if not same_as(op, item, r.old, source, scratch):
            raise Refused(f"{r.source} differs from 1Password's {r.old}: kit secret sync, then run again")


def attach_again(op: Op, s: Step, scratch: Path):
    r = s.rename
    source = expand(r.source)
    first = s.kind == "file" and split(r.old)[1].casefold() == split(r.new)[1].casefold()
    if first:
        op.delete(ITEM, r.old)
    try:
        op.attach(ITEM, r.new, source)
    except Failed as e:
        if first:
            raise Failed(f"{e}. {r.source} still holds what {r.old} did: run again, which attaches it") from None
        raise Failed(f"{e}. {r.old} is as it was: run again") from None
    if s.kind == "file" and not first:
        try:
            op.delete(ITEM, r.old)
        except Failed as e:
            raise Failed(f"{e}. {r.new} is attached, and {r.old} is still there: delete {r.old} in 1Password, then run again") from None
    if not same_as(op, ITEM, r.new, source, scratch):
        raise Failed(f"{r.new} is attached, but doesn't read back as {r.source}: compare them, then run again")


def check_done(doc: dict, steps: list[Step]):
    wrong = [s.rename.new for s in steps if s.kind != "uncopy" and not locate(doc, s.rename.new)]
    wrong += [s.rename.old for s in steps if s.kind != "done" and locate(doc, s.rename.old)]
    if wrong:
        raise Failed(f"Example Secrets doesn't stand as it should, at {', '.join(wrong)}: look at it in 1Password")


# ---------------------------------------------------------------------------


def main(argv: list, op: Op | None = None, say=print) -> int:
    parser = argparse.ArgumentParser(prog="rename-fields", description="Renames Example Secrets' fields as phase 1 names them.")
    parser.add_argument("--dry-run", action="store_true", help="say each label it would change, and change nothing")
    parser.add_argument("--reverse", action="store_true", help="change them back")
    args = parser.parse_args(argv)
    op = op or Op()
    try:
        doc, homelab = op.get(ITEM), op.get(HOMELAB)
        steps = plan(doc, homelab, args.reverse)
        to_do = [s for s in steps if s.kind != "done"]
        say(f"{ITEM} ({VAULT}): {len(to_do)} to change, {len(steps) - len(to_do)} done already")
        if args.dry_run:
            for s in steps:
                say("  " + s.says())
            say("--dry-run: nothing changed")
            return 0
        carry_out(op, doc, homelab, to_do, say=lambda line: say("  " + line))
        say(f"{ITEM} holds every new name, and none of the old" if not args.reverse else f"{ITEM} holds its old names again")
        return 0
    except (Refused, Failed) as e:
        say(f"rename-fields: {e}")
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
