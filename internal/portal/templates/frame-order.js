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
