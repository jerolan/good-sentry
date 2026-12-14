(() => {
  const button = document.querySelector("[data-frame-order]");
  const stacks = [...document.querySelectorAll("ol[data-stack-frames]")].filter(list => list.children.length > 1);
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
