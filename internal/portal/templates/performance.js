(() => {
  const byID = id => document.getElementById(id);
  const {org, group} = document.querySelector("main").dataset;
  const root = "/api/0/organizations/" + encodeURIComponent(org) + "/transaction-groups/";
  const base = byID("catalog").pathname;
  const filters = new URLSearchParams(location.search);
  const projects = new Map(Array.from(byID("project").options, item => [item.value, item.text]));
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
      cell.textContent = label;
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
    if (spans.length) {
      table("spans", ["Operation", "Description", "Count", "Average", "P95", "Total"],
        spans.map(s => [s.op, s.description, s.count, time(s.avgDuration), time(s.p95Duration), time(s.totalTime)]));
    }
  }

  async function load() {
    const columns = ["Project", "Operation", "Count", "Average", "P50", "P95", "Errors"];
    const metrics = row => [projects.get(String(row.project)) || String(row.project), row.op, row.count,
      time(row.avgDuration), time(row.p50), time(row.p95), row.errorCount + " (" + row.errorRate + "%)"];
    if (group) {
      byID("catalog").href = base + location.search;
      const path = root + encodeURIComponent(group) + "/";
      const row = await (await request(path)).json();
      document.querySelector("h1").textContent = row.transaction;
      byID("summary").textContent = row.count + (row.count === 1 ? " transaction" : " transactions") +
        " · Average " + time(row.avgDuration);
      byID("status").textContent = "";
      table("results", columns, [metrics(row)]);
      await breakdown(path).catch(err => failure("span-status", "spans", err));
      return;
    }
    if (filters.get("project") === "") filters.delete("project");
    byID("search").value = filters.get("query") || "";
    byID("project").value = filters.get("project") || "";
    byID("order").value = filters.get("sort") || "-avg_duration";
    const response = await request(root + "?" + filters);
    const rows = await response.json();
    byID("status").textContent = rows.length ? "" : "No matching transactions.";
    if (rows.length) {
      table("results", ["Transaction", ...columns],
        rows.map(row => [link(row.transaction, base + "/" + row.id + location.search), ...metrics(row)]));
    }
    const links = response.headers.get("Link") || "";
    for (const match of links.matchAll(/<([^>]+)>; rel="(previous|next)"; results="true"/g)) {
      byID("pages").append(link(match[2] === "next" ? "Next" : "Previous", base + new URL(match[1]).search));
    }
  }

  load().catch(error => failure("status", "transactions", error));
})();
