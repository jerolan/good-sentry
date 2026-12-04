(() => {
  const list = document.querySelector("[data-issue-merge]");
  const choices = [...list.querySelectorAll("input[name=id]")];
  const button = list.querySelector("[data-open-merge]");
  const dialog = list.querySelector("dialog");
  const confirm = dialog.querySelector("[data-confirm-merge]");
  const summary = dialog.querySelector("p");
  const error = dialog.querySelector("[role=alert]");
  const limit = Number(list.dataset.selectionLimit);
  const selected = () => choices.filter(choice => choice.checked).map(choice => choice.value);

  const updateSelection = () => {
    const count = selected().length;
    button.disabled = count < 2 || count > limit;
  };
  list.addEventListener("change", updateSelection);
  window.addEventListener("pageshow", updateSelection);
  updateSelection();

  button.addEventListener("click", () => {
    summary.textContent = `The ${selected().length} selected issues will appear as one issue.`;
    error.hidden = true;
    dialog.showModal();
  });

  confirm.addEventListener("click", async () => {
    const ids = selected();
    if (ids.length < 2 || ids.length > limit) return;

    const endpoint = new URL(list.dataset.issueMerge, window.location.origin);
    for (const id of ids) endpoint.searchParams.append("id", id);

    confirm.disabled = true;
    error.hidden = true;
    try {
      const response = await fetch(endpoint, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ merge: 1 }),
      });
      if (response.ok) {
        window.location.reload();
        return;
      }
      const problem = await response.json().catch(() => ({}));
      error.textContent = typeof problem?.detail === "string" ? problem.detail : "Could not merge the selected issues.";
    } catch {
      error.textContent = "Could not reach GoodSentry. Check the issue list before trying again.";
    }
    error.hidden = false;
    confirm.disabled = false;
  });
})();
