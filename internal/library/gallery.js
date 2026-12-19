for (const element of document.querySelectorAll("time[data-expiry]")) {
  element.textContent = new Date(element.dateTime).toLocaleString(undefined, {
    year: "numeric", month: "short", day: "numeric",
    hour: "2-digit", minute: "2-digit", second: "2-digit", timeZoneName: "short"
  });
}

document.addEventListener("submit", event => {
  const question = event.submitter?.value === "trash"
    ? "Move the selected items to trash?" : event.target.dataset.confirm;
  if (question && !window.confirm(question)) event.preventDefault();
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
    if (save) save.querySelector("span").textContent = movie ? "Save video" : "Save image";
    count.textContent = `${movie ? "Video" : "Photo"} ${index + 1} of ${links.length}`;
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
      video.setAttribute("aria-label", count.textContent);
      if (play) video.play().catch(() => {
        // Native controls remain available if the browser blocks autoplay.
      });
    } else {
      image.alt = count.textContent;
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
    error.textContent = "Cannot play the original in this browser.";
    error.hidden = false;
  });
  image.addEventListener("error", () => {
    if (image.hidden) return;
    error.textContent = "Could not load this preview.";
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
    mode.querySelector("output").textContent = count + " selected";
    for (const button of mode.querySelectorAll("button")) button.disabled = !count;
  }
  all.onchange = () => {
    for (const item of items) item.checked = all.checked;
    update();
  };
  for (const item of items) item.onchange = update;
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
  const title = url.includes("&set=") ? "Shared photos · kinframe" : "Shared album · kinframe";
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
        ? "Link copied. Anyone with the link can see the thumbnail."
        : "Link copied. Only space members can open it.";
    } catch {
      const input = document.createElement("input");
      input.readOnly = true;
      input.value = url;
      input.setAttribute("aria-label", "Album link");
      result.replaceChildren("Copy this link for space members: ", input);
      result.hidden = false;
      input.select();
    }
    result.hidden = false;
  };
})();

document.querySelector("#album-sort")?.addEventListener("change", event => {
  event.target.form.requestSubmit();
});
