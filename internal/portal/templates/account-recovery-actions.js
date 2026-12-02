{
  const actions = document.getElementById("backup-code-actions");
  const generate = document.getElementById("generate-backup-codes");
  const save = document.getElementById("save-backup-codes");
  const download = document.getElementById("download-backup-codes");
  const copy = document.getElementById("copy-backup-codes");
  const count = document.getElementById("backup-code-count");
  const status = document.getElementById("backup-code-status");
  let codesText = "";

  generate.addEventListener("click", async () => {
    generate.disabled = true;
    status.textContent = "";
    try {
      const response = await fetch("/_allauth/browser/v1/account/authenticators/recovery-codes", {
        method: "POST",
        cache: "no-store",
        credentials: "same-origin",
      });
      if (!response.ok) {
        throw new Error("Backup-code regeneration failed");
      }
      const {data} = await response.json();
      codesText = data.unused_codes.join("\n");
      count.textContent = data.unused_code_count + " of " + data.total_code_count + " codes remaining";
      save.hidden = false;
      status.textContent = "New backup codes generated.";
    } catch {
      generate.disabled = false;
      status.textContent = "Could not generate new backup codes. Try again.";
    }
  });

  copy.hidden = typeof navigator.clipboard?.writeText !== "function";
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(codesText);
      status.textContent = "Backup codes copied to clipboard.";
    } catch {
      status.textContent = "Could not copy the backup codes. Use Download to save them.";
    }
  });

  download.addEventListener("click", () => {
    const objectURL = URL.createObjectURL(new Blob([codesText], {type: "text/plain;charset=utf-8"}));
    const link = document.createElement("a");
    link.href = objectURL;
    link.download = "goodsentry-backup.txt";
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(objectURL), 0);
  });

  actions.hidden = false;
}

{
  const removal = document.getElementById("mfa-removal");
  if (removal) {
    const open = removal.querySelector("[data-removal-open]");
    const dialog = removal.querySelector("dialog");
    const cancel = dialog.querySelector("button[type=submit]");
    const confirm = dialog.querySelector("[data-removal-confirm]");
    const error = dialog.querySelector("[data-removal-error]");

    open.addEventListener("click", () => {
      error.textContent = "";
      dialog.showModal();
    });
    dialog.addEventListener("cancel", event => {
      if (confirm.disabled) event.preventDefault();
    });
    dialog.addEventListener("close", () => open.focus());
    confirm.addEventListener("click", async () => {
      cancel.disabled = true;
      confirm.disabled = true;
      error.textContent = "";
      try {
        const response = await fetch("/_allauth/browser/v1/account/authenticators/totp", {
          method: "DELETE",
          cache: "no-store",
          credentials: "same-origin",
        });
        if (response.ok) {
          location.reload();
          return;
        }
        if (response.status === 409) {
          error.textContent = "An unsupported sign-in factor is registered. Close this confirmation and refresh your settings.";
        } else {
          throw new Error("Authenticator app removal failed");
        }
      } catch {
        error.textContent = "Could not turn off the authenticator app. Try again.";
      }
      cancel.disabled = false;
      confirm.disabled = false;
      confirm.focus();
    });

    if (typeof dialog.showModal === "function") removal.hidden = false;
  }
}
