const $ = (id) => document.getElementById(id);

// Lucide icons (https://lucide.dev, ISC License)
const ICONS = {
  sun: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/></svg>',
  moon: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>',
  copy: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>',
  check: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>',
  plus: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14"/><path d="M12 5v14"/></svg>',
  zap: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/></svg>',
  pencil: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"/></svg>',
  trash: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/></svg>',
  x: '<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>',
};

let connections = [];
let editingId = null;
let selectedDriver = "postgres";
let selectedMode = "readonly";
let toastTimer = null;

function effectiveTheme() {
  const saved = localStorage.getItem("sqlo_theme");
  if (saved === "light" || saved === "dark") return saved;
  return window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

function applyTheme(theme) {
  if (theme) {
    document.documentElement.setAttribute("data-theme", theme);
  }
  const active = effectiveTheme();
  $("btn-theme").innerHTML = active === "dark" ? ICONS.sun : ICONS.moon;
}

function showToast(msg, isError = false) {
  const el = $("toast");
  el.textContent = msg;
  el.className = isError ? "toast err show" : "toast show";
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    el.classList.remove("show");
  }, 2200);
}

async function api(path, opts = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(opts.headers || {}) },
    ...opts,
  });
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function renderChrome() {
  $("btn-mcp-copy").innerHTML = `${ICONS.copy}<span>${esc(t("MCP"))}</span>`;
  $("btn-add").innerHTML = `${ICONS.plus}<span>${esc(t("Add"))}</span>`;
  $("btn-modal-close").innerHTML = ICONS.x;
  $("btn-modal-test").innerHTML = `${ICONS.zap}<span>${esc(t("Test"))}</span>`;
}

async function loadInfo() {
  try {
    const info = await api("/api/info");
    $("meta-ver").textContent = info.version ? `v${info.version}` : "";
  } catch {}
}

async function loadConnections() {
  const data = await api("/api/connections");
  connections = data.connections || [];
  renderList();
}

function driverLabel(driver) {
  return driver === "postgres" ? "PG" : "SQLite";
}

function modeLabel(mode) {
  return mode === "readwrite" ? t("Read-write") : t("Read-only");
}

function renderList() {
  const root = $("conn-list");
  if (connections.length === 0) {
    root.innerHTML = `<div class="empty">${esc(t("No connections"))}</div>`;
    return;
  }
  root.innerHTML = "";
  for (const c of connections) {
    const card = document.createElement("div");
    card.className = "card";
    card.innerHTML = `
      <div class="conn-row">
        <div class="conn-main">
          <div class="conn-title">
            <span class="conn-id">${esc(c.id)}</span>
            <span class="badge">${esc(driverLabel(c.driver))}</span>
            <button type="button" class="mode-btn ${c.mode === "readwrite" ? "mode-readwrite" : "mode-readonly"}" data-action="toggle">${esc(modeLabel(c.mode))}</button>
          </div>
          <div class="conn-meta">${esc(c.dsn_masked)}</div>
          ${c.description ? `<div class="conn-desc">${esc(c.description)}</div>` : ""}
          <div class="status" id="status-${esc(c.id)}"></div>
        </div>
        <div class="conn-btns">
          <button type="button" class="sm" data-action="test">${ICONS.zap}<span>${esc(t("Test"))}</span></button>
          <button type="button" class="sm" data-action="edit">${ICONS.pencil}<span>${esc(t("Edit"))}</span></button>
          <button type="button" class="sm danger" data-action="delete">${ICONS.trash}<span>${esc(t("Delete"))}</span></button>
        </div>
      </div>`;

    card.querySelector('[data-action="toggle"]').onclick = () => toggleMode(c);
    card.querySelector('[data-action="test"]').onclick = () => testExisting(c.id);
    card.querySelector('[data-action="edit"]').onclick = () => openModal(c);

    const delBtn = card.querySelector('[data-action="delete"]');
    let confirmTimer = null;
    delBtn.onclick = () => {
      if (!delBtn.classList.contains("confirming")) {
        delBtn.classList.add("confirming");
        delBtn.innerHTML = `<span>${esc(t("Confirm?"))}</span>`;
        confirmTimer = setTimeout(() => {
          delBtn.classList.remove("confirming");
          delBtn.innerHTML = `${ICONS.trash}<span>${esc(t("Delete"))}</span>`;
        }, 3000);
        return;
      }
      clearTimeout(confirmTimer);
      deleteConn(c.id);
    };

    root.appendChild(card);
  }
}

async function toggleMode(c) {
  const next = c.mode === "readwrite" ? "readonly" : "readwrite";
  try {
    await api(`/api/connections/${encodeURIComponent(c.id)}/mode`, {
      method: "POST",
      body: JSON.stringify({ mode: next }),
    });
    await loadConnections();
  } catch (e) {
    showToast(e.message, true);
  }
}

async function testExisting(id) {
  const el = $(`status-${id}`);
  el.className = "status";
  el.textContent = t("Testing...");
  try {
    const res = await api("/api/connections/test", {
      method: "POST",
      body: JSON.stringify({ id }),
    });
    if (res.ok) {
      el.className = "status ok";
      el.textContent = t("OK · {ms}ms · {ver}", { ms: res.latency_ms, ver: res.version || t("Connected") });
    } else {
      el.className = "status err";
      el.textContent = t("Failed · {ms}ms · {err}", { ms: res.latency_ms, err: res.error });
    }
  } catch (e) {
    el.className = "status err";
    el.textContent = e.message;
  }
}

async function deleteConn(id) {
  try {
    await api(`/api/connections/${encodeURIComponent(id)}`, { method: "DELETE" });
    await loadConnections();
  } catch (e) {
    showToast(e.message, true);
  }
}

function setSegmented(containerId, value) {
  for (const btn of $(containerId).querySelectorAll(".seg-btn")) {
    btn.classList.toggle("active", btn.dataset.value === value);
  }
}

function updateDSNPlaceholder() {
  $("f-dsn").placeholder = selectedDriver === "sqlite"
    ? "/path/to/app.db"
    : "postgres://user:pass@localhost:5432/db";
}

function openModal(conn = null) {
  editingId = conn ? conn.id : null;
  selectedDriver = conn ? conn.driver : "postgres";
  selectedMode = conn ? conn.mode : "readonly";

  $("dialog-title").textContent = conn ? t("Edit {id}", { id: conn.id }) : t("Add Connection");
  $("f-id").value = conn ? conn.id : "";
  $("f-id").disabled = !!conn;
  $("f-dsn").value = "";
  $("f-dsn").required = !conn;
  $("f-timeout").value = conn ? conn.timeout_seconds : 30;
  $("f-maxrows").value = conn ? conn.max_rows : 500;
  $("f-desc").value = conn ? conn.description : "";
  $("modal-status").textContent = "";
  $("modal-status").className = "status";

  setSegmented("seg-driver", selectedDriver);
  setSegmented("seg-mode", selectedMode);
  updateDSNPlaceholder();

  $("conn-modal").classList.add("open");
  $("conn-modal").setAttribute("aria-hidden", "false");
}

function closeModal() {
  $("conn-modal").classList.remove("open");
  $("conn-modal").setAttribute("aria-hidden", "true");
}

$("seg-driver").onclick = (e) => {
  const btn = e.target.closest(".seg-btn");
  if (!btn) return;
  selectedDriver = btn.dataset.value;
  setSegmented("seg-driver", selectedDriver);
  updateDSNPlaceholder();
};

$("seg-mode").onclick = (e) => {
  const btn = e.target.closest(".seg-btn");
  if (!btn) return;
  selectedMode = btn.dataset.value;
  setSegmented("seg-mode", selectedMode);
};

$("btn-theme").onclick = () => {
  const next = effectiveTheme() === "dark" ? "light" : "dark";
  localStorage.setItem("sqlo_theme", next);
  applyTheme(next);
};

$("btn-lang").onclick = () => {
  setLang(currentLang === "zh" ? "en" : "zh", () => {
    renderChrome();
    renderList();
  });
};

$("btn-mcp-copy").onclick = async () => {
  const snippet = JSON.stringify({ mcpServers: { sqlo: { command: "sqlo" } } }, null, 2);
  try {
    await navigator.clipboard.writeText(snippet);
    const btn = $("btn-mcp-copy");
    btn.classList.add("copied");
    btn.innerHTML = `${ICONS.check}<span>${esc(t("MCP"))}</span>`;
    showToast(t("MCP copied"));
    setTimeout(() => {
      btn.classList.remove("copied");
      btn.innerHTML = `${ICONS.copy}<span>${esc(t("MCP"))}</span>`;
    }, 1500);
  } catch (e) {
    showToast(e.message || "Copy failed", true);
  }
};

$("btn-add").onclick = () => openModal(null);
$("btn-cancel").onclick = closeModal;
$("btn-modal-close").onclick = closeModal;
$("conn-modal").onclick = (e) => {
  if (e.target === $("conn-modal")) closeModal();
};
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && $("conn-modal").classList.contains("open")) closeModal();
});

$("btn-modal-test").onclick = async () => {
  const st = $("modal-status");
  st.className = "status";
  st.textContent = t("Testing...");
  const payload = {
    id: editingId || "",
    driver: selectedDriver,
    dsn: $("f-dsn").value.trim(),
    mode: selectedMode,
  };
  try {
    const res = await api("/api/connections/test", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    if (res.ok) {
      st.className = "status ok";
      st.textContent = t("OK · {ms}ms · {ver}", { ms: res.latency_ms, ver: res.version || t("Connected") });
    } else {
      st.className = "status err";
      st.textContent = t("Failed · {ms}ms · {err}", { ms: res.latency_ms, err: res.error });
    }
  } catch (e) {
    st.className = "status err";
    st.textContent = e.message;
  }
};

$("conn-form").onsubmit = async (e) => {
  e.preventDefault();
  const payload = {
    id: $("f-id").value.trim(),
    driver: selectedDriver,
    dsn: $("f-dsn").value.trim(),
    mode: selectedMode,
    timeout_seconds: Number($("f-timeout").value) || 30,
    max_rows: Number($("f-maxrows").value) || 500,
    description: $("f-desc").value.trim(),
  };
  try {
    if (editingId) {
      await api(`/api/connections/${encodeURIComponent(editingId)}`, {
        method: "PUT",
        body: JSON.stringify(payload),
      });
    } else {
      await api("/api/connections", {
        method: "POST",
        body: JSON.stringify(payload),
      });
    }
    closeModal();
    await loadConnections();
  } catch (err) {
    const st = $("modal-status");
    st.className = "status err";
    st.textContent = err.message;
  }
};

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

applyTheme(localStorage.getItem("sqlo_theme"));
applyI18n();
renderChrome();
loadInfo();
loadConnections();
