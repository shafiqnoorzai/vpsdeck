import { api, state, hooks } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, downloadFile, fmtBytes, fmtDateTime,
} from "../ui.js";

let viewEl = null;
let roots = [];
let root = null;
let path = "";
let entries = [];
let exists = true;
let search = "";
let showHidden = false;
let limits = { max_upload_mb: 64, max_edit_kb: 1024 };
let uploadBusy = false;
let dragDepth = 0;
let seq = 0;

const TEXT_EXT = new Set([".html", ".htm", ".css", ".scss", ".js", ".mjs", ".json", ".ts", ".tsx", ".jsx", ".php", ".py", ".rb", ".go", ".rs", ".sh", ".md", ".txt", ".yml", ".yaml", ".xml", ".svg", ".sql", ".csv", ".env", ".ini", ".conf", ".twig", ".vue"]);
const IMAGE_EXT = new Set([".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".ico", ".bmp"]);
const ARCHIVE_EXT = new Set([".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".rar", ".7z", ".woff", ".woff2", ".ttf", ".otf"]);

function extOf(name) {
  const lower = String(name || "").toLowerCase();
  const i = lower.lastIndexOf(".");
  if (i <= 0 && !lower.startsWith(".env")) return "";
  return i >= 0 ? lower.slice(i) : "";
}

function entryVisual(entry) {
  if (entry.type === "dir") return { icon: "folder", tile: "tile-folder" };
  if (entry.type === "symlink") return { icon: "link", tile: "tile-proxy" };
  const ext = extOf(entry.name);
  if (TEXT_EXT.has(ext) || entry.name.toLowerCase().startsWith(".env")) return { icon: "code", tile: "tile-static" };
  if (IMAGE_EXT.has(ext)) return { icon: "file", tile: "tile-site" };
  if (ARCHIVE_EXT.has(ext)) return { icon: "archive", tile: "tile-db" };
  return { icon: "file", tile: "" };
}

function joinPath(dir, name) {
  if (!name) return dir || "";
  return dir ? `${dir}/${name}` : name;
}

function parentPath(p) {
  const parts = String(p || "").split("/").filter(Boolean);
  parts.pop();
  return parts.join("/");
}

function syncURL() {
  if (!root) return;
  const qs = new URLSearchParams();
  qs.set("root", root.id);
  if (path) qs.set("path", path);
  history.replaceState(null, "", "#/files?" + qs.toString());
}

function rootsHTML() {
  const items = roots.map((r) => `<button type="button" class="fm-root ${root && r.id === root.id ? "active" : ""}" data-fm-root="${esc(r.id)}" title="${esc(r.path)}">
    <span class="fm-root-icon">${icon(r.kind === "webroot" ? "globe" : "folder")}</span>
    <span class="fm-root-info"><b>${esc(r.label)}</b><span>${r.kind === "site" && r.domain && r.domain !== r.label ? esc(r.domain) + " · " : ""}${esc(r.path)}</span></span>
  </button>`).join("");
  return `<section class="panel fm-roots-panel">
    <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Locations</div><div class="panel-sub">Only these folders are accessible</div></div></div>
    <div class="fm-root-list">${items || `<div class="empty compact"><p>No locations available.</p></div>`}</div>
  </section>`;
}

function crumbsHTML() {
  if (!root) return "";
  const parts = path ? path.split("/") : [];
  let acc = "";
  const atRoot = parts.length === 0;
  let html = `<button type="button" class="fm-crumb ${atRoot ? "current" : ""}" data-fm-go="" ${atRoot ? "disabled" : ""}>${esc(root.label)}</button>`;
  parts.forEach((part, i) => {
    acc = joinPath(acc, part);
    const isLast = i === parts.length - 1;
    html += `<span class="fm-sep">${icon("chevronRight")}</span><button type="button" class="fm-crumb ${isLast ? "current" : ""}" data-fm-go="${esc(acc)}" ${isLast ? "disabled" : ""}>${esc(part)}</button>`;
  });
  return html;
}

function toolbarHTML() {
  const canUp = Boolean(path);
  return `<div class="fm-toolbar">
    <button type="button" class="btn btn-sm btn-icon" data-fm-up title="Up one folder" aria-label="Up one folder" ${canUp ? "" : "disabled"}>${icon("arrowUp")}</button>
    <div class="fm-crumbs" aria-label="Current folder">${crumbsHTML()}</div>
    <div class="fm-search search-box">${icon("search")}<input class="input" id="fm-search" value="${esc(search)}" placeholder="Filter this folder…" aria-label="Filter files in this folder" autocomplete="off" spellcheck="false"></div>
    <label class="check fm-hidden-check" title="Show files starting with a dot"><input type="checkbox" id="fm-show-hidden" ${showHidden ? "checked" : ""}><span>Hidden</span></label>
  </div>
  <div class="fm-actions">
    <div class="row wrap" style="gap:7px">
      <button type="button" class="btn btn-sm btn-primary" data-fm-upload ${uploadBusy ? "disabled" : ""}>${icon("upload")}Upload files</button>
      <button type="button" class="btn btn-sm" data-fm-new-file>${icon("filePlus")}New file</button>
      <button type="button" class="btn btn-sm" data-fm-new-folder>${icon("folderPlus")}New folder</button>
    </div>
    <span class="form-note fm-upload-note" id="fm-uploading">Drop files anywhere in this panel to upload them here.</span>
  </div>`;
}

function visibleEntries() {
  const q = search.trim().toLowerCase();
  return entries.filter((e) => {
    if (!showHidden && e.name.startsWith(".")) return false;
    if (q && !e.name.toLowerCase().includes(q)) return false;
    return true;
  });
}

function rowHTML(e) {
  const vis = entryVisual(e);
  const isDir = e.type === "dir";
  const isFile = e.type === "file";
  const isLink = e.type === "symlink";
  let nameAttr = `data-fm-open="${esc(e.path)}" data-fm-type="${esc(e.type)}"`;
  let nameTitle = isDir ? "Open folder" : isFile ? (e.editable ? "Edit file" : "Download file") : "Symbolic links are not followed";
  const sub = isDir ? "Folder" : isLink ? "Symbolic link · not followed" : (e.editable ? "Text file" : "");
  const actions = [];
  if (isDir) actions.push(`<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fm-open="${esc(e.path)}" data-fm-type="dir" title="Open folder" aria-label="Open ${esc(e.name)}">${icon("folder")}</button>`);
  if (isFile && e.editable) actions.push(`<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fm-edit="${esc(e.path)}" title="Edit file" aria-label="Edit ${esc(e.name)}">${icon("edit")}</button>`);
  if (isFile) actions.push(`<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fm-download="${esc(e.path)}" title="Download file" aria-label="Download ${esc(e.name)}">${icon("download")}</button>`);
  actions.push(`<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fm-rename="${esc(e.path)}" title="Rename" aria-label="Rename ${esc(e.name)}">${icon("type")}</button>`);
  actions.push(`<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fm-delete="${esc(e.path)}" title="Delete" aria-label="Delete ${esc(e.name)}" style="color:var(--red)">${icon("trash")}</button>`);
  return `<tr>
    <td><button type="button" class="fm-name-btn" ${nameAttr} title="${esc(nameTitle)}"><span class="tile ${vis.tile}">${icon(vis.icon)}</span><span class="cell-text"><span class="cell-title">${esc(e.name)}</span>${sub ? `<span class="cell-sub">${esc(sub)}</span>` : ""}</span></button></td>
    <td>${isFile ? `<span class="mono">${esc(fmtBytes(e.size))}</span>` : `<span class="faint">—</span>`}</td>
    <td><span class="muted nowrap">${esc(fmtDateTime(e.modified))}</span></td>
    <td><span class="mono muted">${esc(e.mode || "—")}</span></td>
    <td><div class="row-actions">${actions.join("")}</div></td>
  </tr>`;
}

function listingHTML() {
  if (!root) {
    return `<div class="empty"><div class="empty-icon">${icon("folder")}</div><h3>No folder selected</h3><p>Add a website or choose a location on the left.</p></div>`;
  }
  if (!exists) {
    return `<div class="empty"><div class="empty-icon">${icon("folder")}</div><h3>This folder doesn't exist yet</h3><p><code>${esc(root.path)}${path ? "/" + esc(path) : ""}</code> is created automatically when you upload a file or create a folder.</p><div class="row"><button type="button" class="btn btn-primary" data-fm-upload>${icon("upload")}Upload files</button><button type="button" class="btn" data-fm-new-folder>${icon("folderPlus")}New folder</button></div></div>`;
  }
  if (entries.length === 0) {
    return `<div class="empty"><div class="empty-icon">${icon("folder")}</div><h3>This folder is empty</h3><p>Upload files from your computer, drag and drop them here, or create a text file in the browser.</p><div class="row"><button type="button" class="btn btn-primary" data-fm-upload>${icon("upload")}Upload files</button><button type="button" class="btn" data-fm-new-file>${icon("filePlus")}New file</button><button type="button" class="btn" data-fm-new-folder>${icon("folderPlus")}New folder</button></div></div>`;
  }
  const list = visibleEntries();
  if (list.length === 0) {
    return `<div class="empty compact"><div class="empty-icon">${icon("search")}</div><h3>Nothing matches${search ? ` “${esc(search)}”` : ""}</h3><p>${!showHidden && entries.some((e) => e.name.startsWith(".")) ? "Hidden files are filtered out. Turn on Hidden to include dotfiles." : "Try a different filter."}</p></div>`;
  }
  return `<div class="table-wrap"><table class="data fm-table">
    <thead><tr><th>Name</th><th>Size</th><th>Modified</th><th>Mode</th><th class="right">Actions</th></tr></thead>
    <tbody>${list.map(rowHTML).join("")}</tbody>
  </table></div>`;
}

function renderRoots() {
  const el = viewEl?.querySelector("#fm-roots");
  if (el) el.innerHTML = rootsHTML();
}

function renderToolbar() {
  const el = viewEl?.querySelector("#fm-toolbar");
  if (!el) return;
  el.innerHTML = toolbarHTML();
  const s = el.querySelector("#fm-search");
  if (s) s.addEventListener("input", () => { search = s.value; renderListing(); });
  const h = el.querySelector("#fm-show-hidden");
  if (h) h.addEventListener("change", () => { showHidden = h.checked; renderListing(); });
}

function renderListing() {
  const el = viewEl?.querySelector("#fm-listing");
  if (el) el.innerHTML = listingHTML();
  const count = viewEl?.querySelector("#fm-item-count");
  if (count) {
    const shown = visibleEntries().length;
    let text = `${entries.length} item${entries.length === 1 ? "" : "s"}`;
    if (shown !== entries.length) text = `${shown} of ${entries.length} shown`;
    count.textContent = root ? `${text}${path ? " in " + path : ""}` : "";
  }
  const note = viewEl?.querySelector("#fm-uploading");
  if (note && !uploadBusy) note.textContent = "Drop files anywhere in this panel to upload them here.";
  const upBtn = viewEl?.querySelector("[data-fm-up]");
  if (upBtn) upBtn.disabled = !path;
  const crumbs = viewEl?.querySelector(".fm-crumbs");
  if (crumbs) crumbs.innerHTML = crumbsHTML();
}

function paint() {
  renderRoots();
  renderToolbar();
  renderListing();
}

async function loadDir(newPath = path) {
  if (!root) return;
  const mySeq = ++seq;
  if ((newPath || "") !== path) search = "";
  path = newPath || "";
  try {
    const res = await api(`/files?root=${encodeURIComponent(root.id)}&path=${encodeURIComponent(path)}`);
    if (mySeq !== seq) return;
    entries = res.entries || [];
    exists = res.exists !== false;
    path = res.path || "";
    if (exists && root) root.exists = true;
    state.fmRoot = root.id;
    state.fmPath = path;
    syncURL();
  } catch (err) {
    if (mySeq !== seq) return;
    if (err.status === 404 && path) {
      const up = parentPath(path);
      toast("That folder no longer exists. Moved up one level.", "warn");
      return loadDir(up);
    }
    entries = [];
    exists = true;
    toast(err.message, "error");
  }
  if (mySeq === seq) paint();
}

async function reloadRoots() {
  const meta = await api("/files/roots");
  roots = meta.items || [];
  limits = { max_upload_mb: meta.max_upload_mb || 64, max_edit_kb: meta.max_edit_kb || 1024 };
  const keep = root ? roots.find((r) => r.id === root.id) : null;
  if (keep) {
    root = keep;
  } else {
    root = roots.find((r) => r.id === "base") || roots[0] || null;
    path = "";
  }
  if (root) {
    state.fmRoot = root.id;
    state.fmPath = path;
  }
}

function findEntry(p) {
  return entries.find((e) => e.path === p);
}

function setUploadBusy(busy, text = "Uploading…") {
  uploadBusy = busy;
  const btn = viewEl?.querySelector(".fm-actions [data-fm-upload]");
  if (btn) setBusy(btn, busy, text);
  const note = viewEl?.querySelector("#fm-uploading");
  if (note) note.textContent = busy ? text : "Drop files anywhere in this panel to upload them here.";
}

async function uploadFiles(fileList, overwrite = false) {
  const files = Array.from(fileList || []);
  if (!root || files.length === 0) return;
  const total = files.reduce((n, f) => n + f.size, 0);
  const limitBytes = (limits.max_upload_mb || 64) * 1024 * 1024;
  if (total > limitBytes) {
    toast(`Upload is too large (${fmtBytes(total)}). The limit is ${limits.max_upload_mb} MB per upload.`, "error");
    return;
  }
  const fd = new FormData();
  fd.append("root", root.id);
  fd.append("path", path);
  if (overwrite) fd.append("overwrite", "1");
  for (const f of files) fd.append("files", f, f.name);
  setUploadBusy(true, `Uploading ${files.length} file${files.length === 1 ? "" : "s"}…`);
  try {
    let res;
    try {
      res = await fetch("/api/files/upload", { method: "POST", body: fd, credentials: "same-origin", headers: { "X-CSRF-Token": state.csrf, Accept: "application/json" } });
    } catch (err) {
      throw new Error("Upload failed. Check the server connection and try again.");
    }
    const data = await res.json().catch(() => null);
    if (res.status === 401) {
      setUploadBusy(false);
      if (hooks.unauthorized) hooks.unauthorized();
      return;
    }
    if (res.status === 409 && data && Array.isArray(data.conflicts)) {
      setUploadBusy(false);
      const names = data.conflicts.map((n) => `<code class="mono">${esc(n)}</code>`).join(", ");
      const ok = await confirmDialog({
        title: "Overwrite existing files?",
        message: `${data.conflicts.length === 1 ? "This file already exists" : "These files already exist"} in this folder: ${names}. Replace ${data.conflicts.length === 1 ? "it" : "them"} with the selected upload?`,
        confirmText: "Overwrite files",
        danger: true,
      });
      if (ok) await uploadFiles(files, true);
      return;
    }
    if (!res.ok) throw new Error((data && data.error) || `Upload failed (${res.status}).`);
    toast(data.message || "Upload complete.", data.failed && data.failed.length ? "warn" : "success");
    if (data.failed && data.failed.length) {
      toast("Could not write: " + data.failed.map((f) => `${f.name} (${f.error})`).join("; "), "error");
    }
    setUploadBusy(false);
    await loadDir(path);
  } catch (err) {
    setUploadBusy(false);
    toast(err.message || "Upload failed.", "error");
  }
}

function editorBody(content, opts) {
  const meta = opts.newFile
    ? `<div class="field"><label for="fm-new-name">File name</label><input class="input mono" id="fm-new-name" placeholder="index.html" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="255"><div class="hint">Created inside <code>${esc(root.label)}${opts.dirPath ? " / " + esc(opts.dirPath) : ""}</code>. Use a text extension such as <code>.html</code>, <code>.css</code>, <code>.js</code>, <code>.php</code> or <code>.txt</code>.</div></div>`
    : `<div class="fm-editor-meta"><span class="mono">${esc(root.label)}${opts.dirPath ? " / " + esc(opts.dirPath) : ""} / <strong>${esc(opts.name)}</strong></span><span>${esc(fmtBytes(opts.size || 0))} · mode ${esc(opts.mode || "0644")}</span></div>`;
  return `<div class="form-error" id="fm-editor-error" role="alert"></div>
    <div class="fm-editor-wrap">
      ${meta}
      <textarea class="fm-editor" id="fm-editor" spellcheck="false" autocomplete="off" autocapitalize="off" wrap="off">${esc(content)}</textarea>
      <div class="fm-editor-foot"><span class="form-note">Ctrl/Cmd + S saves · Tab inserts two spaces</span><span class="form-note" id="fm-editor-count"></span></div>
    </div>`;
}

function openEditor(content, opts) {
  const editing = !opts.newFile;
  const title = editing ? "Edit file" : "New file";
  const sub = editing ? "Saving writes the file immediately. The previous content is replaced." : "Create a text file in the current folder.";
  const m = openModal({
    title, sub, size: "xl", body: editorBody(content, opts),
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="fm-editor-save">${icon("save")}${editing ? "Save file" : "Create file"}</button>`,
  });
  const ta = m.bodyEl.querySelector("#fm-editor");
  const err = m.bodyEl.querySelector("#fm-editor-error");
  const count = m.bodyEl.querySelector("#fm-editor-count");
  const nameInput = m.bodyEl.querySelector("#fm-new-name");
  const saveBtn = m.footerEl.querySelector("#fm-editor-save");
  const updateCount = () => {
    const bytes = new TextEncoder().encode(ta.value).length;
    const lines = ta.value.length === 0 ? 0 : ta.value.split("\n").length;
    count.textContent = `${lines} line${lines === 1 ? "" : "s"} · ${fmtBytes(bytes)}`;
  };
  updateCount();
  ta.addEventListener("input", updateCount);
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);

  let saving = false;
  async function save() {
    if (saving) return;
    hideFormError(err);
    let targetPath = opts.path;
    if (!editing) {
      const name = nameInput.value.trim();
      if (!name) { showFormError(err, "Enter a file name, for example index.html."); nameInput.focus(); return; }
      targetPath = joinPath(opts.dirPath, name);
    }
    const bytes = new TextEncoder().encode(ta.value).length;
    if (bytes > 2 * 1024 * 1024) { showFormError(err, "Editor saves are limited to 2 MB. Use upload for larger files."); return; }
    saving = true;
    setBusy(saveBtn, true, "Saving…");
    try {
      const res = await api("/files/write", { method: "PUT", body: { root: root.id, path: targetPath, content: ta.value } });
      m.close();
      toast(res.message || "File saved.");
      await loadDir(path);
    } catch (e) {
      saving = false;
      setBusy(saveBtn, false);
      showFormError(err, e.message);
    }
  }
  saveBtn.addEventListener("click", save);
  ta.addEventListener("keydown", (ev) => {
    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "s") { ev.preventDefault(); save(); return; }
    if (ev.key === "Tab") {
      ev.preventDefault();
      const start = ta.selectionStart, end = ta.selectionEnd;
      ta.value = ta.value.slice(0, start) + "  " + ta.value.slice(end);
      ta.selectionStart = ta.selectionEnd = start + 2;
      updateCount();
    }
  });
  if (nameInput) nameInput.addEventListener("keydown", (ev) => { if (ev.key === "Enter") { ev.preventDefault(); ta.focus(); } });
  setTimeout(() => { (editing ? ta : nameInput)?.focus({ preventScroll: true }); }, 60);
}

async function openEditorFor(entry) {
  try {
    const data = await api(`/files/read?root=${encodeURIComponent(root.id)}&path=${encodeURIComponent(entry.path)}`);
    const dir = parentPath(data.path);
    openEditor(data.content, { newFile: false, path: data.path, dirPath: dir, name: entry.name, size: data.entry?.size || entry.size, mode: data.entry?.mode || entry.mode });
  } catch (err) {
    toast(err.message, "error");
  }
}

function openNewFile() {
  openEditor("", { newFile: true, dirPath: path });
}

function openNewFolder() {
  const body = `<form id="fm-folder-form" novalidate>
    <div class="form-error" id="fm-folder-error" role="alert"></div>
    <div class="field"><label for="fm-folder-name">Folder name</label><input class="input mono" id="fm-folder-name" placeholder="assets" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="255"><div class="hint">Created inside <code>${esc(root.label)}${path ? " / " + esc(path) : ""}</code>. It inherits the parent folder's permissions and owner.</div></div>
  </form>`;
  const m = openModal({
    title: "New folder",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="fm-folder-save">${icon("folderPlus")}Create folder</button>`,
  });
  const input = m.bodyEl.querySelector("#fm-folder-name");
  const err = m.bodyEl.querySelector("#fm-folder-error");
  const save = m.footerEl.querySelector("#fm-folder-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const submit = async () => {
    hideFormError(err);
    const name = input.value.trim();
    if (!name) { showFormError(err, "Enter a folder name."); input.focus(); return; }
    setBusy(save, true, "Creating…");
    try {
      const res = await api("/files/mkdir", { method: "POST", body: { root: root.id, path: joinPath(path, name) } });
      m.close();
      toast(res.message || "Folder created.");
      await loadDir(path);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  };
  save.addEventListener("click", submit);
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } });
}

function openRename(entry) {
  const body = `<form id="fm-rename-form" novalidate>
    <div class="form-error" id="fm-rename-error" role="alert"></div>
    <div class="field"><label for="fm-rename-name">New name</label><input class="input mono" id="fm-rename-name" value="${esc(entry.name)}" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="255"><div class="hint">Rename <code>${esc(entry.path)}</code> inside its current folder. Moving between folders is done by creating the file in the destination and deleting the old one.</div></div>
  </form>`;
  const m = openModal({
    title: entry.type === "dir" ? "Rename folder" : "Rename file",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="fm-rename-save">Rename</button>`,
  });
  const input = m.bodyEl.querySelector("#fm-rename-name");
  const err = m.bodyEl.querySelector("#fm-rename-error");
  const save = m.footerEl.querySelector("#fm-rename-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  setTimeout(() => { input.focus(); input.select(); }, 60);
  const submit = async () => {
    hideFormError(err);
    const name = input.value.trim();
    if (!name) { showFormError(err, "Enter a new name."); input.focus(); return; }
    if (name === entry.name) { m.close(); return; }
    setBusy(save, true, "Renaming…");
    try {
      const res = await api("/files/rename", { method: "POST", body: { root: root.id, path: entry.path, name } });
      m.close();
      toast(res.message || "Renamed.");
      await loadDir(path);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  };
  save.addEventListener("click", submit);
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } });
}

async function downloadEntry(entry, btn) {
  if (btn) setBusy(btn, true, "");
  try {
    await downloadFile(`/api/files/download?root=${encodeURIComponent(root.id)}&path=${encodeURIComponent(entry.path)}`, entry.name);
  } catch (err) {
    toast(err.message, "error");
  } finally {
    if (btn) setBusy(btn, false);
  }
}

async function deleteEntry(entry) {
  const isDir = entry.type === "dir";
  const isLink = entry.type === "symlink";
  const message = isDir
    ? `Delete the folder <strong>${esc(entry.name)}</strong> and <strong>everything inside it</strong>? This cannot be undone.`
    : isLink
      ? `Remove the symbolic link <strong>${esc(entry.name)}</strong>? The file or folder it points to is not touched.`
      : `Permanently delete <strong>${esc(entry.name)}</strong> (${esc(fmtBytes(entry.size))}) from this folder? This cannot be undone.`;
  const ok = await confirmDialog({
    title: isDir ? "Delete folder?" : isLink ? "Remove symbolic link?" : "Delete file?",
    message,
    confirmText: isDir ? "Delete folder" : "Delete",
    danger: true,
    typed: isDir ? entry.name : null,
  });
  if (!ok) return;
  try {
    const res = await api(`/files?root=${encodeURIComponent(root.id)}&path=${encodeURIComponent(entry.path)}&recursive=${isDir ? "1" : "0"}`, { method: "DELETE" });
    toast(res.message || "Deleted.");
    await loadDir(path);
  } catch (err) {
    toast(err.message, "error");
  }
}

async function openEntry(entryPath, type) {
  if (type === "symlink") { toast("Symbolic links are not followed. Rename or delete the link instead.", "info"); return; }
  if (type === "dir") { await loadDir(entryPath); return; }
  const e = findEntry(entryPath);
  if (!e) return;
  if (e.type === "file" && e.editable) await openEditorFor(e);
  else if (e.type === "file") await downloadEntry(e, null);
}

function bindDragAndDrop() {
  const panel = viewEl.querySelector("#fm-main-panel");
  if (!panel) return;
  panel.addEventListener("dragenter", (e) => {
    if (!e.dataTransfer || !Array.from(e.dataTransfer.types || []).includes("Files")) return;
    e.preventDefault();
    dragDepth++;
    panel.classList.add("dragging");
  });
  panel.addEventListener("dragover", (e) => {
    if (!e.dataTransfer || !Array.from(e.dataTransfer.types || []).includes("Files")) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
  });
  panel.addEventListener("dragleave", (e) => {
    e.preventDefault();
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) panel.classList.remove("dragging");
  });
  panel.addEventListener("drop", (e) => {
    e.preventDefault();
    dragDepth = 0;
    panel.classList.remove("dragging");
    if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length) uploadFiles(e.dataTransfer.files);
  });
}

export async function render(view, query) {
  viewEl = view;
  seq++;
  entries = [];
  search = "";
  showHidden = false;
  uploadBusy = false;
  dragDepth = 0;
  const meta = await api("/files/roots");
  roots = meta.items || [];
  limits = { max_upload_mb: meta.max_upload_mb || 64, max_edit_kb: meta.max_edit_kb || 1024 };

  let next = null;
  if (query.root) next = roots.find((r) => r.id === query.root) || null;
  if (!next && state.fmRoot) next = roots.find((r) => r.id === state.fmRoot) || null;
  if (!next) next = roots.find((r) => r.kind === "webroot") || roots[0] || null;
  root = next;
  if (!root) {
    view.innerHTML = `<div class="page-head"><div><h1>File manager</h1><p class="page-sub">No file locations are available yet.</p></div></div><div class="panel"><div class="empty"><div class="empty-icon">${icon("folder")}</div><h3>No website folders yet</h3><p>Add a static or PHP website first; its document root will appear here.</p><a class="btn btn-primary" href="#/websites">${icon("plus")}New website</a></div></div>`;
    return;
  }
  if (query.root) {
    path = query.path || "";
  } else if (query.path) {
    path = query.path;
  } else if (state.fmRoot === root.id) {
    path = state.fmPath || "";
  } else {
    path = "";
  }

  view.innerHTML = `
    <div class="page-head">
      <div><h1>File manager</h1><p class="page-sub">Browse website roots, upload files, and edit text in the browser. Access is limited to the folders on the left.</p></div>
      <div class="page-actions"><button type="button" class="btn" data-fm-refresh>${icon("refresh")}Refresh</button></div>
    </div>
    <div class="fm-layout">
      <div id="fm-roots"></div>
      <section class="panel fm-main-panel" id="fm-main-panel">
        <div id="fm-toolbar"></div>
        <div id="fm-listing"><div class="page-skeleton" style="padding:24px"><div class="skeleton" style="height:44px"></div><div class="skeleton" style="height:220px"></div></div></div>
        <div class="panel-foot">${icon("info")}<span>Changes are written to disk immediately. Uploads up to ${esc(String(limits.max_upload_mb))} MB per request; the editor loads text files up to ${esc(String(limits.max_edit_kb))} KB. Symbolic links are never followed.</span><span class="spacer"></span><span id="fm-item-count"></span></div>
      </section>
    </div>
    <input type="file" id="fm-file-input" multiple class="sr-only" tabindex="-1" aria-hidden="true">`;
  bindDragAndDrop();
  await loadDir(path);

  view.addEventListener("click", async (e) => {
    const t = e.target.closest("button");
    if (!t) return;
    if (t.matches("[data-fm-root]")) {
      const r = roots.find((x) => x.id === t.dataset.fmRoot);
      if (!r || (root && r.id === root.id)) return;
      root = r;
      search = "";
      await loadDir("");
      return;
    }
    if (t.matches("[data-fm-go]")) { await loadDir(t.dataset.fmGo || ""); return; }
    if (t.matches("[data-fm-up]")) { if (path) await loadDir(parentPath(path)); return; }
    if (t.matches("[data-fm-refresh]")) {
      setBusy(t, true, "Refreshing…");
      try { await reloadRoots(); await loadDir(path); } catch (err) { toast(err.message, "error"); } finally { setBusy(t, false); }
      return;
    }
    if (t.matches("[data-fm-upload]")) { const inp = view.querySelector("#fm-file-input"); if (inp) { inp.value = ""; inp.click(); } return; }
    if (t.matches("[data-fm-new-file]")) { if (!uploadBusy) openNewFile(); return; }
    if (t.matches("[data-fm-new-folder]")) { if (!uploadBusy) openNewFolder(); return; }
    if (t.matches("[data-fm-open]")) { await openEntry(t.dataset.fmOpen || "", t.dataset.fmType || ""); return; }
    if (t.matches("[data-fm-edit]")) { const ent = findEntry(t.dataset.fmEdit); if (ent) await openEditorFor(ent); return; }
    if (t.matches("[data-fm-download]")) { const ent = findEntry(t.dataset.fmDownload); if (ent) await downloadEntry(ent, t); return; }
    if (t.matches("[data-fm-rename]")) { const ent = findEntry(t.dataset.fmRename); if (ent) openRename(ent); return; }
    if (t.matches("[data-fm-delete]")) { const ent = findEntry(t.dataset.fmDelete); if (ent) await deleteEntry(ent); return; }
  });

  view.addEventListener("change", (e) => {
    if (e.target && e.target.id === "fm-file-input") {
      const files = Array.from(e.target.files || []);
      e.target.value = "";
      if (files.length) uploadFiles(files);
    }
  });
}
