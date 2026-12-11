#!/usr/bin/env node
// Headless browser smoke tests for the built krewire.com portal.
//
//   node --experimental-websocket scripts/js/browser-smoke.mjs [build-dir]
//
// No npm dependencies: a Chromium-based browser is driven over the Chrome
// DevTools Protocol using Node's built-in WebSocket and http modules. The build
// is served with the same clean-URL rules as docker/nginx.conf.
//
// Browser lookup: $CHROME_BIN, Playwright's chrome-headless-shell/chromium cache,
// then common system installs. When none is found the suite prints SKIP and exits 0,
// unless REQUIRE_BROWSER=1 (CI sets it), in which case it fails.
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";

const ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), "..", "..");
const BUILD = path.resolve(process.argv[2] || path.join(ROOT, ".krewire", "build"));
const LOCALE_FALLBACKS = { "/id/mcp": "/mcp", "/id/ui/playground": "/ui/playground" };
const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".json": "application/json",
  ".svg": "image/svg+xml", ".png": "image/png", ".ico": "image/x-icon", ".webmanifest": "application/manifest+json" };

if (typeof WebSocket === "undefined") {
  console.error("✗ WebSocket is unavailable: run with `node --experimental-websocket` (Node 20) or Node >= 22");
  process.exit(1);
}

function findBrowser() {
  if (process.env.CHROME_BIN) return fs.existsSync(process.env.CHROME_BIN) ? process.env.CHROME_BIN : null;
  const home = os.homedir();
  const caches = [path.join(home, "Library", "Caches", "ms-playwright"), path.join(home, ".cache", "ms-playwright")];
  for (const c of caches) {
    if (!fs.existsSync(c)) continue;
    for (const d of fs.readdirSync(c).sort().reverse()) {
      for (const rel of ["chrome-headless-shell-mac-arm64/chrome-headless-shell", "chrome-headless-shell-mac-x64/chrome-headless-shell",
        "chrome-headless-shell-linux64/chrome-headless-shell", "chrome-linux/chrome",
        "chrome-mac/Chromium.app/Contents/MacOS/Chromium"]) {
        const p = path.join(c, d, rel);
        if (fs.existsSync(p)) return p;
      }
    }
  }
  for (const p of ["/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser",
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"]) {
    if (fs.existsSync(p)) return p;
  }
  return null;
}

function serve(root) {
  const server = http.createServer((req, res) => {
    let p = decodeURIComponent(new URL(req.url, "http://x").pathname);
    if (LOCALE_FALLBACKS[p.replace(/\/$/, "")]) {
      res.writeHead(302, { Location: LOCALE_FALLBACKS[p.replace(/\/$/, "")] });
      return res.end();
    }
    const rel = path.normalize(p).replace(/^(\.\.[/\\])+/, "").replace(/^[/\\]/, "");
    for (const cand of [rel, rel + ".html", path.join(rel, "index.html")]) {
      const f = path.join(root, cand);
      if (f.startsWith(root) && fs.existsSync(f) && fs.statSync(f).isFile()) {
        res.writeHead(200, { "Content-Type": TYPES[path.extname(f)] || "application/octet-stream" });
        return fs.createReadStream(f).pipe(res);
      }
    }
    res.writeHead(404, { "Content-Type": TYPES[".html"] });
    fs.createReadStream(path.join(root, "404.html")).pipe(res);
  });
  return new Promise((resolve) => server.listen(0, "127.0.0.1", () => resolve(server)));
}

class CDP {
  constructor(ws) {
    this.ws = ws; this.id = 0; this.pending = new Map(); this.listeners = [];
    ws.onmessage = (ev) => {
      const msg = JSON.parse(ev.data);
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result);
      } else if (msg.method) {
        for (const l of this.listeners) l(msg);
      }
    };
  }
  send(method, params = {}, sessionId) {
    const id = ++this.id;
    this.ws.send(JSON.stringify({ id, method, params, sessionId }));
    return new Promise((resolve, reject) => this.pending.set(id, { resolve, reject }));
  }
  waitFor(pred, ms = 10000) {
    return new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error("timeout waiting for CDP event")), ms);
      const l = (m) => { if (pred(m)) { clearTimeout(t); this.listeners = this.listeners.filter((x) => x !== l); resolve(m); } };
      this.listeners.push(l);
    });
  }
}

async function launch(bin) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "krewire-browser-"));
  const proc = spawn(bin, ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${dir}`, "--no-first-run",
    "--no-default-browser-check", "--disable-gpu", "--disable-extensions", "--no-sandbox", "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
  const wsURL = await new Promise((resolve, reject) => {
    let buf = "";
    const t = setTimeout(() => reject(new Error("browser did not expose a DevTools endpoint")), 20000);
    proc.stderr.on("data", (d) => {
      buf += d;
      const m = buf.match(/DevTools listening on (ws:\/\/\S+)/);
      if (m) { clearTimeout(t); resolve(m[1]); }
    });
    proc.on("exit", (c) => reject(new Error(`browser exited with ${c}`)));
  });
  const ws = new WebSocket(wsURL);
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  return { proc, cdp: new CDP(ws), dir };
}

const failures = [];
let passed = 0;
function check(ok, msg) {
  console.log((ok ? "  ✓ " : "  ✗ ") + msg);
  ok ? passed++ : failures.push(msg);
}

async function newPage(cdp, { width, height, mobile = false, js = true, block = [] }) {
  const { targetId } = await cdp.send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await cdp.send("Target.attachToTarget", { targetId, flatten: true });
  const s = (m, p) => cdp.send(m, p, sessionId);
  const errors = [];
  cdp.listeners.push((m) => {
    if (m.sessionId === sessionId && m.method === "Runtime.exceptionThrown") errors.push(m.params.exceptionDetails.text + " " + (m.params.exceptionDetails.exception?.description || ""));
  });
  await s("Page.enable"); await s("Runtime.enable"); await s("Network.enable");
  await s("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile });
  if (!js) await s("Emulation.setScriptExecutionDisabled", { value: true });
  if (block.length) await s("Network.setBlockedURLs", { urls: block });
  const page = {
    errors,
    async goto(url) {
      const loaded = cdp.waitFor((m) => m.sessionId === sessionId && m.method === "Page.loadEventFired", 15000);
      await s("Page.navigate", { url });
      await loaded;
      await new Promise((r) => setTimeout(r, 150));
    },
    async eval(expr) {
      const r = await s("Runtime.evaluate", { expression: expr, returnByValue: true, awaitPromise: true });
      if (r.exceptionDetails) throw new Error(r.exceptionDetails.text + ": " + expr);
      return r.result.value;
    },
    async waitUntil(expr, ms = 5000) {
      const end = Date.now() + ms;
      while (Date.now() < end) {
        try { if (await page.eval(expr)) return true; } catch { /* page navigating */ }
        await new Promise((r) => setTimeout(r, 50));
      }
      return false;
    },
    async content() {
      const { root } = await s("DOM.getDocument", { depth: 0 });
      return (await s("DOM.getOuterHTML", { nodeId: root.nodeId })).outerHTML;
    },
    close: () => cdp.send("Target.closeTarget", { targetId }),
  };
  return page;
}

async function run(cdp, base) {
  for (const vp of [{ name: "desktop", width: 1280, height: 800 }, { name: "mobile", width: 390, height: 844, mobile: true }]) {
    console.log(`▶ ${vp.name} ${vp.width}x${vp.height}`);
    const p = await newPage(cdp, vp);

    await p.goto(base + "/");
    check(await p.eval("!!document.querySelector('h1') && document.title.length > 0"), `${vp.name}: landing page renders a title and h1`);
    const before = await p.eval("window.krewireTheme.get()");
    await p.eval("document.querySelector('[data-theme-toggle]').click()");
    const after = await p.eval("window.krewireTheme.get()");
    check(before !== after && (await p.eval(`document.documentElement.classList.contains('dark') === (${JSON.stringify(after)} === 'dark')`)),
      `${vp.name}: theme switch toggles ${before} -> ${after}`);
    await p.goto(base + "/");
    check((await p.eval("window.krewireTheme.get()")) === after, `${vp.name}: theme choice persists across navigation`);

    await p.goto(base + "/docs/getting-started/quickstart");
    check(await p.eval("document.querySelector('h1') && /quickstart/i.test(document.querySelector('h1').textContent)"), `${vp.name}: docs page renders`);
    if (vp.mobile) {
      await p.eval("document.getElementById('sidebar-toggle').click()");
      check(await p.waitUntil("document.documentElement.classList.contains('sidebar-open')"), "mobile: sidebar drawer opens from the toggle");
      await p.eval("document.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape'}))");
      check(await p.waitUntil("!document.documentElement.classList.contains('sidebar-open')"), "mobile: Escape closes the sidebar drawer");
    }
    // Chapter search (TOC filter): query, select the result, return.
    await p.eval("(() => { const i = document.getElementById('toc-search'); i.value = 'model context'; i.dispatchEvent(new Event('input', {bubbles: true})); })()");
    const visible = await p.eval(`[...document.querySelectorAll('#sidebar-toc a')].filter(a => a.offsetParent !== null).map(a => a.getAttribute('href'))`);
    check(visible.includes("/docs/getting-started/mcp-server"), `${vp.name}: chapter search shows the MCP guide (${visible.length} visible)`);
    check(!visible.includes("/docs/workloads/app"), `${vp.name}: chapter search hides unrelated chapters`);
    await p.eval("(() => { const i = document.getElementById('toc-search'); i.value = 'zzqqxx'; i.dispatchEvent(new Event('input', {bubbles: true})); })()");
    check((await p.eval(`[...document.querySelectorAll('#sidebar-toc a')].filter(a => a.offsetParent !== null).length`)) === 0,
      `${vp.name}: chapter search with no match hides every chapter`);
    await p.eval("(() => { const i = document.getElementById('toc-search'); i.value = 'model context'; i.dispatchEvent(new Event('input', {bubbles: true})); })()");
    await p.eval("[...document.querySelectorAll('#sidebar-toc a')].find(a => a.getAttribute('href') === '/docs/getting-started/mcp-server').click()");
    check(await p.waitUntil("location.pathname === '/docs/getting-started/mcp-server' && /MCP/.test(document.querySelector('h1').textContent)"),
      `${vp.name}: selecting the result opens the MCP guide`);
    await p.eval("history.back()");
    check(await p.waitUntil("location.pathname === '/docs/getting-started/quickstart'"), `${vp.name}: back navigation returns to the previous page`);

    // Locale switch to Indonesian and back.
    await p.eval("document.querySelector('[data-lang-toggle], .lang-switch').click()");
    check(await p.waitUntil("location.pathname.startsWith('/id/docs/getting-started/quickstart') && document.documentElement.lang === 'id'"),
      `${vp.name}: language switch opens the Indonesian page`);
    check(await p.waitUntil("[...document.querySelectorAll('#sidebar-toc a.toc-link, #sidebar-toc a.toc-sub')].every(a => (a.getAttribute('href') || '').startsWith('/id/docs'))"),
      `${vp.name}: Indonesian chapter navigation stays in /id/docs`);
    await p.waitUntil("!!document.querySelector('[data-lang-toggle], .lang-switch')");
    await p.eval("document.querySelector('[data-lang-toggle], .lang-switch').click()");
    check(await p.waitUntil("location.pathname === '/docs/getting-started/quickstart'"), `${vp.name}: language switch returns to English`);

    await p.goto(base + "/id/mcp");
    check(await p.waitUntil("location.pathname === '/mcp'"), `${vp.name}: /id/mcp falls back to the English MCP page`);

    await p.goto(base + "/ui/playground");
    const previews = await p.eval("document.querySelectorAll('[data-component-preview]').length");
    const rendered = await p.eval("[...document.querySelectorAll('[data-component-preview]')].filter(el => el.querySelector('iframe, [data-kiw-component], button, input, .card, .badge, .alert') ).length");
    check(previews > 0 && rendered === previews, `${vp.name}: playground renders ${rendered}/${previews} interactive previews`);
    await p.goto(base + "/ui/preview/button");
    check(await p.eval("!!document.querySelector('button, .btn')"), `${vp.name}: standalone component preview renders`);

    await p.goto(base + "/docs/does-not-exist");
    check(await p.waitUntil("document.title.length > 0"), `${vp.name}: unknown routes serve the 404 page`);

    check(p.errors.length === 0, `${vp.name}: no uncaught JavaScript errors${p.errors.length ? " (" + p.errors.slice(0, 2).join(" | ") + ")" : ""}`);
    await p.close();
  }

  console.log("▶ progressive enhancement");
  for (const mode of [{ js: false, label: "JavaScript disabled" }, { block: ["*krewire.js*"], label: "krewire.js fails to load" }]) {
    const p = await newPage(cdp, { width: 1280, height: 800, ...mode });
    await p.goto(base + "/docs/getting-started/quickstart");
    const html = await p.content();
    check(/<h1[^>]*>[^<]*Quickstart/i.test(html) && (html.match(/<p[\s>]/g) || []).length > 3, `${mode.label}: documentation content is present`);
    check(html.includes('href="/docs/getting-started/mcp-server"'), `${mode.label}: chapter navigation links are present`);
    await p.goto(base + "/");
    check(/<h1[\s>]/.test(await p.content()), `${mode.label}: landing content is present`);
    await p.close();
  }
}

async function main() {
  if (!fs.existsSync(path.join(BUILD, "index.html"))) {
    console.error(`✗ no build at ${BUILD}; run \`krew build\` first`);
    process.exit(1);
  }
  const bin = findBrowser();
  if (!bin) {
    const msg = "SKIP: no Chromium-based browser found (set CHROME_BIN or install chrome-headless-shell); route and search smoke tests still run via scripts/py/site_smoke.py";
    if (process.env.REQUIRE_BROWSER === "1") { console.error("✗ " + msg); process.exit(1); }
    console.log(msg);
    return;
  }
  const server = await serve(BUILD);
  const base = `http://127.0.0.1:${server.address().port}`;
  console.log(`▶ browser ${bin}\n▶ serving ${BUILD} at ${base}`);
  const { proc, cdp, dir } = await launch(bin);
  try {
    await run(cdp, base);
  } catch (e) {
    failures.push(String(e && e.stack || e));
    console.log("  ✗ " + e);
  } finally {
    const exited = new Promise((r) => proc.once("exit", r));
    proc.kill();
    await Promise.race([exited, new Promise((r) => setTimeout(r, 5000))]);
    server.close();
    try { fs.rmSync(dir, { recursive: true, force: true }); } catch { /* profile still flushing */ }
  }
  if (failures.length) {
    console.error(`✗ browser smoke failed (${failures.length} of ${failures.length + passed} checks)`);
    process.exit(1);
  }
  console.log(`✓ browser smoke passed (${passed} checks)`);
}

main();
