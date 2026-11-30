(function () {
  const config = __CONFIG__;
  const endpoint = document.currentScript?.src;
  if (!endpoint || document.querySelector("dialog[data-goodsentry-feedback]")) return;

  const dialog = document.createElement("dialog");
  dialog.dataset.goodsentryFeedback = "";
  const heading = document.createElement("h2");
  heading.id = "goodsentry-feedback-title";
  heading.textContent = config.title;
  dialog.setAttribute("aria-labelledby", heading.id);
  dialog.append(heading);
  for (const text of [config.subtitle, config.subtitle2]) {
    if (!text) continue;
    const description = document.createElement("p");
    description.textContent = text;
    dialog.append(description);
  }

  const form = document.createElement("form");
  for (const [name, kind, maximum] of [["name", "text", 128], ["email", "email", 75], ["comments", "textarea", null]]) {
    const label = document.createElement("label");
    label.textContent = config["label_" + name] + " ";
    const field = document.createElement(kind === "textarea" ? "textarea" : "input");
    field.name = name;
    if (kind !== "textarea") field.type = kind;
    if (maximum !== null) field.maxLength = maximum;
    field.required = true;
    field.value = config[name] || "";
    label.append(field);
    const row = document.createElement("p");
    row.append(label);
    form.append(row);
  }

  const status = document.createElement("p");
  status.setAttribute("role", "status");
  const submit = document.createElement("button");
  submit.type = "submit";
  submit.textContent = config.label_submit;
  const close = document.createElement("button");
  close.type = "button";
  close.textContent = config.label_close;
  close.addEventListener("click", () => dialog.close());
  dialog.addEventListener("close", () => dialog.remove());

  form.append(submit, close, status);
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    submit.disabled = true;
    try {
      const reply = await fetch(endpoint, {
        method: "POST",
        body: new URLSearchParams(new FormData(form)),
        credentials: "omit",
      });
      status.textContent = reply.ok ? config.success_message
        : reply.status === 400 ? config.error_form_entry : config.error_generic;
      if (reply.ok) {
        form.replaceChildren(status, close);
        close.focus();
        return;
      }
    } catch {
      status.textContent = config.error_generic;
    }
    submit.disabled = false;
  });
  dialog.append(form);
  function show() {
    document.body.append(dialog);
    dialog.showModal();
  }
  if (document.body) show();
  else document.addEventListener("DOMContentLoaded", show, { once: true });
}());
