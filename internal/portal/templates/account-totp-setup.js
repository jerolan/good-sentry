{
  const root = document.getElementById("mfa-setup");
  const control = name => root.querySelector("[data-setup-" + name + "]");
  const steps = [...root.querySelectorAll("[data-setup-step]")];
  const start = control("start");
  const cancel = control("cancel");
  const copy = control("copy");
  const backup = control("backup");
  const activation = control("activate");
  const refreshBackup = control("refresh-backup");
  const image = control("qr");
  const manual = control("key");
  const feedback = document.getElementById("setup-error");
  const saved = control("saved");
  const recoveryPath = "/api/0/generate-recovery-codes/";
  const activatePath = "/_allauth/browser/v1/account/authenticators/totp";
  let confirmed = root.dataset.backupSaved === "true";
  let codesText = "";

  function show(step) {
    start.hidden = step !== "";
    cancel.hidden = step === "";
    for (const panel of steps) {
      panel.hidden = panel.dataset.setupStep !== step;
      if (!panel.hidden) panel.querySelector("h3").focus();
    }
    if (!step) start.focus();
  }

  function request(path, code) {
    const options = {cache: "no-store", credentials: "same-origin"};
    if (code !== undefined) {
      options.method = "POST";
      options.headers = {"Content-Type": "application/json"};
      options.body = JSON.stringify({code});
    }
    return fetch(path, options);
  }

  async function run(action, fallback) {
    if (root.getAttribute("aria-busy") === "true") return;
    feedback.textContent = "";
    root.setAttribute("aria-busy", "true");
    try {
      await action();
    } catch {
      feedback.textContent = fallback;
    } finally {
      root.removeAttribute("aria-busy");
    }
  }

  async function prepareBackup() {
    const result = await request(recoveryPath);
    if (!result.ok) throw new Error("Backup preview unavailable");
    const {codes} = await result.json();
    codesText = codes.join("\n");
    backup.reset();
    saved.textContent = "";
    refreshBackup.hidden = true;
    show("backup");
  }

  async function prepareApp() {
    const result = await request("/profile/multi-factor-auth/setup-preview");
    if (result.ok) {
      location.reload();
      return;
    }
    if (result.status === 409) {
      show("instructions");
      feedback.textContent = "Verify your email addresses in your profile before turning on the app.";
      return;
    }
    if (result.status !== 404) throw new Error("Authenticator preview unavailable");
    const {meta} = await result.json();
    manual.textContent = meta.secret;
    image.src = "data:image/png;base64," + meta.qr_png;
    image.hidden = false;
    activation.reset();
    show("scan");
  }

  start.addEventListener("click", () => show("instructions"));
  cancel.addEventListener("click", () => {
    if (root.getAttribute("aria-busy") === "true") return;
    codesText = "";
    image.removeAttribute("src");
    image.hidden = true;
    manual.textContent = "";
    feedback.textContent = "";
    saved.textContent = "";
    backup.reset();
    activation.reset();
    show("");
  });
  control("continue").addEventListener("click", () =>
    run(confirmed ? prepareApp : prepareBackup, "Could not load setup. Try again."));
  refreshBackup.addEventListener("click", () =>
    run(async () => {
      await prepareBackup();
      saved.textContent = "Save the replacement set before confirming a code.";
    }, "Could not load new backup codes. Try again."));
  control("refresh-qr").addEventListener("click", () =>
    run(prepareApp, "Could not load a new QR and key. Try again."));

  copy.hidden = typeof navigator.clipboard?.writeText !== "function";
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(codesText);
      saved.textContent = "Backup codes copied.";
    } catch {
      saved.textContent = "Could not copy the backup codes. Use Download to save them.";
    }
  });
  control("download").addEventListener("click", () => {
    const address = URL.createObjectURL(new Blob([codesText], {type: "text/plain;charset=utf-8"}));
    const link = document.createElement("a");
    link.href = address;
    link.download = "goodsentry-backup.txt";
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(address), 0);
    saved.textContent = "Backup code download started.";
  });

  backup.addEventListener("submit", event => {
    event.preventDefault();
    run(async () => {
      const result = await request(recoveryPath, backup.elements.code.value);
      if (result.status !== 204) {
        const {detail} = await result.json();
        if (detail === "Invalid code" || detail === "No recovery codes set, use GET first") {
          refreshBackup.hidden = false;
          feedback.textContent = "Use a code from the current set, or get and save a new set.";
          backup.elements.code.focus();
          return;
        }
        throw new Error("Backup confirmation unavailable");
      }
      confirmed = true;
      codesText = "";
      backup.reset();
      show("instructions");
      await prepareApp();
    }, "Could not continue setup. Try again.");
  });
  activation.addEventListener("submit", event => {
    event.preventDefault();
    run(async () => {
      const result = await request(activatePath, activation.elements.code.value);
      if (result.ok) {
        location.reload();
        return;
      }
      if (result.status !== 400) throw new Error("Authenticator activation unavailable");
      feedback.textContent = "Enter the latest code from your app. If you started setup elsewhere, get a new QR and key.";
      activation.elements.code.focus();
    }, "Could not enable the app. Try again or get a new QR and key.");
  });
  root.hidden = false;
}
