(() => {
  const selector = document.querySelector("#current-organization");
  selector.addEventListener("change", () => {
    const slug = encodeURIComponent(selector.value);
    if (selector.dataset.section) {
      window.location.assign("/" + slug + "/" + selector.dataset.section);
      return;
    }
    if (selector.hasAttribute("data-scoped")) {
      window.location.assign("/?organization=" + slug);
      return;
    }
    for (const link of selector.closest("nav").querySelectorAll("a")) {
      link.pathname = link.pathname.replace(/^\/[^/]+/, "/" + slug);
    }
    document.querySelector("#lookup-organization").value = selector.value;
  });
})();
