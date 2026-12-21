import { api, replacePath } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, downloadFile, fmtBytes, fmtDateTime,
} from "../ui.js";

let data = null;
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
        <td><span class="badge ${b.kind === "database" ? "badge-amber" : b.kind === "site" ? "badge-violet" : "badge-teal"}">${esc(meta.label)}</span></td>
        <td><span class="mono">${esc(fmtBytes(b.size))}</span></td>
        <td><span class="muted nowrap">${esc(fmtDateTime(b.created_at))}</span></td>
        <td><div class="row-actions">
          <button type="button" class="btn btn-sm" data-download-backup="${b.id}">${icon("download")}Download</button>
          <button type="button" class="btn btn-sm btn-icon btn-ghost" data-delete-backup="${b.id}" title="Delete backup" aria-label="Delete backup ${esc(b.filename)}" style="color:var(--red)">${icon("trash")}</button>
        </div></td>
      </tr>`;
    }).join("")}</tbody>
  </table></div></div>`;
}

function paint() {
  if (!viewEl) return;
  viewEl.querySelector("#backup-stats").innerHTML = statsHTML();
  viewEl.querySelector("#backups-area").innerHTML = tableHTML();
}

async function reload() {
  data = await api("/backups");
  paint();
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
  data = await api("/backups");
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Backups</h1><p class="page-sub">Local archives of panel state, website files and database dumps. Download them to keep a copy off the server.</p></div>
      <div class="page-actions"><button type="button" class="btn btn-primary" data-new-backup>${icon("plus")}Create backup</button></div>
    </div>
    <div class="count-strip three" id="backup-stats">${statsHTML()}</div>
    <div class="section" id="backups-area">${tableHTML()}</div>
    <div class="notice dns-info">${icon("info")}<div><strong>Restoring is manual.</strong> Database dumps are plain <code>.sql</code> files you can import with <code>mysql</code> or <code>psql</code>; website archives unpack into the site's document root; the panel snapshot can replace <code>vpsdeck.db</code> while the service is stopped. Backups are stored in <code>${esc(data.directory || "")}</code>.</div></div>`;
  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-new-backup]")) { openBackupModal(); return; }
    const find = (id) => (data.items || []).find((b) => String(b.id) === String(id));
    if (btn.matches("[data-download-backup]")) { const b = find(btn.dataset.downloadBackup); if (b) await downloadBackup(b, btn); return; }
    if (btn.matches("[data-delete-backup]")) { const b = find(btn.dataset.deleteBackup); if (b) await deleteBackup(b); return; }
  });
  if (query.new && !openedNew) {
    openedNew = true;
    replacePath("backups");
    openBackupModal();
  }
}
