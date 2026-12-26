(function () {
  function safeURL(raw) {
    if (!raw || typeof raw !== "string") return "";
    var u = raw.trim();
    if (u.indexOf("https://") === 0 || u.indexOf("http://") === 0 || (u.indexOf("/") === 0 && u.indexOf("//") !== 0)) {
      return u;
    }
    return "";
  }

  function setText(selector, value) {
    if (typeof value !== "string" || !value.trim()) return;
    var el = document.querySelector(selector);
    if (el) el.textContent = value;
  }

  function setBadgeText(selector, value) {
    if (typeof value !== "string" || !value.trim()) return;
    var el = document.querySelector(selector);
    if (!el) return;
    var inner = el.querySelector(".badge-text");
    if (inner) {
      inner.textContent = value;
    } else {
      el.textContent = value;
    }
  }

  function setLink(selector, label, url) {
    var root = document.querySelector(selector);
    if (!root) return;
    var el = root.tagName === "A" ? root : root.querySelector("a");
    if (!el) return;
    if (typeof label === "string" && label.trim()) {
      var text = el.querySelector(".btn-text");
      if (text) {
        text.textContent = label;
      } else {
        el.textContent = label;
      }
    }
    var href = safeURL(url);
    if (href) el.setAttribute("href", href);
  }

  function renderAnnouncement(ann) {
    var bar = document.querySelector("[data-site-announcement]");
    if (!bar || !ann || !ann.enabled || !ann.message) {
      if (bar) bar.hidden = true;
      return;
    }
    bar.hidden = false;
    setBadgeText("[data-site-announcement-badge]", ann.badge || "NEW");
    setText("[data-site-announcement-message]", ann.message);
    var link = bar.querySelector("[data-site-announcement-link]");
    var href = safeURL(ann.link_url);
    if (link && ann.link_label && href) {
      link.textContent = ann.link_label;
      link.setAttribute("href", href);
      link.hidden = false;
    } else if (link) {
      link.hidden = true;
    }
  }

  function renderStats(stats) {
    var wrap = document.querySelector("[data-site-stats]");
    if (!wrap || !Array.isArray(stats) || stats.length === 0) return;
    wrap.textContent = "";
    stats.forEach(function (item, idx) {
      var box = document.createElement("div");
      var val = document.createElement("div");
      val.className = idx === stats.length - 1
        ? "text-2xl md:text-3xl font-extrabold text-primary tracking-tight"
        : "text-2xl md:text-3xl font-extrabold text-fg tracking-tight";
      val.textContent = item.value || "";
      var lbl = document.createElement("div");
      lbl.className = "text-xs md:text-sm text-muted mt-1";
      lbl.textContent = item.label || "";
      box.appendChild(val);
      box.appendChild(lbl);
      wrap.appendChild(box);
    });
  }

  function renderProducts(products) {
    var wrap = document.querySelector("[data-site-products]");
    if (!wrap || !Array.isArray(products) || products.length === 0) return;
    var visible = products.filter(function (p) { return p && p.enabled !== false && p.title; });
    if (visible.length === 0) return;
    wrap.textContent = "";
    visible.forEach(function (p) {
      var a = document.createElement("a");
      a.setAttribute("href", safeURL(p.url) || "/");
      a.className = "card p-6 flex flex-col gap-2 no-underline";
      var tag = document.createElement("span");
      tag.className = "text-xs font-mono font-bold text-primary flex items-center gap-2";
      tag.textContent = p.tag || "";
      if (p.status_badge) {
        var b = document.createElement("span");
        b.className = "badge badge-neutral";
        b.textContent = p.status_badge;
        tag.appendChild(b);
      }
      var h = document.createElement("h3");
      h.className = "text-base font-bold text-fg m-0";
      h.textContent = p.title;
      var desc = document.createElement("p");
      desc.className = "text-sm text-muted leading-relaxed m-0";
      desc.textContent = p.description || "";
      a.appendChild(tag);
      a.appendChild(h);
      a.appendChild(desc);
      wrap.appendChild(a);
    });
  }

  function renderCourses(courses) {
    var wrap = document.querySelector("[data-site-courses]");
    if (!wrap || !Array.isArray(courses) || courses.length === 0) return;
    wrap.textContent = "";
    courses.forEach(function (c) {
      if (!c || !c.title) return;
      var a = document.createElement("a");
      a.setAttribute("href", safeURL(c.url) || "https://course.krewire.com/");
      a.className = "card p-6 flex flex-col gap-3 no-underline";
      var tag = document.createElement("span");
      tag.className = "text-xs font-mono font-bold text-primary";
      tag.textContent = c.tag || "";
      var h = document.createElement("h3");
      h.className = "text-base font-bold text-fg m-0";
      h.textContent = c.title;
      var desc = document.createElement("p");
      desc.className = "text-sm text-muted leading-relaxed m-0";
      desc.textContent = c.description || "";
      a.appendChild(tag);
      a.appendChild(h);
      a.appendChild(desc);
      wrap.appendChild(a);
    });
  }

  function applyConfig(cfg) {
    if (!cfg || typeof cfg !== "object") return;
    renderAnnouncement(cfg.announcement);
    if (cfg.hero) {
      setBadgeText("[data-site-hero-badge]", cfg.hero.badge);
      setText("[data-site-hero-prefix]", cfg.hero.title_prefix);
      setText("[data-site-hero-highlight]", cfg.hero.title_highlight);
      setText("[data-site-hero-subtitle]", cfg.hero.subtitle);
      if (cfg.hero.install_command) {
        var cmdEl = document.querySelector("[data-site-hero-install] code, [data-site-hero-install] .terminal-cmd");
        if (cmdEl) cmdEl.textContent = cfg.hero.install_command;
      }
      setLink("[data-site-hero-primary]", cfg.hero.primary_cta_label, cfg.hero.primary_cta_url);
      setLink("[data-site-hero-secondary]", cfg.hero.secondary_cta_label, cfg.hero.secondary_cta_url);
    }
    renderStats(cfg.stats);
    renderProducts(cfg.products);
    renderCourses(cfg.courses);
    if (cfg.cta) {
      setText("[data-site-cta-title]", cfg.cta.title);
      setText("[data-site-cta-subtitle]", cfg.cta.subtitle);
      setLink("[data-site-cta-primary]", cfg.cta.primary_label, cfg.cta.primary_url);
      setLink("[data-site-cta-secondary]", cfg.cta.secondary_label, cfg.cta.secondary_url);
    }
  }

  fetch("/api/site/config", { headers: { Accept: "application/json" } })
    .then(function (res) {
      if (!res.ok) return null;
      return res.json();
    })
    .then(applyConfig)
    .catch(function () {});
})();
