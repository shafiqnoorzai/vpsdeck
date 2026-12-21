import { api } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, bindCopyButtons,
} from "../ui.js";

let pageData = null;
let viewEl = null;
let filter = "all";
let search = "";
let openedNew = false;

const TYPE_META = {
  static: { label: "Static", cls: "badge-teal", icon: "file" },
  php: { label: "PHP", cls: "badge-violet", icon: "code" },
  proxy: { label: "Reverse proxy", cls: "badge-blue", icon: "link" },
};

function tlsBadge(mode) {
  switch (mode) {
    case "auto": return `<span class="badge badge-teal">${icon("lock")}Auto HTTPS</span>`;
    case "internal": return `<span class="badge badge-blue">${icon("lock")}Internal TLS</span>`;
    case "custom": return `<span class="badge badge-violet">${icon("lock")}Custom cert</span>`;
    default: return `<span class="badge">HTTP only</span>`;
  }
}

function typeBadge(type) {
  const m = TYPE_META[type] || TYPE_META.static;
  return `<span class="badge ${m.cls}">${esc(m.label)}</span>`;
}

function statsHTML(items) {
  const active = items.filter((s) => s.status === "active").length;
  const tls = items.filter((s) => s.tls_mode && s.tls_mode !== "off").length;
  const caddyOk = pageData.caddy_available;
  return `<div class="count-item"><div class="count-icon teal">${icon("globe")}</div><div><div class="count-val">${active}<small> / ${items.length}</small></div><div class="count-label">Active websites</div></div></div>
    <div class="count-item"><div class="count-icon blue">${icon("lock")}</div><div><div class="count-val">${tls}</div><div class="count-label">Sites with TLS enabled</div></div></div>
    <div class="count-item"><div class="count-icon ${caddyOk ? "amber" : "coral"}">${icon("shield")}</div><div><div class="count-val" style="font-size:17px;line-height:1.35">${caddyOk ? "Caddy ready" : "Caddy missing"}</div><div class="count-label">${caddyOk ? "Configs are validated before reload" : "Install Caddy to serve sites"}</div></div></div>`;
}

function filteredItems() {
  const items = pageData?.items || [];
  const q = search.trim().toLowerCase();
  return items.filter((s) => {
    if (filter !== "all" && s.type !== filter) return false;
    if (!q) return true;
    return [s.name, s.domain, s.aliases, s.root_path, s.upstream].some((v) => String(v || "").toLowerCase().includes(q));
  });
}

function rowHTML(s) {
  const meta = TYPE_META[s.type] || TYPE_META.static;
  const aliases = String(s.aliases || "").split(",").map((x) => x.trim()).filter(Boolean);
  const target = s.type === "proxy" ? s.upstream : s.root_path;
  return `<tr>
    <td><div class="cell-main"><span class="tile tile-${esc(s.type)}">${icon(meta.icon)}</span><div class="cell-text"><span class="cell-title">${esc(s.name || s.domain)}</span><a class="cell-sub text-link" href="${s.tls_mode === "off" ? "http" : "https"}://${esc(s.domain)}" target="_blank" rel="noopener noreferrer">${esc(s.domain)} ${icon("arrowUpRight")}</a></div></div></td>
    <td>${typeBadge(s.type)}${aliases.length ? `<div class="cell-sub" title="${esc(aliases.join(", "))}">+${aliases.length} alias${aliases.length === 1 ? "" : "es"}</div>` : ""}</td>
    <td><span class="mono muted" title="${esc(target)}">${esc(target || "—")}</span></td>
    <td>${tlsBadge(s.tls_mode)}</td>
    <td><button type="button" class="status-toggle ${s.status === "active" ? "" : "off"}" data-toggle-site="${s.id}" title="${s.status === "active" ? "Click to disable" : "Click to enable"}"><span class="status-dot"></span>${s.status === "active" ? "Active" : "Disabled"}</button></td>
    <td><div class="row-actions">
      ${s.type !== "proxy" ? `<a class="btn btn-sm btn-icon btn-ghost" href="#/files?root=site-${s.id}" title="Browse site files" aria-label="Browse files for ${esc(s.domain)}">${icon("folder")}</a>` : ""}
      <button type="button" class="btn btn-sm btn-icon btn-ghost" data-config-site="${s.id}" title="View Caddy config" aria-label="View Caddy config for ${esc(s.domain)}">${icon("code")}</button>
      <button type="button" class="btn btn-sm btn-icon btn-ghost" data-edit-site="${s.id}" title="Edit website" aria-label="Edit ${esc(s.domain)}">${icon("edit")}</button>
      <button type="button" class="btn btn-sm btn-icon btn-ghost" data-delete-site="${s.id}" title="Delete website" aria-label="Delete ${esc(s.domain)}" style="color:var(--red)">${icon("trash")}</button>
    </div></td>
  </tr>`;
}

function tableAreaHTML() {
  const items = pageData?.items || [];
  if (items.length === 0) {
    return `<div class="panel"><div class="empty">
      <div class="empty-icon">${icon("globe")}</div>
      <h3>Bring your first website online</h3>
      <p>Serve a static folder, a PHP application or a reverse proxy through Caddy. VPSDeck writes the config, checks it, and reloads Caddy for you.</p>
      <button type="button" class="btn btn-primary" data-new-site>${icon("plus")}New website</button>
    </div></div>`;
  }
  const list = filteredItems();
  if (list.length === 0) {
    return `<div class="panel"><div class="empty compact"><div class="empty-icon">${icon("search")}</div><h3>No websites match</h3><p>Try a different search or type filter.</p></div></div>`;
  }
  return `<div class="panel"><div class="table-wrap"><table class="data">
    <thead><tr><th>Website</th><th>Type</th><th>Document root or upstream</th><th>TLS</th><th>Status</th><th class="right">Actions</th></tr></thead>
    <tbody>${list.map(rowHTML).join("")}</tbody>
  </table></div></div>`;
}

function renderAll() {
  if (!viewEl) return;
  const items = pageData?.items || [];
  const stats = viewEl.querySelector("#site-stats");
  const tabs = viewEl.querySelector("#site-tabs");
  const area = viewEl.querySelector("#sites-area");
  if (stats) stats.innerHTML = statsHTML(items);
  if (tabs) {
    const counts = { all: items.length, static: 0, php: 0, proxy: 0 };
    items.forEach((s) => { if (counts[s.type] !== undefined) counts[s.type]++; });
    tabs.innerHTML = [["all", "All"], ["static", "Static"], ["php", "PHP"], ["proxy", "Reverse proxy"]].map(([k, label]) => `<button type="button" class="chip-tab ${filter === k ? "active" : ""}" data-filter="${k}">${label}<em>${counts[k]}</em></button>`).join("");
  }
  if (area) area.innerHTML = tableAreaHTML();
}

async function reload() {
  pageData = await api("/sites");
  renderAll();
}

async function openSiteModal(site) {
  const editing = Boolean(site);
  let phpInfo = { supported: ["8.1", "8.2", "8.3", "8.4"], installed: [], socket_dir: "/run/php", default: "8.4" };
  try { phpInfo = await api("/php"); } catch (_) { /* fall back to defaults; the API also validates */ }
  const installed = Array.isArray(phpInfo.installed) ? phpInfo.installed : [];
  const supported = Array.isArray(phpInfo.supported) && phpInfo.supported.length ? phpInfo.supported : ["8.1", "8.2", "8.3", "8.4"];
  const fallback = phpInfo.default || installed[installed.length - 1] || "8.4";
  const s = site || { name: "", domain: "", aliases: "", type: "static", root_path: "", upstream: "", php_version: fallback, tls_mode: "auto", cert_file: "", key_file: "", status: "active" };
  let siteType = s.type || "static";
  const currentPHP = s.php_version || fallback;
  const phpOpts = supported.map((v) => `<option value="${v}" ${currentPHP === v ? "selected" : ""}>PHP ${v}${installed.includes(v) ? "" : " — not installed"}</option>`).join("");
  const socketDir = phpInfo.socket_dir || "/run/php";
  const phpHint = installed.length
    ? `Connects to <code>unix/${esc(socketDir)}/php&lt;version&gt;-fpm.sock</code>. Running PHP-FPM sockets: <strong>${esc(installed.join(", "))}</strong>.`
    : `No PHP-FPM socket found in <code>${esc(socketDir)}</code>. Install it first: <code>apt install php-fpm php-cli php-mysql php-curl php-mbstring php-xml php-zip</code>, then reopen this dialog.`;
  const body = `<form id="site-form" novalidate>
    <div class="form-error" id="site-error" role="alert"></div>
    <div class="field"><span class="field-label">What kind of site is this?</span>
      <div class="segmented" id="site-type">
        <button type="button" data-stype="static" class="${siteType === "static" ? "active" : ""}">${icon("file")}Static files</button>
        <button type="button" data-stype="php" class="${siteType === "php" ? "active" : ""}">${icon("code")}PHP app</button>
        <button type="button" data-stype="proxy" class="${siteType === "proxy" ? "active" : ""}">${icon("link")}Reverse proxy</button>
      </div>
    </div>
    <div class="form-grid" style="margin-top:14px">
      <div class="field"><label for="sf-name">Display name</label><input class="input" id="sf-name" value="${esc(s.name)}" placeholder="My website" maxlength="80"></div>
      <div class="field"><label for="sf-domain">Primary domain <span class="req">*</span></label><input class="input mono" id="sf-domain" value="${esc(s.domain)}" placeholder="example.com" required spellcheck="false" autocapitalize="off"></div>
      <div class="field span-2"><label for="sf-aliases">Domain aliases</label><input class="input mono" id="sf-aliases" value="${esc(s.aliases)}" placeholder="www.example.com, example.org" spellcheck="false" autocapitalize="off"><div class="hint">Optional, comma separated. Each alias gets its own HTTPS certificate and serves the same site.</div></div>
      <div class="field span-2" id="field-root"><label for="sf-root">Document root</label><input class="input mono" id="sf-root" value="${esc(s.root_path)}" placeholder="${esc((pageData.web_root || "/var/www/vpsdeck") + "/example.com")}" spellcheck="false"><div class="hint">Folder served by Caddy. Leave empty to use <code>${esc(pageData.web_root || "/var/www/vpsdeck")}/&lt;domain&gt;</code>. It is created with a starter page when new.</div></div>
      <div class="field span-2 hidden" id="field-php"><label for="sf-php">PHP-FPM version</label><select class="input" id="sf-php">${phpOpts}</select><div class="hint" id="sf-php-hint">${phpHint}</div></div>
      <div class="field span-2 hidden" id="field-upstream"><label for="sf-upstream">Upstream address <span class="req">*</span></label><input class="input mono" id="sf-upstream" value="${esc(s.upstream)}" placeholder="127.0.0.1:3000" spellcheck="false"><div class="hint">Caddy proxies requests to this host and port. Websocket upgrades are handled automatically.</div></div>
      <div class="field"><label for="sf-tls">TLS / HTTPS</label><select class="input" id="sf-tls">
        <option value="auto" ${s.tls_mode === "auto" ? "selected" : ""}>Automatic HTTPS (Let's Encrypt)</option>
        <option value="internal" ${s.tls_mode === "internal" ? "selected" : ""}>Internal self-signed certificate</option>
        <option value="custom" ${s.tls_mode === "custom" ? "selected" : ""}>Custom certificate files</option>
        <option value="off" ${s.tls_mode === "off" ? "selected" : ""}>Off (HTTP only)</option>
      </select></div>
      <div class="field"><label for="sf-status">Site status</label><select class="input" id="sf-status"><option value="active" ${s.status === "active" ? "selected" : ""}>Active — publish config</option><option value="disabled" ${s.status === "disabled" ? "selected" : ""}>Disabled — keep settings only</option></select></div>
      <div class="field hidden" id="field-cert"><label for="sf-cert">Certificate file</label><input class="input mono" id="sf-cert" value="${esc(s.cert_file)}" placeholder="/etc/ssl/certs/example.com.pem" spellcheck="false"></div>
      <div class="field hidden" id="field-key"><label for="sf-key">Private key file</label><input class="input mono" id="sf-key" value="${esc(s.key_file)}" placeholder="/etc/ssl/private/example.com.key" spellcheck="false"></div>
    </div>
  </form>`;
  const m = openModal({
    title: editing ? "Edit website" : "New website",
    sub: editing ? `Changes to <code>${esc(s.domain)}</code> go live after Caddy accepts the config.` : "Caddy validates the new config before reloading, so a mistake won't take other sites offline.",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="site-save">${editing ? "Save changes" : "Create website"}</button>`,
  });
  const q = (id) => m.bodyEl.querySelector(id);
  const err = q("#site-error");
  const sync = () => {
    q("#field-root").classList.toggle("hidden", siteType === "proxy");
    q("#field-php").classList.toggle("hidden", siteType !== "php");
    q("#field-upstream").classList.toggle("hidden", siteType !== "proxy");
  };
  const syncTLS = () => {
    const custom = q("#sf-tls").value === "custom";
    q("#field-cert").classList.toggle("hidden", !custom);
    q("#field-key").classList.toggle("hidden", !custom);
  };
  sync();
  syncTLS();
  m.bodyEl.querySelectorAll("[data-stype]").forEach((btn) => btn.addEventListener("click", () => {
    siteType = btn.dataset.stype;
    m.bodyEl.querySelectorAll("[data-stype]").forEach((b) => b.classList.toggle("active", b === btn));
    sync();
  }));
  q("#sf-tls").addEventListener("change", syncTLS);
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#site-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    const payload = {
      name: q("#sf-name").value.trim(),
      domain: q("#sf-domain").value.trim().toLowerCase(),
      aliases: q("#sf-aliases").value.trim(),
      type: siteType,
      root_path: q("#sf-root").value.trim(),
      upstream: q("#sf-upstream").value.trim(),
      php_version: q("#sf-php").value,
      tls_mode: q("#sf-tls").value,
      cert_file: q("#sf-cert").value.trim(),
      key_file: q("#sf-key").value.trim(),
      status: q("#sf-status").value,
    };
    if (!payload.domain) return showFormError(err, "Enter the primary domain for this site.");
    if (siteType === "proxy" && !payload.upstream) return showFormError(err, "Enter the upstream address, for example 127.0.0.1:3000.");
    if (siteType === "php") {
      if (installed.length === 0) return showFormError(err, `PHP-FPM is not installed on this server (no socket in ${socketDir}). Install it first: apt install php-fpm php-cli php-mysql php-curl php-mbstring php-xml php-zip`);
      if (!installed.includes(payload.php_version)) return showFormError(err, `PHP ${payload.php_version}-FPM is not running. Installed versions: ${installed.join(", ")}.`);
    }
    setBusy(save, true, editing ? "Saving and reloading…" : "Creating and reloading…");
    try {
      const res = await api(editing ? `/sites/${s.id}` : "/sites", { method: editing ? "PUT" : "POST", body: payload });
      m.close();
      toast(res.message || "Website saved.", res.apply && res.apply.applied ? "success" : "warn");
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function showConfig(site) {
  let res;
  try {
    res = await api(`/sites/${site.id}/config`);
  } catch (err) {
    toast(err.message, "error");
    return;
  }
  const m = openModal({
    title: "Caddy config",
    sub: `Generated for <code>${esc(site.domain)}</code>. VPSDeck rewrites this file on every change.`,
    size: "wide",
    body: `<div class="code-head"><code>${esc(res.file)}</code><button type="button" class="btn btn-sm" data-copy="${esc(res.config)}">${icon("copy")}Copy</button></div><pre class="code-block">${esc(res.config)}</pre>`,
    footer: `<button type="button" class="btn btn-primary" data-done>Close</button>`,
  });
  bindCopyButtons(m.bodyEl);
  m.footerEl.querySelector("[data-done]").addEventListener("click", m.close);
}

async function deleteSite(site) {
  const ok = await confirmDialog({
    title: "Delete website?",
    message: `Remove the website <strong>${esc(site.domain)}</strong> from Caddy? Its files in <code class="mono">${esc(site.root_path || "the server")}</code> will <strong>remain on disk</strong>, so you can re-add the site or back the files up later.`,
    confirmText: "Delete website",
    danger: true,
    typed: site.domain,
  });
  if (!ok) return;
  try {
    const res = await api(`/sites/${site.id}`, { method: "DELETE" });
    toast(res.message || "Website deleted.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

async function applySites(btn) {
  setBusy(btn, true, "Validating and reloading…");
  try {
    const res = await api("/sites/apply", { method: "POST" });
    toast(res.message, res.apply && res.apply.applied ? "success" : "warn");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  } finally {
    setBusy(btn, false);
  }
}

async function toggleSite(site) {
  const next = site.status === "active" ? "disabled" : "active";
  try {
    const res = await api(`/sites/${site.id}`, { method: "PUT", body: { ...site, status: next } });
    const prefix = next === "disabled" ? "Website disabled." : "Website enabled.";
    toast(`${prefix} ${res.apply?.message || ""}`.trim(), res.apply && res.apply.applied ? "success" : "warn");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

export async function render(view, query) {
  viewEl = view;
  filter = "all";
  search = "";
  openedNew = false;
  pageData = await api("/sites");
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Websites</h1><p class="page-sub">Serve static sites, PHP apps and reverse proxies through Caddy. Saved changes are validated and reloaded automatically.</p></div>
      <div class="page-actions">
        <button type="button" class="btn" data-apply-sites>${icon("refresh")}Apply all configs</button>
        <button type="button" class="btn btn-primary" data-new-site>${icon("plus")}New website</button>
      </div>
    </div>
    ${pageData.dry_run ? `<div class="notice" style="margin-bottom:14px">${icon("info")}<div><strong>Dry-run mode.</strong> Site configs are generated in the data directory and validated locally, but Caddy is not reloaded.</div></div>` : ""}
    <div class="count-strip three" id="site-stats">${statsHTML(pageData.items)}</div>
    <div class="section">
      <div class="toolbar">
        <div class="chip-tabs" id="site-tabs"></div>
        <div class="spacer"></div>
        <div class="search-box">${icon("search")}<input class="input" id="site-search" placeholder="Search websites, domains or paths…" aria-label="Search websites" autocomplete="off"></div>
      </div>
      <div id="sites-area"></div>
    </div>`;
  renderAll();

  const searchInput = view.querySelector("#site-search");
  searchInput.addEventListener("input", () => {
    search = searchInput.value;
    renderAll();
    const again = view.querySelector("#site-search");
    again.focus();
    again.setSelectionRange(again.value.length, again.value.length);
  });

  view.addEventListener("click", (e) => {
    const t = e.target.closest("button, a");
    if (!t) return;
    if (t.matches("[data-new-site]")) { openSiteModal(null); return; }
    if (t.matches("[data-apply-sites]")) { applySites(t); return; }
    if (t.matches("[data-filter]")) { filter = t.dataset.filter; renderAll(); return; }
    const item = (id) => (pageData.items || []).find((s) => String(s.id) === String(id));
    if (t.matches("[data-edit-site]")) { const s = item(t.dataset.editSite); if (s) openSiteModal(s); return; }
    if (t.matches("[data-delete-site]")) { const s = item(t.dataset.deleteSite); if (s) deleteSite(s); return; }
    if (t.matches("[data-config-site]")) { const s = item(t.dataset.configSite); if (s) showConfig(s); return; }
    if (t.matches("[data-toggle-site]")) { const s = item(t.dataset.toggleSite); if (s) toggleSite(s); return; }
  });

  if (query.new && !openedNew) {
    openedNew = true;
    history.replaceState(null, "", "#/websites");
    openSiteModal(null);
  }
}
