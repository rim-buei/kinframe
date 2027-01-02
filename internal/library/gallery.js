// Loaded before the upload and save scripts on authenticated pages.
function localize(english, japanese) {
  return document.documentElement.lang === "ja" ? japanese : english;
}

const countFormat = new Intl.NumberFormat(document.documentElement.lang);
const captureFormat = new Intl.DateTimeFormat(document.documentElement.lang, {
  year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit",
  second: "2-digit", hourCycle: "h23", timeZone: "UTC"
});

// Format the recorded wall clock without converting it to the viewer's time zone.
function cameraTime(value) {
  const parts = value?.match(/^(\d{4}-\d\d-\d\d)[T ](\d\d:\d\d:\d\d(?:\.\d+)?)(Z|[+-]\d\d:\d\d)?$/);
  if (!parts) return value;
  const stamp = Date.parse(parts[1] + "T" + parts[2] + "Z");
  if (!Number.isFinite(stamp)) return value;
  const zone = parts[3];
  return captureFormat.format(stamp) + (zone ? " UTC" + (zone === "Z" ? "" : zone) : "");
}

function formatBytes(size) {
  const units = ["B", "kB", "MB", "GB", "TB"];
  let unit = 0;
  while (size >= 999.95 && unit < units.length - 1) {
    size /= 1000;
    unit++;
  }
  return Number(size.toFixed(1)) + " " + units[unit];
}

// Keep user-provided text separate from the surrounding translatable UI.
function nameNode(value) {
  const span = document.createElement("span");
  span.translate = false;
  span.textContent = value;
  return span;
}

function localizeTimes(root) {
  for (const element of root.querySelectorAll("time[data-expiry], time[data-archive-date], time[data-created]")) {
    element.textContent = new Date(element.dateTime).toLocaleString(document.documentElement.lang, {
      year: "numeric", month: "short", day: "numeric",
      hour: "2-digit", minute: "2-digit", second: "2-digit", timeZoneName: "short"
    });
  }
}
localizeTimes(document);

// Keep the original forms and submitters so browser validation and the
// server's permission, title and revision checks still apply.
(() => {
  const dialog = document.querySelector("#confirmation");
  if (!dialog) return;
  const accept = dialog.querySelector("[data-accept]");
  const title = dialog.querySelector("input");
  const supported = dialog.showModal && HTMLFormElement.prototype.requestSubmit;
  let approved;
  dialog.querySelector(".ghost").onclick = () => dialog.close();

  function ask(button, message, subject, album) {
    if (dialog.open) return;
    const form = button.form;
    const label = button.textContent.trim();
    dialog.querySelector("h2").textContent = label;
    const description = dialog.querySelector("p");
    description.textContent = message;
    if (subject) description.prepend(nameNode(subject), "\n\n");
    title.parentElement.hidden = album === undefined;
    title.value = "";
    title.oninput = () => { accept.disabled = album !== undefined && title.value !== album; };
    title.oninput();
    accept.textContent = label;
    accept.classList.toggle("danger", button.classList.contains("danger"));
    accept.onclick = () => {
      if (!dialog.open || accept.disabled) return;
      if (album !== undefined) form.elements.namedItem("confirm").value = title.value;
      dialog.close();
      approved = button;
      try {
        form.requestSubmit(button);
      } finally {
        approved = null;
      }
    };
    dialog.showModal();
  }

  // Without modal support, permanent deletion retains its inline confirmation.
  function bindDeletes(root) {
    for (const section of root.querySelectorAll("details[data-delete]")) {
      const summary = section.querySelector("summary");
      summary.setAttribute("aria-haspopup", "dialog");
      summary.onclick = event => {
        event.preventDefault();
        const {subject, title} = section.dataset;
        ask(section.querySelector("button"), section.querySelector("p").textContent, title ?? subject, title);
      };
    }
  }

  if (supported) {
    bindDeletes(document);
    document.querySelector(".trash-grid")?.addEventListener("media-added", event => bindDeletes(event.detail));
  }

  document.addEventListener("submit", event => {
    const button = event.submitter;
    if (!button || button === approved || event.defaultPrevented) return;
    const form = event.target;
    let message = button.dataset.confirm || form.dataset.confirm;
    if (button.value === "trash" && !form.hasAttribute("data-viewer-trash")) {
      const count = new FormData(form).getAll("item").length;
      message = localize(
        count === 1 ? "Move this item to trash? You can recover it for 30 days."
          : "Move " + count + " items to trash? You can recover them for 30 days.",
        count + "件をゴミ箱に移動しますか？30日間は元に戻せます。");
    }
    if (!message) return;
    const option = form.querySelector('input[name="archive-class"]:checked');
    if (option) message = option.dataset.className + "\n\n" + message;
    const subject = button.dataset.subject ?? form.dataset.subject;
    if (!supported && window.confirm(subject ? subject + "\n\n" + message : message)) return;
    event.preventDefault();
    if (supported) ask(button, message, subject);
  });
})();

(() => {
  const button = document.querySelector("#back-to-top");
  if (!button) return;
  function update() {
    const hidden = window.scrollY < Math.min(window.innerHeight * 0.8, 600);
    if (button.hidden !== hidden) button.hidden = hidden;
  }
  window.addEventListener("scroll", update, {passive: true});
  window.addEventListener("resize", update);
  window.addEventListener("pageshow", update);
  update();
  button.onclick = () => {
    document.querySelector(".mast").focus({preventScroll: true});
    const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
    window.scrollTo({top: 0, behavior: reduced ? "instant" : "smooth"});
  };
})();

// One live region for transient feedback. Keep errors that require action
// and ongoing jobs next to their controls.
const notice = document.querySelector("#notice");
let noticeTimer;
function notify(message) {
  if (!notice) return;
  clearTimeout(noticeTimer);
  notice.textContent = message;
  noticeTimer = setTimeout(() => { notice.textContent = ""; }, 4500);
}
window.addEventListener("pagehide", () => {
  if (notice) notice.textContent = "";
});

// Only a successful redirect echoes the random receipt. Store no names or
// media IDs and never use a message supplied by a URL.
const receiptKey = "kinframe:receipt:" + location.pathname;
let freshUpload = false;
function importMessage({imported, duplicates} = {}) {
  if (!Number.isSafeInteger(imported) || !Number.isSafeInteger(duplicates) || imported < 0 || duplicates < 0 || !(imported + duplicates)) {
    return localize("Import complete.", "取り込みが完了しました。");
  }
  if (!imported) return localize("All files are already in this space.", "すべてのファイルがこのスペースに登録済みです。");
  const message = localize(imported + " imported.", imported + "件を取り込みました。");
  return duplicates ? message + localize(" " + duplicates + " duplicates skipped.", "重複" + duplicates + "件をスキップしました。") : message;
}

function prepareReceipt(action, counts) {
  try {
    const id = crypto.randomUUID();
    sessionStorage.setItem(receiptKey, JSON.stringify({id, action, counts}));
    return id;
  } catch {
    return "";
  }
}

const jobErrors = {
  "archiving-failed": localize("Could not archive originals.", "原本のアーカイブに失敗しました。"),
  "restoring-failed": localize("Could not restore originals.", "原本の復元に失敗しました。"),
  "export-failed": localize("Could not create the ZIP file.", "ZIP の作成に失敗しました。"),
  "previews-failed": localize("Some files could not be imported.", "取り込めなかったファイルがあります。"),
  "trash-failed": localize("Could not finish emptying trash.", "ゴミ箱を空にできませんでした。"),
  "trash-partial": localize("Some items could not be deleted.", "削除できなかった項目があります。"),
};

(() => {
  const messages = {
    ...jobErrors,
    pin: localize("Album pinned for everyone.", "全員の一覧にピン留めしました。"),
    unpin: localize("Album unpinned for everyone.", "全員の一覧からピン留めを解除しました。"),
    "set-cover": localize("Cover updated.", "カバーを変更しました。"),
    "unset-cover": localize("Automatic cover restored.", "カバーを自動選択に戻しました。"),
    "edit-date": localize("Capture date and time updated.", "撮影日時を更新しました。"),
    move: localize("Moved to the destination album.", "別のアルバムに移動しました。"),
    trash: localize("Moved to trash.", "ゴミ箱に移動しました。"),
    undo: localize("Recovered from trash.", "ゴミ箱から元に戻しました。"),
    "album-trash": localize("Album moved to trash.", "アルバムをゴミ箱に移動しました。"),
    "album-undo": localize("Album recovered.", "アルバムを元に戻しました。"),
    "album-purge": localize("Album deletion started.", "アルバムの完全削除を開始しました。"),
    "empty-trash": localize("Started emptying trash.", "ゴミ箱を空にする処理を開始しました。"),
    purge: localize("Permanent deletion started.", "完全削除を開始しました。"),
    cleanup: localize("Deletion started.", "削除を開始しました。"),
    album: localize("Album created.", "アルバムを作成しました。"),
    space: localize("Space created.", "スペースを作成しました。"),
    rename: localize("Album name saved.", "アルバム名を保存しました。"),
    "rename-space": localize("Space name saved.", "スペース名を保存しました。"),
    "auto-archive": localize("Auto-archive settings saved.", "自動アーカイブ設定を保存しました。"),
    archive: localize("Archiving started.", "アーカイブを開始しました。"),
    restore: localize("Restoring originals.", "原本の復元を開始しました。"),
    "revoke-link": localize("Link revoked.", "共有リンクを無効にしました。"),
    membership: localize("Member role updated.", "メンバーの権限を変更しました。"),
    remove: localize("Member removed.", "メンバーを削除しました。"),
    preferences: localize("Preferences saved.", "設定を保存しました。"),
    upload: importMessage(),
    "archive-done": localize("Originals archived.", "原本をアーカイブしました。"),
    "restore-done": localize("Originals restored.", "原本を復元しました。"),
    "trash-done": localize("Trash items deleted.", "対象の項目を完全に削除しました。"),
    "zip-done": localize("ZIP ready to download.", "ZIP をダウンロードできます。"),
    "previews-done": localize("Preview processing finished.", "プレビューの処理が完了しました。"),
    "interrupted": localize("Some uploads were interrupted.", "中断されたアップロードがあります。"),
  };
  bindSettings(messages);
  document.addEventListener("submit", event => {
    const form = event.target;
    if (event.defaultPrevented || form.method !== "post") return;
    let action = event.submitter?.value;
    if (action === "membership" && form.elements.namedItem("role")?.value === "remove") action = "remove";
    if (!Object.hasOwn(messages, action)) return;
    const id = prepareReceipt(action);
    if (!id) return;
    const field = form.elements.namedItem("receipt") || document.createElement("input");
    field.type = "hidden";
    field.name = "receipt";
    field.value = id;
    form.append(field);
    setTimeout(() => field.remove(), 0);
  });

  const url = new URL(location.href);
  if (!url.searchParams.has("receipt")) return;
  const receipt = url.searchParams.get("receipt");
  url.searchParams.delete("receipt");
  history.replaceState(history.state, "", url);
  try {
    const pending = JSON.parse(sessionStorage.getItem(receiptKey));
    if (pending?.id !== receipt || !Object.hasOwn(messages, pending.action)) return;
    sessionStorage.removeItem(receiptKey);
    freshUpload = pending.action === "upload" && pending.counts?.resetGallery === true;
    notify(pending.action === "upload" ? importMessage(pending.counts) : messages[pending.action]);
  } catch { /* Storage may be disabled. */ }
})();

// Initialize the original grid and each detached batch before inserting it.
function onMedia(callback) {
  const grid = document.querySelector(".media-grid");
  if (!grid) return;
  callback(grid);
  grid.addEventListener("media-added", event => callback(event.detail));
}

onMedia(batch => {
  for (const time of batch.querySelectorAll(".media-item figcaption > time")) {
    time.textContent = cameraTime(time.textContent);
  }
});

// A failed lazy image can stay broken across dialog closes and history restores.
// Retry the authenticated URL, never a previously signed S3 redirect.
function watchThumbnails() {
  const viewer = document.querySelector(".viewer");
  const visible = new Set();
  const attempts = new WeakMap();
  const waiting = new Set();
  const active = () => !document.hidden && !viewer?.open && navigator.onLine !== false;
  function check(img) {
    if (!active() || !visible.has(img) || waiting.has(img)) return;
    // Resume lazy loads that did not start while the gallery was covered.
    if (!img.complete) {
      img.loading = "eager";
      return;
    }
    const n = attempts.get(img) || 0;
    if (img.naturalWidth || n >= 3) return;
    waiting.add(img);
    setTimeout(() => {
      waiting.delete(img);
      if (!active() || !visible.has(img) || !img.complete || img.naturalWidth) return;
      attempts.set(img, n + 1);
      const url = new URL(img.src);
      url.searchParams.set("retry", String(Date.now()));
      img.src = url.href;
    }, 500 * 3 ** n + Math.random() * 750);
  }
  const observer = new IntersectionObserver(entries => {
    for (const {target, isIntersecting} of entries) {
      if (isIntersecting) {
        visible.add(target);
        check(target);
      } else visible.delete(target);
    }
  });
  function observe(root) {
    for (const img of root.querySelectorAll(".media-item img, .album-card img")) {
      img.addEventListener("error", () => check(img));
      img.addEventListener("load", () => attempts.delete(img));
      observer.observe(img);
    }
  }
  observe(document);
  document.querySelector(".album-grid")?.addEventListener("albums-added", event => observe(event.detail));
  document.querySelector(".media-grid")?.addEventListener("media-added", event => observe(event.detail));
  const resume = () => visible.forEach(check);
  viewer?.addEventListener("close", resume);
  window.addEventListener("pageshow", resume);
  document.addEventListener("visibilitychange", resume);
  window.addEventListener("online", () => {
    visible.forEach(img => attempts.delete(img));
    resume();
  });
}
if ("IntersectionObserver" in window) watchThumbnails();

// Keep each job independent. Reload once results are available and it is
// safe to replace the grid, never in the middle of a selection or edit.
(() => {
  let navigating = false;
  function editing() {
    return document.hidden || document.querySelector(
      "dialog[open], .pick input:checked, [data-settings][open], .upload[open], #upload input:disabled, .photo-actions[open], [data-delete][open], #share:not([hidden])"
    ) || document.querySelector("#upload input")?.files.length ||
      [...document.querySelectorAll(".media-filter select, .media-filter input")].some(el =>
        el.tagName === "SELECT" ? el.value !== (el.querySelector("[selected]")?.value || "") : el.value !== el.defaultValue);
  }
  for (const panel of document.querySelectorAll("[data-job]")) {
    const job = panel.dataset.job;
    const link = panel.querySelector("a");
    link.hidden = true;
    const url = new URL(link.href);
    url.hash = "";
    url.searchParams.set("part", "status");
    if (job !== "export") url.searchParams.delete("export");
    const pending = new Set(panel.dataset.pending?.trim().split(" ").reverse());
    let batch = [];
    let imported = 0, duplicates = 0, interrupted = 0, failed = 0;
    let delay = 2000;
    const slow = job === "archiving" || job === "restoring";
    async function check() {
      if (pending.size) {
        url.searchParams.delete("watch");
        if (!batch.length) batch = [...pending];
        for (const id of batch.slice(0, 48)) url.searchParams.append("watch", id);
      }
      const result = await fetch(url, {redirect:"error", cache:"no-store", signal:AbortSignal.timeout?.(15000)});
      if (!result.ok) throw Error("Status unavailable");
      if (job === "trash") {
        const state = result.headers.get("X-Job-State");
        if (result.status === 202) {
          if (state === "retrying") panel.querySelector("span").textContent =
            localize("Retrying pending deletions…", "未完了の項目の削除を再試行しています…");
          return;
        }
        if (result.status !== 204) throw Error("Unexpected status");
        if (state === "deleted") return "trash-done";
        if (state === "partial") return "trash-partial";
        if (state === "failed") return job + "-failed";
        throw Error("Unknown trash status");
      }
      const state = await result.json();
      if (job !== "previews") {
        if (state === job) return;
        if (state === "failed") return job + "-failed";
        if (state === "glacier") return "archive-done";
        if (state === "hot") return "restore-done";
        if (state === "available") return "zip-done";
        throw Error("Unexpected state");
      }
      const before = pending.size;
      // Walk the whole range before retrying slow items. A query can return
      // fewer than 48 watched items when unrelated rows fall between them.
      if (!Object.hasOwn(state, batch[0])) throw Error("Missing status");
      batch = batch.slice(Object.keys(state).length);
      for (const [id, status] of Object.entries(state)) {
        if (status === "uploading" || !pending.delete(id)) continue;
        if (status === "ready") imported++;
        if (status === "duplicate") duplicates++;
        if (status === "interrupted") interrupted++;
        if (["failed","purging","purge-failed"].includes(status)) failed++;
      }
      if (!pending.size) {
        if (failed) return job + "-failed";
        if (interrupted) return "interrupted";
        return imported + duplicates ? "upload" : "previews-done";
      }
      if (pending.size < before) {
        panel.querySelector("b").textContent = countFormat.format(pending.size);
        delay = 1500;
      }
    }
    function finish(action) {
      if (navigating) return;
      if (editing()) {
        panel.classList.add("settled");
        panel.querySelector("span").textContent = jobErrors[action] ||
          localize("Results ready.", "処理結果を確認できます。");
        setTimeout(() => finish(action), 1500);
        return;
      }
      navigating = true;
      const target = new URL(link.href);
      const receipt = prepareReceipt(action, {imported, duplicates});
      if (receipt) target.searchParams.set("receipt", receipt);
      location.replace(target.href);
    }
    async function refresh() {
      if (navigating || panel.hidden) return;
      if (document.hidden) {
        document.addEventListener("visibilitychange", refresh, {once:true});
        return;
      }
      try {
        const action = await check();
        if (action) return finish(action);
        delay = Math.min(slow ? 120000 : 10000, Math.round(delay * 1.5));
      } catch {
        panel.classList.add("settled");
        panel.querySelector("span").textContent = localize("Could not check progress.", "進捗を確認できませんでした。");
        link.hidden = false;
        return;
      }
      setTimeout(refresh, delay);
    }
    setTimeout(refresh, delay);
  }
})();

function initTimeline() {
  let disposed = false;
  const albums = document.querySelector(".album-grid");
  const grid = albums || document.querySelector(".media-grid");
  const next = document.querySelector('.pager a[rel="next"]');
  if (!grid?.dataset.after || !next) return;
  const pager = next.parentElement;
  const nextLabel = next.querySelector("span");
  const seen = new Set([...document.querySelectorAll("[data-key]")].map(node => node.dataset.key));
  const observer = "IntersectionObserver" in window && new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) load();
  }, {rootMargin: "0px 0px 600px"});
  let pending;
  async function append() {
    const url = new URL(next.href);
    if (grid.classList.contains("trash-grid")) url.searchParams.set("part", "grid");
    else url.searchParams.set("view", albums ? "albums" : "timeline");
    if (albums) url.searchParams.set("sort", document.querySelector("#album-sort").value);
    const response = await fetch(url, {redirect: "error", signal: AbortSignal.timeout?.(30000)});
    if (!response.ok) throw new Error("Timeline unavailable");
    const template = document.createElement("template");
    template.innerHTML = await response.text();
    if (disposed) return false;
    const fragment = template.content;
    const batch = fragment.querySelector(albums ? ".album-grid" : ".media-grid");
    if (!batch || batch.dataset.context !== grid.dataset.context || batch.dataset.after === grid.dataset.after) {
      throw new Error("Timeline changed");
    }
    // A capture time may have changed since the preceding request.
    for (const node of fragment.querySelectorAll("[data-key]")) {
      if (seen.has(node.dataset.key)) (node.closest(".album-tile") || node).remove();
      else seen.add(node.dataset.key);
    }
    let day = grid.querySelector(".media-day:last-of-type time")?.dateTime;
    for (const heading of batch.querySelectorAll(".media-day")) {
      const date = heading.querySelector("time").dateTime;
      if (day === date || !heading.nextElementSibling?.matches(".media-item")) heading.remove();
      else day = date;
    }
    if (albums) grid.dispatchEvent(new CustomEvent("albums-added", {detail: fragment}));
    for (const status of fragment.querySelectorAll(".removed")) {
      pager.before(status);
    }
    grid.dataset.after = batch.dataset.after;
    if (grid.dataset.after) {
      const target = new URL(next.href);
      target.searchParams.set("after", grid.dataset.after);
      next.href = target.href;
    } else {
      if (pager.querySelector('[rel="first"]')) next.remove();
      else pager.remove();
    }
    if (!albums) grid.dispatchEvent(new CustomEvent("media-added", {detail: batch}));
    grid.append(...batch.children);
    return true;
  }
  function load() {
    if (disposed) return Promise.resolve(false);
    if (pending) return pending;
    if (!grid.dataset.after) return Promise.resolve(false);
    if (observer) observer.unobserve(pager);
    nextLabel.textContent = localize("Loading…", "読み込み中…");
    pending = append().then(() => {
      nextLabel.textContent = localize("Load more", "さらに読み込む");
      if (!disposed && grid.dataset.after && observer) observer.observe(pager);
      return true;
    }).catch(() => {
      // Keep the existing grid and selection. Retry only on an explicit click.
      nextLabel.textContent = localize("Could not load more. Retry", "読み込めませんでした。再試行");
      return false;
    }).finally(() => { pending = null; });
    return pending;
  }
  next.addEventListener("click", event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    load();
  });
  nextLabel.textContent = localize("Load more", "さらに読み込む");
  pager.setAttribute("aria-live", "polite");
  if (observer) observer.observe(pager);
  return {load, hasMore: () => !!grid.dataset.after, dispose() { disposed = true; observer?.disconnect(); }};
}

const filters = document.querySelector(".media-filter form");
if (filters) {
  const {start, end} = filters.elements;
  const validate = () => {
    end.setCustomValidity(start.value && end.value && start.value > end.value
      ? localize("Choose an end date on or after the start date.", "終了日は開始日以降にしてください。") : "");
  };
  filters.addEventListener("input", validate);
  validate();
}

let timeline = initTimeline();

// Reuse the existing forms, including after an incremental search.
document.addEventListener("click", event => {
  const trigger = event.target.closest("[data-open-create], [data-open-upload]");
  if (!trigger) return;
  const panel = document.querySelector(trigger.hasAttribute("data-open-create") ? ".heading .create" : ".heading .upload");
  panel.open = true;
  panel.querySelector("input").focus();
  panel.querySelector("form").scrollIntoView({block: "nearest"});
});

(() => {
  const input = document.querySelector("#album-search");
  if (!input) return;
  const grid = document.querySelector(".album-grid");
  const status = document.querySelector("#search-status");
  const sort = document.querySelector("#album-sort");
  let timer, pending, composing = false;

  async function search() {
    const term = input.value.trim();
    if (term === grid.dataset.query) return;
    const controller = pending = new AbortController();
    const url = new URL(location.pathname, location.origin);
    url.searchParams.set("space", input.form.elements.namedItem("space").value);
    url.searchParams.set("sort", sort.value);
    if (term) url.searchParams.set("q", term);
    const timeout = setTimeout(() => controller.abort(), 30000);
    const loading = setTimeout(() => {
      if (pending === controller) status.textContent = localize("Searching…", "検索中…");
    }, 400);
    try {
      const response = await fetch(url.href + "&view=albums", {redirect: "error", signal: controller.signal});
      if (!response.ok) throw new Error();
      const template = document.createElement("template");
      template.innerHTML = await response.text();
      if (pending !== controller) return;
      const fragment = template.content;
      const batch = fragment.querySelector(".album-grid");
      if (!batch || batch.dataset.context !== grid.dataset.context || batch.dataset.query !== term) throw new Error();
      history.replaceState(history.state, "", url);
      timeline?.dispose();
      document.querySelector(".pager")?.remove();
      grid.dispatchEvent(new CustomEvent("albums-added", {detail: fragment}));
      Object.assign(grid.dataset, batch.dataset);
      grid.replaceChildren(...batch.children);
      batch.remove();
      grid.parentElement.append(fragment);
      timeline = initTimeline();
      status.textContent = "";
    } catch {
      if (pending === controller) status.textContent = localize("Search failed. Press Enter to retry.", "検索できませんでした。Enterで再試行してください。");
    } finally {
      clearTimeout(loading);
      clearTimeout(timeout);
      if (pending === controller) pending = null;
    }
  }

  function schedule(event) {
    clearTimeout(timer);
    pending?.abort();
    pending = null;
    status.textContent = "";
    if (!composing && !event.isComposing) timer = setTimeout(search, input.value ? 250 : 0);
  }
  grid.addEventListener("click", event => {
    if (!event.target.closest("[data-clear-search]") || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    input.value = "";
    input.focus();
    schedule(event);
  });
  input.addEventListener("compositionstart", event => { composing = true; schedule(event); });
  input.addEventListener("compositionend", event => { composing = false; schedule(event); });
  input.addEventListener("input", schedule);
  input.form.addEventListener("submit", event => {
    if (event.defaultPrevented || sort.value !== sort.querySelector("option[selected]").value) return;
    event.preventDefault();
    if (!composing) {
      clearTimeout(timer);
      if (!pending) search();
    }
  });
})();

// The authenticated redirect is no-store. Keep only the three JPEG previews
// around the current item, including in-flight requests, for this viewer.
function previewWindow(links) {
  const entries = new Map();
  let timer;
  let activeDisplay;
  function trim(center) {
    clearTimeout(timer);
    for (const [index, entry] of entries) {
      if (center !== undefined && Math.abs(center - index) <= 1) continue;
      entries.delete(index);
      entry.controller.abort();
      if (entry.url) URL.revokeObjectURL(entry.url);
    }
  }
  function load(index, priority) {
    if (entries.has(index)) return entries.get(index);
    const link = links[index];
    if (!link) return;
    const src = link.hasAttribute("data-video") ? link.dataset.poster : link.href;
    if (!src) return;
    const controller = new AbortController();
    const entry = {controller};
    entries.set(index, entry);
    entry.pending = fetch(src, {priority, signal: controller.signal})
      .then(response => {
        if (!response.ok) throw Error("Preview unavailable");
        return response.blob();
      })
      .then(blob => {
        if (controller.signal.aborted || blob.type !== "image/jpeg") throw Error("Invalid preview");
        entry.url = URL.createObjectURL(blob);
        if (priority === "low") {
          const img = new Image();
          img.src = entry.url;
          img.decode?.().catch(() => {});
          entry.image = img;
        }
        return entry.url;
      })
      .catch(() => {
        // Fall back to a normal image request only if this item is displayed.
        if (entries.get(index) === entry) entries.delete(index);
        return src;
      });
    return entry;
  }
  return {
    peek(index, display) {
      const entry = entries.get(index) || (!navigator.connection?.saveData && load(index, "low"));
      if (entry?.url) return display(entry.url);
      // A quick swipe can beat the preview. Use the grid thumbnail until it arrives.
      const thumb = links[index].querySelector("img");
      if (thumb?.naturalWidth) display(thumb.currentSrc);
      entry?.pending?.then(() => {
        if (entries.get(index) === entry && entry.url) display(entry.url);
      });
    },
    show(index, display) {
      activeDisplay = display;
      trim(index);
      const entry = load(index, "high");
      if (!entry) return;
      if (entry.url) display(entry.url);
      else entry.pending.then(url => {
        if (activeDisplay === display) display(url);
      });
    },
    warm(index) {
      clearTimeout(timer);
      if (navigator.connection?.saveData) return;
      timer = setTimeout(() => {
        load(index - 1, "low");
        load(index + 1, "low");
      }, 120);
    },
    clear() {
      activeDisplay = null;
      trim();
    }
  };
}

function bindSwipe(stage, navigate, drag) {
  let start, dragging;
  function cancel() {
    start = null;
    if (dragging) drag.release(0);
    dragging = false;
  }
  stage.addEventListener("touchstart", event => {
    cancel();
    if (event.touches.length !== 1 || window.visualViewport?.scale > 1) return;
    drag.finish();
    const touch = event.touches[0];
    const media = event.target;
    // Leave native video scrubbing and fullscreen controls alone.
    if (media.controls && (document.fullscreenElement || media.webkitDisplayingFullscreen ||
        touch.clientY >= media.getBoundingClientRect().bottom - 64)) return;
    start = touch;
  }, {passive: true});
  stage.addEventListener("touchmove", event => {
    if (!start || event.touches.length !== 1) return cancel();
    const dx = event.touches[0].clientX - start.clientX;
    const dy = event.touches[0].clientY - start.clientY;
    if (!dragging) {
      if (Math.max(Math.abs(dx), Math.abs(dy)) < 7) return;
      if (Math.abs(dx) <= 2 * Math.abs(dy)) return cancel();
      dragging = true;
    }
    if (event.cancelable) event.preventDefault();
    drag.move(dx);
  }, {passive: false});
  stage.addEventListener("touchcancel", cancel);
  stage.addEventListener("touchend", event => {
    if (!start || event.touches.length) return cancel();
    const end = event.changedTouches[0];
    const dx = end.clientX - start.clientX;
    const dy = end.clientY - start.clientY;
    const step = Math.abs(dx) > 50 && Math.abs(dx) > 2 * Math.abs(dy) ? -Math.sign(dx) : 0;
    start = null;
    if ((dragging || step) && event.cancelable) event.preventDefault();
    if (dragging) {
      dragging = false;
      drag.release(step);
    } else if (step) navigate(step);
  }, {passive: false});
  return () => { start = null; dragging = false; };
}

// Move both frames on one strip. Only the centered item ever owns a player.
function swipeStrip(stage, reducedMotion, adjacent, commit, setDragging = () => {}) {
  const strip = stage.querySelector(".swipe-strip");
  let neighbor = stage.querySelector(".swipe-neighbor");
  let placeholder = stage.querySelector(".viewer-placeholder");
  let distance = 0, side = 0, animation, destination, revision = 0;
  const translate = x => `translate3d(${x}px,0,0)`;
  function reset() {
    setDragging(false);
    revision++;
    animation?.cancel();
    animation = null;
    side = destination = distance = 0;
    strip.style.transform = "";
    neighbor.hidden = true;
    neighbor.removeAttribute("src");
  }
  function finish() {
    if (!animation) return;
    const step = destination;
    // Keep the incoming frame painted while the centered preview decodes.
    // Only the outgoing buffer is cleared by reset().
    let poster = "";
    if (step && !neighbor.hidden && neighbor.src) {
      [placeholder, neighbor] = [neighbor, placeholder];
      placeholder.style.transform = "";
      poster = placeholder.src;
    }
    reset();
    if (step) commit(step, poster);
  }
  function move(dx, step = -Math.sign(dx)) {
    if (reducedMotion.matches) return;
    setDragging(true);
    if (!distance) distance = stage.getBoundingClientRect().width + 8;
    if (step && side !== step) {
      const id = ++revision;
      neighbor.hidden = true;
      neighbor.removeAttribute("src");
      neighbor.style.transform = translate(step * distance);
      const available = adjacent(step, url => {
        if (revision !== id) return;
        neighbor.src = url;
        neighbor.hidden = false;
      });
      side = available ? step : 0;
    }
    const shift = side ? Math.min(distance, Math.abs(dx)) : Math.min(32, Math.abs(dx) * 0.2);
    strip.style.transform = translate(Math.sign(dx) * shift);
  }
  function slide(step) {
    if (reducedMotion.matches || !strip.animate) return false;
    move(0, step);
    // Offscreen lazy thumbnails may not be loaded. Avoid sliding in an empty frame.
    if (neighbor.hidden) {
      reset();
      return false;
    }
    release(step, true);
    return true;
  }
  function release(step, full = false) {
    if (reducedMotion.matches || !distance || !strip.animate || (step && step !== side)) {
      reset();
      if (step) commit(step);
      return;
    }
    destination = step;
    const end = translate(-step * distance);
    animation = strip.animate([{transform: strip.style.transform}, {transform: end}],
      {duration: full ? 230 : step ? 180 : 140,
       easing: full ? "cubic-bezier(.22,.61,.36,1)" : "ease-out", fill: "forwards"});
    const id = revision;
    animation.onfinish = () => { if (revision === id) finish(); };
  }
  return {move, release, slide, finish, reset, get placeholder() { return placeholder; }};
}

(() => {
  const viewer = document.querySelector(".viewer");
  if (!viewer?.showModal) return;

  const links = [];
  const previews = previewWindow(links);
  const image = viewer.querySelector("img");
  const video = viewer.querySelector("video");
  const error = viewer.querySelector("[role=alert]");
  const count = viewer.querySelector("[aria-live]");
  const save = viewer.querySelector("[data-save-current]");
  if (save) save.onclick = () => {
    if (save.disabled) return;
    video.pause();
    const input = links[current].closest("figure").querySelector(".pick input");
    save.dispatchEvent(new CustomEvent("save-original", {detail: input}));
  };
  const steps = viewer.querySelectorAll("[data-step]");
  let current = 0;
  const trash = viewer.querySelector("[data-viewer-trash]");
  const info = viewer.querySelector("[data-info]");
  const panel = viewer.querySelector(".photo-info");
  const list = panel.querySelector("dl");
  const prev = document.querySelector('.pager [rel="prev"]');

  function detail(label, value) {
    if (!value) return;
    const dt = document.createElement("dt");
    const dd = document.createElement("dd");
    dt.textContent = label;
    dd.append(value);
    list.append(dt, dd);
  }

  function showDetails() {
    const data = links[current].dataset;
    panel.querySelector("h2").textContent = data.filename;
    list.replaceChildren();
    const edited = Object.hasOwn(data, "camera");
    detail(edited ? localize("Captured (edited)", "撮影日時（編集済み）") : localize("Captured", "撮影日時"),
      cameraTime(data.captured) || localize("Unknown", "不明"));
    if (edited) detail(localize("Original capture time", "元の撮影日時"), cameraTime(data.camera) || localize("Unknown", "不明"));
    if (!data.captured && data.uploaded) {
      detail(localize("Album order", "アルバムの並び順"),
        localize("Uses upload time", "アップロード日時を使用") + " · " + cameraTime(data.uploaded));
    }
    if (data.device) detail(localize("Camera", "撮影機種"), data.device);
    if (data.lens) detail(localize("Lens", "レンズ"), data.lens);
    if (data.exposure) detail(localize("Camera settings", "撮影条件"), data.exposure);
    if (data.uploaded) detail(localize("Uploaded (local time)", "アップロード日時（端末の時刻）"),
      new Date(data.uploaded).toLocaleString(document.documentElement.lang, {dateStyle:"medium", timeStyle:"long"}));
    const kind = data.kind === "video" ? localize("Video", "動画") : localize("Photo", "写真");
    const format = data.format?.split("/")[1]?.toUpperCase();
    detail(localize("File type", "種類"), [kind, format === "OCTET-STREAM" ? "" : format].filter(Boolean).join(" · "));
    detail(localize("Original size", "原本サイズ"), data.filesize);
    const loaded = !video.hidden && video.readyState >= 1 && video.src === links[current].href;
    const width = Number(data.width) || (loaded && video.videoWidth);
    const height = Number(data.height) || (loaded && video.videoHeight);
    if (width && height) detail(localize("Resolution", "解像度"), width + " × " + height);
    const seconds = Number(data.seconds) || (loaded && Math.floor(video.duration));
    if (Number.isFinite(seconds)) {
      const pad = n => String(n).padStart(2, "0");
      detail(localize("Duration", "再生時間"), Math.floor(seconds / 3600) + ":" + pad(Math.floor(seconds / 60) % 60) + ":" + pad(seconds % 60));
    }
    detail(localize("Album", "アルバム"), nameNode(panel.dataset.album));
    detail(localize("Storage class", "保存クラス"), panel.dataset.storage);
  }
  video.addEventListener("loadedmetadata", () => { if (!panel.hidden) showDetails(); });
  function toggleInfo(open) {
    panel.hidden = !open;
    info.setAttribute("aria-expanded", String(open));
    if (open) {
      showDetails();
      panel.scrollTop = 0;
    }
  }
  info.onclick = () => toggleInfo(panel.hidden);
  viewer.addEventListener("cancel", event => {
    if (panel.hidden) return;
    event.preventDefault();
    toggleInfo(false);
    info.focus();
  });

  function crossPage(link, edge) {
    if (!link) return;
    const href = link.href;
    link.hash = edge;
    link.click();
    link.href = href;
  }

  function stopVideo() {
    if (!video.hasAttribute("src")) return;
    video.pause();
    video.removeAttribute("src");
    video.removeAttribute("poster");
    video.load();
  }

  const offset = Number(viewer.dataset.offset);
  let request = 0;
  const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
  const stage = viewer.querySelector(".photo-stage");
  const retry = stage.querySelector("[data-retry]");
  const loading = stage.querySelector("[data-loading]");
  let dragging = false, paging = false, ready = false;
  function updateActions() {
    const locked = !ready || dragging || paging;
    if (save) save.disabled = locked;
    if (trash) trash.querySelector("button").disabled = locked;
  }
  trash?.addEventListener("submit", event => {
    if (trash.querySelector("button").disabled) {
      event.preventDefault();
      event.stopPropagation();
    }
  });
  const drag = swipeStrip(stage, reducedMotion, (step, display) => {
    const index = current + step;
    const link = links[index];
    if (!link) return false;
    previews.peek(index, display);
    return true;
  }, (step, poster) => show(current + step, {poster}), active => {
    dragging = active;
    updateActions();
  });
  const cancelGesture = bindSwipe(stage, navigate, drag);
  function resetSwipe() {
    cancelGesture();
    drag.reset();
  }
  reducedMotion.addEventListener?.("change", () => {
    drag.finish();
    resetSwipe();
  });
  function updatePosition() {
    const more = timeline?.hasMore();
    const loaded = offset + links.length;
    const total = countFormat.format(more ? Math.max(loaded, Number(viewer.dataset.total)) : loaded);
    const number = countFormat.format(offset + current + 1);
    count.textContent = `${number} / ${total}`;
    const link = links[current];
    const movie = link.hasAttribute("data-video");
    const kind = movie ? localize("Video", "動画") : link.dataset.kind === "video"
      ? localize("Video preview", "動画のプレビュー") : localize("Photo", "写真");
    const label = localize(`${kind} ${number} of ${total}`, `${kind}、全${total}件中${number}件目`);
    if (movie) video.setAttribute("aria-label", label);
    else image.alt = label;
    for (const button of steps) {
      const target = current + Number(button.dataset.step);
      button.disabled = (target < 0 && !prev) || (target >= links.length && !more);
    }
  }
  function navigate(direction) {
    drag.finish();
    show(current + direction, {direction});
  }
  async function show(index, {play = false, direction = 0, poster = ""} = {}) {
    const id = ++request;
    paging = false;
    resetSwipe();
    if (index < 0) return crossPage(prev, "view-last");
    while (index >= links.length && timeline?.hasMore()) {
      paging = true;
      updateActions();
      count.textContent = localize("Loading…", "読み込み中…");
      const ok = await timeline.load();
      if (!viewer.open || request !== id) return;
      paging = false;
      updateActions();
      if (!ok) {
        count.textContent = localize("Load failed. Try Next again.", "読み込み失敗。次へで再試行");
        return;
      }
    }
    if (index >= links.length) return updatePosition();
    if (direction && drag.slide(direction)) {
      video.pause();
      return;
    }
    ready = false;
    updateActions();
    image.onload = image.onerror = null;
    image.removeAttribute("src");
    stopVideo();
    current = index;
    const link = links[index];
    const movie = link.hasAttribute("data-video");
    if (save) save.querySelector("span").textContent = movie ? localize("Save video", "動画を保存") : localize("Save image", "画像を保存");
    updatePosition();
    error.hidden = retry.hidden = true;
    image.hidden = true;
    video.hidden = !movie;
    const thumb = link.querySelector("img");
    if (!poster && thumb?.naturalWidth) poster = thumb.currentSrc;
    const placeholder = drag.placeholder;
    placeholder.hidden = !poster;
    loading.hidden = movie || !!poster;
    if (movie && poster) video.poster = poster;
    if (!poster) placeholder.removeAttribute("src");
    else if (placeholder.src !== poster) placeholder.src = poster;
    if (trash) {
      trash.querySelector("input").value = link.closest("figure").querySelector(".pick input").value;
      trash.dataset.subject = link.dataset.filename;
      trash.dataset.confirm =
        localize("Move this item to trash? You can recover it for 30 days.", "ゴミ箱に移動しますか？30日間は元に戻せます。");
    }
    if (!panel.hidden) toggleInfo(true);
    previews.show(index, url => {
      if (!viewer.open || current !== index) return;
      if (movie) {
        if (!video.hidden && video.poster !== url) video.poster = url;
      } else {
        image.onload = async () => {
          const loaded = image.onload;
          if (image.decode) {
            try { await image.decode(); } catch { /* The loaded image is still usable. */ }
          }
          if (!viewer.open || image.src !== url || image.onload !== loaded) return;
          image.onload = image.onerror = null;
          placeholder.hidden = loading.hidden = true;
          image.hidden = false;
          ready = true;
          updateActions();
        };
        image.onerror = () => {
          if (viewer.open && image.src === url) failPreview(false);
        };
        image.src = url;
      }
    });
    previews.warm(index);
    if (index === links.length - 1 && timeline?.hasMore() && !navigator.connection?.saveData) timeline.load();
    if (movie) {
      video.src = link.href;
      // The poster is visible independently of video metadata or playback.
      if (play) video.play().catch(() => {
        // Native controls remain available if the browser blocks autoplay.
      });
    }
  }

  onMedia(batch => {
    for (const link of batch.querySelectorAll("[data-photo], [data-video]")) {
      const index = links.push(link) - 1;
      link.addEventListener("click", event => {
        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        viewer.showModal();
        show(index, {play: true});
      });
    }
    if (viewer.open) {
      updatePosition();
      previews.warm(current);
    }
  });
  viewer.addEventListener("close", () => {
    if (viewer.open) return;
    request++;
    ready = false;
    image.onload = image.onerror = null;
    drag.placeholder.removeAttribute("src");
    resetSwipe();
    stopVideo();
    image.hidden = true;
    image.removeAttribute("src");
    previews.clear();
    toggleInfo(false);
    links[current]?.scrollIntoView({block: "nearest"});
  });
  video.addEventListener("playing", () => {
    if (!video.hidden && video.currentSrc === links[current].href) drag.placeholder.hidden = true;
  });
  video.addEventListener("loadedmetadata", () => {
    if (!viewer.open || video.hidden || !video.readyState || video.currentSrc !== links[current].href) return;
    ready = true;
    updateActions();
  });
  video.addEventListener("error", () => {
    if (viewer.open && !video.hidden && video.error && video.hasAttribute("src")) failPreview(true);
  });
  function failPreview(movie) {
    ready = false;
    image.hidden = video.hidden = drag.placeholder.hidden = loading.hidden = true;
    error.textContent = movie
      ? localize("Cannot play the original in this browser.", "このブラウザでは原本を再生できません。")
      : localize("Could not load this preview.", "プレビューを読み込めませんでした。");
    error.hidden = retry.hidden = false;
  }
  retry.onclick = () => {
    previews.clear();
    show(current);
  };
  viewer.querySelector("[data-close]").onclick = () => viewer.close();
  for (const button of steps) {
    button.onclick = () => navigate(Number(button.dataset.step));
  }
  viewer.addEventListener("keydown", event => {
    if (event.target === video || event.altKey || event.metaKey || event.ctrlKey) return;
    if (event.key === "Home" || event.key === "End") {
      event.preventDefault();
      show(event.key === "Home" ? 0 : links.length - 1);
    }
    if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
      event.preventDefault();
      // Holding a key should advance one complete frame at a time.
      if (event.repeat && (dragging || paging)) return;
      navigate(event.key === "ArrowLeft" ? -1 : 1);
    }
  });
  if (links.length && ["#view-first", "#view-last"].includes(location.hash)) {
    viewer.showModal();
    show(location.hash === "#view-first" ? 0 : links.length - 1);
    history.replaceState(null, "", "#photos");
  }
})();
(() => {
  const openMenus = () => document.querySelectorAll(".account[open], .photo-actions[open]");
  const sheet = document.querySelector("#photo-sheet");
  const compact = matchMedia("(max-width: 760px), (pointer: coarse) and (hover: none)");
  if (sheet) {
    sheet.onclose = () => {
      if (!sheet.open) sheet.querySelector(".menu")?.remove();
    };
    sheet.onclick = event => {
      if (event.target !== sheet) return;
      const rect = sheet.getBoundingClientRect();
      if (event.clientY < rect.top || event.clientX < rect.left || event.clientX > rect.right) sheet.close();
    };
  }
  function position(menu, panel) {
    const anchor = menu.querySelector("summary").getBoundingClientRect();
    const width = document.documentElement.clientWidth;
    const left = Math.max(8, Math.min(anchor.right - panel.offsetWidth, width - panel.offsetWidth - 8));
    panel.style.right = (anchor.right - left - panel.offsetWidth) + "px";
    const below = innerHeight - anchor.bottom - 12;
    const above = anchor.top - 12;
    const flip = panel.scrollHeight + 2 > below && above > below;
    panel.classList.toggle("above", flip);
    panel.style.maxHeight = (flip ? above : below) + "px";
  }
  window.addEventListener("resize", () => {
    for (const menu of document.querySelectorAll(".photo-actions[open]")) {
      const panel = menu.querySelector(".menu");
      if (panel) position(menu, panel);
    }
  });
  // Let save.js bind the buttons first. Detach closed panels so WebKit
  // doesn't leave parts of the previous menu painted over the grid.
  document.addEventListener("DOMContentLoaded", () => onMedia(batch => {
    for (const menu of batch.querySelectorAll(".photo-actions")) {
      const panel = menu.querySelector(".menu");
      const trigger = menu.querySelector("summary");
      trigger.addEventListener("click", event => {
        if (!compact.matches || !sheet?.showModal) return;
        event.preventDefault();
        sheet.querySelector(".menu")?.remove();
        sheet.prepend(panel);
        sheet.setAttribute("aria-label", trigger.getAttribute("aria-label"));
        trigger.focus({preventScroll: true});
        sheet.showModal();
      });
      const sync = () => {
        if (menu.open) {
          menu.append(panel);
          position(menu, panel);
        } else if (panel.parentElement === menu) panel.remove();
      };
      menu.addEventListener("toggle", sync);
      sync();
    }
  }));
  document.addEventListener("click", event => {
    if (event.target.closest("#confirmation")) return;
    for (const menu of openMenus()) {
      if (!menu.contains(event.target)) menu.open = false;
    }
  });
  document.addEventListener("keydown", event => {
    if (event.key !== "Escape" || document.querySelector("dialog[open]")) return;
    for (const menu of openMenus()) {
      menu.open = false;
      menu.querySelector("summary").focus();
    }
  });
})();

// A partial day can be cleared even when there is no room to complete it.
function dayTarget(total, count, remaining) {
  if (count === total || (count && total - count > remaining)) return 0;
  return Math.min(total, count + remaining);
}

(() => {
  const form = document.querySelector("#selection");
  if (!form) return;
  const items = [];
  const limit = Number(form.dataset.limit);
  const grid = document.querySelector(".media-grid");
  grid.classList.add("selectable");
  const actions = form.querySelector("[data-actions]");
  const all = form.querySelector("[data-all]");
  const menu = form.querySelector("#selection-actions");
  function closeMenu() {
    if (actions.getAttribute("aria-expanded") !== "true") return;
    if (menu.contains(document.activeElement)) actions.focus({preventScroll: true});
    actions.setAttribute("aria-expanded", "false");
  }
  actions.onclick = () => {
    if (actions.getAttribute("aria-expanded") === "true") closeMenu();
    else actions.setAttribute("aria-expanded", "true");
  };
  document.addEventListener("click", event => {
    if (!actions.contains(event.target) && !menu.contains(event.target)) closeMenu();
  });
  menu.addEventListener("click", event => {
    if (event.target.closest("button")) closeMenu();
  }, true);
  const move = form.querySelector("#move-items");
  if (move) {
    const search = move.querySelector("input[type=search]");
    const list = move.querySelector("fieldset");
    const empty = list.querySelector("[role=status]");
    const submit = move.querySelector('[value="move"]');
    const choices = [...list.querySelectorAll("label")].map(label => ({
      label, radio: label.querySelector("input"), name: label.querySelector("span").textContent.toLowerCase()
    }));
    function filter() {
      const term = search.value.trim().toLowerCase();
      let matches = 0;
      for (const {label, radio, name} of choices) {
        const match = name.includes(term);
        label.hidden = radio.disabled = !match;
        if (!match) radio.checked = false;
        else matches++;
      }
      list.scrollTop = 0;
      empty.hidden = matches > 0;
      submit.disabled = !list.querySelector(":checked");
    }
    search.addEventListener("input", event => { if (!event.isComposing) filter(); });
    search.addEventListener("compositionend", filter);
    list.onchange = () => { submit.disabled = !list.querySelector(":checked"); };
    // The selection form's first submit action is Share, not Move.
    move.addEventListener("keydown", event => {
      if (event.key === "Enter" && !event.isComposing && event.target.matches("input")) {
        event.preventDefault();
        if (event.target === search) list.querySelector("input:enabled")?.focus();
        else if (!submit.disabled) submit.click();
      }
    });
    form.querySelector("[data-move]").onclick = () => {
      search.value = "";
      const previous = list.querySelector(":checked");
      if (previous) previous.checked = false;
      list.disabled = false;
      filter();
      move.showModal();
    };
    move.querySelector("[data-cancel]").onclick = () => move.close();
    move.onclose = () => { if (!move.open) list.disabled = true; };
  }
  const groups = [];
  let day;
  let selected = new Set();
  let anchor = -1;
  let hover = -1;
  let highlighted = [];
  let partial = false;
  const progress = document.querySelector("#selection-progress");
  const status = progress.querySelector("p");
  const dismiss = progress.querySelector("button");
  dismiss.onclick = () => progress.close();
  progress.oncancel = event => { if (dismiss.hidden) event.preventDefault(); };

  // This listener runs after confirmation, including the approved requestSubmit.
  document.addEventListener("submit", async event => {
    const source = event.target;
    const action = event.submitter?.value;
    if (event.defaultPrevented || !selected.size ||
        !(source === form && ["move", "trash"].includes(action) ||
          action === "edit-date" && source.closest("#date-editor"))) return;
    event.preventDefault();
    if (progress.open) return;
    const body = new URLSearchParams(new FormData(source));
    body.set("action", action);
    body.set("batch", "1");
    const ids = body.getAll("item");
    const receipt = body.get("receipt");
    // Invalidate a day selection still waiting for the next timeline page.
    selected = new Set(selected);
    const dest = new URL(form.dataset.album, location.origin);
    if (receipt) dest.searchParams.set("receipt", receipt);
    move?.close();
    source.closest("dialog")?.close();
    dismiss.hidden = true;
    status.textContent = localize("Processing " + ids.length + (ids.length === 1 ? " item…" : " items…"), ids.length + "件を処理中…");
    progress.showModal();
    let response;
    try {
      response = await fetch(location.href, {method: "POST", body, redirect: "error", signal: AbortSignal.timeout?.(35000)});
    } catch { /* The connection may have closed after a successful write. */ }
    const completed = Number(response?.headers.get("X-Selection-Completed") || 0);
    if (action === "move" && (response?.status === 204 || completed > 0)) {
      document.dispatchEvent(new Event("media-moved"));
    }
    if (response?.status === 204) {
      location.assign(dest.href);
      return;
    }
    if (completed > 0 && completed < ids.length) {
      partial = true;
      const done = new Set(ids.slice(0, completed));
      for (const item of selected) {
        if (!done.has(item.value)) continue;
        item.checked = false;
        item.disabled = true;
        item.closest("figure").hidden = true;
      }
      anchor = items.findLastIndex(item => item.checked);
      update();
    }
    status.textContent = response && response.status < 500
      ? localize(completed + " of " + ids.length + " completed. The remaining items are still selected. Check the album before retrying.",
          ids.length + "件中" + completed + "件が完了しました。残りは選択中です。内容を確認してから再試行してください。")
      : localize("Could not confirm the result. Check the album before retrying.",
          "処理結果を確認できませんでした。再試行の前にアルバムを確認してください。");
    dismiss.hidden = false;
    dismiss.focus();
  });

  function preview(shift) {
    for (const item of highlighted) item.parentElement.classList.remove("preview");
    highlighted = [];
    if (!shift || anchor < 0 || hover < 0) return;
    const range = items.slice(Math.min(anchor, hover), Math.max(anchor, hover) + 1).filter(item => !item.disabled);
    if (range.filter(item => !selected.has(item)).length > limit - selected.size) return;
    highlighted = range;
    for (const item of highlighted) item.parentElement.classList.add("preview");
  }
  function refreshGroups() {
    const remaining = limit - selected.size;
    for (const group of groups) {
      const {box, members, total, hint} = group;
      const count = members.filter(item => item.checked).length;
      const full = count === total;
      const blocked = total - count > remaining;
      box.checked = full;
      box.indeterminate = count > 0 && !full;
      box.disabled = partial || group.loading || (!remaining && !count);
      if (box === all) {
        box.disabled = partial || group.loading || total > limit;
        box.parentElement.hidden = partial || !total;
        box.parentElement.querySelector("small").hidden = total <= limit;
        continue;
      }
      let text = countFormat.format(total) + localize(total === 1 ? " item" : " items", "件");
      if (partial) text = "";
      else if (group.loading) text += localize(" · Loading…", " · 読み込み中…");
      else if (blocked && count) text += localize(" · Clear " + count + " selected", " · 選択中の" + count + "件を解除");
      else if (blocked && remaining) text += localize(" · Select first " + remaining, " · 先頭" + remaining + "件を選択");
      else if (blocked) text += localize(" · Limit reached", " · 上限に達しました");
      if (hint.textContent !== text) hint.textContent = text;
    }
  }
  function update() {
    const checked = items.filter(item => item.checked);
    if (checked.length > limit) {
      for (const item of items) item.checked = selected.has(item);
      refreshGroups();
      preview(false);
      if (press) press.limited = true;
      notify(localize("Select up to " + limit + " items at a time.", "一度に選択できるのは" + limit + "件までです。"));
      return false;
    }
    const count = checked.length;
    if (Boolean(selected.size) !== Boolean(count)) {
      for (const link of grid.querySelectorAll(".media-item > a")) link.inert = count > 0;
    }
    if (!count && form.contains(document.activeElement)) {
      const target = items[anchor] ?? selected.values().next().value;
      target?.focus({preventScroll: true});
    }
    selected = new Set(checked);
    refreshGroups();
    form.querySelector("output strong").textContent = localize(count + " selected", count + "件選択中");
    form.querySelector("output small").textContent = formatBytes(checked.reduce((sum, input) => sum + Number(input.dataset.size), 0)) +
      (count === limit ? localize(" · Limit reached", " · 選択上限です")
        : localize(" · " + (limit - count) + " more allowed", " · あと" + (limit - count) + "件選択可能"));
    closeMenu();
    form.dispatchEvent(new CustomEvent("items-selected", {detail: checked}));
    preview(false);
    if (!count) anchor = -1;
    if (!count && partial) location.replace(form.dataset.album);
    return true;
  }
  function cancel() {
    for (const item of items) item.checked = false;
    update();
  }
  form.addEventListener("reset", event => {
    event.preventDefault();
    cancel();
  });
  function bindGroup(box, members, total, hint) {
    const group = {box, members, total, hint, loading: false};
    groups.push(group);
    box.onchange = async () => {
      const before = selected;
      const count = members.filter(item => item.checked).length;
      const target = dayTarget(total, count, limit - selected.size);
      if (members.length < target) {
        group.loading = true;
        refreshGroups();
        // Fetch only enough batches for the target. Never extend a selection
        // changed or cancelled while a batch was in flight.
        while (before === selected && members.length < target &&
               (box === all || day === group) && timeline?.hasMore()) {
          if (!await timeline.load()) break;
        }
        group.loading = false;
        refreshGroups();
        if (before !== selected) return;
      }
      if (members.length < target || (target > 0 && members.length > total)) {
        refreshGroups();
        notify(localize("Could not load the full selection. Try again or reload the album.",
          "すべての項目を読み込めませんでした。再試行するか、アルバムを再読み込みしてください。"));
        return;
      }
      members.forEach((item, index) => { item.checked = index < target; });
      if (update()) anchor = target ? items.indexOf(members[target - 1]) : -1;
    };
    return group;
  }

  function selectRange(start, end, previous) {
    items.forEach((item, i) => {
      item.checked = !item.disabled && (previous[i] || (i >= Math.min(start, end) && i <= Math.max(start, end)));
    });
    if (update()) anchor = end;
  }
  function bindItem(item, i) {
    const label = item.parentElement;
    label.onmouseenter = event => {
      hover = i;
      if (event.shiftKey) preview(true);
    };
    label.onmouseleave = () => {
      hover = -1;
      preview(false);
    };
    label.onclick = event => {
      if (event.shiftKey && anchor >= 0) {
        // A label click normally dispatches another click on its checkbox.
        if (event.target !== item) event.preventDefault();
        selectRange(anchor, i, items.map(input => input.checked));
      } else if (event.target === item) {
        if (!update()) return;
        if (item.checked) anchor = i;
        else if (anchor === i) anchor = items.findLastIndex(input => input.checked);
      }
    };
  }
  document.addEventListener("keydown", event => {
    if (!selected.size || document.querySelector("dialog[open]")) return;
    if (event.key === "Escape") {
      if (actions.getAttribute("aria-expanded") === "true") closeMenu();
      else cancel();
    }
    if (event.key === "Shift") preview(true);
  });
  document.addEventListener("keyup", event => {
    if (event.key === "Shift") preview(false);
  });

  // Leave native scrolling alone until the hold succeeds. Keep a snapshot
  // so dragging back over a range preserves earlier, unrelated selections.
  let press;
  function stopPress() {
    if (!press) return;
    clearTimeout(press.timer);
    cancelAnimationFrame(press.frame);
    press = null;
  }
  function drag() {
    const {x, y, start, previous} = press;
    const top = form.getBoundingClientRect().bottom;
    const tile = document.elementFromPoint(x, Math.max(top + 1, y))?.closest(".media-item");
    const end = items.indexOf(tile?.querySelector(".pick input"));
    if (end >= 0 && end !== anchor) {
      selectRange(start, end, previous);
      if (press.limited) return;
    }
    const speed = y < top + 36 ? -10 : y > innerHeight - 36 ? 10 : 0;
    if (speed) {
      const before = window.scrollY;
      window.scrollBy(0, speed);
      if (window.scrollY !== before) press.frame = requestAnimationFrame(drag);
    }
  }
  grid.addEventListener("touchstart", event => {
    stopPress();
    const tile = event.target.closest(".media-item");
    if (!tile || event.touches.length !== 1 || event.target.closest("figcaption")) return;
    const {clientX: x, clientY: y} = event.touches[0];
    const start = items.indexOf(tile.querySelector(".pick input"));
    press = {x, y, start};
    press.timer = setTimeout(() => {
      press.previous = items.map(item => item.checked);
      selectRange(start, start, press.previous);
    }, 450);
  }, {passive: true});
  grid.addEventListener("touchmove", event => {
    if (!press) return;
    if (event.touches.length !== 1 || !event.cancelable) return stopPress();
    const {clientX: x, clientY: y} = event.touches[0];
    if (!press.previous) {
      if (Math.hypot(x - press.x, y - press.y) > 8) stopPress();
      return;
    }
    event.preventDefault();
    if (press.limited) return;
    cancelAnimationFrame(press.frame);
    press.x = x;
    press.y = y;
    drag();
  }, {passive: false});
  grid.addEventListener("touchend", event => {
    if (press?.previous && event.cancelable) event.preventDefault();
    stopPress();
  }, {passive: false});
  grid.addEventListener("touchcancel", stopPress);
  grid.addEventListener("contextmenu", event => {
    if (press) event.preventDefault();
  });
  window.addEventListener("blur", () => {
    stopPress();
    preview(false);
  });

  bindGroup(all, items, Number(form.dataset.total));
  onMedia(batch => {
    // When a day spans batches, the next tiles continue the last group.
    for (const tile of batch.children) {
      if (tile.matches(".media-day")) {
        const label = document.createElement("label");
        const box = document.createElement("input");
        box.type = "checkbox";
        const hint = document.createElement("span");
        label.append(box, tile.querySelector("time"), hint);
        tile.append(label);
        day = bindGroup(box, [], Number(tile.dataset.total), hint);
      } else {
        const item = tile.querySelector(".pick input");
        tile.querySelector("a").inert = selected.size > 0;
        bindItem(item, items.push(item) - 1);
        const select = tile.querySelector("[data-select-item]");
        if (select) {
          const menu = select.closest("details");
          menu.hidden = select.hidden = false;
          select.onclick = () => {
            select.closest("dialog")?.close();
            menu.open = false;
            item.click();
            item.focus({preventScroll: true});
          };
        }
        if (day) day.members.push(item);
      }
    }
    if (batch === grid) update();
    else refreshGroups();
  });
})();

(() => {
  const button = document.querySelector("[data-share]");
  if (!button) return;
  const result = document.querySelector("[data-share-result]");
  const panel = document.querySelector("#share");
  const toggle = document.querySelector("[data-share-toggle]");
  const endpoint = new URL(button.dataset.share, location.origin);
  const selection = button.hasAttribute("data-selection");
  const title = selection ? localize("Shared selection · Kinframe", "共有された項目 · Kinframe") : localize("Shared album · Kinframe", "共有アルバム · Kinframe");
  const copy = document.querySelector("[data-copy-share]");
  const label = button.querySelector("span");
  let prepared = "", request;

  function reset() {
    request?.abort();
    request = null;
    prepared = "";
    button.disabled = copy.disabled = false;
    copy.hidden = result.hidden = true;
    label.textContent = localize("Share link", "リンクを共有");
  }
  function showShare(open) {
    reset();
    panel.hidden = !open;
    toggle.setAttribute("aria-expanded", String(open));
  }
  toggle.hidden = false;
  toggle.onclick = () => showShare(panel.hidden);
  showShare(location.hash === "#share");
  window.addEventListener("pagehide", reset);
  button.hidden = false;

  async function prepare(controller) {
    const timeout = setTimeout(() => controller.abort(), 15000);
    try {
      const response = await fetch(endpoint, {
        method: "POST", body: new URLSearchParams({action: "prepare-link", proof: button.dataset.proof}),
        redirect: "error", signal: controller.signal
      });
      if (!response.ok) throw new Error();
      const link = new URL(await response.text());
      if (link.origin !== location.origin || !/\/s\/[\w-]{16}$/.test(link.pathname)) throw new Error();
      return link.href;
    } finally {
      clearTimeout(timeout);
    }
  }
  async function copyLink(url, current) {
    try {
      await navigator.clipboard.writeText(url);
      if (current !== request) return;
      notify(panel.querySelector("img")
        ? localize("Link copied. Anyone with the link can see the thumbnail.", "リンクをコピーしました。リンクを知っている人は誰でもサムネイルを確認できます。")
        : localize("Link copied. Only space members can open it.", "リンクをコピーしました。開けるのはスペースのメンバーだけです。"));
    } catch {
      if (current !== request) return;
      const input = document.createElement("input");
      input.readOnly = true;
      input.translate = false;
      input.value = url;
      input.setAttribute("aria-label", localize("Sharing link", "共有リンク"));
      result.replaceChildren(localize("Copy this link for space members: ", "スペースのメンバー用にこのリンクをコピーしてください。"), input);
      result.hidden = false;
      input.select();
    }
  }

  // Only an explicit share starts a write. Keep the URL for a fresh tap
  // when the network request outlasts the browser's user activation.
  async function share(copyOnly) {
    if (request) return;
    const current = request = new AbortController();
    button.disabled = copy.disabled = true;
    result.hidden = true;
    try {
      if (!prepared && !selection) {
        result.hidden = false;
        result.textContent = localize("Preparing link…", "リンクを準備しています…");
        const url = await prepare(current);
        if (current !== request) return;
        prepared = url;
        result.hidden = true;
      }
      const url = selection ? endpoint.href : prepared;
      if (copyOnly || !navigator.share) return await copyLink(url, current);
      if (navigator.userActivation?.isActive !== false) {
        try {
          await navigator.share({title, url});
          return;
        } catch (error) {
          if (current !== request || error.name === "AbortError") return;
        }
      }
      label.textContent = localize("Open share sheet", "共有メニューを開く");
      copy.hidden = result.hidden = false;
      result.textContent = localize("Link ready. Open the share sheet or copy the link.", "リンクを準備しました。共有メニューを開くか、リンクをコピーしてください。");
    } catch {
      if (current !== request) return;
      result.hidden = false;
      result.textContent = localize("Could not prepare a link. Refresh the page and try again.", "リンクを準備できませんでした。ページを再読み込みしてください。");
    } finally {
      if (current === request) {
        request = null;
        button.disabled = copy.disabled = false;
      }
    }
  }
  button.onclick = () => share(false);
  copy.onclick = () => share(true);
})();

// Keep navigation local to the tab. Shared URLs never carry a browsing position.
(() => {
  const scope = document.querySelector("main[data-browse]")?.dataset.browse;
  const sort = document.querySelector("#album-sort");
  const grid = document.querySelector(".media-grid");
  const query = new URLSearchParams(location.search);
  if (!scope) return;

  const prefix = "kinframe:" + location.pathname + ":" + scope + ":";
  const album = query.get("album");
  const after = query.get("after") || "";
  const order = sort?.querySelector("option[selected]")?.value || "captured";
  const view = query.get("view");
  const sublist = view === "links" || view === "trash";
  const listKey = () => {
    const params = new URLSearchParams(location.search);
    const term = params.get("q");
    return "list:" + order + ":" + (params.get("after") || "") + (term ? ":q:" + term : "");
  };
  const filterNames = ["kind", "camera", "start", "end"];
  const filterKey = filters ? filterNames.filter(k => query.get(k))
    .map(k => ":" + k + "=" + encodeURIComponent(query.get(k))).join("") : "";
  const key = sort ? null : (sublist ? view : "album") + ":" + album + ":" + after + filterKey;
  function read(name) {
    try { return JSON.parse(sessionStorage.getItem(prefix + name)); } catch { return null; }
  }
  function write(name, value) {
    try { sessionStorage.setItem(prefix + name, JSON.stringify(value)); } catch { /* Storage may be disabled. */ }
  }

  // A history snapshot may contain an old album order or a moved item.
  const lastMove = read("lastMove");
  const lastSettings = read("lastSettings");
  document.addEventListener("settings-changed", () => write("lastSettings", Date.now()));
  document.addEventListener("media-moved", () => write("lastMove", Date.now()));
  window.addEventListener("pageshow", event => {
    if (event.persisted && (lastMove !== read("lastMove") || lastSettings !== read("lastSettings"))) {
      location.reload();
    }
  });

  // Keep private navigation state (including the links cursor) out of
  // selection previews and shared URLs. Only rebuild the local back link.
  const linkParams = [...filterNames, "galleryAfter", "after"];
  const backLinks = document.querySelector("[data-back-links]");
  if (backLinks) {
    const origin = read("return-links:" + album);
    if (origin) {
      const url = new URL(backLinks.href);
      if (typeof origin === "string") url.searchParams.set("after", origin);
      for (const name of linkParams) {
        if (origin[name]) url.searchParams.set(name, origin[name]);
      }
      backLinks.href = url.href;
    }
  }
  if (query.has("set") || (!grid && !sort && !sublist)) return;
  if (view === "links") {
    write("return-links:" + album, Object.fromEntries(linkParams.filter(k => query.get(k)).map(k => [k, query.get(k)])));
  }

  // The list is paged, so remember its cursor as well as the selected order.
  let preferred;
  if (sort) {
    document.querySelector("[data-space-trash]")?.addEventListener("click", () => {
      const params = new URLSearchParams(location.search);
      write("return:trash", {order, after: params.get("after"), term: params.get("q")});
    });
    document.querySelector(".album-grid").addEventListener("click", event => {
      const card = event.target.closest(".album-card");
      if (!card) return;
      preferred = card.dataset.key;
      const params = new URLSearchParams(location.search);
      write("return:" + preferred, {order, after: params.get("after"), term: params.get("q")});
    });
  } else if (grid || sublist) {
    const back = document.querySelector("[data-back-space]");
    const origin = read("return:" + (album || "trash"));
    if (back && origin?.order) {
      const url = new URL(back.href);
      url.searchParams.set("sort", origin.order);
      if (origin.term) url.searchParams.set("q", origin.term);
      if (origin.after) url.searchParams.set("after", origin.after);
      back.href = url.href;
    }
    document.addEventListener("submit", event => {
      if (!event.defaultPrevented && event.target.method === "post") {
        preferred = new FormData(event.target).get("item");
      }
    });
  }

  const cards = document.getElementsByClassName(sort ? "album-card" : "media-item");
  const visible = node => {
    const rect = node.getBoundingClientRect();
    return rect.bottom > 0 && rect.top < innerHeight;
  };
  window.addEventListener("pagehide", () => {
    if (location.hash === "#members" || query.has("export")) return;
    const positionKey = sort ? listKey() : key;
    if (scrollY <= 0) return write(positionKey, null);
    const nodes = [...cards];
    let index = nodes.findIndex(node => node.dataset.key === preferred && visible(node));
    if (index < 0) index = nodes.findIndex(visible);
    if (index < 0) return write(positionKey, {y: scrollY});
    // Neighbours keep the same row in view if an edit removes the anchor.
    const anchors = [index, index + 1, index - 1].map(i => nodes[i]).filter(Boolean)
      .map(node => ({id: node.dataset.key, top: node.getBoundingClientRect().top}));
    // A viewport can straddle two batches. Load enough rows below the
    // anchor so the browser won't clamp the restored scroll position.
    let through = index;
    while (through + 1 < nodes.length && visible(nodes[through + 1])) through++;
    write(positionKey, {through, anchors, y: scrollY});
  });

  window.addEventListener("pageshow", async event => {
    if (sort) sort.value = order;
    if (event.persisted || location.hash || query.has("export")) return;
    // Only a redirect from the upload form starts at the unfiltered top.
    // Background preview completion should keep the user's reading position.
    if (freshUpload && album && !sublist) {
      freshUpload = false;
      write(key, null);
      window.scrollTo(0, 0);
      return;
    }
    const saved = read(sort ? listKey() : key);
    if (!saved) return;
    const stop = new AbortController();
    const cancel = () => stop.abort();
    for (const type of ["pointerdown", "touchstart", "wheel", "keydown", "pagehide"]) {
      window.addEventListener(type, cancel, {signal: stop.signal, passive: true});
    }
    try {
      // Allow native history restoration to finish before aligning the row.
      await new Promise(resolve => setTimeout(resolve, 0));
      // Replay only the batches needed for the previous position, even if
      // the item was removed or its capture date moved it much further down.
      while (!stop.signal.aborted && timeline?.hasMore() && cards.length <= saved.through) {
        if (!await timeline.load()) break;
      }
      if (stop.signal.aborted) return;
      const nodes = [...cards];
      for (const anchor of saved.anchors || []) {
        const node = nodes.find(item => item.dataset.key === anchor.id);
        if (node) {
          window.scrollBy(0, node.getBoundingClientRect().top - anchor.top);
          return;
        }
      }
      window.scrollTo(0, saved.y);
    } finally {
      cancel();
    }
  });
})();

document.querySelector("#album-sort")?.addEventListener("change", event => {
  event.target.form.requestSubmit();
});

// Keep the inline disclosure usable when modal dialogs are unavailable.
function bindSettings(messages) {
  const settings = document.querySelector("[data-settings]");
  if (!settings || !window.HTMLDialogElement?.prototype.showModal) return;
  const summary = settings.querySelector("summary");
  const trigger = document.createElement("button");
  trigger.type = "button";
  trigger.className = summary.className;
  trigger.setAttribute("aria-haspopup", "dialog");
  trigger.append(...summary.childNodes);

  const dialog = document.createElement("dialog");
  dialog.className = "settings-dialog";
  dialog.setAttribute("aria-labelledby", "settings-title");
  dialog.append(settings.querySelector(".settings-panel"));
  document.body.append(dialog);
  settings.replaceWith(trigger);

  const close = dialog.querySelector("[data-settings-close]");
  close.hidden = false;
  close.onclick = () => dialog.close();
  trigger.onclick = () => {
    for (const form of dialog.querySelectorAll("form")) form.reset();
    for (const section of dialog.querySelectorAll("details")) section.open = false;
    dialog.querySelector("[data-settings-status]").textContent = "";
    dialog.showModal();
    dialog.scrollTop = 0;
  };
  bindSettingSaves(dialog, messages);
}

function bindSettingSaves(dialog, messages) {
  const status = dialog.querySelector("[data-settings-status]");
  let saving = false, reload = false, timer;
  dialog.addEventListener("cancel", event => {
    if (saving) event.preventDefault();
  });
  dialog.addEventListener("close", () => {
    // Refresh the gallery badge, detached menus and signed sharing preview together.
    if (reload) location.reload();
  });

  // Run after confirmation (including requestSubmit), before redirect receipts.
  document.addEventListener("submit", async event => {
    const form = event.target;
    const button = event.submitter;
    if (event.defaultPrevented || !dialog.contains(form) || !button) return;
    if (saving) return event.preventDefault();
    if (!form.matches("[data-setting], [data-cover-setting] form")) return;
    event.preventDefault();
    const action = button.value;
    const body = new URLSearchParams(new FormData(form));
    body.set("action", action);
    body.set("inline", "1");
    saving = true;
    let focus = button;
    const controls = [...dialog.querySelectorAll("button:enabled"), ...form.querySelectorAll("input:enabled, select:enabled")];
    for (const control of controls) control.disabled = true;
    dialog.setAttribute("aria-busy", "true");
    clearTimeout(timer);
    status.removeAttribute("data-error");
    status.textContent = localize("Saving…", "保存中…");
    try {
      const response = await fetch(location.href, {
        method: "POST", body, redirect: "error", signal: AbortSignal.timeout?.(15000)
      });
      if (action === "auto-archive") {
        if (response.status !== 200) throw Error("Rule update failed");
        const template = document.createElement("template");
        template.innerHTML = await response.text();
        const rule = template.content.querySelector(".auto-archive");
        if (!rule) throw Error("Missing rule");
        localizeTimes(rule);
        rule.querySelector("details").open = true;
        form.closest(".auto-archive").replaceWith(rule);
        focus = rule.querySelector("button");
      } else {
        if (response.status !== 204) throw Error("Settings update failed");
        if (action === "pin" || action === "unpin") {
          const pinned = action === "pin";
          button.setAttribute("aria-checked", String(pinned));
          button.value = pinned ? "unpin" : "pin";
        } else if (action === "unset-cover") {
          reload = true;
          const section = form.closest("[data-cover-setting]");
          section.querySelector("p").hidden = true;
          section.querySelector("p + p").hidden = false;
          form.remove();
          focus = section.querySelector("[tabindex]");
        } else {
          const input = form.elements.namedItem("name");
          const name = body.get("name").trim();
          input.defaultValue = input.value = name;
          document.querySelector("h1").textContent = name;
          document.title = name + " · Kinframe";
          const info = document.querySelector(".photo-info");
          if (info) info.dataset.album = name;
          const remove = dialog.querySelector(".album-removal");
          if (remove) remove.dataset.subject = name;
        }
        document.dispatchEvent(new Event("settings-changed"));
      }
      status.textContent = messages[action];
      timer = setTimeout(() => { status.textContent = ""; }, 4500);
    } catch {
      status.setAttribute("data-error", "");
      status.textContent = localize("Could not confirm the settings change. Try again.", "保存を確認できませんでした。もう一度お試しください。");
    } finally {
      saving = false;
      dialog.removeAttribute("aria-busy");
      for (const control of controls) control.disabled = false;
      if (focus.isConnected && (document.activeElement === dialog || !dialog.contains(document.activeElement))) {
        focus.focus({preventScroll: true});
      }
    }
  });
}

for (const image of document.querySelectorAll(".link-cover img")) {
  const unavailable = () => {
    image.hidden = true;
    image.nextElementSibling.hidden = false;
  };
  image.addEventListener("error", unavailable, {once: true});
  if (image.complete && !image.naturalWidth) unavailable();
}

for (const linkResult of document.querySelectorAll(".invite-result, .link-result")) {
  const input = linkResult.querySelector("input[readonly]");
  const button = linkResult.querySelector("button");
  const status = linkResult.querySelector("[role=status]");
  button.hidden = false;
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(input.value);
      status.textContent = "";
      notify(localize("Link copied.", "リンクをコピーしました。"));
    } catch {
      const details = input.closest("details");
      if (details) details.open = true;
      input.focus();
      input.select();
      status.textContent = localize("Copy the selected link.", "選択したリンクをコピーしてください。");
    }
  };
}

(() => {
  const button = document.querySelector("[data-edit-date]");
  const dialog = document.querySelector("#date-editor");
  if (!button || !dialog?.showModal) return;
  const form = dialog.querySelector("form");
  const fields = form.elements;
  const group = form.querySelector("fieldset");
  const output = group.querySelector("output");
  const legend = group.querySelector("legend");
  const items = form.querySelector("[data-items]");
  let first;
  let multiple;
  button.hidden = false;
  form.querySelector("[data-cancel]").onclick = () => dialog.close();

  function updateDate() {
    const shift = fields.mode.value === "shift";
    group.hidden = group.disabled = fields.mode.value === "reset";
    legend.textContent = shift
      ? localize("Earliest item: ", "最も早い撮影日時：") + cameraTime(first)
      : multiple ? localize("Apply to all selected items", "選択した全件に適用") : "";
    const seconds = String(fields.seconds.valueAsNumber).padStart(2, "0");
    const value = fields.day.value + " " + fields.clock.value.slice(0, 5) + ":" + seconds;
    fields.dateTime.value = value;
    output.textContent = "";
    if (!shift || ![fields.day, fields.clock, fields.seconds].every(field => field.validity.valid)) return;
    // Interpret both wall clocks in the same fixed zone, including across DST.
    const stamp = text => Date.parse(text.replace(" ", "T") + "Z");
    const delta = (stamp(value) - stamp(first)) / 1000;
    if (!Number.isFinite(delta)) return;
    const absolute = Math.abs(delta);
    const days = Math.floor(absolute / 86400);
    const time = new Date(absolute * 1000).toISOString().slice(11, 19);
    output.textContent = localize("Shift: ", "変更量：") + (delta < 0 ? "−" : "+") +
      (days ? days + localize(" days ", "日 ") : "") + time;
  }

  button.onclick = () => {
    const selected = [...document.querySelectorAll(".pick input:checked")];
    if (!selected.length) return;
    form.reset();
    items.replaceChildren();
    for (const item of selected) {
      for (const [name, value] of [["item", item.value], ["rev", item.dataset.rev]]) {
        const field = document.createElement("input");
        field.type = "hidden";
        field.name = name;
        field.value = value;
        items.append(field);
      }
    }
    first = selected.map(item => item.dataset.clock).sort()[0];
    multiple = selected.length > 1;
    form.querySelector("[data-date-summary]").replaceChildren(multiple
      ? selected.length + localize(" selected", "件選択中") : nameNode(selected[0].dataset.name));
    form.querySelector("[data-fallback]").hidden = !selected.some(item => item.hasAttribute("data-upload-time"));
    const edited = selected.some(item => item.hasAttribute("data-edited"));
    form.querySelector("[data-shift]").hidden = !multiple;
    form.querySelector("[data-set]").hidden = !multiple && !edited;
    form.querySelector("[data-set] span").textContent = multiple
      ? localize("Set the same date & time", "すべて同じ日時にする") : localize("Set date & time", "日時を指定");
    form.querySelector("[data-reset]").hidden = !edited;
    fields.mode.value = multiple ? "shift" : "set";
    fields.day.value = first.slice(0, 10);
    fields.clock.value = first.slice(11, 16);
    fields.seconds.value = first.slice(17, 19);
    updateDate();
    dialog.showModal();
    dialog.scrollTop = 0;
  };
  form.oninput = updateDate;
  form.onsubmit = updateDate;
})();

// A whole album can span many timeline pages. Only send explicit, reviewed
// IDs for execution, even if more media arrives while the dialog is open.
async function reviewCopies(request, selected, batch, progress) {
  const hashes = new Set(), ids = [];
  let next = "", count = 0, bytes = 0;
  do {
    const page = selected ? {item: selected.slice(count, count + batch)} : {whole: "1", cursor: next};
    const result = await request("copy-preview", page);
    for (const item of result.items) {
      if (item.Duplicate || hashes.has(item.Hash)) continue;
      hashes.add(item.Hash);
      ids.push(item.ID);
      bytes += item.Bytes;
    }
    count += result.items.length;
    progress(count);
    next = result.next;
  } while (selected ? count < selected.length : next);
  return {ids, count, bytes};
}

(() => {
  const dialog = document.querySelector("#copy-items");
  if (!dialog) return;
  const find = key => dialog.querySelector(key);
  const space = find("[data-space]"), mode = find("[data-mode]"), title = find("[data-new] input");
  const albums = find("[data-albums]"), options = find("[data-options]");
  const search = find("[type=search]"), list = find("fieldset");
  const review = find("[data-review]"), confirm = find("[data-confirm-copy]");
  const status = find("[role=status]"), summary = find("[data-summary]");
  const dismiss = find("[data-dismiss]"), link = find("a");
  const batch = Number(dialog.dataset.batch);
  let controller, selected, plan, choices, submitting = false;
  const existing = () => mode.value === "existing";
  const target = () => existing() ? list.querySelector(":checked")?.value : "";
  function validate() {
    review.disabled = albums.hidden || (existing() ? !target() : !title.value.trim());
  }
  function filter() {
    const term = search.value.trim().toLowerCase();
    let matches = 0;
    for (const label of list.querySelectorAll("label")) {
      label.hidden = !label.querySelector("span").textContent.toLowerCase().includes(term);
      if (label.hidden) label.querySelector("input").checked = false;
      else matches++;
    }
    status.textContent = existing() && !matches ? localize("No matching albums.", "一致するアルバムがありません。") : "";
    validate();
  }
  search.oninput = filter;
  mode.onchange = () => {
    find("[data-new]").hidden = existing();
    find("[data-existing]").hidden = !existing();
    filter();
  };
  title.oninput = list.onchange = validate;

  async function request(action, values = {}) {
    const body = new URLSearchParams({action, destination: space.value});
    for (const [key, value] of Object.entries(values)) {
      for (const part of [].concat(value)) body.append(key, part);
    }
    const signal = AbortSignal.any?.([controller.signal, AbortSignal.timeout(30000)]) ?? controller.signal;
    const response = await fetch(dialog.dataset.source, {method: "POST", body, signal, redirect: "error"});
    if (!response.ok) throw Error("Copy request failed");
    const data = await response.json();
    signal.throwIfAborted();
    return data;
  }
  function failed(err) {
    if (err.name === "AbortError") return;
    status.textContent = localize("Check your access and the album status, then try again.", "権限とアルバムの状態を確認し、もう一度お試しください。");
  }
  function restart() {
    controller?.abort();
    controller = new AbortController();
    albums.hidden = review.disabled = true;
    status.textContent = localize("Loading…", "読み込み中…");
  }
  space.onchange = async () => {
    restart();
    if (!space.value) {
      status.textContent = "";
      return;
    }
    try {
      choices = await request("copy-choices");
      list.replaceChildren();
      for (const choice of choices) {
        const label = document.createElement("label");
        const radio = document.createElement("input");
        radio.type = "radio";
        radio.name = "copy-target";
        radio.value = choice.ID;
        label.append(radio, nameNode(choice.Name));
        if (choice.Dates) {
          const dates = document.createElement("small");
          dates.className = "album-info";
          dates.textContent = choice.Dates;
          label.append(dates);
        }
        list.append(label);
      }
      search.value = "";
      mode.value = "new";
      mode.options[1].disabled = !choices.length;
      albums.hidden = false;
      mode.onchange();
    } catch (err) { failed(err); }
  };

  async function open(items) {
    selected = items;
    restart();
    space.replaceChildren();
    title.value = dialog.dataset.name;
    find("[data-scope]").textContent = items
      ? localize(items.length + " selected", items.length + "件選択中")
      : localize("Entire album, including items outside your filters.", "絞り込み対象外も含むアルバム全体をコピーします。");
    options.hidden = review.hidden = false;
    summary.hidden = confirm.hidden = link.hidden = true;
    dismiss.textContent = localize("Cancel", "キャンセル");
    dialog.showModal();
    try {
      const spaces = await request("copy-choices");
      status.textContent = spaces.length ? "" : localize("You need edit access to another space.", "ほかに編集権限のあるスペースがありません。");
      space.add(new Option(localize("Choose a space", "スペースを選択"), ""));
      for (const entry of spaces) space.add(new Option(entry.Name, entry.ID));
    } catch (err) { failed(err); }
  }
  document.querySelector("[data-copy-album]").onclick = () => open(null);
  const pick = document.querySelector("[data-copy-selected]");
  if (pick) pick.onclick = () => open([...document.querySelectorAll(".pick input:checked")].map(i => i.value));
  dialog.oncancel = event => { if (submitting) event.preventDefault(); };
  dialog.onclose = () => controller.abort();
  dismiss.onclick = () => dialog.close();
  review.onclick = async () => {
    const name = existing() ? choices.find(album => album.ID === target()).Name : title.value.trim();
    summary.textContent = dialog.dataset.name + " → " + space.selectedOptions[0].text + " / " + name;
    summary.hidden = false;
    options.hidden = review.hidden = true;
    const progress = n => {
      status.textContent = localize("Checking for duplicates… ", "重複を確認中… ") + countFormat.format(n);
    };
    progress(0);
    try {
      plan = await reviewCopies(request, selected, batch, progress);
      const total = countFormat.format(plan.count), skipped = countFormat.format(plan.count - plan.ids.length);
      const n = countFormat.format(plan.ids.length), size = formatBytes(plan.bytes);
      status.textContent = localize(
        total + " items · " + skipped + " duplicates\n" + n + " to copy · about " + size +
        "\n\nDuplicates anywhere in the destination space except trash are skipped. Copies are independent and visible to its members.",
        "対象 " + total + "件 · 重複 " + skipped + "件\nコピー予定 " + n + "件 · 約" + size +
        "\n\nコピー先スペース全体で重複を除きます（ゴミ箱を除く）。コピー後は相手のスペースで独立して管理され、メンバー全員が閲覧できます。");
      confirm.hidden = !plan.ids.length;
    } catch (err) { failed(err); }
  };
  confirm.onclick = async () => {
    let album = target(), queued = 0;
    const total = plan.ids.length;
    submitting = dismiss.disabled = confirm.hidden = true;
    try {
      while (queued < total) {
        status.textContent = localize("Keep this page open while queuing copies. ", "登録中はこの画面を開いたままにしてください。") + queued + " / " + total;
        const item = plan.ids.slice(queued, queued + batch);
        const result = await request("copy-items", {item, target: album, name: album ? "" : title.value.trim()});
        album = result.target;
        link.href = result.url;
        queued += item.length;
      }
      status.textContent = localize(queued + " queued. Copies will appear in the destination album as they finish.",
        queued + "件を受け付けました。処理が終わったものからコピー先に表示されます。");
      if (selected) document.querySelector("#selection").reset();
    } catch {
      status.textContent = localize("Could not queue all copies. Check the destination before retrying. ",
        "すべての登録を確認できませんでした。コピー先を確認して再実行してください。") + queued + " / " + total;
    } finally {
      link.hidden = !queued;
      submitting = dismiss.disabled = false;
      dismiss.textContent = localize("Close", "閉じる");
    }
  };
})();
