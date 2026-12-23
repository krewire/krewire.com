#!/usr/bin/env python3
"""End-to-end smoke test for the remote Krewire MCP server (minimal dependency).

Local (CI):    scripts/py/mcp-smoke.py --binary ./krewire-mcp-server --docs content
Deployed:      scripts/py/mcp-smoke.py --url https://krewire.com/mcp

Checks readiness, initialize, tools/list against the golden contract,
get_doc in English and Indonesian (the krewire.com#33 regression), search,
an explicit not_found error, and one request/response round trip over SSE.
Deterministic suites live in `go test`; this verifies a running server.
"""
import argparse
import json
import os
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
GOLDEN = os.path.join(ROOT, "mcp", "mcp", "testdata", "contract", "catalog.json")
HEADERS = {"Content-Type": "application/json", "User-Agent": "krewire-mcp-smoke/1"}
failures = []


def check(ok, msg):
    print(("  ✓ " if ok else "  ✗ ") + msg)
    if not ok:
        failures.append(msg)


def http(method, url, body=None, timeout=15):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers=HEADERS)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def rpc(base, method, params=None, rid=1):
    msg = {"jsonrpc": "2.0", "id": rid, "method": method}
    if params is not None:
        msg["params"] = params
    status, body = http("POST", base + "/message", msg)
    if status != 200:
        raise RuntimeError(f"{method}: HTTP {status}: {body[:200]!r}")
    return json.loads(body)


def call(base, name, args):
    res = rpc(base, "tools/call", {"name": name, "arguments": args})["result"]
    if not isinstance(res.get("structuredContent"), dict):
        res["structuredContent"] = {}  # pre-contract servers returned arrays
    return res


def sse_round_trip(base):
    host_base = base.split("/mcp")[0]
    req = urllib.request.Request(base + "/sse", headers={"Accept": "text/event-stream", "User-Agent": HEADERS["User-Agent"]})
    with urllib.request.urlopen(req, timeout=20) as stream:
        def next_event():
            ev = {}
            while True:
                line = stream.readline().decode().rstrip("\r\n")
                if line == "":
                    if ev:
                        return ev
                    continue
                if line.startswith(":"):
                    continue
                key, _, val = line.partition(": ")
                ev[key] = val
        ep = next_event()
        check(ep.get("event") == "endpoint" and "sessionId=" in ep.get("data", ""), "SSE endpoint event")
        status, _ = http("POST", host_base + ep["data"], {"jsonrpc": "2.0", "id": 42, "method": "ping"})
        check(status == 202, f"SSE POST accepted (HTTP {status})")
        msg = next_event()
        check(msg.get("event") == "message" and json.loads(msg["data"]).get("id") == 42, "SSE delivered the response")


def smoke(base):
    print(f"▶ MCP smoke test against {base}")
    status, body = http("GET", base + "/ready")
    try:
        ready = json.loads(body)
    except ValueError:
        ready = {}
    check(status == 200 and ready.get("ready") is True, f"/ready answers 200 with ready=true (HTTP {status}, docs={ready.get('docs', {}).get('status')})")

    init = rpc(base, "initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "smoke", "version": "1"}})
    check(init.get("result", {}).get("protocolVersion") == "2025-06-18", "initialize negotiates 2025-06-18")

    tools = {t["name"] for t in rpc(base, "tools/list")["result"]["tools"]}
    with open(GOLDEN) as f:
        golden = {t["name"] for t in json.load(f)["tools"]}
    check(tools == golden, f"tools/list matches the golden contract ({len(tools)} tools; missing={sorted(golden - tools)} extra={sorted(tools - golden)})")

    for locale in ("en", "id"):
        for path in ("02-getting-started/08-mcp-server", "getting-started/mcp-server"):
            r = call(base, "get_doc", {"path": path, "locale": locale})
            doc = r.get("structuredContent") or {}
            ok = not r.get("isError") and all(doc.get(k) for k in ("path", "locale", "title", "content", "url")) and doc.get("locale") == locale
            check(ok, f"get_doc {path} [{locale}] returns a complete document")

    r = call(base, "search_docs", {"query": "mcp server", "limit": 3})
    check(not r.get("isError") and (r.get("structuredContent") or {}).get("count", 0) >= 1, "search_docs finds the MCP guide")

    r = call(base, "get_doc", {"path": "getting-started/does-not-exist"})
    cat = ((r.get("structuredContent") or {}).get("error") or {}).get("category")
    check(r.get("isError") is True and cat == "not_found", "unknown document is an explicit not_found error")

    sse_round_trip(base)


def free_port():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
    s.close()
    return port


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--url", help="base URL of a running server, e.g. https://krewire.com/mcp")
    ap.add_argument("--binary", help="krewire-mcp-server binary to launch locally")
    ap.add_argument("--docs", default=os.path.join(ROOT, "content"), help="content directory for --binary")
    a = ap.parse_args()
    proc = None
    base = (a.url or "").rstrip("/")
    if a.binary:
        port = free_port()
        proc = subprocess.Popen([a.binary, "-host", "127.0.0.1", "-port", str(port), "-docs", a.docs])
        base = f"http://127.0.0.1:{port}/mcp"
        for _ in range(100):
            try:
                if http("GET", base + "/health", timeout=1)[0] == 200:
                    break
            except OSError:
                pass
            if proc.poll() is not None:
                sys.exit(f"✗ server exited with {proc.returncode}")
            time.sleep(0.1)
    if not base:
        sys.exit("either --url or --binary is required")
    try:
        smoke(base)
    except Exception as e:  # noqa: BLE001 - report any failure as a smoke failure
        failures.append(repr(e))
        print(f"  ✗ {e!r}")
    finally:
        if proc:
            proc.terminate()
            proc.wait(timeout=10)
    if failures:
        sys.exit(f"✗ MCP smoke test failed ({len(failures)} checks)")
    print("✓ MCP smoke test passed")


if __name__ == "__main__":
    main()
