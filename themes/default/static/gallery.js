(() => {
  const viewer = document.querySelector(".viewer");
  if (!viewer?.showModal) return;

  const links = [...document.querySelectorAll("[data-photo]")];
  const image = viewer.querySelector("img");
  const error = viewer.querySelector("[role=alert]");
  const count = viewer.querySelector("[aria-live]");
  const download = viewer.querySelector("[data-download]");
  const steps = viewer.querySelectorAll("[data-step]");
  let current = 0;

  function show(index) {
    if (index < 0 || index >= links.length) return;
    current = index;
    count.textContent = `Photo ${index + 1} of ${links.length}`;
    error.hidden = true;
    image.hidden = false;
    image.alt = count.textContent;
    image.src = links[index].href;
    if (download) {
      download.href = links[index].dataset.original;
      download.download = links[index].dataset.filename;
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
      show(index);
      viewer.showModal();
    });
  });
  image.addEventListener("error", () => {
    image.hidden = true;
    error.hidden = false;
  });
  viewer.querySelector("[data-close]").onclick = () => viewer.close();
  for (const button of steps) {
    button.onclick = () => show(current + Number(button.dataset.step));
  }
  viewer.addEventListener("keydown", event => {
    if (event.altKey || event.metaKey || event.ctrlKey) return;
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
