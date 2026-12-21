import { api, state, replacePath } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, showCredentials, randomPassword, fmtBytes,
} from "../ui.js";

let engines = [];
let active = "mysql";
let viewEl = null;
let openedNew = false;

const ENGINE_ICON_BG = { mysql: "", postgres: "pg" };
const INSTALL_HINTS = {
  mysql: "sudo apt install mariadb-server mariadb-client\nsudo systemctl enable --now mariadb",
  postgres: "sudo apt install postgresql postgresql-client\nsudo systemctl enable --now postgresql",
};

function engineFor(key) {
  return engines.find((e) => e.engine === key) || null;
}

function engineCardsHTML() {
  return engines.map((e) => {
    const isActive = e.engine === active;
    const meta = e.available ? `${(e.databases || []).length} databases · ${(e.users || []).length} users · v${String(e.version || "").split(" ")[0]}` : "Not available on this server";
    return `<button type="button" class="engine-card ${isActive ? "active" : ""}" data-engine="${esc(e.engine)}" aria-pressed="${isActive}">
      <span class="engine-logo ${ENGINE_ICON_BG[e.engine] || ""}">${icon("database")}</span>
      <span class="engine-info"><span class="engine-name">${esc(e.label)} <span class="badge ${e.available ? "badge-green" : "badge-amber"}">${e.available ? "Ready" : "Unavailable"}</span></span><span class="engine-meta">${esc(meta)}</span></span>
      <span class="engine-check">${icon("check")}</span>
    </button>`;
  }).join("");
}

function unavailableHTML(e) {
  return `<div class="panel"><div class="empty">
    <div class="empty-icon">${icon("database")}</div>
    <h3>${esc(e.label)} isn't ready yet</h3>
    <p>${esc(e.error || "The database client or server was not found on this server.")}</p>
    <div class="code-block" style="text-align:left;margin-top:18px">${esc(INSTALL_HINTS[e.engine] || "")}</div>
    <p style="margin-top:14px;font-size:12.5px">VPSDeck runs as root and signs in through the local Unix socket (MariaDB) or the <code>postgres</code> system account, so no database password has to be stored.</p>
  </div></div>`;
}

function databasesTableHTML(e) {
  const list = e.databases || [];
  if (list.length === 0) {
    return `<div class="empty compact"><div class="empty-icon">${icon("database")}</div><h3>No databases yet</h3><p>Create your first database and VPSDeck adds a dedicated user with a strong password.</p><button type="button" class="btn btn-primary btn-sm" data-new-db>${icon("plus")}New database</button></div>`;
  }
  return `<div class="table-wrap"><table class="data">
    <thead><tr><th>Database</th><th>Size</th>${e.engine === "postgres" ? "<th>Owner</th>" : ""}<th class="right">Actions</th></tr></thead>
    <tbody>${list.map((d) => `<tr>
      <td><div class="cell-main"><span class="tile tile-db">${icon("database")}</span><div class="cell-text"><span class="cell-title mono">${esc(d.name)}</span><span class="cell-sub">${esc(e.label)}</span></div></div></td>
      <td><span class="mono">${esc(fmtBytes(d.size_bytes || 0))}</span></td>
      ${e.engine === "postgres" ? `<td><span class="mono muted">${esc(d.owner || "—")}</span></td>` : ""}
      <td><div class="row-actions">
        <button type="button" class="btn btn-sm" data-sql-db="${esc(d.name)}">${icon("terminal")}SQL</button>
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-backup-db="${esc(d.name)}" title="Dump database to Backups" aria-label="Back up ${esc(d.name)}">${icon("archive")}</button>
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-drop-db="${esc(d.name)}" data-owner="${esc(d.owner || "")}" title="Drop database" aria-label="Drop ${esc(d.name)}" style="color:var(--red)">${icon("trash")}</button>
      </div></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

function usersTableHTML(e) {
  const list = e.users || [];
  if (list.length === 0) {
    return `<div class="empty compact"><div class="empty-icon">${icon("user")}</div><h3>No database users</h3><p>Users created with a new database appear here. System accounts are hidden.</p></div>`;
  }
  return `<div class="table-wrap"><table class="data">
    <thead><tr><th>User</th>${e.engine === "mysql" ? "<th>Host</th>" : ""}<th class="right">Actions</th></tr></thead>
    <tbody>${list.map((u) => `<tr>
      <td><div class="cell-main"><span class="tile" style="background:var(--surface-3)">${icon("user")}</span><div class="cell-text"><span class="cell-title mono">${esc(u.user)}</span><span class="cell-sub">Login role</span></div></div></td>
      ${e.engine === "mysql" ? `<td><span class="badge badge-mono">${esc(u.host || "localhost")}</span></td>` : ""}
      <td><div class="row-actions">
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-reset-user="${esc(u.user)}" data-host="${esc(u.host || "")}" title="Reset password" aria-label="Reset password for ${esc(u.user)}">${icon("key")}</button>
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-drop-user="${esc(u.user)}" data-host="${esc(u.host || "")}" title="Remove user" aria-label="Remove user ${esc(u.user)}" style="color:var(--red)">${icon("trash")}</button>
      </div></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

function engineContentHTML(e) {
  if (!e) return "";
  if (!e.available) return unavailableHTML(e);
  return `<div class="stack">
    <section class="panel">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Databases</div><div class="panel-sub">${(e.databases || []).length} database${(e.databases || []).length === 1 ? "" : "s"} on ${esc(e.label)} ${esc(String(e.version || "").split(" ")[0])}</div></div><button type="button" class="btn btn-primary btn-sm" data-new-db>${icon("plus")}New database</button></div>
      ${databasesTableHTML(e)}
    </section>
    <section class="panel">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Users</div><div class="panel-sub">Non-system login roles. Passwords are never stored by VPSDeck.</div></div></div>
      ${usersTableHTML(e)}
    </section>
  </div>`;
}

function paintBody() {
  const body = viewEl?.querySelector("#db-body");
  if (!body) return;
  const e = engineFor(active);
  body.innerHTML = `<div class="engine-switch" id="engine-switch">${engineCardsHTML()}</div><div id="db-content">${engineContentHTML(e)}</div>`;
}

async function reload() {
  const res = await api("/databases");
  engines = res.engines || [];
  if (!engineFor(active)) active = engines[0]?.engine || "mysql";
  state.dbEngine = active;
  paintBody();
}

function openNewDatabaseModal() {
  const chosen = engineFor(active)?.available ? active : (engines.find((x) => x.available)?.engine || active);
  const body = `<form id="db-form" novalidate>
    <div class="form-error" id="db-error" role="alert"></div>
    <div class="form-grid">
      <div class="field span-2"><label for="nf-engine">Engine</label><select class="input" id="nf-engine">${engines.map((e) => `<option value="${esc(e.engine)}" ${e.engine === chosen ? "selected" : ""} ${e.available ? "" : "disabled"}>${esc(e.label)}${e.available ? "" : " (unavailable)"}</option>`).join("")}</select></div>
      <div class="field"><label for="nf-name">Database name <span class="req">*</span></label><input class="input mono" id="nf-name" placeholder="my_app" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="32"><div class="hint">Lowercase letters, digits and underscores; starts with a letter.</div></div>
      <div class="field"><label for="nf-user">Username <span class="req">*</span></label><input class="input mono" id="nf-user" placeholder="my_app" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="32"><div class="hint">A dedicated login role is created for this database.</div></div>
      <div class="field span-2"><label for="nf-pass">Password <span class="req">*</span></label>
        <div class="input-group"><input class="input mono" id="nf-pass" value="${esc(randomPassword(24))}" autocomplete="off" spellcheck="false" autocapitalize="off"><button type="button" class="btn btn-icon" id="nf-gen" title="Generate another password" aria-label="Generate password">${icon("restart")}</button><button type="button" class="btn btn-icon" id="nf-copy" title="Copy password" aria-label="Copy password">${icon("copy")}</button></div>
        <div class="hint">Shown once after creation. VPSDeck does not store database passwords. At least 8 characters.</div>
      </div>
      <div class="field span-2" id="nf-remote-field"><label class="check"><input type="checkbox" id="nf-remote"><span class="check-text"><span>Allow remote connections (MySQL host <code>%</code>)</span><span class="check-sub">Only enable this if the database port is protected by a firewall or private network. PostgreSQL remote access is controlled by <code>pg_hba.conf</code> and <code>listen_addresses</code>.</span></span></label></div>
    </div>
  </form>`;
  const m = openModal({
    title: "New database",
    sub: "VPSDeck creates the database, a dedicated user and the privileges that connect them.",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="db-create">${icon("database")}Create database</button>`,
  });
  const q = (s) => m.bodyEl.querySelector(s);
  const err = q("#db-error");
  let userTouched = false;
  q("#nf-user").addEventListener("input", () => { userTouched = true; });
  q("#nf-name").addEventListener("input", () => {
    const clean = q("#nf-name").value.toLowerCase().replace(/[^a-z0-9_]/g, "_").replace(/^[^a-z]+/, "");
    if (!userTouched) q("#nf-user").value = clean;
  });
  q("#nf-gen").addEventListener("click", () => { q("#nf-pass").value = randomPassword(24); });
  q("#nf-copy").addEventListener("click", async () => {
    try { await navigator.clipboard.writeText(q("#nf-pass").value); toast("Password copied.", "success", 1500); } catch (e) { toast("Select the password and copy it manually.", "warn"); }
  });
  const syncRemote = () => { q("#nf-remote-field").classList.toggle("hidden", q("#nf-engine").value !== "mysql"); };
  syncRemote();
  q("#nf-engine").addEventListener("change", syncRemote);
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const create = m.footerEl.querySelector("#db-create");
  create.addEventListener("click", async () => {
    hideFormError(err);
    const payload = {
      engine: q("#nf-engine").value,
      name: q("#nf-name").value.trim().toLowerCase(),
      username: q("#nf-user").value.trim().toLowerCase(),
      password: q("#nf-pass").value,
      remote: q("#nf-remote").checked,
    };
    if (!payload.name) return showFormError(err, "Enter a database name.");
    if (!payload.username) return showFormError(err, "Enter a username.");
    setBusy(create, true, "Creating database…");
    try {
      const res = await api("/databases", { method: "POST", body: payload });
      m.close();
      active = res.engine;
      state.dbEngine = active;
      const hostRow = res.engine === "mysql" ? [{ label: "Host", value: res.remote ? "% (remote allowed)" : "localhost" }] : [];
      showCredentials({
        title: "Database created",
        sub: "Save these credentials now. The password is not stored by VPSDeck.",
        rows: [
          { label: "Engine", value: res.engine === "mysql" ? "MariaDB / MySQL" : "PostgreSQL" },
          { label: "Database", value: res.database },
          { label: "Username", value: res.username },
          { label: "Password", value: res.password },
          ...hostRow,
        ],
        note: "Connect from your application using the credentials above. You can reset the password or run SQL from the Databases page at any time.",
      });
      await reload();
    } catch (e) {
      setBusy(create, false);
      showFormError(err, e.message);
    }
  });
}

async function dropDatabase(name, owner) {
  const e = engineFor(active);
  const ok = await confirmDialog({
    title: "Drop database?",
    message: `Permanently delete the database <strong class="mono">${esc(name)}</strong> and everything inside it? This cannot be undone. Create a backup first if you might need the data.`,
    confirmText: "Drop database",
    danger: true,
    typed: name,
  });
  if (!ok) return;
  try {
    const res = await api(`/databases/${active}/${encodeURIComponent(name)}`, { method: "DELETE" });
    toast(res.message || "Database dropped.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
  void owner;
}

async function backupDatabase(name, btn) {
  const e = engineFor(active);
  setBusy(btn, true, "Dumping…");
  try {
    const res = await api(`/databases/${active}/${encodeURIComponent(name)}/backup`, { method: "POST" });
    toast(`${res.message || "Database dump created."} (${fmtBytes(res.backup?.size || 0)})`);
    await reload();
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
  void e;
}

function openResetPasswordModal(user, host) {
  const e = engineFor(active);
  const body = `<form id="pw-form" novalidate>
    <div class="form-error" id="pw-error" role="alert"></div>
    <div class="notice" style="margin-bottom:14px">${icon("key")}<div>Resetting the password for <strong class="mono">${esc(user)}</strong>${e.engine === "mysql" ? `@<span class="mono">${esc(host || "localhost")}</span>` : ""}. Existing connections keep working until they reconnect.</div></div>
    <div class="field"><label for="pw-new">New password</label><input class="input mono" id="pw-new" placeholder="Leave empty to generate a strong password" autocomplete="off" spellcheck="false"><div class="hint">At least 8 characters. The password is shown once and not stored by VPSDeck.</div></div>
  </form>`;
  const m = openModal({
    title: "Reset user password",
    size: "",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="pw-save">${icon("key")}Reset password</button>`,
  });
  const err = m.bodyEl.querySelector("#pw-error");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#pw-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    setBusy(save, true, "Updating password…");
    try {
      const res = await api(`/databases/${active}/users/${encodeURIComponent(user)}/password`, { method: "POST", body: { host, password: m.bodyEl.querySelector("#pw-new").value } });
      m.close();
      showCredentials({
        title: "Password updated",
        sub: "Copy the new password now. VPSDeck does not store it.",
        rows: [
          { label: "Engine", value: e.label },
          { label: "Username", value: user },
          ...(e.engine === "mysql" ? [{ label: "Host", value: host || "localhost" }] : []),
          { label: "Password", value: res.password },
        ],
        note: "Update the password in your application configuration before restarting it.",
      });
      await reload();
    } catch (err2) {
      setBusy(save, false);
      showFormError(err, err2.message);
    }
  });
}

async function dropUser(user, host) {
  const e = engineFor(active);
  const ok = await confirmDialog({
    title: "Remove database user?",
    message: `Drop the login role <strong class="mono">${esc(user)}</strong>${e.engine === "mysql" ? `@<span class="mono">${esc(host || "localhost")}</span>` : ""}? ${e.engine === "postgres" ? "Roles that own databases or objects cannot be dropped until ownership is transferred." : "Connections using this user will stop working."}`,
    confirmText: "Remove user",
    danger: true,
    typed: user,
  });
  if (!ok) return;
  try {
    const qs = host ? `?host=${encodeURIComponent(host)}` : "";
    const res = await api(`/databases/${active}/users/${encodeURIComponent(user)}${qs}`, { method: "DELETE" });
    toast(res.message || "Database user removed.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

function openSQLConsole(initialDb) {
  const e = engineFor(active);
  const dbs = e.databases || [];
  if (dbs.length === 0) { toast("Create a database before opening the SQL console.", "warn"); return; }
  const selectedDb = dbs.some((d) => d.name === initialDb) ? initialDb : dbs[0].name;
  let executed = false;
  const body = `<div class="sql-toolbar">
      <label for="sql-db" class="form-note">Database</label>
      <select class="input" id="sql-db">${dbs.map((d) => `<option value="${esc(d.name)}" ${d.name === selectedDb ? "selected" : ""}>${esc(d.name)}</option>`).join("")}</select>
      <span class="badge badge-mono">${esc(active === "mysql" ? "MariaDB / MySQL" : "PostgreSQL")}</span>
      <span class="spacer"></span>
      <span class="form-note">Ctrl + Enter runs the statement</span>
    </div>
    <textarea class="sql-editor" id="sql-input" spellcheck="false" autocapitalize="off" placeholder="SELECT * FROM …">SELECT NOW();</textarea>
    <div id="sql-result"></div>`;
  const m = openModal({
    title: "SQL console",
    sub: `Run statements as the database administrator on <code>${esc(e.label)}</code>. Results are limited to 1,000 rows and 20 seconds.`,
    drawer: true,
    size: "wide",
    body,
    footer: `<span class="foot-note">${active === "postgres" ? "PostgreSQL executes one statement per run." : "Multiple statements separated by semicolons are allowed."}</span><button type="button" class="btn" data-close>Close</button><button type="button" class="btn btn-primary" id="sql-run">${icon("play")}Run query</button>`,
    onClose: () => { if (executed) reload().catch(() => {}); },
  });
  const input = m.bodyEl.querySelector("#sql-input");
  const result = m.bodyEl.querySelector("#sql-result");
  const runBtn = m.footerEl.querySelector("#sql-run");
  const dbSel = m.bodyEl.querySelector("#sql-db");
  m.footerEl.querySelector("[data-close]").addEventListener("click", m.close);

  const run = async () => {
    const sql = input.value.trim();
    if (!sql) { result.innerHTML = `<div class="sql-error">Enter a SQL statement first.</div>`; return; }
    setBusy(runBtn, true, "Running…");
    result.innerHTML = "";
    try {
      const res = await api("/databases/query", { method: "POST", body: { engine: active, database: dbSel.value, sql } });
      executed = true;
      const cols = res.columns || [], rows = res.rows || [];
      let html = `<div class="sql-result-head"><b>${esc(res.message || "Done")}</b><span>· ${res.duration_ms} ms</span>${res.truncated ? `<span class="badge badge-amber">Showing first 1,000 rows</span>` : ""}</div>`;
      if (cols.length) {
        html += `<div class="sql-result-wrap"><table class="data compact"><thead><tr>${cols.map((c) => `<th>${esc(c)}</th>`).join("")}</tr></thead><tbody>${rows.length ? rows.map((r) => `<tr>${cols.map((_, i) => `<td class="mono">${r[i] === undefined || r[i] === "" ? `<span class="faint">—</span>` : esc(r[i])}</td>`).join("")}</tr>`).join("") : `<tr><td colspan="${cols.length}" class="muted">No rows returned.</td></tr>`}</tbody></table></div>`;
      }
      result.innerHTML = `<div class="sql-result">${html}</div>`;
    } catch (err) {
      result.innerHTML = `<div class="sql-error">${esc(err.message)}</div>`;
    } finally {
      setBusy(runBtn, false);
    }
  };
  runBtn.addEventListener("click", run);
  input.addEventListener("keydown", (ev) => {
    if ((ev.ctrlKey || ev.metaKey) && ev.key === "Enter") { ev.preventDefault(); run(); }
    if (ev.key === "Tab") {
      ev.preventDefault();
      const start = input.selectionStart, end = input.selectionEnd;
      input.value = input.value.slice(0, start) + "  " + input.value.slice(end);
      input.selectionStart = input.selectionEnd = start + 2;
    }
  });
  dbSel.addEventListener("change", () => {
    result.innerHTML = "";
  });
}

export async function render(view, query) {
  viewEl = view;
  openedNew = false;
  engines = (await api("/databases")).engines || [];
  const stored = state.dbEngine;
  const pick = engines.find((e) => e.engine === stored && e.available) || engines.find((e) => e.available) || engines.find((e) => e.engine === stored) || engines[0];
  active = pick?.engine || "mysql";
  state.dbEngine = active;

  view.innerHTML = `
    <div class="page-head">
      <div><h1>Databases</h1><p class="page-sub">Provision databases and users, run SQL in your browser and take dumps on MariaDB/MySQL and PostgreSQL.</p></div>
      <div class="page-actions">
        <button type="button" class="btn" data-refresh-db>${icon("refresh")}Refresh</button>
        <button type="button" class="btn btn-primary" data-new-db>${icon("plus")}New database</button>
      </div>
    </div>
    <div id="db-body"></div>`;
  paintBody();

  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-engine]")) {
      active = btn.dataset.engine;
      state.dbEngine = active;
      paintBody();
      return;
    }
    if (btn.matches("[data-refresh-db]")) {
      setBusy(btn, true, "Refreshing…");
      try { await reload(); } catch (err) { toast(err.message, "error"); } finally { setBusy(btn, false); }
      return;
    }
    if (btn.matches("[data-new-db]")) { openNewDatabaseModal(); return; }
    if (btn.matches("[data-sql-db]")) { openSQLConsole(btn.dataset.sqlDb); return; }
    if (btn.matches("[data-backup-db]")) { backupDatabase(btn.dataset.backupDb, btn); return; }
    if (btn.matches("[data-drop-db]")) { dropDatabase(btn.dataset.dropDb, btn.dataset.owner); return; }
    if (btn.matches("[data-reset-user]")) { openResetPasswordModal(btn.dataset.resetUser, btn.dataset.host); return; }
    if (btn.matches("[data-drop-user]")) { dropUser(btn.dataset.dropUser, btn.dataset.host); return; }
  });

  if (query.new && !openedNew) {
    openedNew = true;
    replacePath("databases");
    openNewDatabaseModal();
  }
}
