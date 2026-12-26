import {
  state, hooks, api, parseHash, clearTimers, runCleanups, setHostInfo, setDocumentTitle,
} from "./js/runtime.js";
import {
  icon, brandMark, esc, initials, toast, closeAllModals, showFormError, hideFormError, setBusy,
} from "./js/ui.js";

import * as dashboard from "./js/pages/dashboard.js";
import * as websites from "./js/pages/websites.js";
import * as files from "./js/pages/files.js";
import * as apps from "./js/pages/apps.js";
import * as domains from "./js/pages/domains.js";
import * as dns from "./js/pages/dns.js";
import * as docker from "./js/pages/docker.js";
import * as databases from "./js/pages/databases.js";
import * as email from "./js/pages/email.js";
import * as backups from "./js/pages/backups.js";
import * as server from "./js/pages/server.js";
import * as notifications from "./js/pages/notifications.js";
import * as security from "./js/pages/security.js";
import * as activity from "./js/pages/activity.js";
import * as settings from "./js/pages/settings.js";

const routes = {
  dashboard: { title: "Overview", renderer: dashboard.render },
  websites: { title: "Websites", renderer: websites.render },
  files: { title: "File manager", renderer: files.render },
  apps: { title: "App store", renderer: apps.render },
  domains: { title: "Domains", renderer: domains.render },
  dns: { title: "DNS", renderer: dns.render },
  email: { title: "Email", renderer: email.render },
  docker: { title: "Docker", renderer: docker.render },
  databases: { title: "Databases", renderer: databases.render },
  backups: { title: "Backups", renderer: backups.render },
  server: { title: "Server", renderer: server.render },
  notifications: { title: "Notifications", renderer: notifications.render },
  security: { title: "Security", renderer: security.render },
  activity: { title: "Activity", renderer: activity.render },
  settings: { title: "Settings", renderer: settings.render },
};

const navGroups = [
  { label: "Overview", items: [["dashboard", "Overview", "dashboard"]] },
  { label: "Hosting", items: [["websites", "Websites", "globe"], ["apps", "App store", "grid"], ["files", "Files", "folder"], ["domains", "Domains", "network"], ["dns", "DNS", "layers"], ["email", "Email", "mail"]] },
  { label: "Infrastructure", items: [["docker", "Docker", "box"], ["databases", "Databases", "database"], ["backups", "Backups", "archive"]] },
  { label: "System", items: [["server", "Server", "server"], ["security", "Security", "shield"], ["notifications", "Notifications", "bell"], ["activity", "Activity", "activity"], ["settings", "Settings", "sliders"]] },
];

const app = document.getElementById("app");
let routeSeq = 0;
let sidebarCleanup = null;

function currentTheme() {
  return document.documentElement.getAttribute("data-theme") === "dark" ? "dark" : "light";
}

function applyThemeButton(btn) {
  if (!btn) return;
  btn.innerHTML = icon(currentTheme() === "dark" ? "sun" : "moon");
}

function toggleTheme() {
  const next = currentTheme() === "dark" ? "light" : "dark";
  document.documentElement.setAttribute("data-theme", next);
  try { localStorage.setItem("vpsdeck_theme", next); } catch (err) { /* ignore */ }
  document.querySelectorAll("[data-theme-toggle], [data-auth-theme]").forEach(applyThemeButton);
}

function passwordField(id, name, label, placeholder, autocomplete, hint = "") {
  return `<div class="field"><label for="${id}">${esc(label)}</label>
    <div class="input-group"><input class="input" id="${id}" name="${name}" type="password" placeholder="${esc(placeholder)}" autocomplete="${esc(autocomplete)}" required>
    <button type="button" class="btn btn-icon" data-toggle-pw="${id}" aria-label="Show password" title="Show or hide password">${icon("eye")}</button></div>
    ${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;
}

function bindPasswordToggles(root) {
  root.querySelectorAll("[data-toggle-pw]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const input = document.getElementById(btn.dataset.togglePw);
      if (!input) return;
      input.type = input.type === "password" ? "text" : "password";
      btn.setAttribute("aria-label", input.type === "password" ? "Show password" : "Hide password");
      btn.style.color = input.type === "text" ? "var(--accent)" : "";
    });
  });
}

function authBrandHTML() {
  return `<section class="auth-brand">
    <div class="auth-orb"></div>
    <div class="auth-top">
      <div class="brand">${brandMark(34)}<div class="brand-name">VPS<span>Deck</span></div>${state.version ? `<span class="brand-ver">v${esc(state.version)}</span>` : ""}</div>
      <span class="auth-kicker">Debian &amp; Ubuntu</span>
    </div>
    <div class="auth-mid">
      <h1>Every part of your server, on <em>one deck.</em></h1>
      <p>Websites, DNS, mail, databases and containers in one focused control panel. Built for a single VPS, with real system tools underneath.</p>
      <div class="auth-points">
        <div class="auth-point"><div class="auth-point-icon">${icon("globe")}</div><div><b>Websites &amp; SSL</b><span>Caddy sites with automatic HTTPS</span></div></div>
        <div class="auth-point"><div class="auth-point-icon">${icon("box")}</div><div><b>Docker &amp; Compose</b><span>Containers, images, stacks and volumes</span></div></div>
        <div class="auth-point"><div class="auth-point-icon">${icon("mail")}</div><div><b>Mail, DNS &amp; domains</b><span>Mailboxes, DKIM, BIND zones and records</span></div></div>
        <div class="auth-point"><div class="auth-point-icon">${icon("database")}</div><div><b>Databases &amp; backups</b><span>MariaDB, PostgreSQL, SQL console and dumps</span></div></div>
      </div>
    </div>
    <div class="auth-bottom"><span>Open source · MIT License</span><span>Your server. Your data.</span></div>
  </section>`;
}

function renderAuth(mode = "login") {
  clearTimers();
  runCleanups();
  closeAllModals();
  if (sidebarCleanup) { sidebarCleanup(); sidebarCleanup = null; }
  document.body.classList.remove("sidebar-open");
  document.body.style.overflow = "";
  setDocumentTitle(mode === "setup" ? "Set up" : "Sign in");
  const isSetup = mode === "setup";
  app.innerHTML = `<div class="auth">
    ${authBrandHTML()}
    <section class="auth-form-side">
      <button type="button" class="theme-btn auth-theme" data-auth-theme aria-label="Toggle colour theme">${icon(currentTheme() === "dark" ? "sun" : "moon")}</button>
      <div class="auth-card">
        <div class="eyebrow">${isSetup ? "First-run setup" : "Administrator access"}</div>
        <h2>${isSetup ? "Set up your control panel" : "Welcome back"}</h2>
        <p class="auth-lead">${isSetup ? "Create the administrator account. It is stored locally on this server and setup only happens once." : "Sign in with your VPSDeck account to manage this server."}</p>
        ${isSetup ? `<div class="auth-steps"><span class="active">1 Create account</span><i></i><span>2 Open the deck</span><i></i><span>3 Manage the server</span></div>` : ""}
        <form class="auth-form" id="auth-form" novalidate>
          <div class="form-error" id="auth-error" role="alert"></div>
          ${isSetup ? `
            <div class="field"><label for="af-name">Your name</label><input class="input" id="af-name" name="name" placeholder="e.g. Shafiq Noorzai" autocomplete="name" required maxlength="80"></div>
            <div class="form-grid">
              <div class="field"><label for="af-username">Username</label><input class="input" id="af-username" name="username" placeholder="shafiq" autocomplete="username" required maxlength="32" spellcheck="false"></div>
              <div class="field"><label for="af-email">Email</label><input class="input" id="af-email" name="email" type="email" placeholder="you@example.com" autocomplete="email" required></div>
            </div>
            ${passwordField("af-password", "password", "Password", "At least 12 characters", "new-password", `<span id="pw-hint">Use 12+ characters. A passphrase works well.</span><div class="pw-meter" id="pw-meter"><i></i><i></i><i></i><i></i></div>`)}
            ${passwordField("af-confirm", "confirm", "Confirm password", "Repeat your password", "new-password")}
            <div class="auth-setup-note">${icon("shield")}<div>This account becomes the administrator. Passwords are hashed with bcrypt and never stored in plain text.</div></div>
            <button class="btn btn-primary btn-lg btn-block" type="submit" id="auth-submit">Create administrator account</button>
          ` : `
            <div class="field"><label for="af-username">Username</label><input class="input" id="af-username" name="username" placeholder="Your username" autocomplete="username" required autofocus spellcheck="false"></div>
            ${passwordField("af-password", "password", "Password", "Your password", "current-password")}
            <div class="auth-meta">
              <label class="check"><input type="checkbox" name="remember" checked><span>Keep me signed in for 7 days</span></label>
            </div>
            <button class="btn btn-primary btn-lg btn-block" type="submit" id="auth-submit">Sign in to VPSDeck</button>
          `}
        </form>
        <div class="auth-alt">${isSetup ? "After setup you can add websites, domains, databases and containers from the dashboard." : "Accounts are managed locally on this server. If you lost your password, reset it from the server console; see the README for recovery steps."}</div>
      </div>
    </section>
  </div>`;

  const form = document.getElementById("auth-form");
  const errEl = document.getElementById("auth-error");
  const submit = document.getElementById("auth-submit");
  bindPasswordToggles(app);
  app.querySelector(".auth-theme").addEventListener("click", toggleTheme);

  if (isSetup) {
    const pw = document.getElementById("af-password");
    const meter = document.getElementById("pw-meter");
    const hint = document.getElementById("pw-hint");
    pw.addEventListener("input", () => {
      const v = pw.value;
      let score = 0;
      if (v.length >= 12) score++;
      if (/[A-Z]/.test(v) && /[a-z]/.test(v)) score++;
      if (/\d/.test(v)) score++;
      if (/[^A-Za-z0-9]/.test(v) || v.length >= 20) score++;
      meter.className = "pw-meter" + (v ? ` score-${score}` : "");
      hint.textContent = !v ? "Use 12+ characters. A passphrase works well." : v.length < 12 ? `${12 - v.length} more character${12 - v.length === 1 ? "" : "s"} needed.` : score >= 3 ? "Strong password." : "Good length. Mix in a number or symbol for extra strength.";
    });
  }

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    hideFormError(errEl);
    const fd = new FormData(form);
    if (isSetup) {
      const payload = {
        name: String(fd.get("name") || "").trim(),
        username: String(fd.get("username") || "").trim(),
        email: String(fd.get("email") || "").trim(),
        password: String(fd.get("password") || ""),
      };
      const confirm = String(fd.get("confirm") || "");
      if (!payload.name) return showFormError(errEl, "Enter your name.");
      if (payload.username.length < 3) return showFormError(errEl, "Username must be at least 3 characters.");
      if (!payload.email) return showFormError(errEl, "Enter your email address.");
      if (payload.password.length < 12) return showFormError(errEl, "Use a password with at least 12 characters.");
      if (payload.password !== confirm) return showFormError(errEl, "The passwords do not match.");
      setBusy(submit, true, "Creating account…");
      try {
        const data = await api("/auth/setup", { method: "POST", body: payload, noRedirect: true });
        enterSession(data);
      } catch (err) {
        setBusy(submit, false);
        showFormError(errEl, err.message);
      }
    } else {
      const payload = { username: String(fd.get("username") || "").trim(), password: String(fd.get("password") || ""), remember: fd.get("remember") === "on" };
      if (!payload.username || !payload.password) return showFormError(errEl, "Enter your username and password.");
      setBusy(submit, true, "Signing in…");
      try {
        const data = await api("/auth/login", { method: "POST", body: payload, noRedirect: true });
        if (data.two_factor_required) {
          setBusy(submit, false);
          renderTwoFactor(data.challenge, payload.remember);
          return;
        }
        enterSession(data);
      } catch (err) {
        setBusy(submit, false);
        showFormError(errEl, err.message);
      }
    }
  });
}

function renderTwoFactor(challenge, remember) {
  clearTimers();
  runCleanups();
  closeAllModals();
  if (sidebarCleanup) { sidebarCleanup(); sidebarCleanup = null; }
  document.body.classList.remove("sidebar-open");
  document.body.style.overflow = "";
  setDocumentTitle("Two-factor verification");
  app.innerHTML = `<div class="auth">
    ${authBrandHTML()}
    <section class="auth-form-side">
      <button type="button" class="theme-btn auth-theme" data-auth-theme aria-label="Toggle colour theme">${icon(currentTheme() === "dark" ? "sun" : "moon")}</button>
      <div class="auth-card">
        <div class="eyebrow">Two-factor authentication</div>
        <h2>Verify it's you</h2>
        <p class="auth-lead">Enter the 6-digit code from your authenticator app, or use one of your recovery codes.</p>
        <form class="auth-form" id="twofa-form" novalidate>
          <div class="form-error" id="twofa-error" role="alert"></div>
          <div class="field">
            <label for="af-code">Authentication code</label>
            <input class="input mono" id="af-code" name="code" inputmode="text" autocomplete="one-time-code" placeholder="123456 or XXXXX-XXXXX" autofocus spellcheck="false" autocapitalize="characters" maxlength="32">
            <div class="hint">Standard TOTP (6 digits, 30 seconds). Recovery codes are single-use.</div>
          </div>
          <button class="btn btn-primary btn-lg btn-block" type="submit" id="twofa-submit">${icon("shield")}Verify and sign in</button>
        </form>
        <div class="auth-alt"><a href="#" id="twofa-back">Back to sign in</a></div>
      </div>
    </section>
  </div>`;
  const form = document.getElementById("twofa-form");
  const errEl = document.getElementById("twofa-error");
  const submit = document.getElementById("twofa-submit");
  const codeInput = document.getElementById("af-code");
  app.querySelector(".auth-theme").addEventListener("click", toggleTheme);
  document.getElementById("twofa-back").addEventListener("click", (e) => { e.preventDefault(); renderAuth("login"); });
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    hideFormError(errEl);
    const code = codeInput.value.trim();
    if (!code) return showFormError(errEl, "Enter your authentication code.");
    setBusy(submit, true, "Verifying…");
    try {
      const data = await api("/auth/2fa", { method: "POST", body: { challenge, code, remember }, noRedirect: true });
      enterSession(data);
    } catch (err) {
      setBusy(submit, false);
      showFormError(errEl, err.message);
      codeInput.focus();
      codeInput.select();
    }
  });
  setTimeout(() => codeInput.focus(), 60);
}

function enterSession(data) {
  state.auth = true;
  state.user = data.user;
  state.csrf = data.csrf;
  renderShell();
  if (!location.hash || location.hash === "#" || location.hash === "#/") {
    history.replaceState(null, "", "#/dashboard");
  }
  route();
}

const quickLinks = [
  ["dashboard", "Dashboard", "dashboard"],
  ["websites", "Websites", "globe"],
  ["apps", "App store", "grid"],
  ["files", "Files", "folder"],
  ["site-files", "Site files", "file"],
  ["databases", "Databases", "database"],
  ["email", "Email", "mail"],
  ["docker", "Docker", "box"],
  ["backups", "Backups", "archive"],
  ["server", "Server", "server"],
];

function sidebarHTML() {
  const u = state.user || {};
  const groups = navGroups.map((g) => `<div class="nav-group"><div class="nav-label">${esc(g.label)}</div>${g.items.map(([key, label, ic]) => `<a class="nav-item" data-nav="${key}" href="#/${key}">${icon(ic)}<span>${esc(label)}</span></a>`).join("")}</div>`).join("");
  const quick = quickLinks.map(([key, label, ic]) => `<a class="side-quick-item" data-nav="${key}" href="${key === "site-files" ? "#/files?root=site" : "#/" + key}" title="${esc(label)}">${icon(ic)}<span>${esc(label)}</span></a>`).join("");
  return `<aside class="sidebar" id="sidebar" aria-label="Main navigation">
    <div class="sidebar-top">
      <a class="brand" href="#/dashboard" aria-label="VPSDeck dashboard">${brandMark(32)}<div class="brand-name">VPS<span>Deck</span></div>${state.version ? `<span class="brand-ver" title="VPSDeck version">v${esc(state.version)}</span>` : ""}</a>
      <button type="button" class="sidebar-close" data-sidebar-close aria-label="Close sidebar" title="Close sidebar">${icon("x")}</button>
    </div>
    <a class="side-server" href="#/server" title="Server details">
      <span class="status-dot ok"></span>
      <span class="side-server-info"><span class="side-server-name" id="side-host">Server</span><span class="side-server-sub" id="side-ip">connecting…</span></span>
    </a>
    <div class="side-quick">
      <div class="nav-label">Quick links</div>
      <div class="side-quick-grid">${quick}</div>
    </div>
    ${groups}
    <div class="sidebar-foot">
      <div class="side-note">${icon("shield")}<div>Every change is written to the audit log and applied through validated system tools.</div></div>
      <div class="side-user">
        <span class="avatar" id="side-avatar">${esc(initials(u.name || u.username))}</span>
        <div class="side-user-info"><div class="side-user-name" id="side-user-name">${esc(u.name || u.username || "")}</div><div class="side-user-role">Administrator</div></div>
        <button type="button" class="side-logout" data-logout aria-label="Sign out" title="Sign out">${icon("logout")}</button>
      </div>
    </div>
  </aside>
  <div class="sidebar-scrim" id="sidebar-scrim"></div>`;
}

function renderShell() {
  closeAllModals();
  app.innerHTML = `<div class="app-shell">
    ${sidebarHTML()}
    <main class="main">
      <header class="topbar">
        <div class="topbar-left">
          <button type="button" class="btn btn-icon btn-ghost menu-btn" data-menu aria-label="Toggle sidebar" title="Toggle sidebar" aria-controls="sidebar" aria-expanded="true">${icon("menu")}</button>
          <div class="server-crumb"><span class="status-dot ok"></span><b id="topbar-host">Server</b><span class="crumb-ip" id="topbar-ip"></span></div>
        </div>
        <div class="topbar-right">
          <span class="live-pill" title="Connected to VPSDeck"><span class="status-dot ok"></span><span>Live</span></span>
          <button type="button" class="theme-btn" data-theme-toggle aria-label="Toggle colour theme" title="Toggle light or dark theme">${icon(currentTheme() === "dark" ? "sun" : "moon")}</button>
        </div>
      </header>
      <div class="content" id="page"></div>
    </main>
  </div>`;
  const shell = document.querySelector(".app-shell");
  const sidebar = document.getElementById("sidebar");
  const scrim = document.getElementById("sidebar-scrim");
  const menuBtn = document.querySelector("[data-menu]");
  const closeBtn = document.querySelector("[data-sidebar-close]");
  const mobileQuery = window.matchMedia("(max-width: 940px)");
  const isMobile = () => mobileQuery.matches;
  const syncMenuButton = (open) => {
    menuBtn.setAttribute("aria-expanded", open ? "true" : "false");
    const label = open ? "Close sidebar" : "Open sidebar";
    menuBtn.setAttribute("aria-label", label);
    menuBtn.setAttribute("title", label);
  };
  const closeMobileSidebar = () => {
    sidebar.classList.remove("open");
    scrim.classList.remove("show");
    document.body.classList.remove("sidebar-open");
    syncMenuButton(false);
  };
  const openMobileSidebar = () => {
    sidebar.classList.add("open");
    scrim.classList.add("show");
    document.body.classList.add("sidebar-open");
    syncMenuButton(true);
    setTimeout(() => closeBtn?.focus(), 120);
  };
  // Desktop: the topbar button collapses/expands the sidebar and the choice
  // is remembered. Mobile: it opens/closes the drawer.
  if (!isMobile()) {
    const collapsed = localStorage.getItem("vpsdeck-sidebar-collapsed") === "1";
    shell.classList.toggle("sidebar-collapsed", collapsed);
    syncMenuButton(!collapsed);
  } else {
    syncMenuButton(sidebar.classList.contains("open"));
  }
  menuBtn.addEventListener("click", () => {
    if (isMobile()) {
      if (sidebar.classList.contains("open")) closeMobileSidebar(); else openMobileSidebar();
      return;
    }
    const collapsed = shell.classList.toggle("sidebar-collapsed");
    localStorage.setItem("vpsdeck-sidebar-collapsed", collapsed ? "1" : "0");
    syncMenuButton(!collapsed);
  });
  closeBtn?.addEventListener("click", closeMobileSidebar);
  scrim.addEventListener("click", closeMobileSidebar);
  sidebar.addEventListener("click", (e) => {
    if (e.target.closest(".nav-item, .side-quick-item, .brand, .side-server")) closeMobileSidebar();
  });
  const onSidebarKey = (e) => {
    if (e.key === "Escape" && isMobile() && sidebar.classList.contains("open")) closeMobileSidebar();
  };
  const onSidebarResize = () => {
    if (isMobile()) {
      shell.classList.remove("sidebar-collapsed");
      syncMenuButton(sidebar.classList.contains("open"));
    } else {
      closeMobileSidebar();
      const collapsed = localStorage.getItem("vpsdeck-sidebar-collapsed") === "1";
      shell.classList.toggle("sidebar-collapsed", collapsed);
      syncMenuButton(!collapsed);
    }
  };
  document.addEventListener("keydown", onSidebarKey);
  window.addEventListener("resize", onSidebarResize);
  if (sidebarCleanup) sidebarCleanup();
  sidebarCleanup = () => {
    document.removeEventListener("keydown", onSidebarKey);
    window.removeEventListener("resize", onSidebarResize);
    document.body.classList.remove("sidebar-open");
  };
  document.querySelector("[data-logout]").addEventListener("click", handleLogout);
  document.querySelector("[data-theme-toggle]").addEventListener("click", toggleTheme);
  if (state.host) setHostInfo(state.host);
  // Populate the server identity without blocking the first page.
  api("/dashboard").then((d) => setHostInfo(d.host)).catch(() => {});
}

function updateSidebarUser() {
  const u = state.user || {};
  const nameEl = document.getElementById("side-user-name");
  const avEl = document.getElementById("side-avatar");
  if (nameEl) nameEl.textContent = u.name || u.username || "";
  if (avEl) avEl.textContent = initials(u.name || u.username);
}

async function handleLogout() {
  try { await api("/auth/logout", { method: "POST" }); } catch (err) { /* session may already be gone */ }
  state.auth = false;
  state.user = null;
  state.csrf = null;
  clearTimers();
  runCleanups();
  closeAllModals();
  renderAuth("login");
}

function skeletonHTML() {
  return `<div class="page-skeleton"><div class="skeleton sk-head"></div><div class="skeleton sk-panel"></div><div class="sk-row"><div class="skeleton"></div><div class="skeleton"></div><div class="skeleton"></div></div></div>`;
}

async function route() {
  if (!state.auth) {
    const st = await api("/auth/status", { noRedirect: true }).catch(() => null);
    if (st && st.authenticated) {
      state.auth = true;
      state.user = st.user;
      state.csrf = st.csrf;
      renderShell();
    } else {
      renderAuth(st && st.setup_required ? "setup" : "login");
      return;
    }
  }
  const { page, query } = parseHash();
  const key = routes[page] ? page : "dashboard";
  if (!routes[page]) history.replaceState(null, "", "#/dashboard");
  state.page = key;
  state.query = query;
  const seq = ++routeSeq;
  clearTimers();
  runCleanups();
  closeAllModals();
  const activeQuery = parseHash().query || {};
  const siteFilesActive = key === "files" && activeQuery.root === "site";
  document.querySelectorAll("[data-nav]").forEach((el) => {
    const nav = el.dataset.nav;
    let active = nav === key && !(siteFilesActive && nav === "files" && el.classList.contains("side-quick-item"));
    if (nav === "site-files") active = siteFilesActive;
    el.classList.toggle("active", active);
  });
  setDocumentTitle(routes[key].title);
  const pageRoot = document.getElementById("page");
  if (!pageRoot) return;
  pageRoot.innerHTML = "";
  const view = document.createElement("div");
  view.className = "page";
  view.innerHTML = skeletonHTML();
  pageRoot.appendChild(view);
  try {
    await routes[key].renderer(view, query);
  } catch (err) {
    if (!state.auth || seq !== routeSeq) return;
    view.innerHTML = `<div class="panel"><div class="empty"><div class="empty-icon">${icon("alert")}</div><h3>This page could not load</h3><p>${esc(err.message || "Unexpected error.")}</p><button type="button" class="btn btn-primary" data-retry>${icon("refresh")}Try again</button></div></div>`;
    view.querySelector("[data-retry]").addEventListener("click", route);
  }
}

hooks.unauthorized = () => {
  if (!state.auth) return;
  state.auth = false;
  state.user = null;
  state.csrf = null;
  clearTimers();
  runCleanups();
  closeAllModals();
  renderAuth("login");
  toast("Your session expired. Sign in again.", "warn");
};
hooks.reroute = () => { if (state.auth) route(); };
window.addEventListener("hashchange", () => { if (state.auth) route(); });

async function boot() {
  bindPasswordToggles(document);
  const health = api("/health", { noRedirect: true }).catch(() => null);
  const status = await api("/auth/status", { noRedirect: true }).catch(() => null);
  const h = await health;
  if (h && h.version) state.version = h.version;
  if (!status) {
    app.innerHTML = `<div class="boot"><p>Cannot reach the VPSDeck service. Check that it is running, then reload.</p></div>`;
    return;
  }
  if (status.setup_required) {
    renderAuth("setup");
    return;
  }
  if (status.authenticated) {
    state.auth = true;
    state.user = status.user;
    state.csrf = status.csrf;
    renderShell();
    route();
    return;
  }
  renderAuth("login");
}

boot();
