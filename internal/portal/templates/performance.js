(() => {
  const byID = id => document.getElementById(id);
  const {org, group} = document.querySelector("main").dataset;
  const root = "/api/0/organizations/" + encodeURIComponent(org) + "/transaction-groups/";
  const base = byID("catalog").pathname;
  const filters = new URLSearchParams(location.search);
  const projects = new Map(Array.from(byID("project").options, item => [item.value, item.text]));
  const title = row => row.method && !row.transaction.startsWith(row.method + " ")
    ? row.method + " " + row.transaction
    : row.transaction;
  const time = ms => ms == null ? "—" : Number(ms.toFixed(2)) + " ms";
  const link = (label, href) => {
    const anchor = document.createElement("a");
    anchor.href = href;
    anchor.textContent = label;
    return anchor;
  };

  function table(id, headings, items) {
    const grid = document.createElement("table");
    const header = grid.createTHead().insertRow();
    for (const label of headings) {
      const cell = document.createElement("th");
      cell.scope = "col";
      cell.append(label);
      header.append(cell);
    }
    const body = grid.createTBody();
    for (const fields of items) {
      const row = body.insertRow();
      for (const field of fields) row.insertCell().append(field);
    }
    byID(id).replaceChildren(grid);
  }

  async function request(path) {
    const response = await fetch(path, {mode: "same-origin"});
    if (!response.ok) throw new Error(String(response.status));
    return response;
  }

  function failure(id, label, error) {
    const status = byID(id);
    if (error.message === "404") {
      status.textContent = "Transaction group not found.";
      return;
    }
    status.replaceChildren("Could not load " + label + ". ", link("Retry", location.href));
  }

  async function breakdown(path) {
    const range = new URLSearchParams();
    for (const key of ["start", "end"]) {
      if (filters.has(key)) range.set(key, filters.get(key));
    }
    byID("span-status").textContent = "Loading spans…";
    const spans = await (await request(path + "spans/?" + range)).json();
    byID("span-status").textContent = spans.length ? "" : "No span data";
    if (!spans.length) return;
    const summary = byID("operations");
    const totals = new Map();
    let total = 0;
    for (const span of spans) {
      total += span.totalTime;
      totals.set(span.op, (totals.get(span.op) || 0) + span.totalTime);
    }
    const share = (ms, digits) => (total ? 100 * ms / total : 0).toFixed(digits) + "%";
    const ordered = Array.from(totals).sort((a, b) => b[1] - a[1]);
    const controls = new Map();
    const clear = document.createElement("button");
    clear.textContent = "Clear filter";
    let selected = null;
    let sort = "totalTime";
    let descending = true;
    function filter(op) {
      selected = op === selected ? null : op;
      for (const [name, button] of controls) button.setAttribute("aria-pressed", String(name === selected));
      clear.hidden = selected === null;
      draw();
    }
    function operation(label, duration, other) {
      const item = document.createElement(other ? "div" : "button");
      const caption = document.createElement("strong");
      caption.textContent = label || "(none)";
      const bar = document.createElement("progress");
      bar.max = total || 1;
      bar.value = duration;
      bar.setAttribute("aria-hidden", "true");
      item.append(caption, " ", share(duration, 0), " · ", time(duration), bar);
      if (!other) {
        controls.set(label, item);
        item.addEventListener("click", () => filter(label));
      }
      summary.append(item);
    }
    for (const [op, duration] of ordered.slice(0, 5)) operation(op, duration, false);
    const remaining = ordered.slice(5);
    if (remaining.length) {
      operation("Other (" + remaining.length + ")", remaining.reduce((sum, item) => sum + item[1], 0), true);
    }
    clear.addEventListener("click", () => {
      const prior = controls.get(selected);
      filter(null);
      prior?.focus();
    });
    summary.append(clear);
    function heading(label, key) {
      const button = document.createElement("button");
      button.textContent = label;
      button.dataset.metric = key;
      button.addEventListener("click", () => {
        descending = sort === key ? !descending : false;
        sort = key;
        draw();
        byID("spans").querySelector("th[aria-sort] button").focus();
      });
      return button;
    }
    function draw() {
      const rows = spans.filter(s => selected === null || s.op === selected);
      rows.sort((a, b) => (a[sort] - b[sort]) * (descending ? -1 : 1));
      table("spans", ["Operation", "Description", heading("Count", "count"),
        heading("Average", "avgDuration"), heading("P95", "p95Duration"), heading("Total time", "totalTime"), "Share"],
        rows.map(s => [s.op, s.description || "(none)", s.count, time(s.avgDuration),
          time(s.p95Duration), time(s.totalTime), share(s.totalTime, 1)]));
      for (const button of byID("spans").querySelectorAll("th button")) {
        if (button.dataset.metric === sort) button.parentElement.setAttribute("aria-sort", descending ? "descending" : "ascending");
      }
    }
    filter(null);
  }

  async function load() {
    const columns = ["Project", "Operation", "Count", "Average", "P50", "P95", "Errors"];
    const metrics = row => [projects.get(String(row.project)) || String(row.project), row.op, row.count,
      time(row.avgDuration), time(row.p50), time(row.p95), row.errorCount + " (" + row.errorRate + "%)"];
    if (group) {
      byID("catalog").href = base + location.search;
      const path = root + encodeURIComponent(group) + "/";
      const row = await (await request(path)).json();
      document.querySelector("h1").textContent = title(row);
      byID("summary").textContent = row.count + (row.count === 1 ? " transaction" : " transactions") +
        " · Average " + time(row.avgDuration);
      byID("status").textContent = "";
      table("results", columns, [metrics(row)]);
      await breakdown(path).catch(err => failure("span-status", "spans", err));
      return;
    }
    if (filters.get("project") === "") filters.delete("project");
    byID("search").value = filters.get("query") || "";
    const projectFilter = byID("project");
    const selected = new Set(filters.getAll("project"));
    for (const option of projectFilter.options) option.selected = selected.has(option.value);
    const projectSearch = byID("project-search");
    const selectMatches = byID("project-matches");
    function updateMatches() {
      const term = projectSearch.value.toLowerCase();
      let matches = 0;
      for (const option of projectFilter.options) {
        option.hidden = !option.text.toLowerCase().includes(term);
        if (!option.hidden) matches++;
      }
      selectMatches.disabled = !matches;
      const count = projectFilter.selectedOptions.length;
      byID("performance-project-help").textContent = matches
        ? matches + " matching · " + count + " selected" : "No projects found";
    }
    projectSearch.addEventListener("input", updateMatches);
    projectFilter.addEventListener("change", updateMatches);
    selectMatches.addEventListener("click", () => {
      for (const option of projectFilter.options) option.selected = !option.hidden;
      updateMatches();
    });
    updateMatches();
    byID("performance-all").addEventListener("click", () => {
      projectFilter.selectedIndex = -1;
      projectFilter.form.requestSubmit();
    });
    byID("order").value = filters.get("sort") || "-avg_duration";
    const range = byID("performance-range");
    const start = filters.get("start");
    const end = filters.get("end");
    range.value = start || "";
    if (range.selectedIndex < 0 || (end && (!start || end !== "now"))) {
      const label = start ? start + " – " + (end || "now") : "Until " + end;
      range.add(new Option(label, "current", true, true));
    }
    const original = range.value;
    range.form.addEventListener("formdata", ({formData}) => {
      if (range.value === original) {
        if (start) formData.set("start", start);
        if (end) formData.set("end", end);
      } else if (range.value) {
        formData.set("start", range.value);
      }
    });
    const dialog = byID("performance-dates");
    const from = byID("performance-start");
    const to = byID("performance-end");
    const utcField = value => value && Number.isFinite(Date.parse(value))
      ? new Date(value).toISOString().slice(0, -1) : "";
    byID("performance-custom").addEventListener("click", () => {
      const today = new Date().toISOString().slice(0, 10);
      from.value = range.value === "current" ? utcField(start) : today + "T00:00";
      to.value = range.value === "current" ? utcField(end) : today + "T23:59:59.999";
      dialog.showModal();
    });
    byID("performance-cancel").addEventListener("click", () => dialog.close());
    dialog.querySelector("form").addEventListener("submit", event => {
      event.preventDefault();
      const params = new URLSearchParams(new FormData(range.form));
      for (const [key, field] of [["start", from], ["end", to]]) {
        if (field.value) params.set(key, new Date(field.value + "Z").toISOString());
        else params.delete(key);
      }
      dialog.close();
      location.search = params.toString();
    });
    const response = await request(root + "?" + filters);
    const rows = await response.json();
    byID("status").textContent = rows.length ? "" : "No matching transactions.";
    if (rows.length) {
      table("results", ["Transaction", ...columns],
        rows.map(row => [link(title(row), base + "/" + row.id + location.search), ...metrics(row)]));
    }
    const links = response.headers.get("Link") || "";
    for (const match of links.matchAll(/<([^>]+)>; rel="(previous|next)"; results="true"/g)) {
      byID("pages").append(link(match[2] === "next" ? "Next" : "Previous", base + new URL(match[1]).search));
    }
  }

  load().catch(error => failure("status", "transactions", error));
})();
