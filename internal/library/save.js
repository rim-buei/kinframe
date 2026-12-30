(() => {
  const dialog = document.querySelector("#save-files");
  const start = document.querySelector("[data-save]");
  if (!dialog?.showModal || !start) return;
  const status = dialog.querySelector("[role=status]");
  const progress = dialog.querySelector("progress");
  const primary = dialog.querySelector("[data-primary]");
  const dismiss = dialog.querySelector("[data-dismiss]");
  const skip = dialog.querySelector("[data-skip-batch]");
  const details = dialog.querySelector("details");
  const list = dialog.querySelector("ul");
  const help = dialog.querySelector("[data-save-help]");
  const batchLimit = 50_000_000;
  const videoLimit = 100 * 1024 * 1024;
  const ios = /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  const mobile = ios || navigator.userAgentData?.mobile || /Android|Mobi/i.test(navigator.userAgent);
  dialog.querySelector("[data-mobile-help]").hidden = !mobile;
  if (mobile) {
    for (const element of document.querySelectorAll(".zip-export")) element.hidden = true;
  }
  const urls = [];
  let controller;

  function downloadURL(original) {
    const url = new URL(original, location.href);
    url.searchParams.set("view", "download");
    return url.href;
  }

  function release() {
    controller?.abort();
    controller = null;
    skip.hidden = true;
    skip.onclick = null;
    primary.onclick = null;
    primary.hidden = true;
    progress.hidden = true;
    progress.value = 0;
    status.textContent = "";
    help.textContent = "";
    details.open = false;
    dismiss.textContent = localize("Cancel", "キャンセル");
    for (const url of urls) URL.revokeObjectURL(url);
    urls.length = 0;
    list.replaceChildren();
  }

  function action(label, callback, share = false) {
    primary.querySelector("span").textContent = label;
    primary.querySelector("svg").style.display = share ? "" : "none";
    primary.onclick = callback;
    primary.hidden = false;
  }

  function individual(...message) {
    status.replaceChildren(...message);
    details.open = true;
    dismiss.textContent = localize("Close", "閉じる");
  }

  function listDownloads(group) {
    return group.map(item => {
      const row = document.createElement("li");
      const link = document.createElement("a");
      link.href = item.url;
      link.textContent = localize("Open original", "原本を開く");
      link.target = "_blank";
      link.rel = "noopener";
      const download = document.createElement("a");
      download.href = downloadURL(item.url);
      download.textContent = localize("Save to Downloads", "ダウンロードに保存");
      const name = document.createElement("div");
      name.translate = false;
      name.textContent = item.name;
      row.append(name, link, download);
      list.append(row);
      return download;
    });
  }

  function batch(items, offset) {
    release();
    controller = new AbortController();
    const {signal} = controller;
    const group = [];
    let bytes = 0;
    for (const item of items.slice(offset)) {
      if (group.length && (group.length >= 10 || bytes + item.size > batchLimit)) break;
      group.push(item);
      bytes += item.size;
    }
    const end = offset + group.length;
    // A single video may use the full upload limit. Keep mixed batches small.
    const singleVideo = group.length === 1 && group[0].video;
    const maxBytes = singleVideo ? videoLimit : batchLimit;
    const range = items.length === group.length ? "" : `${localize("Items", "対象")} ${offset + 1}–${end}${localize(" of ", " / ")}${items.length}. `;
    const links = listDownloads(group);
    dialog.scrollTop = 0;

    function allowSkip() {
      if (end === items.length) return;
      skip.onclick = () => batch(items, end);
      skip.hidden = false;
    }

    function next() {
      skip.hidden = true;
      primary.hidden = true;
      dismiss.textContent = localize("Close", "閉じる");
      if (end < items.length) action(localize("Next batch", "次のグループへ"), () => batch(items, end));
    }

    if (bytes > maxBytes) {
      individual(range + localize("Too large to share. Open the original to save it directly.", "容量が大きすぎて共有できません。原本を開いて直接保存してください。"));
      next();
      return;
    }

    if (!navigator.share || !navigator.canShare) {
      individual(range + localize("Save each file using the links below.", "以下のリンクから個別に保存してください。"));
      next();
      return;
    }

    const files = [];
    const usedNames = new Set();
    progress.max = bytes || 1;
    async function prepare() {
      skip.hidden = true;
      primary.hidden = true;
      dismiss.textContent = localize("Cancel", "キャンセル");
      progress.hidden = false;
      let done = files.reduce((sum, file) => sum + file.size, 0);
      progress.value = done;
      while (files.length < group.length) {
        const index = files.length;
        const item = group[index];
        status.replaceChildren(range, `${localize("Preparing", "準備中")} ${index + 1}${localize(" of ", " / ")}${group.length} · ${(done / 1e6).toFixed(1)} / ${(bytes / 1e6).toFixed(1)} MB · `, nameNode(item.name));
        try {
          const response = await fetch(item.url, {signal});
          if (!response.ok || !/^(image|video)\//.test(response.headers.get("content-type"))) {
            throw Error("Original unavailable");
          }
          const blob = await response.blob();
          if (signal.aborted) return;
          if (!blob.size || blob.size !== item.size || done + blob.size > maxBytes) throw Error("Invalid size");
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
          individual(range, localize("Could not prepare ", ""), nameNode(item.name),
            localize(". Retry or open the originals below.", " を準備できませんでした。再試行するか、以下から原本を開いてください。"));
          action(localize("Retry", "再試行"), prepare);
          allowSkip();
          return;
        }
      }
      progress.hidden = true;
      dismiss.textContent = localize("Close", "閉じる");
      if (!navigator.canShare({files})) {
        individual(range + (singleVideo
          ? localize("This browser cannot share this video. Save it to Downloads, then open it in your file manager.", "このブラウザではこの動画を共有できません。ダウンロードに保存してからファイル管理アプリで開いてください。")
          : localize("This device cannot share these files together.", "この端末ではこれらのファイルをまとめて共有できません。")));
        next();
        return;
      }
      status.textContent = range + localize("Ready to save.", "保存の準備ができました。");
      if (ios) {
        help.textContent = localize("Tap Open share sheet, then look for Save Image or Save Video to add to Photos.", "「共有メニューを開く」をタップし、「画像を保存」または「ビデオを保存」を選ぶと写真アプリに追加できます。");
      } else if (/Android/.test(navigator.userAgent)) {
        help.textContent = localize("Tap Open share sheet and choose a photo app if available. For downloads, check Google Photos → Collections → On this device.", "「共有メニューを開く」をタップし、写真アプリがあれば選択してください。ダウンロードしたファイルは Google フォトの「コレクション」→「このデバイス内」で確認できます。");
      } else {
        help.textContent = localize("Choose Open share sheet to see available apps and save options.", "「共有メニューを開く」で利用できるアプリや保存方法を確認できます。");
      }
      // A fresh tap is required after asynchronous downloads on mobile.
      action(localize("Open share sheet", "共有メニューを開く"), async () => {
        try {
          await navigator.share({files});
          if (signal.aborted) return;
          help.textContent = "";
          status.textContent = range + (end < items.length ? localize("Continue with the next batch.", "次のグループに進んでください。") : localize("Check the destination app for your files.", "共有先のアプリでファイルをご確認ください。"));
          next();
        } catch (error) {
          if (signal.aborted) return;
          allowSkip();
          if (error.name === "AbortError") {
            individual(range + localize("Share canceled. Try again or save individually.", "共有をキャンセルしました。再試行するか、個別に保存してください。"));
          } else {
            individual(range + localize("Sharing failed. Try again or download each file below.", "共有に失敗しました。再試行するか、以下から個別にダウンロードしてください。"));
          }
        }
      }, true);
    }
    prepare();
  }

  function open(inputs) {
    const items = Array.from(inputs, input => {
      const link = input.closest("figure").querySelector("a");
      return {name: input.dataset.name, size: Number(input.dataset.size),
        video: link.hasAttribute("data-video"), url: link.dataset.original || link.href};
    });
    if (!items.length) return;
    if (!mobile && items.length === 1) {
      location.assign(downloadURL(items[0].url));
      return;
    }
    if (dialog.open) return;
    // Prepare the new contents before the browser paints or focuses the modal.
    if (mobile) {
      batch(items, 0);
    } else {
      release();
      listDownloads(items);
      individual(items.reduce((sum, item) => sum + item.size, 0) > zipLimit
        ? localize(`This selection exceeds the ${zipMiB} MiB ZIP limit. Save files individually or select fewer items.`,
          `ZIPの上限（${zipMiB} MiB）を超えています。個別に保存するか、選択する件数を減らしてください。`)
        : localize("Choose the files to download below.", "以下から保存するファイルを選んでください。"));
    }
    document.body.append(dialog);
    dialog.showModal();
    dialog.scrollTop = 0;
  }

  const zip = start.form.querySelector('[value="zip"]');
  const zipLimit = Number(zip.dataset.limit);
  const zipNote = start.form.querySelector("[data-zip-note]");
  const zipMiB = zipLimit / 1024 / 1024;
  zipNote.textContent = localize(`Over ${zipMiB} MiB ZIP limit`, `ZIP上限（${zipMiB} MiB）超過`);
  const saveLabel = start.title;
  function updateSave(inputs) {
    const multiple = !mobile && inputs.length > 1;
    const canZip = multiple && inputs.reduce((sum, input) => sum + Number(input.dataset.size), 0) <= zipLimit;
    zip.hidden = !canZip;
    zipNote.hidden = !multiple || canZip;
    start.hidden = false;
    const single = inputs.length === 1 ? inputs[0].closest("figure").querySelector("a") : null;
    start.title = start.querySelector("span").textContent = single
      ? (single.hasAttribute("data-video") ? localize("Save video", "動画を保存") : localize("Save image", "画像を保存"))
      : multiple ? localize("Save individually", "個別に保存") : saveLabel;
  }
  start.form.addEventListener("items-selected", event => updateSave(event.detail));
  updateSave([...document.querySelectorAll(".pick input:checked")]);
  start.onclick = () => open(document.querySelectorAll(".pick input:checked"));
  onMedia(batch => {
    for (const button of batch.querySelectorAll("[data-save-item]")) {
      // The mobile sheet temporarily moves the button outside its figure.
      const figure = button.closest("figure");
      const menu = button.closest("details");
      menu.hidden = false;
      button.hidden = false;
      button.onclick = () => {
        button.closest("dialog")?.close();
        menu.open = false;
        menu.querySelector("summary").focus({preventScroll: true});
        open([figure.querySelector(".pick input")]);
      };
    }
  });
  const current = document.querySelector("[data-save-current]");
  current.hidden = false;
  current.addEventListener("save-original", event => open([event.detail]));
  function cleanup() {
    // A queued close event can arrive after the next item has opened.
    if (dialog.open || !dialog.isConnected) return;
    dialog.remove();
    release();
  }
  dismiss.onclick = () => {
    dialog.close();
    cleanup();
  };
  dialog.onclose = cleanup;
})();
