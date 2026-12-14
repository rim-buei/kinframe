(() => {
  const form = document.querySelector(".upload-panel");
  if (!form || !window.XMLHttpRequest || !window.FormData) return;

  const input = form.querySelector("input");
  const submit = form.querySelector("[type=submit]");
  const summary = form.querySelector("[data-summary]");
  const progress = form.querySelector("progress");
  const list = form.querySelector("ol");
  const results = form.querySelector("[data-results]");
  const retry = form.querySelector("[data-retry]");
  const limit = Number(form.dataset.limit);
  const pause = form.querySelector("[data-pause]");
  const actions = document.querySelectorAll("#selection fieldset, .album-edit button, .archive-bar button, .danger-zone button, .media-grid button");
  let paused = false;
  let entries = [];
  let busy = false;

  function status(entry, state, message) {
    entry.state = state;
    entry.row.dataset.state = state;
    entry.label.textContent = message;
  }

  function addPreview(entry) {
    const image = document.createElement("img");
    image.alt = "";
    image.loading = "lazy";
    image.decoding = "async";
    image.onerror = () => image.remove();
    entry.preview = URL.createObjectURL(entry.file);
    image.src = entry.preview;
    entry.row.prepend(image);
  }

  function addRemoveButton(entry) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "ghost";
    button.textContent = "Remove";
    button.setAttribute("aria-label", "Remove " + entry.file.name);
    button.addEventListener("click", () => {
      const sibling = entry.row.nextElementSibling || entry.row.previousElementSibling;
      if (entry.preview) URL.revokeObjectURL(entry.preview);
      entry.row.remove();
      entries = entries.filter(other => other !== entry);
      syncFiles();
      updateSelection();
      (sibling?.querySelector("button") || input).focus();
    });
    entry.row.append(button);
  }

  function syncFiles() {
    const selection = new DataTransfer();
    for (const entry of entries) selection.items.add(entry.file);
    input.files = selection.files;
  }

  function addFiles(files) {
    if (busy || !files.length) return;
    if (!window.DataTransfer) {
      for (const entry of entries) {
        if (entry.preview) URL.revokeObjectURL(entry.preview);
      }
      entries = [];
      list.replaceChildren();
      results.hidden = true;
      submit.textContent = "Upload";
    }
    for (const file of files) {
      const row = document.createElement("li");
      const name = document.createElement("span");
      const label = document.createElement("span");
      const size = document.createElement("small");
      size.textContent = file.size < 1048576
        ? Math.ceil(file.size / 1024) + " KiB"
        : (file.size / 1048576).toFixed(1) + " MiB";
      name.append(file.name, size);
      row.append(name, label);
      list.append(row);
      // Keep one key for all attempts, including after a lost response.
      const bytes = crypto.getRandomValues(new Uint8Array(16));
      const key = Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("");
      const entry = { file, row, label, key };
      if (file.size > limit) status(entry, "blocked", "Too large");
      else {
        status(entry, "ready", "Ready");
        if (file.type.startsWith("image/")) addPreview(entry);
      }
      if (window.DataTransfer) addRemoveButton(entry);
      entries.push(entry);
    }
    if (window.DataTransfer) syncFiles();
    updateSelection();
  }

  input.addEventListener("change", () => addFiles(input.files));

  if (window.DataTransfer) {
    form.querySelector("#upload-help").append(" Drop files here or choose more to add to the list.");
    form.addEventListener("dragover", event => {
      if (!event.dataTransfer.types.includes("Files")) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = busy ? "none" : "copy";
      form.classList.toggle("dragging", !busy);
    });
    form.addEventListener("dragleave", event => {
      if (!form.contains(event.relatedTarget)) form.classList.remove("dragging");
    });
    form.addEventListener("drop", event => {
      event.preventDefault();
      form.classList.remove("dragging");
      addFiles(event.dataTransfer.files);
    });
  }

  function updateSelection() {
    list.hidden = !entries.length;
    const ready = entries.filter(e => e.state === "ready").length;
    submit.disabled = !ready;
    summary.textContent = entries.length ? `${ready} of ${entries.length} ready to upload` : "";
  }

  function send(entry, update) {
    return new Promise(resolve => {
      const xhr = new XMLHttpRequest();
      xhr.open("POST", form.dataset.endpoint);
      xhr.setRequestHeader("Idempotency-Key", entry.key);
      xhr.responseType = "json";
      // Leave time for the server to report an upload deadline.
      xhr.timeout = 31 * 60 * 1000;
      xhr.upload.onprogress = event => {
        if (!event.lengthComputable) return;
        const fraction = event.loaded / event.total;
        status(entry, "sending", fraction === 1 ? "Saving…" : `${Math.floor(fraction * 100)}%`);
        update(fraction);
      };
      xhr.onloadend = () => {
        if (xhr.status === 201) status(entry, "saved", "Saved");
        else status(entry, "failed", xhr.response?.error ||
          (xhr.status ? "Upload failed" : "Connection lost or timed out. Retry here."));
        resolve();
      };
      const body = new FormData();
      body.append("file", entry.file);
      status(entry, "sending", "Uploading…");
      try {
        xhr.send(body);
      } catch {
        status(entry, "failed", "Could not send this file.");
        resolve();
      }
    });
  }

  async function upload(state) {
    if (busy) return;
    const batch = entries.filter(e => e.state === state);
    if (!batch.length) return;
    busy = input.disabled = submit.disabled = true;
    for (const button of list.querySelectorAll("button")) button.remove();
    results.hidden = true;
    paused = false;
    pause.hidden = batch.length < 2;
    for (const button of actions) button.disabled = true;
    progress.hidden = false;
    progress.value = 0;
    const bytes = batch.reduce((total, e) => total + Math.max(e.file.size, 1), 0);
    let done = 0;
    for (const [i, entry] of batch.entries()) {
      if (paused) break;
      pause.hidden = i === batch.length - 1;
      summary.textContent = `Uploading ${i + 1} of ${batch.length} · ${entry.file.name}`;
      const size = Math.max(entry.file.size, 1);
      await send(entry, fraction => {
        progress.value = Math.min(99, 100 * (done + size * fraction) / bytes);
      });
      done += size;
    }
    busy = input.disabled = false;
    pause.hidden = true;
    for (const button of actions) button.disabled = false;
    const saved = entries.filter(e => e.state === "saved").length;
    if (saved === entries.length) {
      progress.value = 100;
      const url = new URL(results.querySelector("a").href);
      url.searchParams.set("flash", `Uploaded ${saved} ${saved === 1 ? "file" : "files"}`);
      location.replace(url);
      return;
    }
    progress.hidden = true;
    const pending = entries.filter(e => e.state === "ready").length;
    submit.disabled = pending === 0;
    submit.textContent = pending ? "Resume" : "Upload";
    summary.textContent = `${saved} of ${entries.length} saved.` +
      (pending ? ` ${pending} waiting.` : ` ${entries.length - saved} not saved.`);
    retry.hidden = !entries.some(e => e.state === "failed");
    results.hidden = false;
  }

  form.addEventListener("submit", event => {
    event.preventDefault();
    upload("ready");
  });
  pause.addEventListener("click", () => {
    paused = true;
    pause.hidden = true;
    summary.textContent = "Finishing this file before pausing…";
  });
  function guardNavigation(event) {
    if (event.type === "click" && (!event.target.closest("a") || event.ctrlKey || event.metaKey || event.shiftKey)) return;
    if (busy) {
      event.preventDefault();
      summary.textContent = "Wait for the upload to finish before changing pages.";
    } else if (entries.some(e => e.state === "ready" || e.state === "failed") &&
               !window.confirm("Navigation reloads this album and clears the upload queue. Continue?")) {
      event.preventDefault();
    }
  }
  for (const nav of document.querySelectorAll(".media-sort, .pager")) {
    nav.addEventListener("click", guardNavigation);
    nav.addEventListener("submit", guardNavigation);
  }
  window.addEventListener("beforeunload", event => {
    if (!busy) return;
    event.preventDefault();
    event.returnValue = true;
  });
  retry.addEventListener("click", () => upload("failed"));
})();
