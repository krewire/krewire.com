#!/usr/bin/env python3
"""Snapshot the krewire GitHub organization inventory for the MCP ecosystem
manifest drift check.

Writes JSON {"organization", "generated_at", "repositories": [{name, visibility,
archived, modules}]} where modules lists every directory holding a go.mod on the
default branch, or null when the tree is not readable with the current token
(private repositories in public CI). Requires the GitHub CLI (gh) logged in or
GH_TOKEN set.

Usage: scripts/py/ecosystem-inventory.py [-o inventory.json] [--org krewire]
Then:  KREWIRE_INVENTORY=inventory.json go test ./apps/mcp/... -run TestEcosystemInventory
"""
import argparse
import datetime
import json
import subprocess
import sys


def gh(*args):
    return subprocess.run(["gh", *args], check=True, capture_output=True, text=True).stdout


def modules_of(org, name, branch):
    try:
        out = gh("api", f"repos/{org}/{name}/git/trees/{branch}?recursive=1",
                 "--jq", '.tree[] | select(.type=="blob") | .path')
    except subprocess.CalledProcessError:
        return None
    mods = set()
    for path in out.splitlines():
        if path == "go.mod" or not path.endswith("/go.mod"):
            continue
        d = path[: -len("/go.mod")]
        parts = d.split("/")
        if any(p in ("testdata", "vendor", "node_modules") or p.startswith((".", "_")) for p in parts):
            continue
        mods.add(d)
    return sorted(mods)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("-o", "--output", default="-")
    ap.add_argument("--org", default="krewire")
    a = ap.parse_args()
    repos = json.loads(gh("repo", "list", a.org, "--limit", "500",
                          "--json", "name,visibility,isArchived,defaultBranchRef"))
    inv = {
        "organization": a.org,
        "generated_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "repositories": [],
    }
    for r in sorted(repos, key=lambda r: r["name"]):
        branch = (r.get("defaultBranchRef") or {}).get("name") or "HEAD"
        inv["repositories"].append({
            "name": r["name"],
            "visibility": r["visibility"].lower(),
            "archived": r["isArchived"],
            "modules": modules_of(a.org, r["name"], branch),
        })
    text = json.dumps(inv, indent=2) + "\n"
    if a.output == "-":
        sys.stdout.write(text)
    else:
        with open(a.output, "w") as f:
            f.write(text)


if __name__ == "__main__":
    main()
