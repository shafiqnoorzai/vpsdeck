import { api, replacePath } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, downloadFile, fmtBytes, fmtDateTime,
} from "../ui.js";

let data = null;
let schedule = null;
let offsite = null;
let viewEl = null;
let openedNew = false;

const KIND_META = {
  panel: { label: "Panel state", tile: "tile-panel", icon: "archive" },
  site: { label: "Website files", tile: "tile-site", icon: "globe" },
  database: { label: "Database dump", tile: "tile-db", icon: "database" },
};

function statsHTML() {
  const items = data.items || [];
  const size = items.reduce((n, b) => n + (b.size || 0), 0);
  const latest = items[0];
  return `<div class="count-item"><div class="count-icon amber">${icon("archive")}</div><div><div class="count-val">${items.length}</div><div class="count-label">Backups stored locally</div></div></div>
    <div class="count-item"><div class="count-icon teal">${icon("drive")}</div><div><div class="count-val">${esc(fmtBytes(size))}</div><div class="count-label">Total size on disk</div></div></div>
    <div class="count-item"><div class="count-icon blue">${icon("clock")}</div><div><div class="count-val" style="font-size:17px;line-height:1.35">${latest ? esc(fmtDateTime(latest.created_at)) : "None yet"}</div><div class="count-label">${latest ? esc(latest.filename) : "Create your first backup"}</div></div></div>`;
}

function tableHTML() {
  const items = data.items || [];
  if (items.length === 0) {
    return `<div class="panel"><div class="empty">
      <div class="empty-icon">${icon("archive")}</div>
      <h3>No backups yet</h3>
      <p>Create a local snapshot of panel state or a website's files. Database dumps are created from the Databases page. Backups live under the VPSDeck data directory and can be downloaded from here.</p>
      <button type="button" class="btn btn-primary" data-new-backup>${icon("plus")}Create backup</button>
    </div></div>`;
  }
  return `<div class="panel"><div class="table-wrap"><table class="data">
    <thead><tr><th>Backup</th><th>Type</th><th>Size</th><th>Created</th><th class="right">Actions</th></tr></thead>
    <tbody>${items.map((b) => {
      const meta = KIND_META[b.kind] || { label: b.kind, tile: "tile-panel", icon: "archive" };
      return `<tr>
        <td><div class="cell-main"><span class="tile ${meta.tile}">${icon(meta.icon)}</span><div class="cell-text"><span class="cell-title mono">${esc(b.filename)}</span><span class="cell-sub">${esc(b.target || meta.label)}</span></div></div></td>
        <td><div class="row wrap" style="gap:4px"><span class="badge ${b.kind === "database" ? "badge-amber" : b.kind === "site" ? "badge-violet" : "badge-teal"}">${esc(meta.label)}</span>${b.auto ? `<span class="badge badge-blue" title="Created by the automatic backup schedule">Auto</span>` : ""}${b.offsite_at ? `<span class="badge badge-green" title="Uploaded off-site ${esc(fmtDateTime(b.offsite_at))}">Off-site</span>` : (offsite?.configured ? `<span class="badge badge-amber" title="${esc(b.offsite_error || "Not uploaded off-site yet")}">Off-site pending</span>` : "")}</div></td>
        <td><span class="mono">${esc(fmtBytes(b.size))}</span></td>
        <td><span class="muted nowrap">${esc(fmtDateTime(b.created_at))}</span></td>
        <td><div class="row-actions">
          ${b.kind !== "panel" && b.status === "ready" ? `<button type="button" class="btn btn-sm" data-restore-backup="${b.id}" title="Restore this backup">${icon("refresh")}Restore</button>` : ""}
          <button type="button" class="btn btn-sm" data-download-backup="${b.id}">${icon("download")}Download</button>
          <button type="button" class="btn btn-sm btn-icon btn-ghost" data-delete-backup="${b.id}" title="Delete backup" aria-label="Delete backup ${esc(b.filename)}" style="color:var(--red)">${icon("trash")}</button>
        </div></td>
      </tr>`;
    }).join("")}</tbody>
  </table></div></div>`;
}

const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const WEEKDAYS_SHORT = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

function scheduleSummary(s) {
  const hm = `${String(s.hour).padStart(2, "0")}:${String(s.minute).padStart(2, "0")}`;
  return s.frequency === "weekly" ? `Weekly on ${WEEKDAYS[s.weekday] || "Monday"} at ${hm}` : `Daily at ${hm}`;
}

function scheduleHTML() {
  const s = schedule;
  if (!s) return "";
  const scopes = [];
  if (s.include_panel) scopes.push("Panel state");
  if (s.include_sites) scopes.push("Websites");
  if (s.include_databases) scopes.push("Databases");
  let lastBadgeHTML = "";
  if (s.last_status) {
    const cls = s.last_status === "success" ? "badge-green" : s.last_status === "partial" ? "badge-amber" : s.last_status === "running" ? "badge-blue" : "badge-red";
    lastBadgeHTML = `<span class="badge ${cls}">${esc(s.last_status)}</span>`;
  }
  const neverRun = !s.last_finished_at && !s.last_status;
  const nextText = s.enabled
    ? (s.running ? "Running now…" : (s.due ? "Due now — will start shortly" : `Next run: ${esc(fmtDateTime(s.next_run_at))}`))
    : "Enable a schedule to run backups automatically.";
  return `<section class="panel backup-sched-panel" id="backup-schedule">
    <div class="panel-head">
      <div class="panel-title-row"><div class="panel-title">Automatic backups</div><div class="panel-sub">Scheduled local backups with automatic retention</div></div>
      <span class="badge ${s.enabled ? "badge-green" : "badge-amber"}">${s.enabled ? "Enabled" : "Disabled"}</span>
    </div>
    <div class="panel-body">
      <div class="backup-sched-grid">
        <div><span class="backup-sched-label">Schedule</span><b>${s.enabled ? esc(scheduleSummary(s)) : "Not scheduled"}</b><span>${nextText}</span></div>
        <div><span class="backup-sched-label">Retention</span><b>${esc(String(s.keep_days))} day${s.keep_days === 1 ? "" : "s"}</b><span>Older automatic backups are deleted after each run. Manual backups are never pruned.</span></div>
        <div><span class="backup-sched-label">Last run</span><b>${neverRun ? "Never run" : `${esc(fmtDateTime(s.last_run_at))} ${lastBadgeHTML}`}</b><span>${neverRun ? "No scheduled run has finished yet." : (s.last_detail ? esc(s.last_detail) : "Last run finished.")}</span></div>
      </div>
      <div class="row wrap" style="margin-top:12px;gap:6px">
        <span class="form-note">Includes:</span>${scopes.map((x) => `<span class="badge badge-teal">${esc(x)}</span>`).join("") || `<span class="badge badge-amber">Nothing selected</span>`}
        <span class="form-note" style="margin-left:auto">Times use ${esc(s.timezone || "server local time")}</span>
      </div>
      <div class="row wrap" style="margin-top:14px;gap:8px">
        <button type="button" class="btn btn-sm btn-primary" data-edit-schedule>${icon("clock")}Configure schedule</button>
        <button type="button" class="btn btn-sm" data-run-schedule ${s.running ? "disabled" : ""}>${icon("play")}Run now</button>
        ${s.running ? `<span class="form-note">${icon("refresh")} A backup run is in progress…</span>` : `<span class="form-note">“Run now” executes the selected scopes immediately and applies retention.</span>`}
      </div>
    </div>
  </section>`;
}

function offsiteHTML() {
  const o = offsite;
  if (!o) return "";
  const typeLabel = o.type === "webdav" ? "WebDAV" : o.type === "s3" ? "S3-compatible" : "Not configured";
  const lastCls = o.last_status === "success" ? "badge-green" : o.last_status === "partial" ? "badge-amber" : o.last_status === "failed" ? "badge-red" : "badge-blue";
  return `<section class="panel" id="backup-offsite-panel">
    <div class="panel-head">
      <div class="panel-title-row"><div class="panel-title">Off-site backups</div><div class="panel-sub">Copy backups to WebDAV (Nextcloud, ownCloud, …) or S3-compatible storage (AWS, Backblaze B2, R2, MinIO)</div></div>
      <span class="badge ${o.configured ? "badge-green" : "badge-amber"}">${o.configured ? "Configured" : "Not configured"}</span>
    </div>
    <div class="panel-body">
      <div class="backup-sched-grid">
        <div><span class="backup-sched-label">Destination</span><b>${esc(typeLabel)}</b><span>${o.configured ? esc(o.url || "") : "Add an off-site destination so a lost server doesn't mean lost backups."}</span></div>
        <div><span class="backup-sched-label">Remote path</span><b>${o.configured ? esc(o.prefix || "vpsdeck") : "—"}</b><span>${o.configured ? (o.type === "s3" ? `Bucket ${esc(o.bucket || "")} · ${esc(o.region || "")}` : `User ${esc(o.user || "(none)")}`) + (o.encrypt ? " · AES-256-GCM encrypted" : "") : "Encryption optional (AES-256-GCM with scrypt KDF)."}</span></div>
        <div><span class="backup-sched-label">Last sync</span><b>${o.last_at ? `${esc(fmtDateTime(o.last_at))} <span class="badge ${lastCls}">${esc(o.last_status || "")}</span>` : "Never"}</b><span>${o.last_at ? esc(o.last_detail || "") : (o.pending ? `${o.pending} backup${o.pending === 1 ? "" : "s"} waiting to upload.` : "No uploads yet.")}</span></div>
      </div>
      <div class="row wrap" style="margin-top:14px;gap:8px">
        <button type="button" class="btn btn-sm btn-primary" data-edit-offsite>${icon("upload")}Configure off-site</button>
        <button type="button" class="btn btn-sm" data-test-offsite ${o.configured ? "" : "disabled"}>${icon("send")}Test connection</button>
        <button type="button" class="btn btn-sm" data-sync-offsite ${o.configured ? "" : "disabled"}>${icon("upload")}Upload pending${o.pending ? ` (${o.pending})` : ""}</button>
        ${o.pending && o.configured ? `<span class="form-note">Scheduled and “Run now” backup sets also upload new backups automatically.</span>` : ""}
      </div>
    </div>
  </section>`;
}

function openOffsiteModal() {
  const o = offsite || { type: "webdav", url: "", user: "", bucket: "", region: "", prefix: "vpsdeck", encrypt: false };
  const type = o.type || "webdav";
  const body = `<form id="offsite-form" novalidate>
    <div class="form-error" id="offsite-error" role="alert"></div>
    <div class="field"><label for="os-type">Provider</label><select class="input" id="os-type">
      <option value="webdav" ${type === "webdav" ? "selected" : ""}>WebDAV (Nextcloud, ownCloud, Apache/nginx WebDAV, Storage Box)</option>
      <option value="s3" ${type === "s3" ? "selected" : ""}>S3-compatible (AWS S3, Backblaze B2, Cloudflare R2, MinIO)</option>
      <option value="none" ${type === "none" || type === "" ? "selected" : ""}>Disabled</option>
    </select></div>
    <div id="os-webdav-fields" class="${type === "webdav" ? "" : "hidden"}">
      <div class="field"><label for="os-url">WebDAV collection URL</label><input class="input mono" id="os-url" placeholder="https://cloud.example.com/remote.php/dav/files/alice/" value="${esc(o.type === "webdav" ? (o.url || "") : "")}" autocomplete="off" spellcheck="false"><div class="hint">Missing folders are created with MKCOL. HTTPS strongly recommended.</div></div>
      <div class="form-grid"><div class="field"><label for="os-user">Username</label><input class="input" id="os-user" value="${esc(o.type === "webdav" ? (o.user || "") : "")}" autocomplete="off"></div>
      <div class="field"><label for="os-pass">Password / app password</label><input class="input" id="os-pass" type="password" placeholder="${o.has_password ? "Saved — leave blank to keep" : ""}" autocomplete="new-password"></div></div>
    </div>
    <div id="os-s3-fields" class="${type === "s3" ? "" : "hidden"}">
      <div class="field"><label for="os-endpoint">S3 endpoint URL</label><input class="input mono" id="os-endpoint" placeholder="https://s3.eu-central-1.amazonaws.com" value="${esc(o.type === "s3" ? (o.url || "") : "")}" autocomplete="off" spellcheck="false"></div>
      <div class="form-grid">
        <div class="field"><label for="os-bucket">Bucket</label><input class="input mono" id="os-bucket" value="${esc(o.type === "s3" ? (o.bucket || "") : "")}" autocomplete="off" spellcheck="false"></div>
        <div class="field"><label for="os-region">Region</label><input class="input mono" id="os-region" value="${esc(o.type === "s3" ? (o.region || "us-east-1") : "us-east-1")}" autocomplete="off" spellcheck="false"></div>
        <div class="field"><label for="os-access">Access key ID</label><input class="input mono" id="os-access" placeholder="${o.has_access_key ? "Saved — leave blank to keep" : ""}" autocomplete="off" spellcheck="false"></div>
        <div class="field"><label for="os-secret">Secret access key</label><input class="input mono" id="os-secret" type="password" placeholder="${o.has_secret_key ? "Saved — leave blank to keep" : ""}" autocomplete="new-password"></div>
      </div>
    </div>
    <div class="field"><label for="os-prefix">Remote folder / prefix</label><input class="input mono" id="os-prefix" value="${esc(o.prefix || "vpsdeck")}" autocomplete="off" spellcheck="false"></div>
    <div class="field"><label class="check"><input type="checkbox" id="os-encrypt" ${o.encrypt ? "checked" : ""}><span>Encrypt backups before upload (AES-256-GCM, scrypt key derivation)</span></label>
      <div class="hint">Uploaded files get a <code>.enc</code> suffix; local copies stay unchanged. Keep the passphrase safe — it cannot be recovered.</div></div>
    <div class="field"><label for="os-passphrase">Encryption passphrase</label><input class="input" id="os-passphrase" type="password" placeholder="${o.has_passphrase ? "Saved — leave blank to keep" : "Choose a strong passphrase"}" autocomplete="new-password">
      ${o.has_passphrase ? `<label class="check" style="margin-top:6px"><input type="checkbox" id="os-clear-pass"><span>Clear saved passphrase (disables encryption)</span></label>` : ""}</div>
  </form>`;
  const m = openModal({
    title: "Off-site backup destination",
    sub: "Uploads run automatically after scheduled backups and from the Upload pending button",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="os-save">${icon("upload")}Save destination</button>`,
  });
  const q = (sel) => m.bodyEl.querySelector(sel);
  const err = q("#offsite-error");
  const typeSel = q("#os-type");
  const syncType = () => {
    q("#os-webdav-fields").classList.toggle("hidden", typeSel.value !== "webdav");
    q("#os-s3-fields").classList.toggle("hidden", typeSel.value !== "s3");
  };
  typeSel.addEventListener("change", syncType);
  const save = m.footerEl.querySelector("#os-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  save.addEventListener("click", async () => {
    hideFormError(err);
    const t = typeSel.value;
    const payload = {
      type: t, prefix: q("#os-prefix").value.trim(), encrypt: q("#os-encrypt").checked,
      passphrase: q("#os-passphrase").value, clear_passphrase: Boolean(q("#os-clear-pass")?.checked),
    };
    if (t === "webdav") {
      payload.url = q("#os-url").value.trim();
      payload.user = q("#os-user").value.trim();
      payload.password = q("#os-pass").value;
      if (!payload.url) { showFormError(err, "Enter the WebDAV collection URL."); return; }
    } else if (t === "s3") {
      payload.url = q("#os-endpoint").value.trim();
      payload.bucket = q("#os-bucket").value.trim();
      payload.region = q("#os-region").value.trim();
      payload.access_key = q("#os-access").value.trim();
      payload.secret_key = q("#os-secret").value.trim();
      if (!payload.url || !payload.bucket || !payload.region) { showFormError(err, "Enter the S3 endpoint, bucket and region."); return; }
    }
    if (payload.encrypt && !payload.passphrase && !(o.has_passphrase && !payload.clear_passphrase)) {
      showFormError(err, "Enter an encryption passphrase."); return;
    }
    setBusy(save, true, "Saving…");
    try {
      await api("/backups/offsite", { method: "PUT", body: payload });
      m.close();
      toast(t === "none" ? "Off-site backups disabled." : "Off-site destination saved.");
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function testOffsite(btn) {
  setBusy(btn, true, "Testing…");
  try {
    const res = await api("/backups/offsite/test", { method: "POST", body: {} });
    toast(res.message || "Test upload succeeded.");
  } catch (e) {
    toast(e.message || "Off-site test failed.", "error");
  } finally {
    setBusy(btn, false);
  }
}

async function syncOffsite(btn) {
  setBusy(btn, true, "Uploading…");
  try {
    const res = await api("/backups/offsite/run", { method: "POST", body: {} });
    toast(res.message || `Uploaded ${res.uploaded} backup(s).`, res.failed ? "warn" : "success");
    if (res.errors && res.errors.length) toast("Upload failures: " + res.errors.slice(0, 3).join("; "), "error");
    await reload();
  } catch (e) {
    setBusy(btn, false);
    toast(e.message || "Off-site upload failed.", "error");
  }
}

function paint() {
  if (!viewEl) return;
  viewEl.querySelector("#backup-stats").innerHTML = statsHTML();
  viewEl.querySelector("#backup-schedule-area").innerHTML = scheduleHTML();
  viewEl.querySelector("#backup-offsite-area").innerHTML = offsiteHTML();
  viewEl.querySelector("#backups-area").innerHTML = tableHTML();
}

async function reload() {
  const [d, s, o] = await Promise.all([api("/backups"), api("/backups/schedule"), api("/backups/offsite")]);
  data = d;
  schedule = s;
  offsite = o;
  paint();
}

function parseTimeValue(v) {
  const m = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(String(v || ""));
  if (!m) return null;
  return { hour: Number(m[1]), minute: Number(m[2]) };
}

function openScheduleModal() {
  const s = schedule || { enabled: false, frequency: "daily", weekday: 1, hour: 3, minute: 0, keep_days: 7, include_panel: true, include_sites: true, include_databases: true };
  const timeVal = `${String(s.hour).padStart(2, "0")}:${String(s.minute).padStart(2, "0")}`;
  const weekdayOpts = [1, 2, 3, 4, 5, 6, 0].map((d) => `<option value="${d}" ${s.weekday === d ? "selected" : ""}>${WEEKDAYS[d]}</option>`).join("");
  const body = `<form id="schedule-form" novalidate>
    <div class="form-error" id="schedule-error" role="alert"></div>
    <div class="notice" style="margin-bottom:14px">${icon("info")}<div>Backups are written locally under <code>${esc(data.directory || "the panel data directory")}</code> and appear in the list below. Download important backups off the server; retention only prunes <strong>automatic</strong> backups.</div></div>
    <div class="field"><label class="check" style="font-weight:600"><input type="checkbox" id="sc-enabled" ${s.enabled ? "checked" : ""}><span>Enable automatic backups</span></label></div>
    <div class="form-grid" style="margin-top:14px">
      <div class="field"><label for="sc-frequency">Frequency</label><select class="input" id="sc-frequency"><option value="daily" ${s.frequency !== "weekly" ? "selected" : ""}>Daily</option><option value="weekly" ${s.frequency === "weekly" ? "selected" : ""}>Weekly</option></select></div>
      <div class="field ${s.frequency === "weekly" ? "" : "hidden"}" id="sc-weekday-field"><label for="sc-weekday">Day of week</label><select class="input" id="sc-weekday">${weekdayOpts}</select></div>
      <div class="field"><label for="sc-time">Time</label><input class="input mono" id="sc-time" type="time" value="${esc(timeVal)}" required><div class="hint">Uses ${esc(s.timezone || "server local time")}.</div></div>
      <div class="field"><label for="sc-keep">Keep automatic backups for</label><div class="row" style="gap:8px"><input class="input mono" id="sc-keep" type="number" min="1" max="365" step="1" value="${esc(String(s.keep_days || 7))}" style="max-width:110px"><span class="form-note" style="align-self:center">days (1–365)</span></div><div class="hint">Older automatic backups are deleted after each run. Manual backups are kept.</div></div>
      <div class="field span-2"><span class="field-label">What to back up</span>
        <div class="row wrap" style="gap:16px;margin-top:6px">
          <label class="check"><input type="checkbox" id="sc-panel" ${s.include_panel ? "checked" : ""}><span>Panel state (SQLite database)</span></label>
          <label class="check"><input type="checkbox" id="sc-sites" ${s.include_sites ? "checked" : ""}><span>Website files (static &amp; PHP roots)</span></label>
          <label class="check"><input type="checkbox" id="sc-dbs" ${s.include_databases ? "checked" : ""}><span>Database dumps (MariaDB &amp; PostgreSQL)</span></label>
        </div>
        <div class="hint">Each matching item becomes its own archive or dump in the list below.</div>
      </div>
    </div>
  </form>`;
  const m = openModal({
    title: "Automatic backup schedule",
    sub: "Choose when VPSDeck runs backups and how long to keep automatic copies",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="sc-save">${icon("save")}Save schedule</button>`,
  });
  const q = (id) => m.bodyEl.querySelector(id);
  const err = q("#schedule-error");
  const save = m.footerEl.querySelector("#sc-save");
  const freq = q("#sc-frequency");
  freq.addEventListener("change", () => { q("#sc-weekday-field").classList.toggle("hidden", freq.value !== "weekly"); });
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  save.addEventListener("click", async () => {
    hideFormError(err);
    const tm = parseTimeValue(q("#sc-time").value);
    if (!tm) { showFormError(err, "Enter a valid time in HH:MM format."); q("#sc-time").focus(); return; }
    const keepDays = Number(q("#sc-keep").value);
    if (!Number.isInteger(keepDays) || keepDays < 1 || keepDays > 365) { showFormError(err, "Retention must be a whole number between 1 and 365 days."); q("#sc-keep").focus(); return; }
    const payload = {
      enabled: q("#sc-enabled").checked,
      frequency: freq.value,
      weekday: Number(q("#sc-weekday").value),
      hour: tm.hour, minute: tm.minute, keep_days: keepDays,
      include_panel: q("#sc-panel").checked,
      include_sites: q("#sc-sites").checked,
      include_databases: q("#sc-dbs").checked,
    };
    if (!payload.include_panel && !payload.include_sites && !payload.include_databases) {
      showFormError(err, "Choose at least one item to back up.");
      return;
    }
    setBusy(save, true, "Saving…");
    try {
      await api("/backups/schedule", { method: "PUT", body: payload });
      m.close();
      toast(payload.enabled ? `Automatic backups enabled — ${scheduleSummary(payload)}.` : "Automatic backups disabled.");
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function runScheduleNow(btn) {
  const s = schedule || {};
  const scopes = [];
  if (s.include_panel) scopes.push("panel state");
  if (s.include_sites) scopes.push("websites");
  if (s.include_databases) scopes.push("databases");
  const ok = await confirmDialog({
    title: "Run scheduled backup set now?",
    message: `Create backups now for: <strong>${esc(scopes.join(", ") || "panel state")}</strong>? Existing automatic backups older than ${esc(String(s.keep_days || 7))} days will be pruned. This can take a few moments.`,
    confirmText: "Run backups now",
  });
  if (!ok) return;
  setBusy(btn, true, "Running backups…");
  try {
    const res = await api("/backups/schedule/run", { method: "POST", body: {} });
    const msg = res.detail || `Created ${res.created} backup(s).`;
    toast(msg, res.failed > 0 ? "warn" : "success");
    if (res.errors && res.errors.length) toast("Some backups failed: " + res.errors.slice(0, 3).join("; "), "error");
    await reload();
  } catch (e) {
    setBusy(btn, false);
    toast(e.message || "Backup run failed.", "error");
  }
}

async function openBackupModal() {
  let sites = [];
  try {
    const res = await api("/sites");
    sites = (res.items || []).filter((s) => s.type !== "proxy");
  } catch (err) { /* the modal still offers panel state */ }
  const siteOptions = sites.map((s) => `<option value="${s.id}">${esc(s.domain)} — ${esc(s.root_path)}</option>`).join("");
  const body = `<form id="backup-form" novalidate>
    <div class="form-error" id="backup-error" role="alert"></div>
    <div class="field"><span class="field-label">What should be backed up?</span>
      <div class="segmented" id="backup-kind"><button type="button" class="active" data-kind="panel">${icon("archive")}Panel state</button><button type="button" data-kind="site" ${sites.length ? "" : "disabled"}>${icon("globe")}Website files</button></div>
    </div>
    <div id="backup-kind-panel" style="margin-top:16px">
      <div class="notice">${icon("info")}<div>A consistent snapshot of the VPSDeck SQLite database, packaged as <code>vpsdeck.db</code> with a small metadata file. Website files and mail data are not included.</div></div>
    </div>
    <div id="backup-kind-site" class="hidden" style="margin-top:16px">
      <div class="field"><label for="bk-site">Website</label><select class="input" id="bk-site">${siteOptions || `<option value="">No static or PHP websites found</option>`}</select><div class="hint">Archives the document root as a <code>.tar.gz</code>. Regular files and folders are included; symlinks and special files are skipped. Database dumps are separate, from the Databases page.</div></div>
    </div>
  </form>`;
  const m = openModal({
    title: "Create backup",
    sub: "Backups are written locally to the panel data directory with mode 0600.",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="backup-save">${icon("archive")}Create backup</button>`,
  });
  let kind = "panel";
  const err = m.bodyEl.querySelector("#backup-error");
  m.bodyEl.querySelectorAll("[data-kind]").forEach((btn) => btn.addEventListener("click", () => {
    kind = btn.dataset.kind;
    m.bodyEl.querySelectorAll("[data-kind]").forEach((b) => b.classList.toggle("active", b === btn));
    m.bodyEl.querySelector("#backup-kind-panel").classList.toggle("hidden", kind !== "panel");
    m.bodyEl.querySelector("#backup-kind-site").classList.toggle("hidden", kind !== "site");
  }));
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#backup-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    const payload = { kind };
    if (kind === "site") {
      const siteId = Number(m.bodyEl.querySelector("#bk-site").value);
      if (!siteId) return showFormError(err, "Choose a website with files to archive.");
      payload.site_id = siteId;
    }
    setBusy(save, true, kind === "site" ? "Archiving files…" : "Snapshotting database…");
    try {
      const res = await api("/backups", { method: "POST", body: payload });
      m.close();
      toast(res.message || "Backup created.");
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function restoreBackup(b, btn) {
  const meta = KIND_META[b.kind] || { label: b.kind };
  const what = b.kind === "site"
    ? `the website files for <strong>${esc(b.target)}</strong>`
    : `the <strong>${esc(b.target)}</strong> database`;
  const ok = await confirmDialog({
    title: `Restore ${meta.label.toLowerCase()} backup?`,
    message: `Restore ${what} from <code>${esc(b.filename)}</code>? Current data will be replaced. VPSDeck creates an automatic safety backup first so you can go back if needed.`,
    confirmText: "Restore backup",
    danger: true,
  });
  if (!ok) return;
  setBusy(btn, true, "Restoring…");
  try {
    const res = await api(`/backups/${b.id}/restore`, { method: "POST", body: { confirm: true } });
    toast(res.message || "Backup restored.", "success");
    await reload();
  } catch (e) {
    setBusy(btn, false);
    toast(e.message || "Restore failed.", "error");
  }
}

async function downloadBackup(b, btn) {
  setBusy(btn, true, "");
  try {
    await downloadFile(`/api/backups/${b.id}/download`, b.filename);
  } catch (err) {
    toast(err.message, "error");
  } finally {
    setBusy(btn, false);
  }
}

async function deleteBackup(b) {
  const ok = await confirmDialog({
    title: "Delete backup?",
    message: `Permanently delete the backup file <strong class="mono">${esc(b.filename)}</strong> (${esc(fmtBytes(b.size))}) from disk? This cannot be undone.`,
    confirmText: "Delete backup",
    danger: true,
  });
  if (!ok) return;
  try {
    const res = await api(`/backups/${b.id}`, { method: "DELETE" });
    toast(res.message || "Backup deleted.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

export async function render(view, query) {
  viewEl = view;
  openedNew = false;
  const [d, s, o] = await Promise.all([api("/backups"), api("/backups/schedule"), api("/backups/offsite")]);
  data = d;
  schedule = s;
  offsite = o;
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Backups</h1><p class="page-sub">Local archives of panel state, website files and database dumps. Schedule automatic backups and download copies off the server.</p></div>
      <div class="page-actions"><button type="button" class="btn btn-primary" data-new-backup>${icon("plus")}Create backup</button></div>
    </div>
    <div class="count-strip three" id="backup-stats">${statsHTML()}</div>
    <div class="section" id="backup-schedule-area">${scheduleHTML()}</div>
    <div class="section" id="backup-offsite-area">${offsiteHTML()}</div>
    <div class="section" id="backups-area">${tableHTML()}</div>
    <div class="notice dns-info">${icon("info")}<div><strong>Website and database backups can be restored from the list above.</strong> A safety backup is created first. Panel snapshots are restored manually by stopping VPSDeck and replacing <code>vpsdeck.db</code>. Backups are stored in <code>${esc(data.directory || "")}</code>.</div></div>`;
  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-new-backup]")) { openBackupModal(); return; }
    if (btn.matches("[data-edit-schedule]")) { openScheduleModal(); return; }
    if (btn.matches("[data-run-schedule]")) { await runScheduleNow(btn); return; }
    if (btn.matches("[data-edit-offsite]")) { openOffsiteModal(); return; }
    if (btn.matches("[data-test-offsite]")) { await testOffsite(btn); return; }
    if (btn.matches("[data-sync-offsite]")) { await syncOffsite(btn); return; }
    const find = (id) => (data.items || []).find((b) => String(b.id) === String(id));
    if (btn.matches("[data-download-backup]")) { const b = find(btn.dataset.downloadBackup); if (b) await downloadBackup(b, btn); return; }
    if (btn.matches("[data-restore-backup]")) { const b = find(btn.dataset.restoreBackup); if (b) await restoreBackup(b, btn); return; }
    if (btn.matches("[data-delete-backup]")) { const b = find(btn.dataset.deleteBackup); if (b) await deleteBackup(b); return; }
  });
  if (query.new && !openedNew) {
    openedNew = true;
    replacePath("backups");
    openBackupModal();
  }
}
