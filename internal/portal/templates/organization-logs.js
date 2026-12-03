(() => {
  const region = document.querySelector("[data-organization-logs]");
  if (!region) return;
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
  const start = region.querySelector("#logs-time-range").value;
  const projects = filters.getAll("project");
  if (query) first.searchParams.set("query", query);
  for (const level of levels) first.searchParams.append("level", level);
  if (service) first.searchParams.set("service", service);
  if (start) first.searchParams.set("start", start);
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
        : (query || levels.length || service || projects.length || start ? "No matching logs" : "No logs yet");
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

  more.addEventListener("click", load);
  retry.addEventListener("click", load);
  load();
  loadServices();
})();
