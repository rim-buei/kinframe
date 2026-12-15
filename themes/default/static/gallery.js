document.addEventListener("submit", event => {
  const question = event.target.dataset.confirm;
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
  const download = viewer.querySelector("[data-download]");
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
    link.click(); // Keep the upload queue's navigation guard.
    link.href = href;
  }

  const convert = viewer.querySelector("[data-convert]");
  let conversion, objectURL;

  function stopVideo() {
    conversion?.abort();
    conversion = null;
    if (objectURL) URL.revokeObjectURL(objectURL);
    objectURL = null;
    convert.disabled = false;
    convert.textContent = "Play at 480p";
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
    count.textContent = `${movie ? "Video" : "Photo"} ${Number(viewer.dataset.first) + index} of ${viewer.dataset.total}`;
    error.hidden = true;
    stage.hidden = zoom.hidden = movie;
    info.hidden = !link.dataset.details;
    image.hidden = movie;
    panel.textContent = link.dataset.details || "";
    transform(1);
    video.hidden = !movie;
    convert.hidden = !movie;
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
    if (download) {
      download.href = movie ? link.href : link.dataset.original;
      download.download = link.dataset.filename;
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
  convert.onclick = async () => {
    const controller = new AbortController();
    conversion = controller;
    convert.disabled = true;
    convert.textContent = "Converting…";
    video.pause();
    error.hidden = true;
    try {
      const res = await fetch(links[current].dataset.compatible, {
        method: "POST", signal: controller.signal
      });
      if (!res.ok) throw new Error((await res.json()).error);
      const blob = await res.blob();
      if (controller.signal.aborted) return;
      objectURL = URL.createObjectURL(blob);
      video.src = objectURL;
      error.hidden = true;
      video.hidden = false;
      convert.hidden = true;
      video.play().catch(() => {});
    } catch (err) {
      if (controller.signal.aborted) return;
      video.hidden = true;
      error.hidden = false;
      error.textContent = err.message || "Could not convert video.";
      convert.disabled = false;
      convert.textContent = "Retry 480p";
    }
  };
  video.addEventListener("error", () => {
    if (video.hidden || !video.hasAttribute("src")) return;
    video.hidden = true;
    error.textContent = objectURL ? "Cannot play this copy. Download the original."
      : "Cannot play the original. Try 480p or download the video.";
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
