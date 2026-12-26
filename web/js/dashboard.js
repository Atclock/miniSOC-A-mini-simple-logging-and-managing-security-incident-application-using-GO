// MiniSOC frontend — uses the existing Go API plus three read-only routes.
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
  feedback("message", "Loading...");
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

// Build table cells with textContent, never HTML strings from incident data.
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
    feedback("list-message", `Showing up to ${incidents.length} most recent incidents.`);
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
  } catch (error) {
    feedback("list-message", `Could not load analysts: ${error.message}`, true);
  }
}

async function loadEvents(id) {
  const list = $("event-list");
  const placeholder = document.createElement("li");
  placeholder.textContent = "Loading history...";
  list.replaceChildren(placeholder);
  try {
    const events = await api(`/api/incidents/${id}/events`);
    if (selectedId !== id) return; // user selected another incident
    list.replaceChildren();
    if (!events.length) {
      const empty = document.createElement("li");
      empty.textContent = "No events recorded.";
      list.appendChild(empty);
    }
    for (const event of events) {
      const li = document.createElement("li");
      li.textContent = `${event.event_type}: ${event.notes || ""} `;
      const time = document.createElement("small");
      time.textContent = `(${new Date(event.created_at).toLocaleString()})`;
      li.appendChild(time);
      list.appendChild(li);
    }
  } catch (error) {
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
  button.disabled = true;
  feedback("action-message", "Saving...");
  try {
    await api(`/api/incidents/${selectedId}/${path}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    await Promise.all([loadIncidents(), loadReport()]);
    await loadEvents(selectedId);
    feedback("action-message", "Changes saved successfully.");
  } catch (error) {
    feedback("action-message", `Could not save: ${error.message}`, true);
  } finally {
    button.disabled = false;
  }
}

// Navigation and dashboard
for (const button of document.querySelectorAll(".nav-button")) {
  button.addEventListener("click", () => showView(button.dataset.view));
}
$("refresh").addEventListener("click", loadReport);
$("refresh-incidents").addEventListener("click", refreshManage);
$("search").addEventListener("input", renderIncidents);
$("status-filter").addEventListener("change", renderIncidents);

// Operation 1: create an incident
$("incident-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = event.currentTarget.querySelector('button[type="submit"]');
  const payload = {
    title: $("title").value.trim(),
    description: $("description").value.trim(),
    category: $("category").value.trim(),
    source_ip: $("source-ip").value.trim()
  };
  button.disabled = true;
  feedback("incident-message", "Registering...");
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

// Operations 2, 3, 4
$("severity-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  await patchSelected("severity", {
    impact: Number($("impact").value),
    likelihood: Number($("likelihood").value)
  }, event.currentTarget.querySelector("button"));
});
$("assign-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  await patchSelected("assign", {
    analyst_id: Number($("analyst").value)
  }, event.currentTarget.querySelector("button"));
});
$("status-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  await patchSelected("status", {
    status: $("new-status").value
  }, event.currentTarget.querySelector("button"));
});

loadReport();
