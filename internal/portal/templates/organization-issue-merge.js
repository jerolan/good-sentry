(() => {
  const list = document.querySelector("[data-bulk-status-endpoint]");
  const choices = [...list.querySelectorAll("input[name=id]")];
  const statusButtons = [...list.querySelectorAll("[data-set-status]")];
  const statusError = list.querySelector("[data-bulk-status-error]");
  const mergeButton = list.querySelector("[data-open-merge]");
  const dialog = list.querySelector("dialog");
  const limit = Number(list.dataset.selectionLimit);
  const selected = () => choices.filter(choice => choice.checked).map(choice => choice.value);
  let busy = false;

  const updateSelection = () => {
    const count = selected().length;
    for (const button of statusButtons) {
      button.disabled = busy || count < 1 || count > limit;
    }
    if (mergeButton) mergeButton.disabled = busy || count < 2 || count > limit;
  };
  list.addEventListener("change", updateSelection);
  window.addEventListener("pageshow", updateSelection);
  updateSelection();

  async function updateIssues(path, ids, changes, error, failureMessage) {
    const endpoint = new URL(path, window.location.origin);
    for (const id of ids) endpoint.searchParams.append("id", id);

    busy = true;
    updateSelection();
    error.hidden = true;
    try {
      const response = await fetch(endpoint, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(changes),
      });
      if (response.ok) {
        window.location.reload();
        return;
      }
      const problem = await response.json().catch(() => ({}));
      error.textContent = typeof problem?.detail === "string" ? problem.detail : failureMessage;
    } catch {
      error.textContent = "Could not reach GoodSentry. Check the issue list before trying again.";
    }
    error.hidden = false;
    busy = false;
    updateSelection();
  }

  for (const button of statusButtons) {
    button.addEventListener("click", () => {
      const ids = selected();
      if (busy || ids.length < 1 || ids.length > limit) return;
      void updateIssues(list.dataset.bulkStatusEndpoint, ids, { status: button.dataset.setStatus },
        statusError, "Could not change the status of the selected issues.");
    });
  }

  if (mergeButton) {
    const confirm = dialog.querySelector("[data-confirm-merge]");
    const summary = dialog.querySelector("p");
    const error = dialog.querySelector("[role=alert]");

    mergeButton.addEventListener("click", () => {
      summary.textContent = `The ${selected().length} selected issues will appear as one issue.`;
      error.hidden = true;
      dialog.showModal();
    });

    confirm.addEventListener("click", async () => {
      const ids = selected();
      if (busy || ids.length < 2 || ids.length > limit) return;
      confirm.disabled = true;
      await updateIssues(list.dataset.issueMerge, ids, { merge: 1 }, error, "Could not merge the selected issues.");
      if (!busy) confirm.disabled = false;
    });
  }
})();
