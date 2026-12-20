(() => {
  const form = document.querySelector("#upload");
  if (!form) return;
  const input = form.querySelector("input");
  const button = form.querySelector("button");
  const status = form.querySelector("output");
  const progress = form.querySelector("progress");
  const album = form.dataset.album;
  const link = form.querySelector("a");
  const limit = Number(form.dataset.limitMib) * 1024 * 1024;
  let retry = [];
  let skipped = [];

  function sizeWarning() {
    return localize("Over the size limit, skipped: ", "上限を超えたためスキップ：") + skipped.map(file => file.name).join(", ");
  }

  async function upload(file) {
    const response = await fetch(album, {
      method: "POST",
      body: new URLSearchParams({action:"upload", name:file.name, size:file.size, mime:file.type})
    });
    if (!response.ok) throw Error("Cannot start upload");
    const {url, fields, id} = await response.json();
    const data = new FormData();
    for (const [key,value] of Object.entries(fields)) data.append(key,value);
    data.append("file",file);
    if (!(await fetch(url,{method:"POST",body:data})).ok) throw Error("Upload failed");
    return id;
  }

  async function waitForPreviews(pending, failed) {
    const total = pending.size;
    progress.max = total;
    progress.value = 0;
    let delay = 1500;
    const deadline = Date.now() + 10 * 60 * 1000;
    while (pending.size) {
      status.textContent = localize("Preparing previews · ", "プレビューを準備中 · ") + progress.value + localize(" of ", " / ") + total;
      if (Date.now() >= deadline) return;
      await new Promise(resolve => setTimeout(resolve, delay));
      if (document.hidden) continue;
      const newest = [...pending.keys()].sort().pop();
      try {
        const response = await fetch(album + "&view=upload-status&from=" + encodeURIComponent(newest));
        if (!response.ok) throw Error("Status unavailable");
        const states = await response.json();
        const before = pending.size;
        for (const [id, file] of pending) {
          if (!Object.hasOwn(states, id) || states[id] === "uploading") continue;
          if (states[id] !== "ready") failed.push(file.name);
          pending.delete(id);
        }
        progress.value = total - pending.size;
        delay = pending.size < before ? 1500 : Math.min(delay * 1.5, 10000);
      } catch {
        status.textContent = localize("Checking previews again shortly…", "まもなくプレビューを再確認します…");
        delay = 10000;
      }
    }
  }

  input.onchange = () => {
    retry = [];
    skipped = [...input.files].filter(file => file.size > limit);
    const count = input.files.length - skipped.length;
    button.disabled = input.files.length > 0 && !count;
    button.textContent = localize("Upload", "アップロード");
    status.textContent = count ? count + localize(" selected", "件選択中") : "";
    if (skipped.length) status.textContent += " " + sizeWarning();
  };

  form.onsubmit = async event => {
    event.preventDefault();
    if (button.disabled) return;
    const files = retry.length ? retry : [...input.files].filter(file => file.size <= limit);
    retry = [];
    input.disabled = button.disabled = true;
    progress.hidden = false;
    link.hidden = true;
    progress.max = files.length;
    progress.value = 0;
    const pending = new Map();
    const failed = [];
    for (const [i, file] of files.entries()) {
      status.textContent = localize("Uploading ", "アップロード中 ") + (i + 1) + localize(" of ", " / ") + files.length + " · " + file.name;
      try {
        pending.set(await upload(file), file);
      } catch {
        retry.push(file);
      }
      progress.value = i + 1;
    }
    if (pending.size) await waitForPreviews(pending, failed);
    if (!retry.length && !failed.length && !pending.size && !skipped.length) {
      location.replace(album);
      return;
    }
    progress.hidden = true;
    link.hidden = false;
    input.disabled = button.disabled = false;
    const messages = [];
    if (skipped.length) messages.push(sizeWarning());
    if (pending.size) messages.push(pending.size + localize(" still processing. No need to upload again.", "件を処理中です。再アップロードは不要です。"));
    if (failed.length) messages.push(localize("Preview failed: ", "プレビュー作成に失敗しました：") + failed.join(", "));
    if (retry.length) messages.push(localize("Upload failed: ", "アップロードに失敗しました：") + retry.map(file => file.name).join(", "));
    status.textContent = messages.join("\n");
    button.textContent = retry.length ? localize("Retry failed (", "失敗した項目を再試行 (") + retry.length + ")" : localize("Upload", "アップロード");
    if (!retry.length) input.value = "";
  };
})();
