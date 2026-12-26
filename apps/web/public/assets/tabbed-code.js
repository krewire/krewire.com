(function () {
  document.addEventListener("click", (event) => {
    const btn = event.target instanceof Element ? event.target.closest("[data-code-tab]") : null;
    if (!btn) return;
    const wrapper = btn.closest("[data-code-tabs]");
    if (!wrapper) return;
    const buttons = Array.from(wrapper.querySelectorAll("[data-code-tab]"));
    const index = buttons.indexOf(btn);
    if (index < 0) return;
    const panels = wrapper.querySelectorAll(".code-tab-panel");
    buttons.forEach((b, i) => {
      const active = i === index;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-selected", active ? "true" : "false");
    });
    panels.forEach((p, i) => {
      p.classList.toggle("hidden", i !== index);
    });
  });
})();
