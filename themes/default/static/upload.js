(() => {
  const form = document.querySelector(".upload-panel");
  if (!form || !window.XMLHttpRequest || !window.FormData) return;

  const skip = form.querySelector("[data-skip]");
  skip.parentElement.hidden = false;
  const policy = () => skip.checked ? "?duplicates=skip" : "";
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
    button.textContent = entry.chunkURL ? "Cancel upload" : "Remove";
    button.setAttribute("aria-label", button.textContent + " " + entry.file.name);
    button.addEventListener("click", async () => {
      if (busy) return;
      if (entry.chunkURL) {
        busy = button.disabled = input.disabled = true;
        try {
          const response = await fetch(entry.chunkURL, { method: "DELETE" });
          if (!response.ok) throw new Error();
          forget(entry);
        } catch {
          summary.textContent = "Could not cancel the upload. Try again.";
          return;
        } finally {
          busy = button.disabled = input.disabled = false;
        }
      }
      const sibling = entry.row.nextElementSibling || entry.row.previousElementSibling;
      if (entry.preview) URL.revokeObjectURL(entry.preview);
      entry.row.remove();
      entries = entries.filter(other => other !== entry);
      if (window.DataTransfer) syncFiles();
      else if (!entries.length) input.value = "";
      retry.hidden = !entries.some(e => e.state === "failed");
      if (!entries.length) {
        results.hidden = true;
        submit.textContent = "Upload";
      }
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

  const chunkSize = 4 * 1024 * 1024;
  const types = {
    jpg: "image/jpeg", jpeg: "image/jpeg", png: "image/png", gif: "image/gif",
    webp: "image/webp", heic: "image/heic", heif: "image/heif", mp4: "video/mp4",
    webm: "video/webm", mov: "video/quicktime", m4v: "video/x-m4v"
  };
  function chunkType(file) {
    if (file.size <= chunkSize) return "";
    if (Object.values(types).includes(file.type)) return file.type;
    const ext = file.name.split(".").pop().toLowerCase();
    return Object.hasOwn(types, ext) ? types[ext] : "";
  }

  // Hash fixed-size pieces so a reselected file cannot accidentally append
  // to another file with an identical name, length and modification time.
  async function remember(entry) {
    if (entry.resumeKey || !crypto.subtle) return;
    const hashes = [];
    const hash = async blob => new Uint8Array(await crypto.subtle.digest("SHA-256", await blob.arrayBuffer()));
    for (let i = 0; i < entry.file.size; i += chunkSize) {
      if (paused) return;
      hashes.push(await hash(entry.file.slice(i, i + chunkSize)));
    }
    const fingerprint = await hash(new Blob(hashes));
    const name = "kinframe:" + form.dataset.endpoint + ":" + fingerprint.join("-");
    try {
      const previous = sessionStorage.getItem(name);
      if (previous && entries.some(e => e !== entry && e.key === previous)) return;
      if (previous) entry.key = previous;
      sessionStorage.setItem(name, entry.key);
      entry.resumeKey = name;
    } catch {
      // In-memory retries still work when storage is disabled.
    }
  }

  function forget(entry) {
    try {
      if (entry.resumeKey) sessionStorage.removeItem(entry.resumeKey);
    } catch {
      // Storage may be disabled.
    }
  }

  async function sendChunks(entry, update, type) {
    const file = entry.file;
    try {
      status(entry, "sending", "Checking resume point…");
      await remember(entry);
      const url = form.dataset.endpoint + "/chunks/" + entry.key;
      entry.chunkURL = url;
      const state = await fetch(url);
      const result = await state.json();
      if (!state.ok) throw new Error(result.error);
      let offset = result.offset;
      while (offset < file.size) {
        if (paused) {
          status(entry, "ready", "Paused at " + Math.floor(100 * offset / file.size) + "%");
          return;
        }
        const end = Math.min(file.size, offset + chunkSize);
        status(entry, "sending", Math.floor(100 * offset / file.size) + "%");
        update(offset / file.size);
        const response = await fetch(url + policy(), {
          method: "PUT",
          headers: { "Content-Type": type, "Upload-Offset": String(offset), "Upload-Length": String(file.size), "Upload-Filename": encodeURIComponent(file.name) },
          body: file.slice(offset, end)
        });
        if (!response.ok) throw new Error((await response.json()).error);
        if (response.status === 204) {
          status(entry, "skipped", "Skipped duplicate");
          break;
        }
        if (end === file.size && response.status !== 201) throw new Error("Upload incomplete.");
        offset = end;
      }
      update(1);
      if (entry.state !== "skipped") status(entry, "saved", "Saved");
      forget(entry);
    } catch (err) {
      status(entry, "failed", err.message || "Connection lost. Retry to resume.");
    }
  }

  function send(entry, update) {
    const type = chunkType(entry.file);
    if (type) return sendChunks(entry, update, type);
    return new Promise(resolve => {
      const xhr = new XMLHttpRequest();
      xhr.open("POST", form.dataset.endpoint + policy());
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
        if (xhr.status === 204) status(entry, "skipped", "Skipped duplicate");
        else if (xhr.status === 201) status(entry, "saved", "Saved");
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
    busy = skip.disabled = input.disabled = submit.disabled = true;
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
      const chunked = Boolean(chunkType(entry.file));
      pause.hidden = !chunked && i === batch.length - 1;
      pause.textContent = chunked ? "Pause after this chunk" : "Pause after this file";
      summary.textContent = `Uploading ${i + 1} of ${batch.length} · ${entry.file.name}`;
      const size = Math.max(entry.file.size, 1);
      await send(entry, fraction => {
        progress.value = Math.min(99, 100 * (done + size * fraction) / bytes);
      });
      done += size;
    }
    busy = skip.disabled = input.disabled = false;
    pause.hidden = true;
    for (const button of actions) button.disabled = false;
    for (const entry of entries) {
      if ((entry.state === "ready" || entry.state === "failed") && (entry.chunkURL || window.DataTransfer)) {
        addRemoveButton(entry);
      }
    }
    const saved = entries.filter(e => e.state === "saved").length;
    const skipped = entries.filter(e => e.state === "skipped").length;
    const note = skipped ? ` · Skipped ${skipped} duplicate(s)` : "";
    if (saved + skipped === entries.length) {
      progress.value = 100;
      const url = new URL(results.querySelector("a").href);
      url.searchParams.set("flash", `Uploaded ${saved} ${saved === 1 ? "file" : "files"}` + note);
      location.replace(url);
      return;
    }
    progress.hidden = true;
    const pending = entries.filter(e => e.state === "ready").length;
    submit.disabled = pending === 0;
    submit.textContent = pending ? "Resume" : "Upload";
    summary.textContent = `${saved} of ${entries.length} saved.` + note +
      (pending ? ` ${pending} waiting.` : ` ${entries.length - saved - skipped} not saved.`);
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
    summary.textContent = "Pausing after the current transfer…";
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
