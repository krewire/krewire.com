(function () {
  let searchIndex = null;
  let selectedIndex = -1;

  function escapeHtml(s) {
    return String(s)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function escapeRegex(s) {
    return s.replace(/[-/\\^$*+?.()|[\]{}]/g, "\\$&");
  }

  function safeDocPath(p) {
    const raw = String(p || "");
    if (!raw.startsWith("/") || raw.startsWith("//")) return "#";
    return escapeHtml(raw);
  }

  function highlight(text, tokens) {
    if (!text) return "";
    let esc = escapeHtml(text);
    tokens.forEach((tok) => {
      if (!tok) return;
      const re = new RegExp("(" + escapeRegex(tok) + ")", "gi");
      esc = esc.replace(re, '<span class="search-res-highlight">$1</span>');
    });
    return esc;
  }

  async function loadSearchIndex() {
    if (searchIndex) return searchIndex;
    const isId = location.pathname.startsWith("/id/") || location.pathname === "/id";
    const indexPath = isId ? "/id/docs/search-index.json" : "/docs/search-index.json";
    try {
      const res = await fetch(indexPath);
      if (res.ok) {
        searchIndex = await res.json();
      }
    } catch (e) {
      console.warn("Failed to load search index", e);
    }
    return searchIndex;
  }

  async function openSearchModal() {
    const dialog = document.getElementById("searchModal");
    if (!dialog) return;
    dialog.setAttribute("open", "");
    const input = document.getElementById("docSearchInput");
    if (input) {
      input.value = "";
      input.focus();
    }
    await loadSearchIndex();
  }

  function closeSearchModal() {
    const dialog = document.getElementById("searchModal");
    if (dialog) dialog.removeAttribute("open");
  }

  window.openSearchModal = openSearchModal;
  window.closeSearchModal = closeSearchModal;

  function updateSelection(items) {
    items.forEach((item, i) => {
      item.classList.toggle("selected", i === selectedIndex);
      if (i === selectedIndex) {
        item.scrollIntoView({ block: "nearest" });
      }
    });
  }

  document.addEventListener("click", (event) => {
    if (!(event.target instanceof Element)) return;
    if (event.target.closest("[data-search-close]")) {
      closeSearchModal();
    }
  });

  document.addEventListener("keydown", (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      const dialog = document.getElementById("searchModal");
      if (dialog && dialog.hasAttribute("open")) {
        closeSearchModal();
      } else {
        openSearchModal();
      }
    } else if (e.key === "Escape") {
      closeSearchModal();
    }
  });

  function bindInput() {
    const input = document.getElementById("docSearchInput");
    const resultsContainer = document.getElementById("searchResults");
    if (!input || !resultsContainer || input.dataset.searchBound === "1") return;
    input.dataset.searchBound = "1";

    input.addEventListener("input", () => {
      const query = input.value.trim().toLowerCase();
      if (!query || !searchIndex || !searchIndex.docs) {
        resultsContainer.innerHTML = '<div class="search-hint">Type a keyword to search...</div>';
        selectedIndex = -1;
        return;
      }

      const tokens = query.split(/\s+/);
      const matches = [];
      for (const doc of searchIndex.docs) {
        let score = 0;
        const titleLower = String(doc.title || "").toLowerCase();
        const snippetLower = String(doc.snippet || "").toLowerCase();
        for (const tok of tokens) {
          if (titleLower.includes(tok)) score += 10;
          if (snippetLower.includes(tok)) score += 3;
          if (doc.tokens && doc.tokens.includes(tok)) score += 5;
        }
        if (score > 0) matches.push({ doc, score });
      }

      matches.sort((a, b) => b.score - a.score);
      const topMatches = matches.slice(0, 10);
      if (topMatches.length === 0) {
        resultsContainer.innerHTML = `<div class="search-hint">No results found for "<strong>${escapeHtml(query)}</strong>"</div>`;
        selectedIndex = -1;
        return;
      }

      resultsContainer.innerHTML = topMatches
        .map(({ doc }, idx) => {
          const highlightedTitle = highlight(doc.title, tokens);
          const highlightedSnippet = highlight(doc.snippet, tokens);
          return `<a href="${safeDocPath(doc.path)}" class="search-result-item ${idx === 0 ? "selected" : ""}" data-idx="${idx}" data-search-close>
            <div class="search-res-title">${highlightedTitle}</div>
            <div class="search-res-snippet">${highlightedSnippet}</div>
          </a>`;
        })
        .join("");
      selectedIndex = 0;
    });

    input.addEventListener("keydown", (e) => {
      const items = resultsContainer.querySelectorAll(".search-result-item");
      if (items.length === 0) return;
      if (e.key === "ArrowDown") {
        e.preventDefault();
        selectedIndex = (selectedIndex + 1) % items.length;
        updateSelection(items);
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        selectedIndex = (selectedIndex - 1 + items.length) % items.length;
        updateSelection(items);
      } else if (e.key === "Enter") {
        e.preventDefault();
        if (selectedIndex >= 0 && selectedIndex < items.length) {
          items[selectedIndex].click();
        }
      }
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", bindInput);
  } else {
    bindInput();
  }
})();
