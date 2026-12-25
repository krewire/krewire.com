(function () {
  var cachedCSRFToken = "";

  function readCookie(name) {
    var prefix = name + "=";
    var parts = document.cookie ? document.cookie.split(";") : [];
    for (var i = 0; i < parts.length; i++) {
      var part = parts[i].trim();
      if (part.indexOf(prefix) === 0) {
        return decodeURIComponent(part.slice(prefix.length));
      }
    }
    return "";
  }

  function getCSRFToken() {
    return cachedCSRFToken || readCookie("XSRF-TOKEN");
  }

  function setText(selector, value) {
    if (!value) return;
    var el = document.querySelector(selector);
    if (el) el.textContent = value;
  }

  function showFeedback(el, message, isError) {
    if (!el) return;
    el.textContent = message;
    el.className = isError
      ? "rounded-md p-3 text-sm font-semibold border border-danger text-danger bg-subtle"
      : "rounded-md p-3 text-sm font-semibold border border-primary text-fg bg-subtle";
  }

  function selectPartner(name) {
    var select = document.querySelector('select[name="partner_preference"]');
    if (select && name) {
      select.value = name;
    }
  }

  function renderPartners(partners) {
    var container = document.querySelector("[data-agency-partners]");
    var select = document.querySelector('select[name="partner_preference"]');
    if (!container || !Array.isArray(partners) || partners.length === 0) return;

    container.textContent = "";
    if (select) {
      var prev = select.value;
      select.textContent = "";
      var anyOpt = document.createElement("option");
      anyOpt.value = "";
      anyOpt.textContent = "Any Verified Partner";
      select.appendChild(anyOpt);
      partners.forEach(function (p) {
        var opt = document.createElement("option");
        opt.value = p.name;
        opt.textContent = p.name;
        select.appendChild(opt);
      });
      select.value = prev;
    }

    partners.forEach(function (p) {
      var card = document.createElement("article");
      card.className = "card p-6 md:p-8 flex flex-col gap-4";

      var header = document.createElement("div");
      header.className = "flex items-start justify-between gap-3";
      var brandRow = document.createElement("div");
      brandRow.className = "flex items-center gap-3";
      if (p.logo_url) {
        var logo = document.createElement("img");
        logo.src = p.logo_url;
        logo.alt = (p.name || "Agency") + " logo";
        logo.width = 44;
        logo.height = 44;
        logo.loading = "lazy";
        logo.className = "h-11 w-11 rounded-lg object-contain bg-subtle p-1.5 border border-border-subtle shrink-0";
        brandRow.appendChild(logo);
      }
      var titleWrap = document.createElement("div");
      var h3 = document.createElement("h3");
      h3.className = "text-xl font-bold text-fg m-0";
      h3.textContent = p.name || "";
      titleWrap.appendChild(h3);
      if (p.location) {
        var loc = document.createElement("p");
        loc.className = "text-xs text-muted m-0 mt-0.5";
        loc.textContent = p.location;
        titleWrap.appendChild(loc);
      }
      brandRow.appendChild(titleWrap);
      header.appendChild(brandRow);
      if (p.featured) {
        var feat = document.createElement("span");
        feat.className = "badge badge-primary";
        feat.textContent = "Featured";
        header.appendChild(feat);
      }
      card.appendChild(header);

      if (p.tagline) {
        var tag = document.createElement("p");
        tag.className = "text-sm font-semibold text-fg m-0";
        tag.textContent = p.tagline;
        card.appendChild(tag);
      }

      if (p.description) {
        var desc = document.createElement("p");
        desc.className = "text-sm text-muted leading-relaxed m-0";
        desc.textContent = p.description;
        card.appendChild(desc);
      }

      if (p.specialties) {
        var badges = document.createElement("div");
        badges.className = "flex flex-wrap gap-2";
        p.specialties.split(",").forEach(function (item) {
          var label = item.trim();
          if (!label) return;
          var b = document.createElement("span");
          b.className = "badge badge-muted";
          b.textContent = label;
          badges.appendChild(b);
        });
        card.appendChild(badges);
      }

      if (p.highlights) {
        var hi = document.createElement("p");
        hi.className = "text-xs text-muted m-0";
        hi.textContent = p.highlights;
        card.appendChild(hi);
      }

      var actions = document.createElement("div");
      actions.className = "flex flex-wrap items-center gap-2 pt-2 mt-auto";

      var visit = document.createElement("a");
      visit.href = p.website_url || "#";
      visit.target = "_blank";
      visit.rel = "noopener";
      visit.className = "btn btn-outline btn-sm";
      visit.textContent = "Visit Website";
      actions.appendChild(visit);

      var reqBtn = document.createElement("a");
      reqBtn.href = "#request-service";
      reqBtn.className = "btn btn-primary btn-sm";
      reqBtn.textContent = "Request Project";
      reqBtn.addEventListener("click", function () {
        selectPartner(p.name);
      });
      actions.appendChild(reqBtn);

      card.appendChild(actions);
      container.appendChild(card);
    });
  }

  function renderBenefits(raw) {
    var list = document.querySelector("[data-partner-program-benefits]");
    if (!list || !raw) return;
    var items = raw.split(/\r?\n/).map(function (s) { return s.trim(); }).filter(Boolean);
    if (items.length === 0) return;
    list.textContent = "";
    items.forEach(function (line) {
      var li = document.createElement("li");
      li.textContent = line;
      list.appendChild(li);
    });
  }

  document.addEventListener("DOMContentLoaded", function () {
    document.querySelectorAll("[data-select-partner]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        selectPartner(btn.getAttribute("data-select-partner"));
      });
    });

    var reqForm = document.querySelector("[data-service-request-form]");
    var reqFeedback = document.querySelector("[data-service-feedback]");
    if (reqForm) {
      reqForm.addEventListener("submit", function (e) {
        e.preventDefault();
        showFeedback(reqFeedback, "Please contact us via dash.krewire.com to submit a service request.", true);
      });
    }

    var applyForm = document.querySelector("[data-partner-apply-form]");
    var applyFeedback = document.querySelector("[data-partner-feedback]");
    if (applyForm) {
      applyForm.addEventListener("submit", function (e) {
        e.preventDefault();
        showFeedback(applyFeedback, "Please contact us via dash.krewire.com to apply as an agency partner.", true);
      });
    }
  });
})();
