(() => {
  const form = document.querySelector("#selection");
  const all = form.querySelector("[data-all]");
  const boxes = [...document.querySelectorAll(".pick input")];
  const target = form.querySelector("select");
  const move = form.querySelector('[value="move"]');
  const download = form.querySelector('[value="download"]');
  const remove = form.querySelector('[value="delete"]');
  const count = form.querySelector("output");

  const toggle = form.querySelector("[data-toggle-actions]");
  const compact = matchMedia("(max-width: 40rem)");

  function expand(open) {
    toggle.setAttribute("aria-expanded", String(open));
    toggle.textContent = open ? "Hide" : "Actions";
    if (!open && remove) form.querySelector("details").open = false;
  }

  function refresh() {
    const selected = boxes.filter(box => box.checked).length;
    toggle.disabled = !selected;
    if (!selected) expand(false);
    all.checked = selected === boxes.length;
    all.indeterminate = selected > 0 && !all.checked;
    count.textContent = selected + " selected";
    if (move) move.disabled = !selected || !target.value;
    download.disabled = !selected;
    if (remove) {
      remove.disabled = !selected;
      form.querySelector("details").open = false;
    }
  }

  toggle.addEventListener("click", () => expand(toggle.getAttribute("aria-expanded") !== "true"));
  form.addEventListener("keydown", event => {
    if (event.key === "Escape" && compact.matches) {
      expand(false);
      toggle.focus();
    }
  });
  const mode = form.closest(".select-mode");
  mode.addEventListener("toggle", () => {
    if (!mode.open) {
      for (const box of boxes) box.checked = false;
      refresh();
    }
  });
  toggle.hidden = false;
  all.parentElement.hidden = false;
  all.addEventListener("change", () => {
    for (const box of boxes) box.checked = all.checked;
    refresh();
  });
  for (const box of boxes) box.addEventListener("change", refresh);
  target?.addEventListener("change", refresh);
  window.addEventListener("pageshow", refresh);
  refresh();
})();
