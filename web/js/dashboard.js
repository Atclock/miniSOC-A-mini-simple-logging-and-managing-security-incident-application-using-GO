// MiniSOC frontend — uses the existing Go API. No backend changes required.
const $ = (id) => document.getElementById(id);
let incidents = [];
let selectedId = null;

async function api(path, options = {}) {
  const response = await fetch(path, options);
  if (!response.ok) {
    throw new Error((await response.text()).trim() || `HTTP ${response.status}`);
  }
  return response.json();
}

function feedback(id, text, isError = false) {
  $(id).textContent = text;
  $(id).classList.toggle("error", isError);
}

function showView(viewId) {
  document.querySelectorAll(".view").forEach((view) => {
    view.hidden = view.id !== viewId;
  });
  document.querySelectorAll(".nav-button").forEach((button) => {
    const active = button.dataset.view === viewId;
    button.classList.toggle("active", active);
    button.setAttribute("aria-pressed", String(active));
  });
  if (viewId === "dashboard-view") loadReport();
  if (viewId === "manage-view") refreshManage();
}

async function loadReport() {
  feedback("message", "Loading report...");
  try {
    const data = await api("/api/reports/summary");
    $("total").textContent = data.total_incidents;
    ["open", "investigating", "resolved"].forEach((key) => {
      $(key).textContent = data.by_status[key] ?? 0;
    });
    ["Low", "Medium", "High", "Critical", "Unassessed"].forEach((key) => {
      $(key.toLowerCase()).textContent = data.by_severity[key] ?? 0;
    });
    feedback("message", "Report loaded successfully.");
  } catch (error) {
    feedback("message", `Report failed: ${error.message}`, true);
  }
}

// Use textContent for all incident data — don't parse user input as HTML.
function addCell(row, value) {
  const td = document.createElement("td");
  td.textContent = value;
  row.appendChild(td);
  return td;
}

function renderIncidents() {
  const query = $("search").value.trim().toLowerCase();
  const status = $("status-filter").value;
  const visible = incidents.filter((item) => {
    const text = `${item.id} ${item.title} ${item.category}`.toLowerCase();
    return text.includes(query) && (!status || item.status === status);
  });
  const tbody = $("incident-rows");
  tbody.replaceChildren();

  if (!visible.length) {
    const row = document.createElement("tr");
    addCell(row, "No matching incidents.").colSpan = 6;
    tbody.appendChild(row);
    return;
  }

  for (const item of visible) {
    const row = document.createElement("tr");
    if (item.id === selectedId) row.classList.add("selected");
    addCell(row, item.id);
    addCell(row, item.title);
    addCell(row, item.status);
    addCell(row, item.severity);
    addCell(row, item.analyst_name || "Unassigned");
    const td = addCell(row, "");
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = "Select";
    button.addEventListener("click", () => selectIncident(item.id));
    td.appendChild(button);
    tbody.appendChild(row);
  }
}

function detail(label, value) {
  const box = document.createElement("div");
  box.className = "detail";
  const name = document.createElement("span");
  name.textContent = label;
  const text = document.createElement("strong");
  text.textContent = value;
  box.append(name, text);
  return box;
}

function displaySelected(item) {
  $("incident-detail").hidden = false;
  $("selected-heading").textContent = `Incident #${item.id}: ${item.title}`;
  $("selected-description").textContent = item.description;
  $("selected-meta").replaceChildren(
    detail("Category", item.category),
    detail("Source IP", item.source_ip || "Not provided"),
    detail("Severity", item.severity),
    detail("Status", item.status),
    detail("Assigned analyst", item.analyst_name || "Unassigned"),
    detail("Created", new Date(item.created_at).toLocaleString())
  );
  $("impact").value = item.impact ? String(item.impact) : "";
  $("likelihood").value = item.likelihood ? String(item.likelihood) : "";
  $("new-status").value = item.status;
  $("analyst").value = item.analyst_id ? String(item.analyst_id) : "";
  updateRiskPreview();
  updateAnalystPreview();
  updateStatusPreview();
}

function severityFor(score) {
  if (score <= 4) return "Low";
  if (score <= 9) return "Medium";
  if (score <= 16) return "High";
  return "Critical";
}

function updateRiskPreview() {
  const impact = Number($("impact").value);
  const likelihood = Number($("likelihood").value);
  if (!impact || !likelihood) {
    $("risk-preview").textContent = "Choose both values to preview the risk score.";
    return;
  }
  const score = impact * likelihood;
  $("risk-preview").textContent = `Risk score: ${score}/25 · ${severityFor(score)} severity`;
}

function updateAnalystPreview() {
  const select = $("analyst");
  const item = incidents.find((incident) => incident.id === selectedId);
  if (!select.value) {
    $("analyst-preview").textContent = "Choose an analyst to assign this incident.";
  } else if (item && String(item.analyst_id) === select.value) {
    $("analyst-preview").textContent = `Currently assigned to ${item.analyst_name}.`;
  } else {
    $("analyst-preview").textContent = `Selected: ${select.selectedOptions[0]?.textContent || "Analyst"}`;
  }
}

function updateStatusPreview() {
  const item = incidents.find((incident) => incident.id === selectedId);
  const next = $("new-status").value;
  if (!item) {
    $("status-preview").textContent = "Choose the next incident status.";
  } else if (item.status === next) {
    $("status-preview").textContent = `Current status: ${next}. No change selected.`;
  } else {
    $("status-preview").textContent = `Change: ${item.status} → ${next}`;
  }
}

async function selectIncident(id) {
  selectedId = id;
  const item = incidents.find((incident) => incident.id === id);
  if (!item) return;
  renderIncidents();
  displaySelected(item);
  feedback("action-message", "");
  await loadEvents(id);
}

async function loadIncidents() {
  feedback("list-message", "Loading incidents...");
  try {
    incidents = await api("/api/incidents");
    renderIncidents();
    feedback("list-message", `Showing ${incidents.length} most recent incidents (maximum 200).`);
    const selected = incidents.find((incident) => incident.id === selectedId);
    if (selected) displaySelected(selected);
    else { selectedId = null; $("incident-detail").hidden = true; }
  } catch (error) {
    feedback("list-message", `Could not load incidents: ${error.message}`, true);
  }
}

async function loadAnalysts() {
  try {
    const analysts = await api("/api/analysts");
    const select = $("analyst");
    select.replaceChildren(new Option("Choose analyst", ""));
    for (const analyst of analysts.filter((person) => person.active)) {
      select.add(new Option(analyst.full_name, String(analyst.id)));
    }
    const item = incidents.find((incident) => incident.id === selectedId);
    if (item) select.value = item.analyst_id ? String(item.analyst_id) : "";
    updateAnalystPreview();
  } catch (error) {
    feedback("list-message", `Could not load analysts: ${error.message}`, true);
  }
}

const eventTitles = {
  created: "Incident registered",
  severity_assessed: "Severity assessed",
  analyst_assigned: "Analyst assigned",
  status_changed: "Status changed"
};

function makeEventRow(event) {
  const row = document.createElement("li");
  const marker = document.createElement("span");
  marker.className = "event-marker";
  marker.setAttribute("aria-hidden", "true");

  const body = document.createElement("div");
  body.className = "event-body";
  const title = document.createElement("span");
  title.className = "event-title";
  const code = String(event.event_type || "").toLowerCase();
  title.textContent = eventTitles[code] || code.replaceAll("_", " ") || "Activity recorded";

  const notes = document.createElement("p");
  notes.className = "event-notes";
  notes.textContent = event.notes || "No additional notes.";

  const time = document.createElement("time");
  time.className = "event-time";
  time.dateTime = event.created_at;
  time.textContent = new Date(event.created_at).toLocaleString();

  body.append(title, notes, time);
  row.append(marker, body);
  return row;
}

async function loadEvents(id) {
  const list = $("event-list");
  const placeholder = document.createElement("li");
  placeholder.textContent = "Loading history...";
  list.replaceChildren(placeholder);
  try {
    const events = await api(`/api/incidents/${id}/events`);
    if (selectedId !== id) return;
    list.replaceChildren();
    if (!events.length) {
      const empty = document.createElement("li");
      empty.textContent = "No events recorded for this incident.";
      list.appendChild(empty);
      return;
    }
    for (const event of events) list.appendChild(makeEventRow(event));
  } catch (error) {
    if (selectedId !== id) return;
    list.replaceChildren();
    const li = document.createElement("li");
    li.textContent = `History unavailable: ${error.message}`;
    list.appendChild(li);
  }
}

async function refreshManage() {
  await Promise.all([loadIncidents(), loadAnalysts()]);
  if (selectedId !== null) await loadEvents(selectedId);
}

async function patchSelected(path, payload, button) {
  if (selectedId === null) return;
  const id = selectedId;
  button.disabled = true;
  feedback("action-message", "Saving changes...");
  try {
    await api(`/api/incidents/${id}/${path}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    await Promise.all([loadIncidents(), loadReport()]);
    if (selectedId === id) await loadEvents(id);
    feedback("action-message", "Changes saved successfully.");
  } catch (error) {
    feedback("action-message", `Could not save: ${error.message}`, true);
  } finally {
    button.disabled = false;
  }
}

for (const button of document.querySelectorAll(".nav-button")) {
  button.addEventListener("click", () => showView(button.dataset.view));
}
$("refresh").addEventListener("click", loadReport);
$("refresh-incidents").addEventListener("click", refreshManage);
$("search").addEventListener("input", renderIncidents);
$("status-filter").addEventListener("change", renderIncidents);
$("impact").addEventListener("change", updateRiskPreview);
$("likelihood").addEventListener("change", updateRiskPreview);
$("analyst").addEventListener("change", updateAnalystPreview);
$("new-status").addEventListener("change", updateStatusPreview);

// Register incident (Operation 1)
$("incident-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = event.currentTarget.querySelector('button[type="submit"]');
  const payload = {
    title: $("title").value.trim(),
    description: $("description").value.trim(),
    category: $("category").value,
    source_ip: $("source-ip").value.trim()
  };
  button.disabled = true;
  feedback("incident-message", "Registering incident...");
  try {
    const result = await api("/api/incidents", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    $("incident-form").reset();
    feedback("incident-message", `Incident #${result.id} registered successfully.`);
    await loadReport();
  } catch (error) {
    feedback("incident-message", `Registration failed: ${error.message}`, true);
  } finally {
    button.disabled = false;
  }
});

// Assess severity (Operation 2)
$("severity-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  await patchSelected("severity", {
    impact: Number($("impact").value),
    likelihood: Number($("likelihood").value)
  }, event.currentTarget.querySelector("button"));
});

// Assign analyst (Operation 3)
$("assign-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  await patchSelected("assign", {
    analyst_id: Number($("analyst").value)
  }, event.currentTarget.querySelector("button"));
});

// Change status (Operation 4); avoid unnecessary duplicate status events.
$("status-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const item = incidents.find((incident) => incident.id === selectedId);
  const status = $("new-status").value;
  if (item && item.status === status) {
    feedback("action-message", "The incident already has that status. No changes made.");
    return;
  }
  await patchSelected("status", { status }, event.currentTarget.querySelector("button"));
});

loadReport();
