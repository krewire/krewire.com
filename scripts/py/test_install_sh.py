"""Regression tests for public/scripts/install.sh release resolution and verification."""
import hashlib
import http.server
import json
import os
import platform
import subprocess
import tempfile
import threading
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
INSTALL_SH = os.path.join(ROOT, "apps", "web", "public", "scripts", "install.sh")


def current_platform():
    system = "linux" if platform.system() == "Linux" else "darwin"
    machine = platform.machine()
    arch = "arm64" if machine in ("arm64", "aarch64") else "amd64"
    return system, arch


def fake_binary(tag):
    return ("#!/bin/sh\n"
            'printf "krew mock %s\\n" "%s"\n' % (tag, tag)).encode()


class MockReleases(http.server.BaseHTTPRequestHandler):
    releases = []
    assets = {}

    def log_message(self, *args):
        pass

    def resolve(self):
        path = self.path.split("?", 1)[0]
        if path == "/repos/krewire/krew/releases/latest":
            stable = next((r for r in self.releases if not r["prerelease"]), None)
            return (200, json.dumps(stable).encode(), "application/json") if stable else (404, b"", "text/plain")
        if path.startswith("/repos/krewire/krew/releases/tags/"):
            tag = path.rsplit("/", 1)[-1]
            rel = next((r for r in self.releases if r["tag_name"] == tag), None)
            return (200, json.dumps(rel).encode(), "application/json") if rel else (404, b"", "text/plain")
        prefix = "/krewire/krew/releases/download/"
        if path.startswith(prefix):
            rel = path[len(prefix):]
            tag, _, name = rel.partition("/")
            if (tag, name) in self.assets:
                return 200, self.assets[(tag, name)], "application/octet-stream"
        return 404, b"", "text/plain"

    def serve(self, body=True):
        code, payload, ctype = self.resolve()
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        if body and payload:
            self.wfile.write(payload)

    def do_HEAD(self):
        self.serve(body=False)

    def do_GET(self):
        self.serve(body=True)


class InstallerTest(unittest.TestCase):
    def setUp(self):
        self.os_name, self.arch = current_platform()
        self.asset = "krew-%s-%s" % (self.os_name, self.arch)
        self.stable_tag = "v0.2.2"
        self.nightly_tag = "v0.3.0-nightly.20261216"
        self.payloads = {
            self.stable_tag: fake_binary(self.stable_tag),
            self.nightly_tag: fake_binary(self.nightly_tag),
        }
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), MockReleases)
        MockReleases.releases = [
            {"tag_name": self.nightly_tag, "prerelease": True},
            {"tag_name": self.stable_tag, "prerelease": False},
        ]
        MockReleases.assets = {}
        for tag, payload in self.payloads.items():
            MockReleases.assets[(tag, self.asset)] = payload
            entry = hashlib.sha256(payload).hexdigest() + "  " + self.asset
            MockReleases.assets[(tag, "SHA256SUMS")] = (entry + "\n").encode()
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        base = "http://127.0.0.1:%d" % self.server.server_address[1]
        self.env = os.environ.copy()
        self.env.update({
            "KREW_API_BASE": base,
            "KREW_DOWNLOAD_BASE": base,
            "PATH": os.environ.get("PATH", ""),
        })
        self.env.pop("KREW_VERSION", None)
        self.env.pop("KREW_CHANNEL", None)
        self.tmp = tempfile.TemporaryDirectory()
        self.install_dir = os.path.join(self.tmp.name, "bin")
        self.env["INSTALL_DIR"] = self.install_dir

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=5)
        self.tmp.cleanup()

    def run_installer(self, **extra_env):
        env = self.env.copy()
        env.update(extra_env)
        return subprocess.run(
            ["sh", INSTALL_SH], env=env, capture_output=True, text=True, timeout=60
        )

    def installed_bytes(self):
        with open(os.path.join(self.install_dir, "krew"), "rb") as f:
            return f.read()

    def test_default_uses_latest_stable_release(self):
        res = self.run_installer()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertIn("Release: v0.2.2 (stable)", res.stdout)
        self.assertEqual(self.installed_bytes(), self.payloads[self.stable_tag])
        self.assertTrue(os.path.islink(os.path.join(self.install_dir, "kiw")))

    def test_pinned_stable_version(self):
        res = self.run_installer(KREW_VERSION=self.stable_tag)
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertIn("Release: v0.2.2 (stable)", res.stdout)

    def test_pinned_prerelease_is_rejected(self):
        res = self.run_installer(KREW_VERSION=self.nightly_tag)
        self.assertNotEqual(res.returncode, 0)
        self.assertIn("not stable", res.stderr)
        self.assertFalse(os.path.exists(os.path.join(self.install_dir, "krew")))

    def test_checksum_mismatch_aborts(self):
        MockReleases.assets[(self.stable_tag, "SHA256SUMS")] = (
            ("0" * 64) + "  " + self.asset + "\n"
        ).encode()
        res = self.run_installer()
        self.assertNotEqual(res.returncode, 0)
        self.assertIn("Checksum MISMATCH", res.stderr)
        self.assertFalse(os.path.exists(os.path.join(self.install_dir, "krew")))

    def test_malformed_tag_is_rejected(self):
        res = self.run_installer(KREW_VERSION="v0.9.0; touch /tmp/pwned")
        self.assertNotEqual(res.returncode, 0)
        self.assertIn("Invalid KREW_VERSION", res.stderr)
        self.assertFalse(os.path.exists("/tmp/pwned"))


if __name__ == "__main__":
    unittest.main()
