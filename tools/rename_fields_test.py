#!/usr/bin/env -S uv run --script --quiet
# /// script
# requires-python = ">=3.11"
# ///
"""rename-fields' tests: uv run tools/rename_fields_test.py

They run it against a fake op holding a made-up Example Secrets and Homelab, every value fake, in a home folder
of their own holding the files kit would have written, so nothing reaches 1Password.
"""

import copy
import importlib.machinery
import importlib.util
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock


def _load():
    loader = importlib.machinery.SourceFileLoader("rename_fields", str(Path(__file__).with_name("rename-fields.py")))
    spec = importlib.util.spec_from_loader("rename_fields", loader)
    module = importlib.util.module_from_spec(spec)
    sys.modules["rename_fields"] = module
    loader.exec_module(module)
    return module


rf = _load()


def field(id_, section, label, value):
    return {"id": id_, "type": "CONCEALED", "label": label, "value": value,
            "section": section, "reference": f"op://vault/Example Secrets/{label}"}


def example_secrets():
    s = {name: {"id": "s-" + name.lower(), "label": name}
         for name in ("GitHub", "Apple", "MCP", "N8N", "Workflows", "TablePlus", "GPG", "Google")}
    return {
        "id": "item-1", "title": "Example Secrets", "version": 6, "category": "SECURE_NOTE",
        "vault": {"id": "vault-1", "name": "vault"},
        "sections": list(s.values()),
        "fields": [
            {"id": "notesPlain", "type": "STRING", "purpose": "NOTES", "label": "notesPlain", "value": "fake-notes"},
            field("f1", s["GitHub"], "gh-cli-pat", "fake-value-gh-cli"),
            field("f2", s["GitHub"], "composer-pat", "fake-value-composer"),
            field("f3", s["GitHub"], "homebrew-pat", "fake-value-homebrew"),
            field("f4", s["GitHub"], "release-dispatch-pat", "fake-value-dispatch"),
            field("f5", s["Apple"], "developer-id-p12-password", "fake-value-signing"),
            field("f6", s["Apple"], "notarytool-password", "fake-value-notary"),
            field("f7", s["MCP"], "refero-api-key", "fake-value-refero"),
            field("f8", s["MCP"], "resend-api-key-alpha", "fake-value-alpha"),
            field("f9", s["MCP"], "resend-api-key-beta", "fake-value-beta"),
            field("f10", s["MCP"], "resend-api-key-gamma", "fake-value-gamma"),
            field("f11", {"id": "s-n8n"}, "dev-api-key", "fake-value-n8n-dev"),
            field("f12", {"id": "s-n8n"}, "runway-api-key", "fake-value-n8n-rwy"),
            field("f13", {"id": "s-n8n"}, "prod-api-key", "fake-value-n8n-prod"),
            field("f14", s["Workflows"], "credentials", '{"openai": "fake-value-openai"}'),
            field("f15", s["TablePlus"], "export-password", "fake-value-tableplus"),
            field("f16", s["GPG"], "passphrase", "fake-value-gpg"),
            field("f17", s["Google"], "vision-api-key", "fake-value-vision"),
        ],
        "files": [
            {"id": "a1", "name": "npmrc", "size": 18, "content_path": "/v1/a1", "section": {"id": rf.NO_SECTION}},
            {"id": "a2", "name": "composer-auth", "size": 24, "content_path": "/v1/a2"},
            {"id": "a3", "name": "connections", "size": 26, "content_path": "/v1/a3", "section": s["TablePlus"]},
            {"id": "a4", "name": "key", "size": 22, "content_path": "/v1/a4", "section": {"id": "s-gpg"}},
            {"id": "a5", "name": "developer-id.p12", "size": 20, "content_path": "/v1/a5", "section": s["Apple"]},
        ],
    }


def homelab():
    return {
        "id": "item-2", "title": "Homelab", "category": "SECURE_NOTE", "vault": {"id": "vault-1", "name": "vault"},
        "sections": [{"id": "s-mini", "label": "Mini"}],
        "fields": [field("h1", {"id": "s-mini", "label": "Mini"}, "harvest", '{"token": "fake-value-harvest"}'),
                   field("h2", {"id": "s-mini", "label": "Mini"}, "cloudflare_ini", "fake-value-cloudflare")],
        "files": [],
    }


# Each attachment's bytes, and where kit writes it.
ATTACHED = {
    "a1": (b"fake-value-npmrc\n\x00", "~/.npmrc"),
    "a2": (b'{"fake-value-composer-auth"}', "~/.composer/auth.json"),
    "a3": (b"fake-value-tableplus-export\x01", "~/.config/tableplus/connections.tableplusconnection"),
    "a4": (b"fake-value-gpg-secret-key", "~/.gnupg/secret-key.asc"),
    "a5": (b"fake-value-p12", "~/.config/apple/developer-id.p12"),
}
VALUES = [f["value"] for d in (example_secrets(), homelab()) for f in d["fields"]] + [b.decode("latin-1") for b, _ in ATTACHED.values()]


def unescaped_split(assignment: str) -> list:
    """An op assignment's name, split at its unescaped periods, each part unescaped."""
    parts, part, i = [], "", 0
    while i < len(assignment):
        c = assignment[i]
        if c == "\\":
            part += assignment[i + 1]
            i += 2
            continue
        if c == ".":
            parts.append(part)
            part = ""
        else:
            part += c
        i += 1
    return parts + [part]


class FakeOp:
    """op, as far as rename-fields drives it: items kept as their JSON, attachments as their bytes. A template
    edit keeps the item's attachments whatever its JSON says, as kit proved op's does."""

    def __init__(self):
        self.items = {"Example Secrets": example_secrets(), "Homelab": homelab()}
        self.bytes = {fid: b for fid, (b, _) in ATTACHED.items()}
        self.calls = []
        # An assignment whose name holds this fails, as op's would: True for every one.
        self.fail_attach = None
        self.fail_delete = None

    def __call__(self, argv, input=None, **_):
        self.calls.append((argv, input))
        args = argv[1:]
        if args[:2] == ["item", "get"]:
            return self.done(json.dumps(self.items[args[2]]))
        if args[:2] == ["item", "edit"] and len(args) == 5:
            edited = json.loads(input)
            edited["files"] = self.items[args[2]]["files"]
            self.items[args[2]] = edited
            return self.done()
        if args[:2] == ["item", "edit"]:
            return self.assign(self.items[args[2]], args[5])
        if args[0] == "read":
            return self.read(args[args.index("--out-file") + 1], args[-1])
        raise AssertionError(argv)

    @staticmethod
    def done(out="", code=0, err=""):
        return subprocess.CompletedProcess([], code, out, err)

    @staticmethod
    def failing(which, name):
        return which is True or (isinstance(which, str) and which in name)

    def assign(self, doc, assignment):
        if assignment.endswith("[delete]"):
            if self.failing(self.fail_delete, assignment):
                return self.done(code=1, err="[ERROR] couldn't delete")
            name = unescaped_split(assignment.removesuffix("[delete]"))
            kind, entry = rf.locate(doc, "/".join(name))
            doc["fields" if kind == "field" else "files"].remove(entry)
            return self.done()
        target, _, path = assignment.partition("[file]=")
        if self.failing(self.fail_attach, target):
            return self.done(code=1, err="[ERROR] couldn't attach")
        name = unescaped_split(target)
        entry = {"id": f"a{len(self.bytes) + 1}", "name": name[-1], "size": 0, "content_path": "/v1/new"}
        if len(name) == 2:
            entry["section"] = rf.section_ref(doc, name[0])
        doc["files"].append(entry)
        self.bytes[entry["id"]] = Path(path).read_bytes()
        return self.done()

    def read(self, out, ref):
        item, name = ref.removeprefix("op://vault/").split("/", 1)
        found = rf.locate(self.items[item], name)
        if not found:
            return self.done(code=1, err=f'[ERROR] could not read secret "{ref}"')
        kind, entry = found
        Path(out).write_bytes(self.bytes[entry["id"]] if kind == "file" else entry["value"].encode())
        return self.done()

    def argvs(self, *first):
        return [a for a, _ in self.calls if tuple(a[1:1 + len(first)]) == first]

    def value(self, name, item="Example Secrets"):
        """What name holds in item: an attachment's bytes, or a field's value."""
        kind, entry = rf.locate(self.items[item], name)
        return self.bytes[entry["id"]] if kind == "file" else entry["value"]


class Base(unittest.TestCase):
    def setUp(self):
        self.begin()

    def begin(self):
        """A home folder of the test's own, holding the files kit writes, and a fake op as it found them."""
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        patch = mock.patch.dict(os.environ, {"HOME": str(self.home)})
        patch.start()
        self.addCleanup(patch.stop)
        for data, where in ATTACHED.values():
            path = Path(os.path.expanduser(where))
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
        self.fake = FakeOp()
        self.said = []

    def main(self, *argv):
        return rf.main(list(argv), op=rf.Op(run=self.fake), say=self.said.append)

    def output(self):
        return "\n".join(self.said)

    def doc(self, item="Example Secrets"):
        return self.fake.items[item]

    def value(self, name, item="Example Secrets"):
        return self.fake.value(name, item)


class PlanTest(Base):
    def test_each_rename_by_what_it_is(self):
        steps = rf.plan(example_secrets(), homelab())
        kinds = {s.rename.old: s.kind for s in steps}
        self.assertEqual(kinds["GitHub/gh-cli-pat"], "field")
        self.assertEqual(kinds["Workflows/credentials"], "field")
        self.assertEqual(kinds["npmrc"], "file")
        self.assertEqual(kinds["GPG/key"], "file", "an attachment whose section is named by its id alone")
        self.assertEqual(kinds["Mini/harvest"], "copy-field")
        self.assertEqual(len(steps), 18)

    def test_both_names_held_is_refused(self):
        doc = example_secrets()
        doc["sections"].append({"id": "s-refero", "label": "Refero"})
        doc["fields"].append(field("f99", {"id": "s-refero", "label": "Refero"}, "api-key", "fake-value-other"))
        with self.assertRaises(rf.Refused) as e:
            rf.plan(doc, homelab())
        self.assertEqual(str(e.exception), "Example Secrets holds both MCP/refero-api-key and Refero/api-key: delete one, then run again")

    def test_a_label_twice_once_renamed_is_refused(self):
        doc = example_secrets()
        doc["fields"].append(field("f99", {"id": "s-google", "label": "Google"}, "API-key", "fake-value-other"))
        with self.assertRaises(rf.Refused) as e:
            rf.plan(doc, homelab())
        self.assertIn("Example Secrets would hold API-key, api-key more than once", str(e.exception))

    def test_neither_name_held_is_refused(self):
        doc = example_secrets()
        doc["fields"] = [f for f in doc["fields"] if f.get("label") != "homebrew-pat"]
        with self.assertRaises(rf.Refused) as e:
            rf.plan(doc, homelab())
        self.assertEqual(str(e.exception), "Example Secrets holds neither GitHub/homebrew-pat nor GitHub/homebrew-token")

    def test_assignments_escape_periods(self):
        self.assertEqual(rf.assigned("OpenAI/ledger-credentials.json"), "OpenAI.ledger-credentials\\.json")
        self.assertEqual(rf.assigned("npmrc"), "npmrc")
        self.assertEqual(rf.assigned("a/b=c\\d"), "a.b\\=c\\\\d")


class TransformTest(Base):
    def test_fields_renamed_values_untouched_attachments_left(self):
        before = example_secrets()
        steps = [s for s in rf.plan(before, homelab()) if s.kind in ("field", "copy-field")]
        after = rf.transform(before, homelab(), steps)
        self.assertEqual(before, example_secrets(), "the JSON read is left as it was")
        for s in steps:
            if s.kind == "field":
                self.assertEqual(rf.locate(after, s.rename.new)[1]["value"], rf.locate(before, s.rename.old)[1]["value"], s.rename.new)
                self.assertIsNone(rf.locate(after, s.rename.old), s.rename.old)
        self.assertEqual(rf.locate(after, "Harvest/credentials.json")[1]["value"], '{"token": "fake-value-harvest"}')
        self.assertEqual(after["files"], before["files"])
        sections = [s["label"] for s in after["sections"]]
        self.assertEqual(sorted(sections), ["Acme", "Apple", "GPG", "GitHub", "Google", "Harvest", "OpenAI", "Refero", "Resend", "TablePlus"])
        self.assertEqual(len({s["id"] for s in after["sections"]}), len(sections))


class RunTest(Base):
    def test_dry_run_says_labels_alone_and_changes_nothing(self):
        self.assertEqual(self.main("--dry-run"), 0, self.output())
        self.assertIn("  field   GitHub/gh-cli-pat → GitHub/cli-token", self.said)
        self.assertIn("  file    npmrc → npm/npmrc, attached again from ~/.npmrc", self.said)
        self.assertIn("  copy    Homelab Mini/harvest → Harvest/credentials.json, a field", self.said)
        self.assertEqual(self.said[-1], "--dry-run: nothing changed")
        self.assertEqual(self.fake.items, FakeOp().items)
        self.assertEqual({tuple(a[1:3]) for a, _ in self.fake.calls}, {("item", "get")})
        for value in VALUES:
            self.assertNotIn(value, self.output())

    def test_renames_every_field_and_attachment_keeping_each_value(self):
        before = FakeOp()
        self.assertEqual(self.main(), 0, self.output())
        self.assertEqual(self.said[-1], "Example Secrets holds every new name, and none of the old")
        for r in rf.RENAMES:
            self.assertEqual(self.value(r.new), before.value(r.old), r.new)
            self.assertIsNone(rf.locate(self.doc(), r.old), r.old)
        self.assertEqual(self.value("Harvest/credentials.json"), '{"token": "fake-value-harvest"}')
        self.assertEqual(self.value("Mini/harvest", "Homelab"), '{"token": "fake-value-harvest"}', "Homelab keeps its own")
        self.assertEqual(rf.doubled(rf.labels(self.doc())), [])
        for value in VALUES:
            self.assertNotIn(value, self.output())

    def test_no_value_reaches_a_command_line(self):
        self.assertEqual(self.main(), 0, self.output())
        for argv, _ in self.fake.calls:
            for value in VALUES:
                self.assertFalse(any(value in a for a in argv), argv)
        edits = [given for argv, given in self.fake.calls if argv[1:3] == ["item", "edit"] and given is not None]
        self.assertEqual(len(edits), 1, "the fields go in one edit, on op's input")
        self.assertIn("fake-value-gh-cli", edits[0])

    def assignments(self):
        return [a[-1] for a in self.fake.argvs("item", "edit") if len(a) == 7]

    def test_attachments_are_attached_by_path_before_the_old_goes(self):
        self.assertEqual(self.main(), 0, self.output())
        edits = self.assignments()
        for attach, delete in [
            (f"TablePlus.connections\\.tableplusconnection[file]={self.home}/.config/tableplus/connections.tableplusconnection",
             "TablePlus.connections[delete]"),
            (f"Composer.auth\\.json[file]={self.home}/.composer/auth.json", "composer-auth[delete]"),
            (f"GPG.secret-key\\.asc[file]={self.home}/.gnupg/secret-key.asc", "GPG.key[delete]"),
        ]:
            self.assertLess(edits.index(attach), edits.index(delete), delete)

    def test_an_attachment_sharing_its_label_goes_before_the_new_is_attached(self):
        self.assertEqual(self.main(), 0, self.output())
        edits = self.assignments()
        self.assertEqual(edits.index(f"npm.npmrc[file]={self.home}/.npmrc"), edits.index("npmrc[delete]") + 1)

    def test_any_attachment_unlike_its_file_is_refused_before_anything_changes(self):
        for name, (data, where) in ATTACHED.items():
            if not any(r.source == where for r in rf.RENAMES):
                continue
            with self.subTest(where):
                self.begin()
                Path(os.path.expanduser(where)).write_bytes(b"edited by hand")
                self.assertEqual(self.main(), 1)
                old = next(r.old for r in rf.RENAMES if r.source == where)
                self.assertIn(f"rename-fields: {where} differs from 1Password's {old}: kit secret sync, then run again", self.said)
                self.assertEqual(self.fake.items, FakeOp().items)
                self.assertFalse(self.fake.argvs("item", "edit"), "not even the fields' edit")

    def test_each_copy_is_read_in_the_home_folder_never_the_temporary_one(self):
        elsewhere = tempfile.TemporaryDirectory()
        self.addCleanup(elsewhere.cleanup)
        with mock.patch.object(tempfile, "tempdir", elsewhere.name):
            self.assertEqual(self.main(), 0, self.output())
        reads = [a[a.index("--out-file") + 1] for a in self.fake.argvs("read")]
        self.assertTrue(reads)
        for read in reads:
            self.assertTrue(read.startswith(f"{self.home}/.rename-fields-"), read)
        self.assertEqual(list(self.home.glob(".rename-fields-*")), [], "the folder goes once it's done")
        self.assertEqual(list(Path(elsewhere.name).iterdir()), [])

    def test_running_again_changes_nothing(self):
        self.assertEqual(self.main(), 0, self.output())
        after = copy.deepcopy(self.fake.items)
        self.said.clear()
        self.fake.calls.clear()
        self.assertEqual(self.main(), 0, self.output())
        self.assertEqual(self.said[0], "Example Secrets (vault): 0 to change, 18 done already")
        self.assertEqual(self.fake.items, after)
        self.assertFalse(self.fake.argvs("item", "edit"))

    def test_a_failed_attach_says_how_to_finish_and_running_again_does(self):
        self.fake.fail_attach = True
        self.assertEqual(self.main(), 1)
        self.assertIn("~/.npmrc still holds what npmrc did: run again, which attaches it", self.output())
        self.fake.fail_attach = None
        self.said.clear()
        self.assertEqual(self.main(), 0, self.output())
        self.assertIn("  file    npm/npmrc, in neither name: attached from ~/.npmrc", self.said)
        self.assertEqual(self.value("npm/npmrc"), ATTACHED["a1"][0])

    def test_a_failed_attach_before_the_old_goes_leaves_the_old_as_it_was(self):
        self.fake.fail_attach = "tableplusconnection"
        self.assertEqual(self.main(), 1)
        self.assertIn("TablePlus/connections is as it was: run again", self.output())
        self.assertIsNotNone(rf.locate(self.doc(), "TablePlus/connections"))
        self.fake.fail_attach = None
        self.said.clear()
        self.assertEqual(self.main(), 0, self.output())
        self.assertEqual(self.value("TablePlus/connections.tableplusconnection"), ATTACHED["a3"][0])
        self.assertIsNone(rf.locate(self.doc(), "TablePlus/connections"))

    def test_a_failed_delete_after_attaching_says_to_delete_the_old(self):
        self.fake.fail_delete = "TablePlus"
        self.assertEqual(self.main(), 1)
        self.assertIn("TablePlus/connections.tableplusconnection is attached, and TablePlus/connections is still there: "
                      "delete TablePlus/connections in 1Password, then run again", self.output())
        self.assertEqual(self.value("TablePlus/connections.tableplusconnection"), ATTACHED["a3"][0])

    def test_reverse_puts_every_name_back(self):
        original = FakeOp()
        self.assertEqual(self.main(), 0, self.output())
        self.assertEqual(self.main("--reverse"), 0, self.output())
        self.assertEqual(self.said[-1], "Example Secrets holds its old names again")
        for r in rf.RENAMES:
            self.assertEqual(self.value(r.old), original.value(r.old), r.old)
            self.assertIsNone(rf.locate(self.doc(), r.new), r.new)
        self.assertIsNone(rf.locate(self.doc(), "Harvest/credentials.json"))
        self.assertIsNotNone(rf.locate(self.doc("Homelab"), "Mini/harvest"))

    def test_reverse_keeps_harvest_when_homelab_has_lost_its_own(self):
        self.assertEqual(self.main(), 0, self.output())
        lab = self.doc("Homelab")
        lab["fields"] = [f for f in lab["fields"] if f["label"] != "harvest"]
        self.assertEqual(self.main("--reverse"), 1)
        self.assertIn("Homelab holds no Mini/harvest, so Example Secrets' Harvest/credentials.json is the only copy: it's kept", self.output())


if __name__ == "__main__":
    unittest.main()
