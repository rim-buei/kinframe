(() => {
  const dialog = document.querySelector("#save-files");
  const start = document.querySelector("[data-save]");
  if (!dialog?.showModal || !start) return;
  const status = dialog.querySelector("[role=status]");
  const progress = dialog.querySelector("progress");
  const primary = dialog.querySelector("[data-primary]");
  const dismiss = dialog.querySelector("[data-dismiss]");
  const details = dialog.querySelector("details");
  const list = dialog.querySelector("ul");
  const maxBytes = 50_000_000;
  const urls = [];
  let controller;

  function release() {
    controller?.abort();
    primary.onclick = null;
    primary.hidden = true;
    progress.hidden = true;
    for (const url of urls) URL.revokeObjectURL(url);
    urls.length = 0;
    list.replaceChildren();
  }

  function action(label, callback) {
    primary.textContent = label;
    primary.onclick = callback;
    primary.hidden = false;
  }

  function individual(message) {
    status.textContent = message;
    details.open = true;
    dismiss.textContent = "Close";
  }

  function batch(items, offset) {
    release();
    controller = new AbortController();
    const {signal} = controller;
    const group = [];
    let bytes = 0;
    for (const item of items.slice(offset)) {
      if (group.length && (group.length >= 10 || bytes + item.size > maxBytes)) break;
      group.push(item);
      bytes += item.size;
    }
    const end = offset + group.length;
    const range = items.length === group.length ? "" : `Items ${offset + 1}–${end} of ${items.length}. `;
    details.open = false;
    dismiss.textContent = "Cancel";
    const links = group.map(item => {
      const row = document.createElement("li");
      const link = document.createElement("a");
      link.href = item.url;
      link.textContent = item.name;
      link.target = "_blank";
      link.rel = "noopener";
      row.append(link);
      list.append(row);
      return link;
    });

    function next() {
      primary.hidden = true;
      dismiss.textContent = "Close";
      if (end < items.length) action("Next batch", () => batch(items, end));
    }

    if (bytes > maxBytes) {
      individual(range + "Over 50 MB. Open the original to save it directly.");
      next();
      return;
    }

    const files = [];
    const usedNames = new Set();
    progress.max = bytes || 1;
    async function prepare() {
      primary.hidden = true;
      dismiss.textContent = "Cancel";
      progress.hidden = false;
      let done = files.reduce((sum, file) => sum + file.size, 0);
      progress.value = done;
      while (files.length < group.length) {
        const index = files.length;
        const item = group[index];
        status.textContent = range + `Preparing ${index + 1} of ${group.length} · ${(done / 1e6).toFixed(1)} / ${(bytes / 1e6).toFixed(1)} MB · ${item.name}`;
        try {
          const response = await fetch(item.url, {signal});
          if (!response.ok || !/^(image|video)\//.test(response.headers.get("content-type"))) {
            throw Error("Original unavailable");
          }
          const blob = await response.blob();
          if (signal.aborted) return;
          if (!blob.size || done + blob.size > maxBytes) throw Error("Invalid size");
          let name = item.name;
          for (let n = 2; usedNames.has(name); n++) {
            name = item.name.replace(/(\.[^.]+)?$/, ` (${n})$1`);
          }
          usedNames.add(name);
          const file = new File([blob], name, {type: blob.type});
          files.push(file);
          const url = URL.createObjectURL(file);
          urls.push(url);
          links[index].href = url;
          links[index].download = file.name;
          done += file.size;
          progress.value = done;
        } catch {
          if (signal.aborted) return;
          progress.hidden = true;
          individual(range + "Could not prepare " + item.name + ". Retry or open the originals below.");
          action("Retry", prepare);
          return;
        }
      }
      progress.hidden = true;
      dismiss.textContent = "Close";
      if (!navigator.share || !navigator.canShare?.({files})) {
        individual(range + "File sharing is unavailable. Tap each file to download it.");
        next();
        return;
      }
      status.textContent = range + "Ready. Choose Share, then a save option or an app.";
      // A fresh tap is required after asynchronous downloads on mobile.
      action("Share", async () => {
        try {
          await navigator.share({files});
          if (signal.aborted) return;
          status.textContent = range + (end < items.length ? "Continue with the next batch." : "Shared.");
          next();
        } catch (error) {
          if (!signal.aborted && error.name !== "AbortError") {
            individual(range + "Sharing failed. Try again or download each file below.");
          }
        }
      });
    }
    prepare();
  }

  start.hidden = false;
  start.onclick = () => {
    const items = [...document.querySelectorAll(".pick input:checked")].map(input => {
      const link = input.closest("figure").querySelector("a");
      return {name: input.dataset.name, size: Number(input.dataset.size), url: link.dataset.original || link.href};
    });
    if (!items.length) return;
    dialog.showModal();
    batch(items, 0);
  };
  dismiss.onclick = () => dialog.close();
  dialog.onclose = release;
})();
