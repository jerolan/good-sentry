(() => {
  const controls = document.querySelector("[data-issue-trends]");
  if (!controls) return;
  const cells = [...document.querySelectorAll("[data-trend-id]")];
  const message = controls.querySelector("[role=status]");
  const retry = controls.querySelector("button");
  const svgNS = "http://www.w3.org/2000/svg";
  const events = count => count + (count === 1 ? " event" : " events");
  const hourlyLabel = new Intl.DateTimeFormat(undefined, {
    month: "short", day: "numeric", hour: "numeric", minute: "numeric", timeZoneName: "short",
  });

  function chart(points, period, now) {
    const hourly = period === "24h";
    const size = hourly ? 3600 : 86400;
    const slots = hourly ? 24 : 14;
    const last = Math.floor(now / size) * size;
    const values = new Map(points);
    const peak = Math.max(1, ...values.values());
    const details = document.createElement("details");
    const summary = document.createElement("summary");
    const svg = document.createElementNS(svgNS, "svg");
    svg.setAttribute("viewBox", "0 0 168 32");
    svg.setAttribute("aria-hidden", "true");
    const history = document.createElement("ul");
    let total = 0;
    for (let i = 0; i < slots; i++) {
      const stamp = last - (slots - 1 - i) * size;
      const count = values.get(stamp) ?? 0;
      total += count;
      const date = new Date(stamp * 1000);
      const label = hourly ? hourlyLabel.format(date) : date.toISOString().slice(0, 10) + " UTC";
      const text = label + " · " + events(count);
      const bar = document.createElementNS(svgNS, "rect");
      const height = count ? Math.max(3, 32 * count / peak) : 1;
      bar.setAttribute("x", i * 168 / slots);
      bar.setAttribute("width", 168 / slots - 2);
      bar.setAttribute("height", height);
      bar.setAttribute("y", 32 - height);
      if (!count) bar.setAttribute("opacity", "0.35");
      const title = document.createElementNS(svgNS, "title");
      title.textContent = text;
      bar.append(title);
      svg.append(bar);
      const entry = document.createElement("li");
      entry.textContent = text;
      history.append(entry);
    }
    summary.append(events(total) + " · " + period, svg);
    details.append(summary, history);
    return details;
  }

  let current;
  async function refresh() {
    current?.abort();
    current = new AbortController();
    const { signal } = current;
    const period = controls.querySelector(":checked").value;
    retry.hidden = true;
    message.textContent = "Loading trends…";
    for (const cell of cells) cell.textContent = "…";
    try {
      for (let start = 0; start < cells.length; start += 100) {
        const batch = cells.slice(start, start + 100);
        const url = new URL(controls.dataset.issueTrends, location.origin);
        url.searchParams.set("statsPeriod", period);
        for (const cell of batch) url.searchParams.append("groups", cell.dataset.trendId);
        const response = await fetch(url, { signal });
        if (!response.ok) throw new Error();
        const rows = new Map((await response.json()).map(row => [row.id, row.stats[period]]));
        if (signal.aborted) return;
        const now = (Date.parse(response.headers.get("Date")) || Date.now()) / 1000;
        for (const cell of batch) {
          const series = rows.get(cell.dataset.trendId);
          cell.replaceChildren(series ? chart(series, period, now) : "Unavailable");
        }
      }
      message.textContent = "";
    } catch {
      if (signal.aborted) return;
      for (const cell of cells) cell.textContent = "Unavailable";
      message.textContent = "Could not load trends.";
      retry.hidden = false;
    }
  }

  controls.hidden = false;
  document.querySelector("[data-trend-heading]").hidden = false;
  for (const cell of cells) cell.hidden = false;
  controls.addEventListener("change", refresh);
  retry.addEventListener("click", refresh);
  refresh();
})();
