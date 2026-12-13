(() => {
  const panel = document.querySelector("[data-job-url]");
  const message = panel.querySelector("[role=status]");
  const progress = panel.querySelector("progress");

  async function poll() {
    if (!document.hidden) {
      try {
        const response = await fetch(panel.dataset.jobUrl, { cache: "no-store" });
        if (!response.ok) throw new Error();
        const job = await response.json();
        if (job.status === "succeeded" || job.status === "failed") {
          const url = new URL(panel.querySelector("a").href);
          if (job.status === "failed") url.searchParams.set("error", "Storage operation failed.");
          location.replace(url);
          return;
        }
        if (job.status === "queued") {
          progress.removeAttribute("value");
          message.textContent = "Waiting for the worker…";
        } else {
          progress.value = job.progress_pct;
          message.textContent = progress.value + "% complete";
        }
      } catch {
        message.textContent = "Unable to check progress. Retrying…";
      }
    }
    setTimeout(poll, 3000);
  }
  poll();
})();
