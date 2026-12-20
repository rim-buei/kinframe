// Loaded before the upload and save scripts on authenticated pages.
function localize(english, japanese) {
  return document.documentElement.lang === "ja" ? japanese : english;
}

for (const element of document.querySelectorAll("time[data-expiry], time[data-archive-date]")) {
  element.textContent = new Date(element.dateTime).toLocaleString(document.documentElement.lang, {
    year: "numeric", month: "short", day: "numeric",
    hour: "2-digit", minute: "2-digit", second: "2-digit", timeZoneName: "short"
  });
}

document.addEventListener("submit", event => {
  const question = event.submitter?.value === "trash"
    ? localize("Move the selected items to trash?", "選択した項目をゴミ箱に移動しますか？") : event.target.dataset.confirm;
  if (!question) return;
  const option = event.target.querySelector('input[name="archive-class"]:checked');
  const name = option?.dataset.className;
  if (!window.confirm(name ? name + "\n\n" + question : question)) event.preventDefault();
});

(() => {
  const viewer = document.querySelector(".viewer");
  if (!viewer?.showModal) return;

  const links = [...document.querySelectorAll("[data-photo], [data-video]")];
  const image = viewer.querySelector("img");
  const video = viewer.querySelector("video");
  const error = viewer.querySelector("[role=alert]");
  const count = viewer.querySelector("[aria-live]");
  const save = viewer.querySelector("[data-save-current]");
  if (save) save.onclick = () => {
    video.pause();
    const input = links[current].closest("figure").querySelector(".pick input");
    save.dispatchEvent(new CustomEvent("save-original", {detail: input}));
  };
  const steps = viewer.querySelectorAll("[data-step]");
  let current = 0;
  const stage = viewer.querySelector(".photo-stage");
  const info = viewer.querySelector("[data-info]");
  const panel = viewer.querySelector(".photo-info");
  const zoom = viewer.querySelector("[data-zoom]");
  const prev = document.querySelector('.pager [rel="prev"]');
  const next = document.querySelector('.pager [rel="next"]');
  let scale = 1, x = 0, y = 0;
  function transform(value, dx = 0, dy = 0) {
    scale = Math.max(1, Math.min(5, value));
    const fit = Math.min(stage.clientWidth / (image.naturalWidth || 1), stage.clientHeight / (image.naturalHeight || 1));
    const bound = (pos, length, box) => {
      const edge = Math.max(0, (length * fit * scale - box) / 2);
      return Math.min(edge, Math.max(-edge, pos));
    };
    x = bound(dx, image.naturalWidth, stage.clientWidth);
    y = bound(dy, image.naturalHeight, stage.clientHeight);
    image.style.transform = 'translate(' + x + 'px,' + y + 'px) scale(' + scale + ')';
    zoom.textContent = Number(scale.toFixed(1)) + '×';
  }
  zoom.onclick = () => transform(scale >= 3 ? 1 : scale + 1);
  image.ondblclick = () => transform(scale > 1 ? 1 : 2);
  info.onclick = () => {
    panel.hidden = !panel.hidden;
    info.setAttribute("aria-expanded", String(!panel.hidden));
  };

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

  function show(index, play = false) {
    if (index < 0) return crossPage(prev, "view-last");
    if (index >= links.length) return crossPage(next, "view-first");
    stopVideo();
    current = index;
    const link = links[index];
    const movie = link.hasAttribute("data-video");
    if (save) save.querySelector("span").textContent = movie ? localize("Save video", "動画を保存") : localize("Save image", "画像を保存");
    count.textContent = `${index + 1} / ${links.length}`;
    const label = localize(
      `${movie ? "Video" : "Photo"} ${index + 1} of ${links.length}`,
      `${movie ? "動画" : "写真"}、全${links.length}件中${index + 1}件目`
    );
    error.hidden = true;
    stage.hidden = zoom.hidden = movie;
    info.hidden = movie || !link.dataset.details;
    image.hidden = movie;
    panel.textContent = link.dataset.details || "";
    transform(1);
    video.hidden = !movie;
    if (movie) {
      video.poster = link.dataset.poster;
      video.src = link.href;
      video.setAttribute("aria-label", label);
      if (play) video.play().catch(() => {
        // Native controls remain available if the browser blocks autoplay.
      });
    } else {
      image.alt = label;
      image.src = link.href;
    }
    for (const button of steps) {
      const target = index + Number(button.dataset.step);
      button.disabled = (target < 0 && !prev) || (target >= links.length && !next);
    }
  }

  links.forEach((link, index) => {
    link.addEventListener("click", event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      viewer.showModal();
      show(index, true);
    });
  });
  viewer.addEventListener("close", stopVideo);
  video.addEventListener("error", () => {
    if (video.hidden || !video.hasAttribute("src")) return;
    video.hidden = true;
    error.textContent = localize("Cannot play the original in this browser.", "このブラウザではオリジナルを再生できません。");
    error.hidden = false;
  });
  image.addEventListener("error", () => {
    if (image.hidden) return;
    error.textContent = localize("Could not load this preview.", "プレビューを読み込めませんでした。");
    stage.hidden = info.hidden = zoom.hidden = true;
    error.hidden = false;
  });
  viewer.querySelector("[data-close]").onclick = () => viewer.close();
  for (const button of steps) {
    button.onclick = () => show(current + Number(button.dataset.step));
  }
  viewer.addEventListener("keydown", event => {
    if (event.target === video || event.altKey || event.metaKey || event.ctrlKey) return;
    if (event.key === "Home" || event.key === "End") {
      event.preventDefault();
      show(event.key === "Home" ? 0 : links.length - 1);
    }
    if (event.key === "ArrowLeft") show(current - 1);
    if (event.key === "ArrowRight") show(current + 1);
  });
  let start;
  const distance = touches => Math.hypot(touches[0].clientX - touches[1].clientX,
    touches[0].clientY - touches[1].clientY);
  image.addEventListener("touchstart", event => {
    const t = event.touches;
    start = { left: t[0].clientX, top: t[0].clientY, x, y, scale,
      pinch: t.length === 2 ? Math.max(1, distance(t)) : 0 };
  });
  image.addEventListener("touchmove", event => {
    if (!start) return;
    const t = event.touches;
    if (start.pinch && t.length === 2) {
      transform(start.scale * distance(t) / start.pinch, start.x, start.y);
    } else if (!start.pinch && t.length === 1 && scale > 1) {
      transform(scale, start.x + t[0].clientX - start.left, start.y + t[0].clientY - start.top);
    }
  });
  image.addEventListener("touchcancel", () => { start = null; });
  image.addEventListener("touchend", event => {
    const gesture = start;
    start = null;
    if (!gesture || gesture.pinch || scale > 1 || event.touches.length) return;
    const end = event.changedTouches[0];
    const dx = end.clientX - gesture.left;
    if (Math.abs(dx) > 50 && Math.abs(dx) > 2 * Math.abs(end.clientY - gesture.top)) {
      show(current - Math.sign(dx));
    }
  });
  image.addEventListener("pointerdown", e => {
    if (e.pointerType === "mouse" && scale > 1) image.setPointerCapture(e.pointerId);
  });
  image.addEventListener("pointermove", e => {
    if (e.pointerType === "mouse" && image.hasPointerCapture(e.pointerId)) {
      transform(scale, x + e.movementX, y + e.movementY);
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
  // Let save.js bind the buttons first. Detach closed panels so WebKit
  // doesn't leave parts of the previous menu painted over the grid.
  document.addEventListener("DOMContentLoaded", () => {
    for (const menu of document.querySelectorAll(".photo-actions")) {
      const panel = menu.querySelector(".menu");
      const sync = () => {
        if (!menu.open) panel.remove();
        else if (!panel.isConnected) menu.append(panel);
      };
      menu.addEventListener("toggle", sync);
      sync();
    }
  });
  document.addEventListener("click", event => {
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

(() => {
  const mode = document.querySelector(".select-mode");
  if (!mode) return;
  const items = [...document.querySelectorAll(".pick input")];
  mode.hidden = !items.length;
  const all = mode.querySelector("[data-all]");
  all.parentElement.hidden = false;
  function update() {
    const count = items.filter(item => item.checked).length;
    all.checked = count === items.length;
    all.indeterminate = count > 0 && !all.checked;
    mode.querySelector("output").textContent = count + localize(" selected", "件選択中");
    for (const button of mode.querySelectorAll("button")) button.disabled = !count;
  }
  all.onchange = () => {
    for (const item of items) item.checked = all.checked;
    update();
  };
  for (const item of items) item.onchange = update;
  mode.addEventListener("toggle", () => {
    if (mode.open) return;
    for (const item of items) item.checked = false;
    update();
  });
  update();
})();

(() => {
  const button = document.querySelector("[data-share]");
  if (!button) return;
  const result = document.querySelector("[data-share-result]");
  const panel = document.querySelector("#share");
  const toggle = document.querySelector("[data-share-toggle]");
  function showShare(open) {
    panel.hidden = !open;
    toggle.setAttribute("aria-expanded", String(open));
  }
  toggle.hidden = false;
  toggle.onclick = () => showShare(panel.hidden);
  showShare(location.hash === "#share");
  const url = new URL(button.dataset.share, location.origin).href;
  const title = url.includes("&set=") ? localize("Shared photos · kinframe", "共有された写真 · kinframe") : localize("Shared album · kinframe", "共有アルバム · kinframe");
  button.hidden = false;
  button.onclick = async () => {
    result.hidden = true;
    if (navigator.share) {
      try {
        await navigator.share({title, url});
        return;
      } catch (error) {
        if (error.name === "AbortError") return;
      }
    }
    try {
      await navigator.clipboard.writeText(url);
      result.textContent = url.includes("&preview=")
        ? localize("Link copied. Anyone with the link can see the thumbnail.", "リンクをコピーしました。リンクを知っている人は誰でもサムネイルを確認できます。")
        : localize("Link copied. Only space members can open it.", "リンクをコピーしました。開けるのはスペースのメンバーだけです。");
    } catch {
      const input = document.createElement("input");
      input.readOnly = true;
      input.value = url;
      input.setAttribute("aria-label", localize("Album link", "アルバムのリンク"));
      result.replaceChildren(localize("Copy this link for space members: ", "スペースのメンバー用にこのリンクをコピーしてください。"), input);
      result.hidden = false;
      input.select();
    }
    result.hidden = false;
  };
})();

document.querySelector("#album-sort")?.addEventListener("change", event => {
  event.target.form.requestSubmit();
});

// Keep the inline disclosure usable when modal dialogs are unavailable.
(() => {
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
    dialog.showModal();
    dialog.scrollTop = 0;
  };
})();

const inviteResult = document.querySelector(".invite-result");
if (inviteResult) {
  const input = inviteResult.querySelector("input");
  const button = inviteResult.querySelector("button");
  const status = inviteResult.querySelector("[role=status]");
  button.hidden = false;
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(input.value);
      status.textContent = localize("Link copied.", "リンクをコピーしました。");
    } catch {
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
      ? localize("Earliest item: ", "最も早い撮影日時：") + first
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
    form.querySelector("[data-date-summary]").textContent = multiple
      ? selected.length + localize(" selected", "件選択中") : selected[0].dataset.name;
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
