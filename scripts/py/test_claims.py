"""Validates docs/claims/register.json (run: python3 -m unittest discover -s scripts/py -p 'test_*.py')."""
import datetime
import json
import os
import re
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
REGISTER = os.path.join(ROOT, "docs", "claims", "register.json")
REQUIRED = ("id", "claim", "category", "status", "pages", "scope", "verification", "evidence", "limitations", "last_verified", "tested_revision")


class ClaimRegister(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with open(REGISTER, encoding="utf-8") as f:
            cls.reg = json.load(f)

    def test_entries_are_complete(self):
        ids = set()
        for c in self.reg["claims"]:
            for k in REQUIRED:
                self.assertIn(k, c, f"{c.get('id')}: missing {k}")
            self.assertRegex(c["id"], r"^C-[A-Z0-9-]+$")
            self.assertNotIn(c["id"], ids, f"duplicate claim id {c['id']}")
            ids.add(c["id"])
            self.assertIn(c["status"], self.reg["statuses"], c["id"])
            when = datetime.date.fromisoformat(c["last_verified"])
            self.assertLessEqual(when, datetime.date.today(), f"{c['id']}: last_verified in the future")
            if c["status"].startswith("implemented"):
                self.assertTrue(c["evidence"], f"{c['id']}: implemented claims need evidence")

    def test_evidence_and_pages_exist(self):
        for c in self.reg["claims"]:
            for path in c["evidence"]:
                if not path.startswith("external:"):
                    self.assertTrue(os.path.exists(os.path.join(ROOT, path)), f"{c['id']}: evidence {path} does not exist")
            for page in c["pages"]:
                self.assertTrue(os.path.exists(os.path.join(ROOT, page)), f"{c['id']}: page {page} does not exist")
                m = re.match(r"content/en/(docs/.*)", page)
                if m:
                    self.assertTrue(os.path.exists(os.path.join(ROOT, "content", "id", m.group(1))), f"{c['id']}: {page} has no Indonesian page")

    def test_unverified_figures_are_qualified_in_docs(self):
        # Claims without published evidence must not be stated as guarantees.
        banned = [r"Guaranteed 100% backward compatible", r"Dijamin 100% kompatibel", r"rely 100% on Go", r"mengandalkan 100% pustaka",
                  r"Lean memory footprints \(10–30 MB\)", r"\(10–30 MB RAM\)"]
        for locale in ("en", "id"):
            base = os.path.join(ROOT, "content", locale, "docs")
            for dirpath, _, names in os.walk(base):
                for n in names:
                    if n.endswith(".md"):
                        text = open(os.path.join(dirpath, n), encoding="utf-8").read()
                        for pat in banned:
                            self.assertIsNone(re.search(pat, text), f"{os.path.join(dirpath, n)}: unqualified claim {pat!r}")


if __name__ == "__main__":
    unittest.main()
