"""Invalid build fixtures must produce actionable diagnostics (run: python3 -m unittest discover -s scripts/py)."""
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import site_smoke as s  # noqa: E402

NGINX_OK = """
    location ~ ^/id(?:/(mcp|cloud|dash|ui/playground))?/?$ {
        return 302 /$1;
    }
"""
NGINX_OLD = """
    location ~ ^/id/(mcp|ui/playground)/?$ {
        return 302 /$1;
    }
"""


def write(root, rel, text):
    p = os.path.join(root, rel)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "w", encoding="utf-8") as f:
        f.write(text)


def portal(b, switch='<button data-lang-toggle=""></button>'):
    for rel in ("index.html", "mcp.html", "cloud.html", "dash.html", "ui/playground.html"):
        write(b, rel, switch)


class Sources(unittest.TestCase):
    def test_source_routes_follow_file_based_routing(self):
        with tempfile.TemporaryDirectory() as d:
            for rel in ("index.kiw", "mcp.kiw", "dash/index.kiw", "ui/preview/button.kiw", "ui/notes.txt"):
                write(d, rel, "")
            self.assertEqual(s.source_routes(d), {"/", "/mcp", "/dash", "/ui/preview/button"})


class OutputChecks(unittest.TestCase):
    def test_links_assets_and_fragments(self):
        with tempfile.TemporaryDirectory() as b:
            write(b, "assets/a.css", "body{}")
            write(b, "404.html", '<script src="/404-redirect.js"></script>')
            write(b, "404-redirect.js", "")
            write(b, "mcp.html", '<h2 id="here">x</h2>')
            write(b, "index.html", '<link rel="canonical" href="https://krewire.com/">'
                  '<link href="/assets/a.css?v=deadbeef"><a href="/mcp#here">ok</a>'
                  '<a href="/mcp#gone">bad frag</a><a href="/missing">bad</a><img src="/img/none.png">'
                  '<a href="/id/docs/workloads/app">moved</a><a href="/id/mcp">fallback</a>')
            rep = s.Report()
            s.check_links(b, s.scan_pages(b), rep)
            out = "\n".join(rep.errors)
            self.assertIn('href="/missing"> does not resolve', out)
            self.assertIn('src="/img/none.png"> does not resolve', out)
            self.assertIn("fragment #gone not found", out)
            self.assertIn("version does not match the content hash", out)
            self.assertIn("documentation moved: use https://docs.krewire.com/id/workloads/app", out)
            self.assertNotIn("#here", out)
            self.assertNotIn('"/id/mcp"', out)

    def test_canonical_must_match_route(self):
        with tempfile.TemporaryDirectory() as b:
            write(b, "404.html", '<script src="/404-redirect.js"></script>')
            write(b, "404-redirect.js", "")
            write(b, "dash.html", '<link rel="canonical" href="https://krewire.com/">'
                  '<meta property="og:url" content="https://krewire.com/dash">')
            rep = s.Report()
            s.check_links(b, s.scan_pages(b), rep)
            out = "\n".join(rep.errors)
            self.assertIn("dash.html: canonical https://krewire.com/ does not match route /dash", out)
            self.assertNotIn("og:url", out)

    def test_missing_route_is_reported(self):
        with tempfile.TemporaryDirectory() as b:
            write(b, "index.html", "")
            rep = s.Report()
            s.check_routes(b, {"/", "/mcp"}, s.scan_pages(b), rep)
            self.assertIn("expected route /mcp was not generated", "\n".join(rep.errors))


class Locales(unittest.TestCase):
    def test_current_fallbacks_pass(self):
        with tempfile.TemporaryDirectory() as b:
            portal(b)
            rep = s.Report()
            s.check_locales(b, s.scan_pages(b), rep, conf=NGINX_OK)
            self.assertEqual(rep.errors, [])

    def test_missing_nginx_redirect_is_reported(self):
        with tempfile.TemporaryDirectory() as b:
            portal(b)
            rep = s.Report()
            s.check_locales(b, s.scan_pages(b), rep, conf=NGINX_OLD)
            out = "\n".join(rep.errors)
            self.assertIn("redirects /id/dash to None, want /dash", out)
            self.assertIn("redirects /id to None, want /", out)
            self.assertNotIn("/id/mcp to", out)

    def test_language_switch_without_fallback_is_reported(self):
        with tempfile.TemporaryDirectory() as b:
            portal(b)
            write(b, "pricing.html", '<button data-lang-toggle=""></button>')
            rep = s.Report()
            s.check_locales(b, s.scan_pages(b), rep, conf=NGINX_OK)
            self.assertIn("pricing.html: the language switch navigates to /id/pricing", "\n".join(rep.errors))

    def test_nginx_redirect_substitutes_groups(self):
        self.assertEqual(s.nginx_redirect(NGINX_OK, "/id/ui/playground/"), "/ui/playground")
        self.assertEqual(s.nginx_redirect(NGINX_OK, "/id"), "/")
        self.assertIsNone(s.nginx_redirect(NGINX_OK, "/id/docs/quickstart"))


class Sitemap(unittest.TestCase):
    def test_unresolvable_and_unlisted_routes(self):
        with tempfile.TemporaryDirectory() as b:
            write(b, "index.html", "")
            write(b, "mcp.html", "")
            write(b, "404.html", "")
            write(b, "sitemap.xml", '<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">'
                  "<url><loc>https://krewire.com/</loc></url>"
                  "<url><loc>https://krewire.com/docs/cli-reference</loc></url></urlset>")
            rep = s.Report()
            s.check_sitemap(b, {"/", "/mcp", "/404"}, rep)
            out = "\n".join(rep.errors)
            self.assertIn("https://krewire.com/docs/cli-reference does not resolve "
                          "(documentation moved: https://docs.krewire.com/cli-reference)", out)
            self.assertIn("route /mcp is not listed in sitemap.xml", out)
            self.assertNotIn("/404", out)


if __name__ == "__main__":
    unittest.main()
