(() => {
  const panel = document.querySelector("[data-invite]");
  const url = panel.querySelector("a").href;
  const status = panel.querySelector("[role=status]");

  function action(label, run, success) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = label;
    button.addEventListener("click", async () => {
      status.textContent = "";
      try {
        await run();
        status.textContent = success;
      } catch (error) {
        if (error.name !== "AbortError") status.textContent = "Select and copy the link above.";
      }
    });
    panel.querySelector(".stack").append(button);
  }

  if (navigator.clipboard?.writeText) {
    action("Copy link", () => navigator.clipboard.writeText(url), "Link copied.");
  }
  if (navigator.share) {
    action("Share", () => navigator.share({ title: "Join my kinframe space", url }), "");
  }
})();
