const copyButton = document.querySelector("#copy-token");
if (copyButton) {
  const tokenField = document.querySelector("#token-value");
  const copyStatus = document.querySelector("#copy-token-status");
  copyButton.hidden = false;
  copyButton.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(tokenField.value);
      copyStatus.textContent = "Token copied.";
    } catch {
      tokenField.focus();
      tokenField.select();
      copyStatus.textContent = "Token selected. Use your copy shortcut.";
    }
  });
}

const fullAccess = document.querySelector("#token-full-access");
if (fullAccess) {
  const scopes = Array.from(document.querySelectorAll('input[name="scope"]'));
  function updateFullAccess() {
    fullAccess.checked = scopes.every(scope => scope.checked);
    fullAccess.indeterminate = !fullAccess.checked && scopes.some(scope => scope.checked);
  }
  fullAccess.addEventListener("change", () => {
    const select = !scopes.some(scope => scope.checked);
    scopes.forEach(scope => { scope.checked = select; });
    updateFullAccess();
  });
  scopes.forEach(scope => scope.addEventListener("change", updateFullAccess));
  updateFullAccess();
  fullAccess.closest("label").hidden = false;
}
