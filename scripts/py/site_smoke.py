#!/usr/bin/env python3
"""Deterministic build, route, link, locale, and sitemap smoke tests for the krewire.com portal.

Usage:
  scripts/py/site_smoke.py                      # copy the checkout to a temp dir, `krew build`, check
  scripts/py/site_smoke.py --build-dir DIR      # check an existing build output
  scripts/py/site_smoke.py --determinism        # also build twice and compare normalized outputs
  scripts/py/site_smoke.py --update-manifest    # rewrite tests/site/manifest.json after review

The documentation (and its English/Indonesian routes and search index) moved to
https://docs.krewire.com, built from content/ of krewire/krewire; this repository
only builds the portal pages under pages/. Checks (stdlib only):
  routes   every page source in pages/ is generated; route and asset manifest matches
           tests/site/manifest.json
  links    every internal href/src resolves like nginx try_files ($uri $uri.html $uri/index.html)
           plus the locale redirects of docker/nginx.conf, every #fragment exists in its target,
           versioned assets carry their sha256 prefix, canonical/og:url values match the page
           route, 404.html loads the clean-URL fallback; links into the retired /docs and
           /id/docs trees are reported with their docs.krewire.com replacement
  locales  every page with a language switch has an /id<route> redirect in docker/nginx.conf that
           lands on a generated page (the Krewire UI switch navigates to /id<route>)
  sitemap  every sitemap.xml URL resolves and every indexable portal route is listed
Exit status is non-zero when any check fails; every failure is printed as one diagnostic line.
"""
import argparse
import hashlib
import html.parser
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
MANIFEST = os.path.join(ROOT, "tests", "site", "manifest.json")
PAGES = os.path.join(ROOT, "pages")
SITE = "https://krewire.com"
DOCS_SITE = "https://docs.krewire.com"
NGINX_CONF = os.path.join(ROOT, "docker", "nginx.conf")
# Pages that are not indexed (sitemap) and need no locale redirect.
UNLISTED = {"/404"}
UNLISTED_PREFIXES = ("/ui/preview/",)
# Redirects served by docker/nginx.conf for portal pages that exist in one language only and
# are translated client-side. Keep in sync with docker/nginx.conf and scripts/js/browser-smoke.mjs.
LOCALE_FALLBACKS = {"/id": "/", "/id/mcp": "/mcp", "/id/cloud": "/cloud", "/id/dash": "/dash",
                    "/id/ui/playground": "/ui/playground"}
# Accepted, documented deviations. Each entry is (check, substring of the diagnostic, reason).
# Anything not listed fails the run, so new regressions are never hidden.
KNOWN_ISSUES = []


class Report:
    def __init__(self):
        self.errors, self.known = [], []

    def error(self, check, msg):
        for kcheck, needle, reason in KNOWN_ISSUES:
            if kcheck == check and needle in msg:
                if (needle, reason) not in self.known:
                    self.known.append((needle, reason))
                return
        self.errors.append(f"[{check}] {msg}")

    def ok(self):
        return not self.errors


# ── sources ─────────────────────────────────────────────────────────────────

def route_of_source(rel):
    """pages-relative .kiw path -> route, like the krew static site generator."""
    rel = rel.replace(os.sep, "/")[: -len(".kiw")]
    if rel == "index":
        return "/"
    if rel.endswith("/index"):
        rel = rel[: -len("/index")]
    return "/" + rel


def source_routes(pages_dir=PAGES):
    routes = set()
    for dirpath, _, names in os.walk(pages_dir):
        for n in names:
            if n.endswith(".kiw"):
                routes.add(route_of_source(os.path.relpath(os.path.join(dirpath, n), pages_dir)))
    return routes


def indexable(route):
    return route not in UNLISTED and not route.startswith(UNLISTED_PREFIXES)


# ── build output ────────────────────────────────────────────────────────────

class PageParser(html.parser.HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.refs, self.ids, self.meta = [], set(), {}
        self.lang_switch = False

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        for key in ("id", "name"):
            if a.get(key):
                self.ids.add(a[key])
        for key in ("href", "src"):
            if a.get(key):
                self.refs.append((tag, key, a[key]))
        if "data-lang-toggle" in a:
            self.lang_switch = True
        if tag == "link" and a.get("rel") == "canonical":
            self.meta["canonical"] = a.get("href")
        if tag == "meta" and a.get("property") == "og:url":
            self.meta["og:url"] = a.get("content")


def resolve(build, path):
    """nginx try_files $uri $uri.html $uri/index.html; returns the file path or None."""
    path = LOCALE_FALLBACKS.get(path.rstrip("/") or "/", path)
    rel = path.lstrip("/")
    for cand in (rel, rel + ".html", os.path.join(rel, "index.html")):
        full = os.path.join(build, cand) if cand else None
        if full and os.path.isfile(full):
            return full
    if rel == "":
        return os.path.join(build, "index.html") if os.path.isfile(os.path.join(build, "index.html")) else None
    return None


def route_of(build, html_file):
    rel = os.path.relpath(html_file, build).replace(os.sep, "/")[:-5]
    if rel == "index":
        return "/"
    if rel.endswith("/index"):
        rel = rel[: -len("/index")]
    return "/" + rel


def scan_pages(build):
    pages = {}
    for dirpath, _, names in os.walk(build):
        for n in names:
            if n.endswith(".html"):
                full = os.path.join(dirpath, n)
                p = PageParser()
                with open(full, encoding="utf-8", errors="replace") as f:
                    p.feed(f.read())
                pages[full] = p
    return pages


def check_routes(build, expected, pages, rep):
    generated = {route_of(build, f) for f in pages}
    for r in sorted(expected - generated):
        rep.error("routes", f"expected route {r} was not generated")
    return generated


def manifest_of(build, generated):
    assets = []
    for dirpath, _, names in os.walk(build):
        for n in names:
            if not n.endswith(".html"):
                assets.append(os.path.relpath(os.path.join(dirpath, n), build).replace(os.sep, "/"))
    return {"routes": sorted(generated), "assets": sorted(assets)}


def check_manifest(manifest, rep, update):
    if update:
        os.makedirs(os.path.dirname(MANIFEST), exist_ok=True)
        with open(MANIFEST, "w") as f:
            json.dump(manifest, f, indent=1)
            f.write("\n")
        print(f"wrote {os.path.relpath(MANIFEST, ROOT)}")
        return
    try:
        with open(MANIFEST) as f:
            golden = json.load(f)
    except FileNotFoundError:
        rep.error("manifest", "tests/site/manifest.json is missing; run with --update-manifest")
        return
    for kind in ("routes", "assets"):
        want, got = set(golden[kind]), set(manifest[kind])
        for x in sorted(want - got):
            rep.error("manifest", f"{kind[:-1]} {x} disappeared from the build")
        for x in sorted(got - want):
            rep.error("manifest", f"new {kind[:-1]} {x} is not in tests/site/manifest.json (review, then --update-manifest)")


def docs_replacement(target):
    """/docs/<path> or /id/docs/<path> -> the matching https://docs.krewire.com URL, else None."""
    m = re.match(r"^/(id/)?docs(/.*)?$", target)
    if not m:
        return None
    return DOCS_SITE + ("/id" if m.group(1) else "") + (m.group(2) or "")


def check_links(build, pages, rep):
    ids_by_file = {f: p.ids for f, p in pages.items()}
    sha_cache = {}
    for f, p in sorted(pages.items()):
        page = os.path.relpath(f, build)
        route = route_of(build, f)
        for key in ("canonical", "og:url"):
            v = p.meta.get(key)
            if v and v.rstrip("/") != (SITE + route).rstrip("/"):
                rep.error("links", f"{page}: {key} {v} does not match route {route}")
        for tag, attr, ref in p.refs:
            if ref.startswith(("http:", "https:", "mailto:", "tel:", "data:", "javascript:", "//")):
                continue
            target, _, frag = ref.partition("#")
            target, _, query = target.partition("?")
            if not target:  # same-page fragment
                tfile = f
            elif not target.startswith("/"):
                continue  # relative references are not used by the generator
            else:
                tfile = resolve(build, target)
                if tfile is None:
                    hint = docs_replacement(target)
                    hint = f" (documentation moved: use {hint})" if hint else ""
                    rep.error("links", f"{page}: <{tag} {attr}=\"{ref}\"> does not resolve{hint}")
                    continue
            if frag and tfile.endswith(".html") and frag not in ids_by_file.get(tfile, set()):
                rep.error("links", f"{page}: fragment #{frag} not found in {os.path.relpath(tfile, build)}")
            m = re.search(r"(?:^|&)v=([0-9a-f]+)", query)
            if m:
                if tfile not in sha_cache:
                    with open(tfile, "rb") as fh:
                        sha_cache[tfile] = hashlib.sha256(fh.read()).hexdigest()
                if not sha_cache[tfile].startswith(m.group(1)):
                    rep.error("links", f"{page}: {ref} version does not match the content hash of {os.path.relpath(tfile, build)}")
    p404 = os.path.join(build, "404.html")
    if not os.path.isfile(p404):
        rep.error("links", "404.html is missing")
    elif "404-redirect.js" not in open(p404, encoding="utf-8").read():
        rep.error("links", "404.html does not load the clean-URL fallback /404-redirect.js")
    elif not os.path.isfile(os.path.join(build, "404-redirect.js")):
        rep.error("links", "404-redirect.js is missing")


NGINX_REDIRECT = re.compile(r"location\s+~\s+(\S+)\s*\{\s*return\s+30[12]\s+(\S+?);\s*\}")


def nginx_redirect(conf, path):
    """Target of the first regex `location ~ RE { return 302 TARGET; }` matching path, else None."""
    for regex, target in NGINX_REDIRECT.findall(conf):
        m = re.match(regex, path)
        if m:
            return re.sub(r"\$(\d)", lambda g: m.group(int(g.group(1))) or "", target)
    return None


def check_locales(build, pages, rep, conf=None):
    if conf is None:
        conf = open(NGINX_CONF, encoding="utf-8").read() if os.path.isfile(NGINX_CONF) else ""
    for src, dst in sorted(LOCALE_FALLBACKS.items()):
        for variant in (src, src + "/"):
            got = nginx_redirect(conf, variant)
            if got != dst:
                rep.error("locales", f"docker/nginx.conf redirects {variant} to {got}, want {dst}")
        if resolve(build, dst) is None:
            rep.error("locales", f"locale fallback {src} -> {dst} lands on a page that was not generated")
    fallback_of = {dst: src for src, dst in LOCALE_FALLBACKS.items()}
    for f, p in sorted(pages.items()):
        route = route_of(build, f)
        if p.lang_switch and route not in fallback_of:
            want = "/id" + (route if route != "/" else "")
            rep.error("locales", f"{os.path.relpath(f, build)}: the language switch navigates to {want}, "
                                 f"which has no locale fallback (add it to docker/nginx.conf and LOCALE_FALLBACKS)")


def check_sitemap(build, generated, rep):
    path = os.path.join(build, "sitemap.xml")
    if not os.path.isfile(path):
        rep.error("sitemap", "sitemap.xml is missing")
        return
    try:
        root = ET.parse(path).getroot()
    except ET.ParseError as e:
        rep.error("sitemap", f"sitemap.xml is not well-formed XML: {e}")
        return
    locs = [el.text.strip() for el in root.iter() if el.tag.endswith("}loc") or el.tag == "loc"]
    seen = set()
    for loc in locs:
        if loc in seen:
            rep.error("sitemap", f"duplicate URL {loc}")
        seen.add(loc)
        if not loc.startswith(SITE + "/"):
            rep.error("sitemap", f"{loc} is not a {SITE} URL")
            continue
        route = "/" + loc[len(SITE) + 1:]
        target = route.rstrip("/") or "/"
        if resolve(build, target) is None:
            hint = docs_replacement(target)
            rep.error("sitemap", f"{loc} does not resolve" + (f" (documentation moved: {hint})" if hint else ""))
    listed = {("/" + l[len(SITE) + 1:]).rstrip("/") or "/" for l in locs if l.startswith(SITE + "/")}
    for r in sorted(r for r in generated if indexable(r)):
        if r not in listed:
            rep.error("sitemap", f"route {r} is not listed in sitemap.xml")


# ── build orchestration ─────────────────────────────────────────────────────

def clean_copy(dest):
    """Copy tracked and untracked-but-not-ignored files (a clean checkout of the worktree)."""
    out = subprocess.run(["git", "-C", ROOT, "ls-files", "-z", "-co", "--exclude-standard"], check=True, capture_output=True).stdout
    for rel in filter(None, out.decode().split("\0")):
        src = os.path.join(ROOT, rel)
        if os.path.isfile(src):
            os.makedirs(os.path.dirname(os.path.join(dest, rel)), exist_ok=True)
            shutil.copy2(src, os.path.join(dest, rel))


def krew_build(work):
    # Build in an isolated copy of the checkout so stale local output cannot leak in.
    clean_copy(work)
    r = subprocess.run(["krew", "build"], cwd=work, capture_output=True, text=True)
    if r.returncode != 0:
        sys.exit(f"✗ krew build failed:\n{r.stdout[-2000:]}\n{r.stderr[-2000:]}")
    return os.path.join(work, ".krewire", "build")


def normalized_digest(build):
    h = hashlib.sha256()
    for dirpath, _, names in sorted(os.walk(build)):
        for n in sorted(names):
            full = os.path.join(dirpath, n)
            data = open(full, "rb").read()
            if n == "search-index.json":
                d = json.loads(data)
                d.pop("generated_at", None)
                data = json.dumps(d, sort_keys=True).encode()
            h.update(os.path.relpath(full, build).encode() + b"\0" + data)
    return h.hexdigest()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--build-dir")
    ap.add_argument("--determinism", action="store_true")
    ap.add_argument("--update-manifest", action="store_true")
    a = ap.parse_args()

    rep = Report()
    tmp = None
    build = a.build_dir
    if not build:
        tmp = tempfile.mkdtemp(prefix="krewire-site-")
        build = krew_build(os.path.join(tmp, "a"))
        print(f"▶ built clean checkout in {build}")
    pages = scan_pages(build)
    generated = check_routes(build, source_routes(), pages, rep)
    check_manifest(manifest_of(build, generated), rep, a.update_manifest)
    check_links(build, pages, rep)
    check_locales(build, pages, rep)
    check_sitemap(build, generated, rep)
    if a.determinism:
        other = krew_build(os.path.join(tmp or tempfile.mkdtemp(prefix="krewire-site-"), "b"))
        if normalized_digest(build) != normalized_digest(other):
            rep.error("determinism", "two clean builds differ after normalizing search-index generated_at")
    print(f"▶ checked {len(pages)} pages, {len(generated)} routes, {len(LOCALE_FALLBACKS)} locale fallbacks")
    if tmp:
        shutil.rmtree(tmp, ignore_errors=True)
    for needle, reason in rep.known:
        print(f"  ⚠ known issue: {needle} ({reason})")
    for e in rep.errors:
        print("  ✗ " + e)
    if not rep.ok():
        sys.exit(f"✗ site smoke failed with {len(rep.errors)} diagnostics")
    print("✓ site smoke passed")


if __name__ == "__main__":
    main()
