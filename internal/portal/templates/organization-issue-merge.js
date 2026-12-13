(() => {
  const list = document.querySelector("[data-bulk-status-endpoint]");
  const choices = [...list.querySelectorAll("input[name=id]")];
  const selectVisible = list.querySelector("[data-select-visible]");
  const selectionCount = list.querySelector("[data-selection-count]");
  const statusButtons = [...list.querySelectorAll("[data-set-status]")];
  const statusError = list.querySelector("[data-bulk-status-error]");
  const mergeButton = list.querySelector("[data-open-merge]");
  const deleteButton = list.querySelector("[data-open-delete]");
  const deleteDialog = list.querySelector("[data-delete-dialog]");
  const mergeDialog = list.querySelector("[data-merge-dialog]");
  const limit = Number(list.dataset.selectionLimit);
  const selected = () => choices.filter(choice => choice.checked).map(choice => choice.value);
  let busy = false;

  const updateSelection = () => {
    const count = selected().length;
    selectVisible.checked = count === choices.length;
    selectVisible.indeterminate = count > 0 && count < choices.length;
    selectVisible.disabled = busy;
    for (const choice of choices) choice.disabled = busy;
    const summary = `${count} of ${choices.length} visible issues selected`;
    selectionCount.textContent = count > limit ? `${summary}. Select at most ${limit} to continue.` : summary;
    for (const button of statusButtons) {
      button.disabled = busy || count < 1 || count > limit;
    }
    deleteButton.disabled = busy || count < 1 || count > limit;
    if (mergeButton) mergeButton.disabled = busy || count < 2 || count > limit;
  };
  selectVisible.addEventListener("change", () => {
    for (const choice of choices) choice.checked = selectVisible.checked;
  });
  list.addEventListener("change", updateSelection);
  window.addEventListener("pageshow", updateSelection);
  updateSelection();

  async function updateIssues(path, ids, changes, error, failureMessage, method = "PUT") {
    const endpoint = new URL(path, window.location.origin);
    for (const id of ids) endpoint.searchParams.append("id", id);

    busy = true;
    updateSelection();
    error.hidden = true;
    try {
      const response = await fetch(endpoint, {
        method,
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

  const deleteConfirm = deleteDialog.querySelector("[data-confirm-delete]");
  const deleteSummary = deleteDialog.querySelector("[data-delete-summary]");
  const deleteError = deleteDialog.querySelector("[role=alert]");
  let confirmedSelection = [];

  deleteButton.addEventListener("click", () => {
    confirmedSelection = selected();
    const noun = confirmedSelection.length === 1 ? "issue" : "issues";
    deleteSummary.textContent = `Permanently delete ${confirmedSelection.length} selected ${noun} and all associated events?`;
    deleteError.hidden = true;
    deleteDialog.showModal();
  });

  deleteConfirm.addEventListener("click", async () => {
    if (busy || confirmedSelection.length < 1 || confirmedSelection.length > limit) return;
    deleteConfirm.disabled = true;
    await updateIssues(list.dataset.deleteEndpoint, confirmedSelection, {}, deleteError,
      "Could not delete the selected issues.", "POST");
    if (!busy) deleteConfirm.disabled = false;
  });

  if (mergeButton) {
    const confirm = mergeDialog.querySelector("[data-confirm-merge]");
    const summary = mergeDialog.querySelector("p");
    const error = mergeDialog.querySelector("[role=alert]");

    mergeButton.addEventListener("click", () => {
      summary.textContent = `The ${selected().length} selected issues will appear as one issue.`;
      error.hidden = true;
      mergeDialog.showModal();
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
