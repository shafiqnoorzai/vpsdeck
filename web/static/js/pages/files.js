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
let limits = { max_upload_mb: 64, max_edit_kb: 1024, max_chunked_mb: 2048, max_url_mb: 256, chunk_kb: 4096 };
let dragDepth = 0;
let seq = 0;
let uploadItems = [];
let uploadSeq = 0;
let uploadActive = 0;
let dockMinimized = false;
let refreshTimer = null;
let pasteHandler = null;
const MAX_UPLOAD_CONCURRENCY = 2;
const CHUNK_THRESHOLD = 8 * 1024 * 1024;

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
      <button type="button" class="btn btn-sm btn-primary" data-fm-upload>${icon("upload")}Upload files</button>
      <button type="button" class="btn btn-sm" data-fm-upload-folder>${icon("folderPlus")}Upload folder</button>
      <button type="button" class="btn btn-sm" data-fm-upload-url>${icon("link")}From URL</button>
      <button type="button" class="btn btn-sm" data-fm-new-file>${icon("filePlus")}New file</button>
      <button type="button" class="btn btn-sm" data-fm-new-folder>${icon("folderPlus")}New folder</button>
    </div>
    <span class="form-note fm-upload-note" id="fm-uploading">Drop files or folders here · paste with Ctrl/Cmd+V · uploads from URL supported.</span>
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
  if (isFile && /\.(zip|tar\.gz|tgz)$/i.test(e.name)) actions.push(`<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fm-extract="${esc(e.path)}" title="Extract archive" aria-label="Extract ${esc(e.name)}">${icon("archive")}</button>`);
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
  if (note) note.textContent = "Drop files or folders here · paste with Ctrl/Cmd+V · uploads from URL supported.";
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

function parseUploadJSON(text) {
  try { return JSON.parse(text || "null"); } catch (_) { return null; }
}

function xhrSend({ method, url, body, headers = {}, onProgress, setAbort }) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, url, true);
    xhr.withCredentials = true;
    xhr.timeout = 15 * 60 * 1000;
    for (const [k, v] of Object.entries(headers)) xhr.setRequestHeader(k, v);
    if (xhr.upload && onProgress) {
      xhr.upload.onprogress = (ev) => { if (ev.lengthComputable) { try { onProgress(ev.loaded, ev.total); } catch (_) {} } };
    }
    xhr.onload = () => resolve({ status: xhr.status, text: xhr.responseText || "" });
    xhr.onerror = () => reject(new Error("Network error during upload."));
    xhr.ontimeout = () => reject(new Error("Upload timed out."));
    xhr.onabort = () => { const err = new Error("Upload cancelled."); err.name = "AbortError"; reject(err); };
    if (setAbort) setAbort(() => xhr.abort());
    xhr.send(body);
  });
}

function abortError(message = "Skipped.") {
  const err = new Error(message);
  err.name = "AbortError";
  return err;
}

function promptOverwrite(conflicts, item) {
  const names = conflicts.map((n) => `<code class="mono">${esc(n)}</code>`).join(", ");
  const dest = `${item.rootLabel}${item.dir ? " / " + item.dir : ""}`;
  return confirmDialog({
    title: "Overwrite existing files?",
    message: `${conflicts.length === 1 ? "This file already exists" : "These files already exist"} in <code>${esc(dest)}</code>: ${names}. Replace ${conflicts.length === 1 ? "it" : "them"} with the uploaded version?`,
    confirmText: conflicts.length === 1 ? "Overwrite file" : "Overwrite files",
    danger: true,
  });
}

async function uploadMultipart(item) {
  const fd = new FormData();
  fd.append("root", item.rootId);
  fd.append("path", item.dir);
  fd.append("files", item.file, item.name);
  if (item.mkdirs) fd.append("mkdirs", "1");
  if (item.overwrite) fd.append("overwrite", "1");
  const res = await xhrSend({
    method: "POST", url: "/api/files/upload", body: fd,
    headers: { "X-CSRF-Token": state.csrf, Accept: "application/json" },
    onProgress: (loaded, total) => {
      if (item.status === "uploading" && total > 0) {
        item.loaded = Math.min(item.size, Math.round((loaded / total) * item.size));
        updateProgressUI(item);
      }
    },
    setAbort: (fn) => { item.abortXHR = fn; },
  });
  item.abortXHR = null;
  const data = parseUploadJSON(res.text);
  if (res.status === 401) { if (hooks.unauthorized) hooks.unauthorized(); throw new Error("Session expired. Sign in again."); }
  if (res.status === 409 && data && Array.isArray(data.conflicts)) {
    const ok = await promptOverwrite(data.conflicts, item);
    if (!ok) throw abortError("Skipped — file already exists.");
    item.overwrite = true;
    item.loaded = 0;
    updateProgressUI(item);
    return uploadMultipart(item);
  }
  if (res.status < 200 || res.status >= 300) throw new Error((data && data.error) || `Upload failed (HTTP ${res.status}).`);
  if (data && Array.isArray(data.failed) && data.failed.length) {
    throw new Error(data.failed.map((f) => `${f.name}: ${f.error}`).join("; "));
  }
  item.loaded = item.size;
}

async function uploadChunked(item) {
  if (!item.uploadId) {
    const res = await fetch("/api/files/upload/init", {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": state.csrf, Accept: "application/json" },
      body: JSON.stringify({ root: item.rootId, path: item.dir, name: item.name, size: item.size, overwrite: item.overwrite, mkdirs: item.mkdirs }),
    });
    if (res.status === 401) { if (hooks.unauthorized) hooks.unauthorized(); throw new Error("Session expired. Sign in again."); }
    const data = await res.json().catch(() => null);
    if (res.status === 409 && data && Array.isArray(data.conflicts)) {
      const ok = await promptOverwrite(data.conflicts, item);
      if (!ok) throw abortError("Skipped — file already exists.");
      item.overwrite = true;
      return uploadChunked(item);
    }
    if (!res.ok) throw new Error((data && data.error) || `Upload could not start (HTTP ${res.status}).`);
    item.uploadId = data.upload_id;
    item.chunkSize = data.chunk_size || (limits.chunk_kb || 4096) * 1024;
    item.offset = data.received || 0;
    item.loaded = item.offset;
  }
  updateProgressUI(item);
  while (item.offset < item.size) {
    if (item.canceled) throw abortError("Upload cancelled.");
    const end = Math.min(item.size, item.offset + item.chunkSize);
    const chunk = item.file.slice(item.offset, end);
    const res = await xhrSend({
      method: "PUT", url: `/api/files/upload/chunk?id=${encodeURIComponent(item.uploadId)}&offset=${item.offset}`, body: chunk,
      headers: { "X-CSRF-Token": state.csrf, "Content-Type": "application/octet-stream", Accept: "application/json" },
      onProgress: (loaded, total) => {
        if (item.status === "uploading") {
          const spent = total > 0 ? Math.round((loaded / total) * chunk.size) : loaded;
          item.loaded = Math.min(item.size, item.offset + spent);
          updateProgressUI(item);
        }
      },
      setAbort: (fn) => { item.abortXHR = fn; },
    });
    item.abortXHR = null;
    const data = parseUploadJSON(res.text);
    if (res.status === 401) { if (hooks.unauthorized) hooks.unauthorized(); throw new Error("Session expired. Sign in again."); }
    if (res.status === 409 && data && typeof data.received === "number") {
      item.offset = data.received;
      item.loaded = data.received;
      updateProgressUI(item);
      continue;
    }
    if (res.status < 200 || res.status >= 300) throw new Error((data && data.error) || `Chunk upload failed (HTTP ${res.status}).`);
    item.offset = data && typeof data.received === "number" ? data.received : end;
    item.loaded = item.offset;
    updateProgressUI(item);
  }
  let fin = await fetch("/api/files/upload/complete", {
    method: "POST", credentials: "same-origin",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": state.csrf, Accept: "application/json" },
    body: JSON.stringify({ id: item.uploadId, overwrite: item.overwrite }),
  });
  if (fin.status === 401) { if (hooks.unauthorized) hooks.unauthorized(); throw new Error("Session expired. Sign in again."); }
  let fdata = await fin.json().catch(() => null);
  if (fin.status === 409 && fdata && Array.isArray(fdata.conflicts)) {
    const ok = await promptOverwrite(fdata.conflicts, item);
    if (!ok) throw abortError("Skipped — file already exists.");
    item.overwrite = true;
    fin = await fetch("/api/files/upload/complete", {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": state.csrf, Accept: "application/json" },
      body: JSON.stringify({ id: item.uploadId, overwrite: true }),
    });
    fdata = await fin.json().catch(() => null);
  }
  if (!fin.ok) throw new Error((fdata && fdata.error) || `Could not finish upload (HTTP ${fin.status}).`);
  item.uploadId = null;
  item.loaded = item.size;
}

function uploadMetaText(item) {
  if (item.status === "queued") return "Waiting…";
  if (item.status === "done") return `${fmtBytes(item.size)} · completed`;
  if (item.status === "canceled") return item.error || "Cancelled";
  if (item.status === "error") return item.error || "Upload failed";
  const elapsed = Math.max(0.2, (Date.now() - item.startedAt) / 1000);
  const speed = item.loaded / elapsed;
  return `${fmtBytes(item.loaded)} of ${fmtBytes(item.size)} · ${fmtBytes(speed)}/s`;
}

function uploadItemHTML(item) {
  const pct = item.size > 0 ? Math.min(100, Math.round((item.loaded / item.size) * 100)) : (item.status === "done" ? 100 : 0);
  const dest = `${item.rootLabel}${item.dir ? " / " + item.dir : ""}`;
  const iconName = item.status === "done" ? "check" : item.status === "error" ? "alert" : item.status === "canceled" ? "x" : "file";
  let actions = "";
  if (item.status === "uploading" || item.status === "queued") {
    actions = `<button type="button" class="up-act" data-up-action="cancel" data-up-id="${item.id}" title="Cancel upload" aria-label="Cancel upload">${icon("x")}</button>`;
  } else if (item.status === "error") {
    actions = `<button type="button" class="up-act" data-up-action="retry" data-up-id="${item.id}" title="Retry upload" aria-label="Retry upload">${icon("refresh")}</button><button type="button" class="up-act" data-up-action="dismiss" data-up-id="${item.id}" title="Dismiss" aria-label="Dismiss">${icon("x")}</button>`;
  } else {
    actions = `<button type="button" class="up-act" data-up-action="dismiss" data-up-id="${item.id}" title="Dismiss" aria-label="Dismiss">${icon("x")}</button>`;
  }
  return `<div class="up-item ${esc(item.status)}" data-up-item="${item.id}">
    <span class="up-icon">${icon(iconName)}</span>
    <div class="up-main">
      <div class="up-head"><span class="up-name" title="${esc(item.name)}">${esc(item.name)}</span><span class="up-percent">${item.status === "done" ? icon("check") : pct + "%"}</span></div>
      <div class="up-dest" title="${esc(dest)}">${esc(dest)}</div>
      <div class="up-bar ${esc(item.status)}"><span data-up-bar="${item.id}" style="width:${pct}%"></span></div>
      <div class="up-meta" data-up-meta="${item.id}">${esc(uploadMetaText(item))}</div>
    </div>
    <div class="up-actions">${actions}</div>
  </div>`;
}

function updateProgressUI(item) {
  if (!viewEl) return;
  const el = viewEl.querySelector(`[data-up-item="${item.id}"]`);
  if (!el) return;
  const pct = item.size > 0 ? Math.min(100, Math.round((item.loaded / item.size) * 100)) : 0;
  const bar = el.querySelector(`[data-up-bar="${item.id}"]`);
  if (bar) bar.style.width = pct + "%";
  const percent = el.querySelector(".up-percent");
  if (percent && item.status !== "done") percent.textContent = pct + "%";
  const meta = el.querySelector(`[data-up-meta="${item.id}"]`);
  if (meta) meta.textContent = uploadMetaText(item);
}

function renderDock() {
  if (!viewEl) return;
  const dock = viewEl.querySelector("#fm-upload-dock");
  if (!dock) return;
  const layout = viewEl.querySelector(".fm-layout");
  if (uploadItems.length === 0) {
    dock.hidden = true;
    dock.innerHTML = "";
    if (layout) layout.classList.remove("with-upload-dock");
    return;
  }
  dock.hidden = false;
  dock.classList.toggle("minimized", dockMinimized);
  if (layout) layout.classList.toggle("with-upload-dock", !dockMinimized);
  const active = uploadItems.filter((i) => i.status === "queued" || i.status === "uploading").length;
  const done = uploadItems.filter((i) => i.status === "done").length;
  const failed = uploadItems.filter((i) => i.status === "error").length;
  const finished = uploadItems.length - active;
  const badges = [];
  if (active) badges.push(`<em class="up-badge">${active} active</em>`);
  if (done) badges.push(`<em class="up-badge done">${done} done</em>`);
  if (failed) badges.push(`<em class="up-badge fail">${failed} failed</em>`);
  const head = `<div class="upload-dock-head">
      <button type="button" class="upload-dock-toggle" data-up-action="toggle" aria-expanded="${!dockMinimized}" title="${dockMinimized ? "Show" : "Hide"} uploads">${icon(dockMinimized ? "chevronRight" : "chevronDown")}<span>Uploads</span>${badges.join("")}</button>
      ${finished > 0 ? `<button type="button" class="btn btn-sm btn-ghost" data-up-action="clear">Clear finished</button>` : ""}
    </div>`;
  const body = dockMinimized ? "" : `<div class="upload-dock-body">${uploadItems.slice().reverse().map(uploadItemHTML).join("")}</div>`;
  dock.innerHTML = head + body;
}

function scheduleRefresh(item) {
  if (!viewEl || !root || item.rootId !== root.id) return;
  const inCurrentBranch = (item.dir || "") === path || (path ? (item.dir || "").startsWith(path + "/") : true);
  if (!inCurrentBranch) return;
  clearTimeout(refreshTimer);
  refreshTimer = setTimeout(() => {
    if (viewEl && viewEl.isConnected) loadDir(path).catch(() => {});
  }, 350);
}

async function processUpload(item) {
  if (item.size > CHUNK_THRESHOLD) await uploadChunked(item);
  else await uploadMultipart(item);
}

function pumpUploads() {
  while (uploadActive < MAX_UPLOAD_CONCURRENCY) {
    const next = uploadItems.find((i) => i.status === "queued");
    if (!next) break;
    uploadActive++;
    next.status = "uploading";
    next.error = "";
    next.canceled = false;
    next.startedAt = Date.now();
    renderDock();
    processUpload(next).then(() => {
      if (next.status !== "canceled") { next.status = "done"; next.loaded = next.size; }
      scheduleRefresh(next);
    }).catch((err) => {
      if ((err && err.name === "AbortError") || next.status === "canceled") {
        next.status = "canceled";
        if (err && err.message) next.error = err.message === "Upload cancelled." ? "Cancelled" : err.message;
        abortServerUpload(next);
      } else {
        next.status = "error";
        next.error = (err && err.message) || "Upload failed.";
        toast(`${next.name}: ${next.error}`, "error");
      }
    }).finally(() => {
      uploadActive = Math.max(0, uploadActive - 1);
      if (viewEl) renderDock();
      pumpUploads();
    });
  }
  if (viewEl) renderDock();
}

function enqueueEntries(entries) {
  if (!root || !entries || entries.length === 0) return;
  for (const entry of entries) {
    if (!entry || !entry.file) continue;
    const file = entry.file;
    if (file.size > (limits.max_chunked_mb || 2048) * 1024 * 1024) {
      toast(`${file.name} is larger than the ${limits.max_chunked_mb || 2048} MB upload limit.`, "error");
      continue;
    }
    uploadItems.push({
      id: ++uploadSeq, file, name: file.name, size: file.size,
      rootId: entry.rootId || root.id, rootLabel: entry.rootLabel || root.label,
      dir: entry.dir !== undefined ? entry.dir : path, mkdirs: Boolean(entry.mkdirs),
      overwrite: false, loaded: 0, status: "queued", error: "", uploadId: null, chunkSize: 0,
      offset: 0, abortXHR: null, canceled: false, startedAt: 0,
    });
  }
  dockMinimized = false;
  renderDock();
  pumpUploads();
}

function relativeDirOf(relPath) {
  const parts = String(relPath || "").split("/").filter((p) => p && p !== "." && p !== "..");
  parts.pop();
  return parts.join("/");
}

function bindPaste() {
  if (pasteHandler) document.removeEventListener("paste", pasteHandler);
  pasteHandler = (ev) => {
    if (!viewEl || !viewEl.isConnected || document.querySelector(".modal")) return;
    const items = Array.from((ev.clipboardData && ev.clipboardData.items) || []);
    const entries = [];
    let idx = 0;
    for (const it of items) {
      if (it.kind !== "file") continue;
      const f = it.getAsFile && it.getAsFile();
      if (!f) continue;
      idx++;
      let name = f.name || "";
      if (!name || /^image\.(png|jpe?g|gif|webp)$/i.test(name)) {
        const ext = (f.type && f.type.split("/")[1]) || "png";
        name = `pasted-${Date.now()}-${idx}.${ext.split("+")[0]}`;
      }
      const named = new File([f], name, { type: f.type, lastModified: Date.now() });
      entries.push({ file: named, dir: path, mkdirs: false });
    }
    if (entries.length) {
      ev.preventDefault();
      enqueueEntries(entries);
      toast(`${entries.length} pasted file${entries.length === 1 ? "" : "s"} added to uploads.`, "info");
    }
  };
  document.addEventListener("paste", pasteHandler);
}

function openUploadURLModal() {
  const dest = `${root.label}${path ? " / " + path : ""}`;
  const body = `<form id="fm-url-form" novalidate>
      <div class="form-error" id="fm-url-error" role="alert"></div>
      <div class="field"><label for="fm-url">File URL</label><input class="input mono" id="fm-url" placeholder="https://example.com/file.zip" autocomplete="off" spellcheck="false" autocapitalize="off"><div class="hint">The server downloads the file into <code>${esc(dest)}</code>. Private, loopback and link-local addresses are blocked. Maximum ${esc(String(limits.max_url_mb || 256))} MB.</div></div>
      <div class="field"><label for="fm-url-name">File name <span class="muted">(optional)</span></label><input class="input mono" id="fm-url-name" placeholder="Detected from the URL or Content-Disposition header" autocomplete="off" spellcheck="false" maxlength="255"></div>
    </form>`;
  const m = openModal({
    title: "Upload from URL",
    sub: "Download a file from the internet directly into this folder",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="fm-url-save">${icon("download")}Download file</button>`,
  });
  const urlInput = m.bodyEl.querySelector("#fm-url");
  const nameInput = m.bodyEl.querySelector("#fm-url-name");
  const err = m.bodyEl.querySelector("#fm-url-error");
  const save = m.footerEl.querySelector("#fm-url-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  setTimeout(() => urlInput.focus(), 60);

  const request = async (overwrite) => {
    const res = await fetch("/api/files/upload-url", {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": state.csrf, Accept: "application/json" },
      body: JSON.stringify({ root: root.id, path, url: urlInput.value.trim(), filename: nameInput.value.trim(), overwrite }),
    });
    const data = await res.json().catch(() => null);
    return { res, data };
  };
  const submit = async () => {
    hideFormError(err);
    const raw = urlInput.value.trim();
    if (!raw) { showFormError(err, "Enter the URL of the file to download."); urlInput.focus(); return; }
    if (!/^https?:\/\//i.test(raw)) { showFormError(err, "Only http:// and https:// URLs are supported."); urlInput.focus(); return; }
    setBusy(save, true, "Downloading…");
    try {
      let { res, data } = await request(false);
      if (res.status === 401) { if (hooks.unauthorized) hooks.unauthorized(); return; }
      if (res.status === 409 && data && Array.isArray(data.conflicts)) {
        const names = data.conflicts.map((n) => `<code class="mono">${esc(n)}</code>`).join(", ");
        const ok = await confirmDialog({
          title: "Overwrite existing file?",
          message: `${names} already exists in this folder. Replace it with the downloaded version?`,
          confirmText: "Overwrite file",
          danger: true,
        });
        if (!ok) { setBusy(save, false); return; }
        ({ res, data } = await request(true));
      }
      if (!res.ok) throw new Error((data && data.error) || `Download failed (HTTP ${res.status}).`);
      m.close();
      toast(data.message || "File downloaded.", "success");
      await loadDir(path);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message || "Download failed.");
    }
  };
  save.addEventListener("click", submit);
  urlInput.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); nameInput.focus(); } });
  nameInput.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } });
}

async function extractArchive(entry) {
  const base = entry.name.replace(/\.(tar\.gz|tgz|zip)$/i, "") || entry.name;
  const ok = await confirmDialog({
    title: "Extract archive?",
    message: `Extract <strong>${esc(entry.name)}</strong> into a new folder <code>${esc(base)}</code> in this directory? Existing files are not overwritten.`,
    confirmText: "Extract archive",
  });
  if (!ok) return;
  try {
    const res = await api("/files/extract", { method: "POST", body: { root: root.id, path: entry.path } });
    toast(res.message || "Archive extracted.");
    await loadDir(path);
  } catch (err) {
    toast(err.message || "Extraction failed.", "error");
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

async function collectDroppedEntries(dt) {
  const rootEntries = [];
  for (const it of Array.from(dt.items || [])) {
    if (it.kind !== "file") continue;
    const entry = it.webkitGetAsEntry ? it.webkitGetAsEntry() : null;
    if (entry) rootEntries.push(entry);
  }
  const out = [];
  async function walk(entry, relDir) {
    if (!entry) return;
    if (entry.isFile) {
      const file = await new Promise((resolve, reject) => entry.file(resolve, reject));
      out.push({ file, dir: joinPath(path, relDir), mkdirs: Boolean(relDir) });
    } else if (entry.isDirectory) {
      const dirRel = joinPath(relDir, entry.name);
      const reader = entry.createReader();
      for (;;) {
        const batch = await new Promise((resolve, reject) => reader.readEntries(resolve, reject));
        if (!batch.length) break;
        for (const child of batch) await walk(child, dirRel);
      }
    }
  }
  for (const rootEntry of rootEntries) await walk(rootEntry, "");
  return out;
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
    const dt = e.dataTransfer;
    if (!dt) return;
    const fallbackFiles = dt.files ? Array.from(dt.files) : [];
    if (dt.items && dt.items.length && dt.items[0].webkitGetAsEntry) {
      collectDroppedEntries(dt).then((entries) => {
        if (entries.length) enqueueEntries(entries);
        else if (fallbackFiles.length) enqueueEntries(fallbackFiles.map((file) => ({ file })));
      }).catch(() => {
        if (fallbackFiles.length) enqueueEntries(fallbackFiles.map((file) => ({ file })));
      });
    } else if (fallbackFiles.length) {
      enqueueEntries(fallbackFiles.map((file) => ({ file })));
    }
  });
}

function abortServerUpload(item) {
  if (!item.uploadId) return;
  const id = item.uploadId;
  item.uploadId = null;
  fetch(`/api/files/upload?id=${encodeURIComponent(id)}`, {
    method: "DELETE", credentials: "same-origin", headers: { "X-CSRF-Token": state.csrf },
  }).catch(() => {});
}

function handleUploadAction(action, id) {
  if (action === "toggle") { dockMinimized = !dockMinimized; renderDock(); return; }
  if (action === "clear") {
    uploadItems = uploadItems.filter((i) => i.status === "queued" || i.status === "uploading");
    renderDock();
    return;
  }
  const item = uploadItems.find((i) => i.id === id);
  if (!item) return;
  if (action === "dismiss") {
    uploadItems = uploadItems.filter((i) => i.id !== id);
    renderDock();
    return;
  }
  if (action === "retry") {
    item.status = "queued";
    item.error = "";
    item.canceled = false;
    if (item.uploadId) item.loaded = item.offset;
    else { item.offset = 0; item.loaded = 0; }
    dockMinimized = false;
    renderDock();
    pumpUploads();
    return;
  }
  if (action === "cancel") {
    item.canceled = true;
    if (item.abortXHR) { try { item.abortXHR(); } catch (_) {} }
    abortServerUpload(item);
    if (item.status === "queued") {
      item.status = "canceled";
      item.error = "Cancelled";
      renderDock();
      pumpUploads();
    }
  }
}

export async function render(view, query) {
  viewEl = view;
  seq++;
  entries = [];
  search = "";
  showHidden = false;
  dragDepth = 0;
  const meta = await api("/files/roots");
  roots = meta.items || [];
  limits = {
    max_upload_mb: meta.max_upload_mb || 64, max_edit_kb: meta.max_edit_kb || 1024,
    max_chunked_mb: meta.max_chunked_mb || 2048, max_url_mb: meta.max_url_mb || 256, chunk_kb: meta.chunk_kb || 4096,
  };

  let next = null;
  const siteOnly = query.root === "site";
  if (siteOnly) {
    // Direct "Site files" shortcut: reopen the last site root this session,
    // otherwise pick the first website root (alphabetical by domain).
    const preferred = state.fmRoot && state.fmRoot.startsWith("site-") ? roots.find((r) => r.id === state.fmRoot) : null;
    next = preferred || roots.find((r) => r.kind === "site") || null;
    if (!next) {
      view.innerHTML = `<div class="page-head"><div><h1>File manager</h1><p class="page-sub">Browse and edit files inside a website's document root.</p></div></div><div class="panel"><div class="empty"><div class="empty-icon">${icon("folder")}</div><h3>No website folders yet</h3><p>Add a static or PHP website first; its document root will appear here.</p><a class="btn btn-primary" href="#/websites">${icon("plus")}New website</a></div></div>`;
      return;
    }
  } else if (query.root) {
    next = roots.find((r) => r.id === query.root) || null;
  }
  if (!siteOnly) {
    if (!next && state.fmRoot) next = roots.find((r) => r.id === state.fmRoot) || null;
    if (!next) next = roots.find((r) => r.kind === "webroot") || roots[0] || null;
  }
  root = next;
  if (!root) {
    view.innerHTML = `<div class="page-head"><div><h1>File manager</h1><p class="page-sub">No file locations are available yet.</p></div></div><div class="panel"><div class="empty"><div class="empty-icon">${icon("folder")}</div><h3>No website folders yet</h3><p>Add a static or PHP website first; its document root will appear here.</p><a class="btn btn-primary" href="#/websites">${icon("plus")}New website</a></div></div>`;
    return;
  }
  if (siteOnly) {
    path = "";
  } else if (query.root) {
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
        <div class="panel-foot">${icon("info")}<span>Changes are written to disk immediately. Uploads up to ${esc(String(limits.max_upload_mb))} MB per request; larger files use resumable chunked uploads up to ${esc(String(limits.max_chunked_mb))} MB. URL downloads up to ${esc(String(limits.max_url_mb))} MB; the editor loads text files up to ${esc(String(limits.max_edit_kb))} KB. Symbolic links are never followed.</span><span class="spacer"></span><span id="fm-item-count"></span></div>
      </section>
    </div>
    <input type="file" id="fm-file-input" multiple class="sr-only" tabindex="-1" aria-hidden="true">
    <input type="file" id="fm-folder-input" webkitdirectory multiple class="sr-only" tabindex="-1" aria-hidden="true">
    <div id="fm-upload-dock" class="upload-dock" hidden></div>`;
  bindDragAndDrop();
  bindPaste();
  await loadDir(path);
  renderDock();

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
    if (t.matches("[data-fm-upload-folder]")) { const inp = view.querySelector("#fm-folder-input"); if (inp) { inp.value = ""; inp.click(); } return; }
    if (t.matches("[data-fm-upload-url]")) { openUploadURLModal(); return; }
    if (t.matches("[data-fm-new-file]")) { openNewFile(); return; }
    if (t.matches("[data-fm-new-folder]")) { openNewFolder(); return; }
    if (t.matches("[data-up-action]")) { handleUploadAction(t.dataset.upAction || "", Number(t.dataset.upId || 0)); return; }
    if (t.matches("[data-fm-open]")) { await openEntry(t.dataset.fmOpen || "", t.dataset.fmType || ""); return; }
    if (t.matches("[data-fm-edit]")) { const ent = findEntry(t.dataset.fmEdit); if (ent) await openEditorFor(ent); return; }
    if (t.matches("[data-fm-extract]")) { const ent = findEntry(t.dataset.fmExtract); if (ent) await extractArchive(ent); return; }
    if (t.matches("[data-fm-download]")) { const ent = findEntry(t.dataset.fmDownload); if (ent) await downloadEntry(ent, t); return; }
    if (t.matches("[data-fm-rename]")) { const ent = findEntry(t.dataset.fmRename); if (ent) openRename(ent); return; }
    if (t.matches("[data-fm-delete]")) { const ent = findEntry(t.dataset.fmDelete); if (ent) await deleteEntry(ent); return; }
  });

  view.addEventListener("change", (e) => {
    if (e.target && e.target.id === "fm-file-input") {
      const files = Array.from(e.target.files || []);
      e.target.value = "";
      if (files.length) enqueueEntries(files.map((file) => ({ file })));
    } else if (e.target && e.target.id === "fm-folder-input") {
      const files = Array.from(e.target.files || []);
      e.target.value = "";
      if (files.length) {
        const entries = files.map((file) => {
          const rel = relativeDirOf(file.webkitRelativePath || file.name);
          return { file, dir: rel ? joinPath(path, rel) : path, mkdirs: true };
        });
        enqueueEntries(entries);
      }
    }
  });
}
