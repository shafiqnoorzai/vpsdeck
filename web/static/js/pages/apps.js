import { api } from "../runtime.js";
import {
  icon, esc, toast, openModal, setBusy, showFormError, hideFormError, showCredentials, fmtDateTime,
} from "../ui.js";

let viewEl = null;
let apps = [];
let installs = [];
let phpInfo = { supported: [], installed: [], socket_dir: "/run/php", default: "8.4" };
let filter = "All";

function versionParts(v) {
  const p = String(v || "").split(".");
  const major = parseInt(p[0], 10), minor = parseInt(p[1], 10);
  return [Number.isFinite(major) ? major : 0, Number.isFinite(minor) ? minor : 0];
}

function phpAtLeast(v, min) {
  if (!min) return true;
  const [a, b] = versionParts(v), [c, d] = versionParts(min);
  return a > c || (a === c && b >= d);
}

function compatiblePHP(app) {
  return (phpInfo.installed || []).filter((v) => !app.php_min || phpAtLeast(v, app.php_min));
}

function logoHTML(app, small = false) {
  const glyph = app.glyph || (app.name || "?").slice(0, 1).toUpperCase();
  const cls = `${small ? "app-logo mini" : "app-logo"}${glyph.length > 2 ? " sm-text" : ""}`;
  return `<span class="${cls}" style="--app-accent:${esc(app.accent || "#16837a")}" aria-hidden="true">${esc(glyph)}</span>`;
}

function categories() {
  const seen = [];
  for (const app of apps) if (app.category && !seen.includes(app.category)) seen.push(app.category);
  return ["All", ...seen];
}

function appById(id) {
  return apps.find((a) => a.id === id) || null;
}

function adminButtonLabel(app) {
  const label = String(app.admin_label || "Open app").trim();
  return /^open\b/i.test(label) ? label : "Open " + label;
}

function catalogCardsHTML() {
  const list = filter === "All" ? apps : apps.filter((a) => a.category === filter);
  if (list.length === 0) return `<div class="panel"><div class="empty compact"><p>No apps in this category.</p></div></div>`;
  return list.map((app) => {
    const isPHP = app.kind === "php";
    const compatible = isPHP ? compatiblePHP(app) : [];
    const blocked = isPHP && compatible.length === 0;
    const btnLabel = blocked ? "PHP unavailable" : "Install";
    const req = isPHP
      ? (blocked ? `Requires PHP ${esc(app.php_min || "8.1")}+ — no compatible PHP-FPM socket` : (app.requirements || app.runtime))
      : (app.setup_hint || app.requirements || "Managed Docker Compose stack");
    return `<article class="app-card" data-app-card="${esc(app.id)}">
      <div class="app-card-head">
        ${logoHTML(app)}
        <div class="app-card-title"><h3>${esc(app.name)}</h3><span class="app-tagline">${esc(app.tagline)}</span></div>
      </div>
      <p class="app-desc">${esc(app.description)}</p>
      <div class="app-meta">
        <span class="badge ${isPHP ? "badge-violet" : "badge-teal"}">${isPHP ? "PHP app" : "Docker app"}</span>
        <span class="badge">${esc(app.category)}</span>
        <span class="app-version">v${esc(app.version)}</span>
      </div>
      <div class="app-runtime">${icon(isPHP ? "code" : "box")}<span>${esc(app.runtime)}</span></div>
      <div class="app-card-foot">
        <button type="button" class="btn btn-primary" data-install-app="${esc(app.id)}" ${blocked ? "disabled title=\"Install a compatible PHP-FPM version first\"" : ""}>${icon(blocked ? "alert" : "plus")}${btnLabel}</button>
        <span class="app-req">${isPHP ? esc(req) : req}</span>
      </div>
    </article>`;
  }).join("");
}

function catalogHTML() {
  const cats = categories();
  const counts = {};
  for (const app of apps) counts[app.category] = (counts[app.category] || 0) + 1;
  const chips = cats.map((c) => `<button type="button" class="chip-tab ${filter === c ? "active" : ""}" data-app-cat="${esc(c)}">${esc(c)}<em>${c === "All" ? apps.length : counts[c] || 0}</em></button>`).join("");
  return `<div class="app-chip-row" role="tablist" aria-label="App categories">${chips}</div>
    <div class="app-grid" id="app-grid">${catalogCardsHTML()}</div>`;
}

function installedHTML() {
  if (installs.length === 0) {
    return `<div class="panel"><div class="empty compact"><div class="empty-icon">${icon("grid")}</div><h3>No apps installed yet</h3><p>Pick an app above, enter a domain, and VPSDeck will publish it over HTTPS for you.</p></div></div>`;
  }
  const rows = installs.map((inst) => {
    const app = appById(inst.app_id) || { name: inst.app_name, kind: "compose", admin_path: inst.admin_path || "/", admin_label: "Open app", glyph: (inst.app_name || "?").slice(0, 1), accent: "#16837a" };
    const adminPath = inst.admin_path || app.admin_path || "/";
    const adminURL = `https://${inst.domain}${adminPath}`;
    const isPHP = app.kind === "php";
    const statusBadge = inst.status === "installed" ? `<span class="badge badge-green">installed</span>` : `<span class="badge badge-amber">${esc(inst.status)}</span>`;
    const actions = [`<a class="btn btn-sm btn-primary" href="${esc(adminURL)}" target="_blank" rel="noopener">${icon("external")}${esc(adminButtonLabel(app))}</a>`];
    if (isPHP && inst.site_id) actions.push(`<a class="btn btn-sm" href="#/files?root=site-${inst.site_id}" title="Browse app files">${icon("folder")}Files</a>`);
    if (!isPHP) actions.push(`<a class="btn btn-sm" href="#/docker" title="Manage Docker stacks">${icon("box")}Stacks</a>`);
    actions.push(`<a class="btn btn-sm btn-icon btn-ghost" href="https://${esc(inst.domain)}" target="_blank" rel="noopener" title="Visit site" aria-label="Visit ${esc(inst.domain)}">${icon("globe")}</a>`);
    return `<tr>
      <td><div class="app-mini">${logoHTML(app, true)}<div class="cell-text"><span class="cell-title">${esc(inst.app_name || app.name)}</span><span class="cell-sub">${inst.detail ? esc(inst.detail) : (isPHP ? "PHP app" : "Docker Compose")}</span></div></div></td>
      <td><a class="app-domain-link" href="https://${esc(inst.domain)}" target="_blank" rel="noopener">${esc(inst.domain)} ${icon("external")}</a></td>
      <td><span class="badge ${isPHP ? "badge-violet" : "badge-teal"}">${isPHP ? "PHP" : "Docker"}</span> ${statusBadge}</td>
      <td><span class="muted nowrap">${esc(fmtDateTime(inst.created_at))}</span></td>
      <td><div class="row-actions">${actions.join("")}</div></td>
    </tr>`;
  }).join("");
  return `<section class="panel">
    <div class="panel-head">
      <div class="panel-title-row"><div class="panel-title">Installed apps</div><div class="panel-sub">${installs.length} app${installs.length === 1 ? "" : "s"} deployed by VPSDeck</div></div>
    </div>
    <div class="table-wrap"><table class="data app-installed-table">
      <thead><tr><th>App</th><th>Domain</th><th>Runtime</th><th>Installed</th><th class="right">Actions</th></tr></thead>
      <tbody>${rows}</tbody>
    </table></div>
  </section>`;
}

function pageHTML() {
  const installed = phpInfo.installed || [];
  const phpBadge = installed.length
    ? `<span class="badge badge-green" title="Detected PHP-FPM sockets">${icon("check")}PHP-FPM ${esc(installed.join(", "))}</span>`
    : `<span class="badge badge-amber" title="No PHP-FPM socket detected">${icon("alert")}PHP-FPM not installed</span>`;
  return `<div class="page-head">
      <div><h1>App store</h1><p class="page-sub">Install WordPress, phpBB, Flarum and popular self-hosted apps in one click. VPSDeck creates the database, website config, HTTPS certificate and admin account for you.</p></div>
      <div class="page-actions"><button type="button" class="btn" data-refresh-apps>${icon("refresh")}Refresh</button></div>
    </div>
    <div class="app-store-bar"><div class="row wrap" style="gap:8px">${phpBadge}<span class="badge">${icon("shield")}Automatic HTTPS</span><span class="badge">${icon("lock")}Managed by VPSDeck</span></div><span class="form-note">PHP apps install the official archive and database. Docker apps create a managed Compose stack on a local port.</span></div>
    <section id="app-catalog" aria-label="Available apps">${catalogHTML()}</section>
    <div style="height:18px"></div>
    <div id="app-installed">${installedHTML()}</div>`;
}

function renderCatalog() {
  const el = viewEl?.querySelector("#app-catalog");
  if (el) el.innerHTML = catalogHTML();
}

function renderInstalled() {
  const el = viewEl?.querySelector("#app-installed");
  if (el) el.innerHTML = installedHTML();
}

function modalFieldsHTML(app, compatible) {
  const isPHP = app.kind === "php";
  const hideAdmin = Boolean(app.no_admin);
  const phpOptions = compatible.map((v) => `<option value="${esc(v)}" ${v === compatible[compatible.length - 1] ? "selected" : ""}>PHP ${esc(v)} (FPM running)</option>`).join("");
  const phpField = isPHP ? `<div class="field"><label for="af-php">PHP-FPM version</label><select class="input" id="af-php">${phpOptions || `<option value="">No compatible PHP-FPM</option>`}</select><div class="hint">Detected sockets: <code>${esc((phpInfo.socket_dir || "/run/php") + "/php<version>-fpm.sock")}</code></div></div>` : "";
  const emailField = (!hideAdmin && (isPHP || app.id === "gitea"))
    ? `<div class="field ${isPHP ? "" : "span-2"}"><label for="af-email">Admin email</label><input class="input" id="af-email" type="email" placeholder="admin@${esc(app.id)}.example.com" autocomplete="off" spellcheck="false"><div class="hint">Leave blank to use <code>admin@&lt;domain&gt;</code>.</div></div>`
    : "";
  const adminFields = hideAdmin ? "" : (isPHP
    ? `<div class="field"><label for="af-user">Admin username</label><input class="input mono" id="af-user" value="admin" maxlength="40" autocomplete="off" spellcheck="false" autocapitalize="off"><div class="hint">Lowercase letters, digits, dots, dashes or underscores.</div></div>
       ${emailField}
       <div class="field span-2"><label for="af-password">Admin password</label><input class="input mono" id="af-password" type="text" placeholder="Leave blank to generate a strong password" autocomplete="off" spellcheck="false" autocapitalize="off"><div class="hint">Shown once after installation. VPSDeck never stores the app admin password.</div></div>`
    : emailField);
  return `<form id="af-form" novalidate>
      <div class="form-error" id="af-error" role="alert"></div>
      <div class="form-grid">
        <div class="field span-2"><label for="af-domain">Domain <span class="req">*</span></label><input class="input mono" id="af-domain" placeholder="app.example.com" autocomplete="off" spellcheck="false" autocapitalize="off" required><div class="hint">Point this domain's A/AAAA record at this server first; Caddy requests a free HTTPS certificate automatically.</div></div>
        <div class="field span-2"><label for="af-title">${isPHP ? "Site title" : "Website name"}</label><input class="input" id="af-title" value="${esc(app.name)}" maxlength="100" autocomplete="off"></div>
        ${isPHP ? phpField : ""}
        ${adminFields}
      </div>
    </form>`;
}

function installNote(app) {
  if (app.kind === "php") {
    if (app.no_admin) return `VPSDeck downloads the official single-file ${esc(app.name)} script into a new PHP site at <code>https://&lt;domain&gt;</code> with automatic HTTPS.${app.setup_hint ? " " + esc(app.setup_hint) : ""}`;
    return `VPSDeck downloads the official ${esc(app.name)} archive, creates a dedicated MariaDB database, writes the configuration and runs the installer to create your admin account. The site is published at <code>https://&lt;domain&gt;</code> with automatic HTTPS. This usually takes 10–60 seconds.`;
  }
  const hint = app.setup_hint ? ` ${esc(app.setup_hint)}` : "";
  return `VPSDeck deploys a managed Docker Compose stack using <code>${esc(app.image || "the official image")}</code>, binds it to a local loopback port and publishes it at <code>https://&lt;domain&gt;</code> through Caddy.${hint}`;
}

async function loadData() {
  const data = await api("/apps");
  apps = data.apps || [];
  installs = data.installs || [];
  phpInfo = data.php || phpInfo;
}

async function openInstallModal(app) {
  const isPHP = app.kind === "php";
  const compatible = isPHP ? compatiblePHP(app) : [];
  const m = openModal({
    title: `Install ${app.name}`,
    sub: esc(app.tagline),
    size: "wide",
    body: `<div class="app-install-summary">${logoHTML(app)}<div><b>${esc(app.name)}</b><span>${esc(app.tagline)}</span></div><span class="badge ${isPHP ? "badge-violet" : "badge-teal"}">${isPHP ? "PHP app" : "Docker app"}</span></div>
      <div class="notice" style="margin:14px 0"><div>${installNote(app)}</div></div>
      ${isPHP && compatible.length === 0 ? `<div class="notice notice-warn" style="margin-bottom:12px"><div>${icon("alert")} <strong>No compatible PHP-FPM version is running.</strong> ${esc(app.name)} requires PHP ${esc(app.php_min || "8.1")}+. Install it first, for example: <code>apt install php-fpm php-cli php-mysql php-curl php-mbstring php-xml php-zip</code>, then refresh this page.</div></div>` : ""}
      ${modalFieldsHTML(app, compatible)}`,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="af-install" ${isPHP && compatible.length === 0 ? "disabled" : ""}>${icon("plus")}Install ${esc(app.name)}</button>`,
  });
  const q = (s) => m.bodyEl.querySelector(s);
  const err = q("#af-error");
  const save = m.footerEl.querySelector("#af-install");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  setTimeout(() => q("#af-domain")?.focus(), 60);

  save.addEventListener("click", async () => {
    hideFormError(err);
    const domain = (q("#af-domain").value || "").trim().toLowerCase();
    if (!domain) { showFormError(err, "Enter the domain for this app, for example app.example.com."); q("#af-domain").focus(); return; }
    const payload = {
      app_id: app.id,
      domain,
      title: (q("#af-title").value || "").trim(),
    };
    if (isPHP) {
      payload.php_version = q("#af-php").value;
      if (!app.no_admin) {
        payload.admin_user = (q("#af-user").value || "").trim().toLowerCase();
        payload.admin_email = (q("#af-email")?.value || "").trim();
        payload.admin_password = q("#af-password").value || "";
      }
      if (!payload.php_version) { showFormError(err, "Choose a PHP-FPM version."); return; }
    } else if (q("#af-email")) {
      payload.admin_email = (q("#af-email").value || "").trim();
    }
    setBusy(save, true, "Installing…");
    try {
      const res = await api("/apps/install", { method: "POST", body: payload });
      m.close();
      await loadData();
      renderInstalled();
      const rows = (res.credentials || []).map((c) => ({ label: c.label, value: c.value }));
      const extra = `<div class="row wrap" style="margin-top:14px;gap:8px">
        <a class="btn btn-primary" href="${esc(res.admin_url)}" target="_blank" rel="noopener">${icon("external")}${esc(adminButtonLabel(app))}</a>
        <a class="btn" href="${esc(res.url)}" target="_blank" rel="noopener">${icon("globe")}Visit site</a>
      </div>`;
      showCredentials({
        title: `${app.name} installed`,
        sub: app.no_admin
          ? `${app.name} is live at ${esc(res.url)}.${app.setup_hint ? " " + esc(app.setup_hint) : ""}`
          : `${app.name} is live at ${esc(res.url)}. Save these details now — the password or token is shown only once.`,
        rows,
        extra,
        note: isPHP
          ? `The app files are in ${res.install?.root_path || "the site document root"}. Manage them from Files or the Websites page; the database is listed under Databases.`
          : `The app runs as a managed Compose stack. Use the Docker page to restart, stop or edit it.`,
      });
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message || "Installation failed.");
    }
  });
}

export async function render(view) {
  viewEl = view;
  filter = "All";
  view.innerHTML = `<div class="page-head"><div><h1>App store</h1><p class="page-sub">Loading apps…</p></div></div><div class="page-skeleton"><div class="skeleton" style="height:120px"></div><div class="skeleton" style="height:260px"></div></div>`;
  try {
    await loadData();
  } catch (err) {
    view.innerHTML = `<div class="page-head"><div><h1>App store</h1></div></div><div class="panel"><div class="empty"><div class="empty-icon">${icon("grid")}</div><h3>Could not load the app store</h3><p>${esc(err.message)}</p></div></div>`;
    return;
  }
  view.innerHTML = pageHTML();

  view.addEventListener("click", async (e) => {
    const t = e.target.closest("button, a");
    if (!t) return;
    if (t.matches("[data-app-cat]")) {
      filter = t.dataset.appCat || "All";
      renderCatalog();
      return;
    }
    if (t.matches("[data-install-app]")) {
      const app = appById(t.dataset.installApp);
      if (app) await openInstallModal(app);
      return;
    }
    if (t.matches("[data-refresh-apps]")) {
      setBusy(t, true, "Refreshing…");
      try { await loadData(); view.innerHTML = pageHTML(); } catch (err) { toast(err.message, "error"); } finally { setBusy(t, false); }
      return;
    }
  });
}
