(() => {
  const form = document.querySelector("#recover");
  const all = form.querySelector("input");
  const items = [...document.querySelectorAll('input[form="recover"]')];
  function refresh() {
    const count = items.filter(item => item.checked).length;
    all.checked = count === items.length;
    all.indeterminate = count > 0 && !all.checked;
    form.querySelector("output").textContent = count + " selected";
    for (const button of form.querySelectorAll("button")) button.disabled = !count;
    const confirmation = form.querySelector("details");
    if (confirmation) confirmation.open = false;
  }
  all.addEventListener("change", () => {
    for (const item of items) item.checked = all.checked;
    refresh();
  });
  for (const item of items) item.addEventListener("change", refresh);
  window.addEventListener("pageshow", refresh);
  all.parentElement.hidden = false;
  refresh();
})();
