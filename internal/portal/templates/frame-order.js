(() => {
  const section = document.querySelector("[data-exception]");
  if (!section) return;
  const format = section.querySelector("[data-stack-format]");
  const plain = section.querySelector("pre");
  const detail = section.querySelector("[data-stack-detail]");
  format.addEventListener("click", () => {
    plain.hidden = !plain.hidden;
    detail.hidden = !plain.hidden;
    format.textContent = plain.hidden ? "Raw" : "Full";
  });
  format.hidden = false;

  const button = section.querySelector("[data-frame-order]");
  const stacks = [...section.querySelectorAll("ol[data-stack-frames]")].filter(list => list.children.length > 1);
  if (!button || !stacks.length) return;

  let recentFirst = false;
  function reverseStacks() {
    for (const stack of stacks) {
      stack.replaceChildren(...Array.from(stack.children).reverse());
    }
    recentFirst = !recentFirst;
    button.textContent = recentFirst ? "Most recent call first" : "Most recent call last";
  }

  reverseStacks();
  button.addEventListener("click", reverseStacks);
  button.hidden = false;
})();

(() => {
  const request = document.querySelector("[data-event-request]");
  if (!request) return;
  const body = request.querySelector("[data-request-body]");
  if (!body) return;
  const fields = request.querySelector("[data-request-fields]");
  const modes = request.querySelector("[data-request-modes]");
  if (modes) {
    const buttons = modes.querySelectorAll("button");
    for (const button of buttons) {
      button.addEventListener("click", () => {
        fields.hidden = button.hasAttribute("data-raw");
        body.hidden = !fields.hidden;
        for (const other of buttons) other.setAttribute("aria-pressed", String(other === button));
      });
    }
    modes.hidden = false;
  }
  const copy = body.querySelector("[data-copy-request]");
  const status = body.querySelector('[role="status"]');
  copy.addEventListener("click", async () => {
    const json = body.querySelector("pre");
    try {
      await navigator.clipboard.writeText(json.textContent);
      status.textContent = "Copied";
    } catch {
      window.getSelection()?.selectAllChildren(json);
      status.textContent = "Copy the selected JSON manually.";
    }
  });
  copy.hidden = false;
})();
