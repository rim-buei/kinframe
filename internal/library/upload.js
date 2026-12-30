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
  const details = form.querySelector("[data-skipped]");
  const uploadLabel = button.textContent;
  let queue = [];
  let selection = 0;
  let failed = [];
  let processing = 0;
  let completed = 0;
  let duplicates = 0;

  function showSkipped(skipped) {
    details.hidden = !skipped.length;
    details.open = false;
    details.querySelector("summary span").textContent = skipped.length + localize(" skipped", "件をスキップ");
    details.querySelector("ul").replaceChildren(...skipped.map(({path, reason}) => {
      const li = document.createElement("li");
      li.append(nameNode(path), " · ", reason);
      return li;
    }));
  }

  function describe(files) {
    const videos = files.filter(file => file.type.startsWith("video/")).length;
    const bytes = files.reduce((sum, file) => sum + file.size, 0);
    const size = bytes >= 1024 ** 3 ? (bytes / 1024 ** 3).toFixed(2) + " GiB" :
      Math.ceil(bytes / 1024 ** 2 * 10) / 10 + " MiB";
    return localize("Photos: ", "写真 ") + (files.length - videos) +
      localize(" · Videos: ", " · 動画 ") + videos + " · " + size;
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
          if (states[id] === "duplicate") duplicates++;
          else if (states[id] !== "ready") failed.push([nameNode(file.path || file.name)]);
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

  input.onchange = async () => {
    if (input.disabled) return;
    const token = ++selection;
    queue = [];
    completed = 0;
    duplicates = 0;
    button.disabled = true;
    button.textContent = uploadLabel;
    link.hidden = true;
    showSkipped([]);
    const files = [], skipped = [];
    const selected = [...input.files];
    let hasArchive = false;
    failed = [];
    processing = 0;
    for (const file of selected) {
      if (/\.zip$/i.test(file.name) || ["application/zip", "application/x-zip-compressed"].includes(file.type)) {
        hasArchive = true;
        status.replaceChildren(localize("Reading ZIP… ", "ZIP を確認中… "), nameNode(file.name));
        try {
          const zip = await zipMedia(file, limit);
          if (token !== selection) return;
          for (const entry of zip.files) {
            entry.path = file.name + " / " + entry.path;
            files.push(entry);
          }
          for (const {path, reason} of zip.skipped) skipped.push({path: file.name + " / " + path, reason});
        } catch (error) {
          if (token !== selection) return;
          skipped.push({path: file.name, reason: error.message});
        }
      } else if (file.size > limit) {
        skipped.push({path: file.name, reason: localize("Over size limit", "サイズ超過")});
      } else {
        files.push(file);
      }
    }
    showSkipped(skipped);
    queue = files;
    button.disabled = !files.length;
    status.textContent = !selected.length ? "" : !files.length
      ? localize("No files to upload.", "アップロードできるファイルがありません。")
      : hasArchive ? describe(files) + localize("\nOnly individual photos and videos will be uploaded to this album.",
        "\n写真・動画のみをこのアルバムに取り込みます。")
      : files.length + localize(" selected", "件選択中");
    if (hasArchive && files.length) button.textContent = localize("Upload " + files.length, files.length + "件をアップロード");
    if (!files.length) details.open = !!skipped.length;
  };

  form.onsubmit = async event => {
    event.preventDefault();
    if (button.disabled || !queue.length) return;
    const files = queue;
    queue = [];
    input.disabled = button.disabled = true;
    progress.hidden = false;
    link.hidden = true;
    progress.max = files.length;
    progress.value = 0;
    const pending = new Map();
    const priorFailures = failed.length;
    for (const [i, item] of files.entries()) {
      const label = (i + 1) + localize(" of ", " / ") + files.length + " · ";
      let file = item;
      if (item.extract) {
        status.replaceChildren(localize("Extracting ", "展開中 ") + label, nameNode(item.name));
        try {
          file = await item.extract();
        } catch {
          failed.push([nameNode(item.path), localize(" (extraction)", "（展開）")]);
          progress.value = i + 1;
          continue;
        }
      }
      status.replaceChildren(localize("Uploading ", "アップロード中 ") + label, nameNode(item.name));
      try {
        pending.set(await upload(file), item);
      } catch {
        queue.push(item);
      }
      progress.value = i + 1;
    }
    if (pending.size) await waitForPreviews(pending, failed);
    processing += pending.size;
    completed += files.length - queue.length - pending.size - (failed.length - priorFailures);
    if (!queue.length && !failed.length && !processing && details.hidden) {
      const receipt = prepareReceipt("upload", {imported: completed - duplicates, duplicates, resetGallery: true});
      if (receipt) {
        location.replace(album + "&receipt=" + receipt);
        return;
      }
    }
    progress.hidden = true;
    link.hidden = false;
    input.disabled = button.disabled = false;
    const messages = [completed - duplicates + localize(" imported", "件を取り込みました")];
    if (duplicates) messages.push("\n", duplicates + localize(" skipped because they already exist in this space.", "件はこのスペースにあるためスキップしました。"));
    if (processing) messages.push("\n", processing + localize(" still processing. No need to upload again.", "件を処理中です。再アップロードは不要です。"));
    if (failed.length) {
      messages.push("\n", localize("Import failed: ", "取り込み失敗："));
      failed.forEach((parts, i) => messages.push(i ? ", " : "", ...parts));
    }
    if (queue.length) {
      messages.push("\n", localize("Upload failed: ", "アップロードに失敗しました："));
      queue.forEach((file, i) => messages.push(i ? ", " : "", nameNode(file.path || file.name)));
    }
    status.replaceChildren(...messages);
    button.textContent = queue.length ? localize("Retry failed (", "失敗した項目を再試行 (") + queue.length + ")" : uploadLabel;
    if (!queue.length) input.value = "";
  };
})();
