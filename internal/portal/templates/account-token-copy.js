const tokenField = document.querySelector("#token-value");
const copyButton = document.querySelector("#copy-token");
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
