import { api, state } from "../runtime.js";
import {
  icon, esc, toast, setBusy, showFormError, hideFormError, bindCopyButtons, initials,
} from "../ui.js";

const ENV_SNIPPET = `# /etc/vpsdeck/vpsdeck.env
VPSDECK_ADDR=:8080
VPSDECK_DATA_DIR=/var/lib/vpsdeck
VPSDECK_WEB_ROOT=/var/www/vpsdeck
VPSDECK_CADDYFILE=/etc/caddy/Caddyfile
VPSDECK_CADDY_SITES_DIR=/etc/caddy/vpsdeck
VPSDECK_DNS_ZONES_DIR=/var/lib/bind/vpsdeck
VPSDECK_DNS_CONF_DIR=/etc/bind/vpsdeck
# VPSDECK_DRY_RUN=1   # generate configs without reloading services`;

function kvRows(s) {
  const rows = [
    ["Panel version", s.version],
    ["Listen address", s.addr],
    ["Data directory", s.data_dir],
    ["Website root", s.web_root],
    ["Caddyfile", s.caddyfile],
    ["Caddy site directory", s.caddy_sites_dir],
    ["BIND zone directory", s.dns_zones_dir],
    ["BIND config directory", s.dns_conf_dir],
    ["Mail container", s.mail_container],
    ["Dry-run mode", s.dry_run ? "enabled" : "disabled"],
    ["External site roots", s.allow_external_dirs ? "allowed" : "blocked (web root only)"],
  ];
  return rows.map(([k, v]) => `<div class="kv-row"><span class="kv-key">${esc(k)}</span><span class="kv-val">${esc(v)}</span></div>`).join("");
}

export async function render(view) {
  const s = await api("/settings");
  const u = state.user || {};
  const theme = document.documentElement.getAttribute("data-theme") === "dark" ? "dark" : "light";
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Settings</h1><p class="page-sub">Your profile, password, appearance and the server paths VPSDeck is wired to.</p></div>
    </div>
    <div class="grid-2">
      <div class="stack">
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Profile</div><div class="panel-sub">How your name appears in the panel and audit log</div></div></div>
          <div class="panel-body">
            <form id="profile-form" novalidate>
              <div class="form-error" id="profile-error" role="alert"></div>
              <div class="form-grid">
                <div class="field"><label for="pf-name">Full name</label><input class="input" id="pf-name" value="${esc(u.name || "")}" maxlength="80" autocomplete="name"></div>
                <div class="field"><label for="pf-email">Email</label><input class="input" id="pf-email" type="email" value="${esc(u.email || "")}" autocomplete="email"></div>
                <div class="field span-2"><label for="pf-username">Username</label><input class="input mono" id="pf-username" value="${esc(u.username || "")}" disabled><div class="hint">The username is fixed after setup.</div></div>
              </div>
              <div class="form-actions" style="margin-top:16px"><button type="submit" class="btn btn-primary" id="profile-save">Save profile</button></div>
            </form>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Password</div><div class="panel-sub">Use at least 12 characters. Changing it signs out your other sessions.</div></div></div>
          <div class="panel-body">
            <form id="password-form" novalidate>
              <div class="form-error" id="password-error" role="alert"></div>
              <div class="form-grid one">
                <div class="field"><label for="pw-current">Current password</label><input class="input" id="pw-current" type="password" autocomplete="current-password"></div>
                <div class="form-grid">
                  <div class="field"><label for="pw-new">New password</label><input class="input" id="pw-new" type="password" autocomplete="new-password"></div>
                  <div class="field"><label for="pw-confirm">Confirm new password</label><input class="input" id="pw-confirm" type="password" autocomplete="new-password"></div>
                </div>
              </div>
              <div class="form-actions" style="margin-top:16px"><button type="submit" class="btn btn-primary" id="password-save">Update password</button></div>
            </form>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Appearance</div><div class="panel-sub">Your choice is saved in this browser</div></div></div>
          <div class="panel-body">
            <div class="theme-choices">
              <button type="button" class="theme-choice ${theme === "light" ? "active" : ""}" data-set-theme="light"><div class="theme-preview"><div class="tp-side"></div><div class="tp-body"><i></i><i></i><i></i></div></div><b>${icon("sun")}Light</b><span>Cool mist canvas with an ink sidebar.</span></button>
              <button type="button" class="theme-choice dark ${theme === "dark" ? "active" : ""}" data-set-theme="dark"><div class="theme-preview"><div class="tp-side" style="background:#07131b"></div><div class="tp-body"><i></i><i></i><i></i></div></div><b>${icon("moon")}Dark</b><span>Low-light teal and ink for late shifts.</span></button>
            </div>
          </div>
        </section>
      </div>

      <div class="stack">
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Server paths</div><div class="panel-sub">Read-only values from the running service</div></div>${s.dry_run ? `<span class="badge badge-amber">Dry-run</span>` : `<span class="badge badge-green">Live</span>`}</div>
          <div class="panel-body"><div class="kv-list">${kvRows(s)}</div></div>
          <div class="panel-foot">${icon("info")}<span>These come from environment variables. Edit them in the service environment file and restart VPSDeck to change a path.</span></div>
        </section>
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Configuration reference</div><div class="panel-sub">Defaults used by <code>vpsdeck serve</code></div></div><button type="button" class="btn btn-sm" data-copy="${esc(ENV_SNIPPET)}">${icon("copy")}Copy</button></div>
          <div class="panel-body"><pre class="code-block" style="max-height:none">${esc(ENV_SNIPPET)}</pre></div>
        </section>
      </div>
    </div>`;

  bindCopyButtons(view);

  // Theme cards
  view.querySelectorAll("[data-set-theme]").forEach((btn) => btn.addEventListener("click", () => {
    const next = btn.dataset.setTheme;
    document.documentElement.setAttribute("data-theme", next);
    try { localStorage.setItem("vpsdeck_theme", next); } catch (err) { /* ignore */ }
    view.querySelectorAll("[data-set-theme]").forEach((b) => b.classList.toggle("active", b.dataset.setTheme === next));
    document.querySelectorAll("[data-theme-toggle]").forEach((b) => { b.innerHTML = icon(next === "dark" ? "sun" : "moon"); });
    toast(`${next === "dark" ? "Dark" : "Light"} theme applied.`, "success", 1600);
  }));

  // Profile
  const profileForm = view.querySelector("#profile-form");
  const profileErr = view.querySelector("#profile-error");
  const profileSave = view.querySelector("#profile-save");
  profileForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    hideFormError(profileErr);
    const payload = { name: view.querySelector("#pf-name").value.trim(), email: view.querySelector("#pf-email").value.trim() };
    if (!payload.name) return showFormError(profileErr, "Enter your name.");
    if (!payload.email) return showFormError(profileErr, "Enter your email address.");
    setBusy(profileSave, true, "Saving…");
    try {
      const res = await api("/auth/profile", { method: "PUT", body: payload });
      if (res.user) {
        state.user = { ...state.user, ...res.user };
        const nameEl = document.getElementById("side-user-name");
        const avEl = document.getElementById("side-avatar");
        if (nameEl) nameEl.textContent = res.user.name || res.user.username;
        if (avEl) avEl.textContent = initials(res.user.name || res.user.username);
      }
      toast(res.message || "Profile saved.");
    } catch (err) {
      showFormError(profileErr, err.message);
    } finally {
      setBusy(profileSave, false);
    }
  });

  // Password
  const pwForm = view.querySelector("#password-form");
  const pwErr = view.querySelector("#password-error");
  const pwSave = view.querySelector("#password-save");
  pwForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    hideFormError(pwErr);
    const current = view.querySelector("#pw-current").value;
    const next = view.querySelector("#pw-new").value;
    const confirm = view.querySelector("#pw-confirm").value;
    if (!current) return showFormError(pwErr, "Enter your current password.");
    if (next.length < 12) return showFormError(pwErr, "Use a new password with at least 12 characters.");
    if (next !== confirm) return showFormError(pwErr, "The new passwords do not match.");
    setBusy(pwSave, true, "Updating password…");
    try {
      const res = await api("/auth/password", { method: "POST", body: { current_password: current, new_password: next } });
      pwForm.reset();
      toast(res.message || "Password updated.");
    } catch (err) {
      showFormError(pwErr, err.message);
    } finally {
      setBusy(pwSave, false);
    }
  });
}
