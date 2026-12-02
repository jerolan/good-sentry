"use strict";

const teamSlugForm = document.querySelector("[data-team-slug-editor]");
if (teamSlugForm) {
  const slugInput = teamSlugForm.elements.namedItem("slug");
  const saveSlug = teamSlugForm.querySelector('button[type="submit"]');
  const updateSaveState = () => {
    saveSlug.disabled = slugInput.value === teamSlugForm.dataset.currentSlug;
  };
  slugInput.addEventListener("input", updateSaveState);
  window.addEventListener("pageshow", updateSaveState);
  updateSaveState();
}
