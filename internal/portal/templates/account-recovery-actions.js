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
