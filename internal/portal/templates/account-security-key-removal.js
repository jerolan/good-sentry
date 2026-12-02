{
  const endpoint = "/_allauth/browser/v1/account/authenticators/webauthn";

  for (const removal of document.querySelectorAll("[data-key-removal]")) {
    const keyID = removal.dataset.keyId;
    const lastKey = removal.dataset.lastKey === "true";
    const dialog = removal.querySelector("dialog");
    if (!/^[1-9][0-9]*$/.test(keyID) || typeof dialog.showModal !== "function") continue;

    const open = removal.querySelector("[data-key-removal-open]");
    const cancel = dialog.querySelector("button[type=submit]");
    const confirm = dialog.querySelector("[data-key-removal-confirm]");
    const error = dialog.querySelector("[data-key-removal-error]");
    const refresh = dialog.querySelector("[data-key-removal-refresh]");
    let busy = false;

    open.addEventListener("click", () => {
      if (refresh.hidden) error.textContent = "";
      dialog.showModal();
      if (!refresh.hidden) refresh.focus();
    });
    dialog.addEventListener("cancel", event => {
      if (busy) event.preventDefault();
    });
    dialog.addEventListener("close", () => open.focus());
    confirm.addEventListener("click", async () => {
      busy = true;
      cancel.disabled = true;
      confirm.disabled = true;
      error.textContent = "";
      let response;
      try {
        response = await fetch(endpoint, {
          method: "DELETE",
          cache: "no-store",
          credentials: "same-origin",
          headers: {"Content-Type": "application/json"},
          // The server-rendered decimal preserves the whole database ID.
          body: '{"authenticators":[' + keyID + '],"expect_last_key":' + lastKey + '}',
        });
      } catch {
        // The server may already have applied the removal.
      }
      if (response?.ok) {
        location.reload();
        return;
      }
      busy = false;
      cancel.disabled = false;
      const stale = response?.status === 400 || response?.status === 409;
      if (!response || stale || response.status >= 500) {
        error.textContent = stale
          ? "Your sign-in methods have changed. Refresh to see your current security keys."
          : "Could not confirm whether the key was removed. Refresh the list before trying again.";
        refresh.hidden = false;
        refresh.focus();
        return;
      }
      error.textContent = "Could not remove the security key. Try again.";
      confirm.disabled = false;
      confirm.focus();
    });
    removal.hidden = false;
  }
}
