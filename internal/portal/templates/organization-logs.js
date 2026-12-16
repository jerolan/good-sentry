(() => {
  const region = document.querySelector("[data-organization-logs]");
  if (!region) return;
  const organization = document.querySelector("#current-organization");
  organization?.addEventListener("change", () => {
    window.location.assign("/" + encodeURIComponent(organization.value) + "/logs");
  });
  const rows = region.querySelector("#logs-rows");
  const table = region.querySelector("#logs-table");
  const status = region.querySelector("#logs-status");
  const failure = region.querySelector("#logs-failure");
  const more = region.querySelector("#logs-more");
  const retry = region.querySelector("#logs-retry");
  const serviceField = region.querySelector("#logs-service");
  const serviceFailure = region.querySelector("#logs-service-failure");
  const first = new URL(region.dataset.endpoint, window.location.origin);
  const filters = new URLSearchParams(window.location.search);
  const query = filters.get("query");
  const levels = filters.getAll("level").filter(Boolean);
  const service = serviceField.value;
  const timeRange = region.querySelector("#logs-time-range");
  const customTime = region.querySelector("#logs-custom-time");
  const customStartInput = region.querySelector("#logs-custom-start");
  const customEndInput = region.querySelector("#logs-custom-end");
  const filtersForm = region.querySelector("#logs-filters");
  let customStart = filters.getAll("start").at(-1) ?? "";
  let customEnd = filters.getAll("end").at(-1) ?? "";
  const start = timeRange.value === "custom" ? customStart : timeRange.value;
  const end = timeRange.value === "custom" ? customEnd : "";
  const projects = filters.getAll("project");
  if (query) first.searchParams.set("query", query);
  for (const level of levels) first.searchParams.append("level", level);
  if (service) first.searchParams.set("service", service);
  if (start) first.searchParams.set("start", start);
  if (end) first.searchParams.set("end", end);
  for (const project of projects) first.searchParams.append("project", project);
  first.searchParams.set("limit", "200");

  let next = first;
  let loading = false;
  let displayed = 0;

  function nextPage(header) {
    const match = /<([^>]+)>; rel="next"; results="true"/.exec(header ?? "");
    if (!match) return null;
    const url = new URL(match[1], first);
    if (url.origin !== first.origin || url.pathname !== first.pathname || !url.searchParams.has("cursor")) {
      return null;
    }
    return url;
  }

  function append(records) {
    const fragment = document.createDocumentFragment();
    for (const record of records) {
      const row = document.createElement("tr");
      const time = document.createElement("time");
      time.dateTime = record.timestamp;
      time.textContent = record.timestamp;
      row.insertCell().append(time);
      row.insertCell().textContent = record.level.toUpperCase();
      row.insertCell().textContent = record.service || "—";
      row.insertCell().textContent = record.body;
      fragment.append(row);
    }
    rows.append(fragment);
    displayed += records.length;
  }

  async function loadServices() {
    const url = new URL("resources/", first);
    url.searchParams.set("resource_type", "service");
    try {
      const response = await fetch(url, {headers: {Accept: "application/json"}});
      if (!response.ok) throw new Error("Service catalog request failed");
      const resources = await response.json();
      const selected = serviceField.value;
      const names = new Set(resources.filter(resource =>
        resource.type === "service" && typeof resource.name === "string" && resource.name
      ).map(resource => resource.name));
      if (selected) names.add(selected);
      serviceField.options.length = 1;
      for (const name of names) {
        const option = document.createElement("option");
        option.value = name;
        option.textContent = name;
        serviceField.append(option);
      }
      serviceField.value = selected;
      serviceField.disabled = names.size === 0;
    } catch {
      serviceFailure.hidden = false;
    }
  }

  async function load() {
    if (loading || !next) return;
    loading = true;
    more.disabled = retry.disabled = true;
    retry.hidden = true;
    failure.hidden = true;
    region.setAttribute("aria-busy", "true");
    try {
      const response = await fetch(next, {headers: {Accept: "application/json"}});
      if (!response.ok) throw new Error("Log request failed");
      const records = await response.json();
      const following = nextPage(response.headers.get("Link"));
      append(records);
      next = following;
      table.hidden = displayed === 0;
      more.hidden = next === null;
      status.textContent = displayed > 0
        ? `${displayed} ${displayed === 1 ? "log" : "logs"} shown`
        : (query || levels.length || service || projects.length || start || end ? "No matching logs" : "No logs yet");
    } catch {
      if (!displayed) status.textContent = "";
      failure.hidden = retry.hidden = false;
      more.hidden = true;
    } finally {
      loading = false;
      more.disabled = retry.disabled = false;
      region.setAttribute("aria-busy", "false");
    }
  }

  function utcDateTimeFieldValue(raw) {
    if (!raw) return "";
    const date = new Date(raw);
    return Number.isNaN(date.getTime()) ? "" : date.toISOString().slice(0, -1);
  }

  region.querySelector("#logs-custom-time-open").addEventListener("click", () => {
    const today = new Date().toISOString().slice(0, 10);
    const isCustom = timeRange.value === "custom";
    customStartInput.value = isCustom ? utcDateTimeFieldValue(customStart) : today + "T00:00";
    customEndInput.value = isCustom ? utcDateTimeFieldValue(customEnd) : today + "T23:59:59.999";
    customTime.showModal();
  });

  region.querySelector("#logs-custom-time-cancel").addEventListener("click", () => customTime.close());
  region.querySelector("#logs-custom-time-form").addEventListener("submit", event => {
    event.preventDefault();
    customStart = customStartInput.value ? new Date(customStartInput.value + "Z").toISOString() : "";
    customEnd = customEndInput.value ? new Date(customEndInput.value + "Z").toISOString() : "";
    timeRange.value = "custom";
    customTime.close();
    filtersForm.requestSubmit();
  });

  filtersForm.addEventListener("formdata", event => {
    if (timeRange.value !== "custom") return;
    event.formData.delete("start");
    if (customStart) event.formData.set("start", customStart);
    if (customEnd) event.formData.set("end", customEnd);
  });

  const projectSearch = region.querySelector("#logs-project-search");
  if (projectSearch) {
    const options = [...region.querySelectorAll("[data-log-project-option]")].map(label => ({
      label,
      name: label.textContent.trim().toLowerCase(),
      checkbox: label.querySelector("input"),
    }));
    const noMatches = region.querySelector("#logs-project-no-matches");
    const selectProjects = region.querySelector("#logs-project-select-all");
    const canSelect = option => !option.label.hidden && option.checkbox.hasAttribute("data-log-project-available");
    function updateProjectSearch() {
      const query = projectSearch.value.toLowerCase();
      for (const option of options) option.label.hidden = !option.name.includes(query);
      noMatches.hidden = options.some(option => !option.label.hidden);
      selectProjects.textContent = query ? "Select matching projects" : "Select all projects";
      selectProjects.disabled = !options.some(canSelect);
    }
    projectSearch.addEventListener("input", updateProjectSearch);
    updateProjectSearch();
    projectSearch.addEventListener("keydown", event => {
      if (event.key === "Enter") event.preventDefault();
    });
    selectProjects.addEventListener("click", () => {
      for (const option of options) option.checkbox.checked = canSelect(option);
    });
    region.querySelector("#logs-project-clear").addEventListener("click", () => {
      for (const option of options) option.checkbox.checked = false;
    });
  }

  more.addEventListener("click", load);
  retry.addEventListener("click", load);
  load();
  loadServices();
})();
