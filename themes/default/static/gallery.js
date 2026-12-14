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

  function stopVideo() {
    if (!video.hasAttribute("src")) return;
    video.pause();
    video.removeAttribute("src");
    video.removeAttribute("poster");
    video.load();
  }

  function show(index, play = false) {
    if (index < 0 || index >= links.length) return;
    stopVideo();
    current = index;
    const link = links[index];
    const movie = link.hasAttribute("data-video");
    count.textContent = `${movie ? "Video" : "Photo"} ${index + 1} of ${links.length}`;
    error.hidden = true;
    image.hidden = movie;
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
    if (download) {
      download.href = movie ? link.href : link.dataset.original;
      download.download = link.dataset.filename;
    }
    for (const button of steps) {
      const target = index + Number(button.dataset.step);
      button.disabled = target < 0 || target >= links.length;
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
    error.textContent = "Cannot play this video. Try downloading the original.";
    error.hidden = false;
  });
  image.addEventListener("error", () => {
    if (image.hidden) return;
    error.textContent = "Could not load this preview.";
    image.hidden = true;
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
  image.addEventListener("touchstart", event => {
    const zoomed = window.visualViewport?.scale > 1;
    start = !zoomed && event.touches.length === 1 ? event.touches[0] : null;
  });
  function cancelSwipe() {
    start = null;
  }
  image.addEventListener("touchcancel", cancelSwipe);
  viewer.addEventListener("close", cancelSwipe);
  image.addEventListener("touchend", event => {
    if (!start) return;
    const end = event.changedTouches[0];
    const dx = end.clientX - start.clientX;
    const dy = end.clientY - start.clientY;
    if (window.visualViewport?.scale > 1 || end.identifier !== start.identifier) {
      cancelSwipe();
      return;
    }
    if (Math.abs(dx) > 50 && Math.abs(dx) > 2 * Math.abs(dy)) {
      show(current - Math.sign(dx));
    }
    start = null;
  });
})();
