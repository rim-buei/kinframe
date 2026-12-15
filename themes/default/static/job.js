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
          if (job.status === "failed") url.searchParams.set("error", job.partial ? "Storage operation stopped after " + job.completed + " of " + job.total + " originals. Check album storage." : "Storage operation failed.");
          location.replace(url);
          return;
        }
        if (job.status === "queued" && job.type === "album_restore" && job.attempts > 0) {
          progress.value = job.progress_pct;
          const next = new Date(job.next_check);
          message.textContent = progress.value + "% restored. Waiting for Glacier. Next check at " + next.toLocaleTimeString() + ".";
          setTimeout(poll, Math.max(3000, Math.min(60000, next - Date.now())));
          return;
        }
        if (job.status === "queued") {
          progress.removeAttribute("value");
          message.textContent = "Waiting for the worker…";
        } else {
          progress.value = job.progress_pct;
          message.textContent = job.completed + " of " + job.total + " originals processed";
        }
      } catch {
        message.textContent = "Unable to check progress. Retrying…";
      }
    }
    setTimeout(poll, 3000);
  }
  poll();
})();
