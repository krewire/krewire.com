(function () {
  document.addEventListener("click", (event) => {
    const btn = event.target instanceof Element ? event.target.closest(".code-tab-btn") : null;
    if (!btn) return;
    const wrapper = btn.closest("[data-code-tabs]");
    if (!wrapper) return;
    const buttons = Array.from(wrapper.querySelectorAll(".code-tab-btn"));
    const index = buttons.indexOf(btn);
    if (index < 0) return;
    const panels = wrapper.querySelectorAll(".code-tab-panel");
    buttons.forEach((b, i) => {
      const active = i === index;
      b.classList.toggle("active", active);
      b.setAttribute("aria-selected", active ? "true" : "false");
    });
    panels.forEach((p, i) => {
      const active = i === index;
      p.style.display = active ? "block" : "none";
      p.classList.toggle("active", active);
    });
  });
})();
