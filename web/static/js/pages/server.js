import { api, setHostInfo } from "../runtime.js";
import {
  icon, esc, toast, confirmDialog, setBusy, fmtBytes, fmtUptime, relTime,
} from "../ui.js";

let data = null;
let settings = null;
let viewEl = null;

const CONTROLLABLE = new Set(["docker", "caddy", "named", "mariadb", "postgresql", "fail2ban", "ssh"]);

const SERVICE_NOTES = {
  docker: "Docker Engine powers the Docker page. Stopping it stops every container on this host.",
  caddy: "Caddy serves websites managed in VPSDeck. Restarting briefly interrupts all sites.",
  named: "BIND answers DNS for zones managed in VPSDeck.",
  mariadb: "MariaDB / MySQL databases become unavailable while stopped.",
  postgresql: "PostgreSQL databases become unavailable while stopped.",
  fail2ban: "Fail2ban blocks repeated failed login attempts.",
  ssh: "Stopping SSH will disconnect remote terminal sessions. Make sure you have console access before changing it.",
  vpsdeck: "This is the panel's own systemd service and cannot be stopped from inside VPSDeck.",
};

function serviceBadge(s) {
  if (!s.installed) return `<span class="badge">Not installed</span>`;
  const st = String(s.state || "unknown");
  const cls = st === "active" ? "badge-green" : st === "failed" ? "badge-red" : st === "activating" || st === "reloading" ? "badge-amber" : "badge";
  return `<span class="badge ${cls}"><span class="status-dot ${st === "active" ? "ok" : st === "failed" ? "bad" : "idle"}"></span>${esc(st)}</span>`;
}

function servicesHTML() {
  const list = data.services || [];
  return `<div class="table-wrap"><table class="data">
    <thead><tr><th>Service</th><th>State</th><th>Boot</th><th class="right">Actions</th></tr></thead>
    <tbody>${list.map((s) => {
      const controllable = CONTROLLABLE.has(s.name);
      let actions = `<span class="faint">—</span>`;
      if (s.name === "vpsdeck") actions = `<span class="badge badge-teal">${icon("shield")}This panel</span>`;
      else if (controllable && s.installed) {
        actions = `<div class="row-actions">
          ${s.active
            ? `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-service-action="stop" data-service="${esc(s.name)}" data-label="${esc(s.label)}" title="Stop ${esc(s.label)}" aria-label="Stop ${esc(s.label)}">${icon("stop")}</button>`
            : `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-service-action="start" data-service="${esc(s.name)}" data-label="${esc(s.label)}" title="Start ${esc(s.label)}" aria-label="Start ${esc(s.label)}">${icon("play")}</button>`}
          <button type="button" class="btn btn-sm btn-icon btn-ghost" data-service-action="restart" data-service="${esc(s.name)}" data-label="${esc(s.label)}" title="Restart ${esc(s.label)}" aria-label="Restart ${esc(s.label)}">${icon("restart")}</button>
        </div>`;
      }
      return `<tr>
        <td><div class="cell-main"><span class="tile ${s.active ? "tile-static" : ""}">${icon("wrench")}</span><div class="cell-text"><span class="cell-title">${esc(s.label)}</span><span class="cell-sub mono">${esc(s.name)}.service${s.required ? " · required" : ""}</span></div></div></td>
        <td>${serviceBadge(s)}</td>
        <td>${s.installed ? `<span class="badge badge-mono">${esc(s.enabled || "—")}</span>` : `<span class="faint">—</span>`}</td>
        <td><div class="row-actions">${actions}</div></td>
      </tr>`;
    }).join("")}</tbody>
  </table></div>`;
}

function securityHTML() {
  const sec = data.security || {};
  const item = (ic, title, value, bad = false) => `<div class="security-item">${icon(ic)}<div style="min-width:0"><b>${esc(title)}</b><span style="color:${bad ? "var(--amber)" : "var(--muted)"}">${esc(value)}</span></div></div>`;
  const rootBad = String(sec.ssh_root_login || "").toLowerCase() === "yes";
  const passBad = String(sec.ssh_password_auth || "").toLowerCase() === "yes";
  return `<div class="security-list">
    ${item("shield", "Firewall (ufw)", sec.firewall_active ? "Active — filtering inbound ports" : (sec.firewall_detail || "Inactive or not installed"), !sec.firewall_active)}
    ${item("lock", "Fail2ban", sec.fail2ban_active ? "Active — brute-force protection running" : "Not running", !sec.fail2ban_active)}
    ${item("user", "SSH root login", sec.ssh_root_login || "not set", rootBad)}
    ${item("key", "SSH password auth", sec.ssh_password_auth || "not set", passBad)}
  </div>
  <div class="form-note" style="margin-top:11px">Read-only checks from ufw, fail2ban-client and <code>/etc/ssh/sshd_config</code>. Change firewall and SSH rules directly on the host.</div>`;
}

function integrationsHTML() {
  return `<div class="service-list">${(data.integrations || []).map((x) => `<div class="service-row"><span class="status-dot ${x.available ? "ok" : "idle"}"></span><b>${esc(x.label)}</b><span class="service-meta mono" title="${esc(x.detail || "")}">${esc(x.detail || "")}</span></div>`).join("")}</div>`;
}

function bodyHTML() {
  const h = data.host;
  const s = settings || {};
  return `<div class="grid-2">
      <section class="panel">
        <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Machine</div><div class="panel-sub">Hardware and operating system facts for ${esc(h.hostname)}</div></div></div>
        <div class="panel-body"><div class="machine-grid">
          <div class="machine-fact"><span>Hostname</span><b>${esc(h.hostname)}</b></div>
          <div class="machine-fact"><span>Operating system</span><b>${esc(h.os || "—")}</b></div>
          <div class="machine-fact"><span>Kernel</span><b class="mono">${esc(h.kernel || "—")}</b></div>
          <div class="machine-fact"><span>Architecture</span><b class="mono">${esc(h.arch || "—")}</b></div>
          <div class="machine-fact"><span>CPU</span><b>${esc(h.cpu_model || "—")}</b></div>
          <div class="machine-fact"><span>Cores</span><b>${esc(h.cpu_cores)} threads</b></div>
          <div class="machine-fact"><span>Memory</span><b>${esc(fmtBytes(h.mem_total))} · ${esc(fmtBytes(h.mem_available))} free</b></div>
          <div class="machine-fact"><span>Disk</span><b>${esc(fmtBytes(h.disk_used))} used of ${esc(fmtBytes(h.disk_total))}</b></div>
          <div class="machine-fact"><span>Uptime</span><b>${esc(fmtUptime(h.uptime))}</b></div>
          <div class="machine-fact"><span>IPv4</span><b class="mono">${esc(h.ipv4 || "—")}</b></div>
          <div class="machine-fact"><span>IPv6</span><b class="mono">${esc(h.ipv6 || "—")}</b></div>
          <div class="machine-fact"><span>Timezone</span><b>${esc(h.timezone || "—")}</b></div>
        </div></div>
      </section>
      <section class="panel">
        <div class="panel-head"><div class="panel-title-row"><div class="panel-title">VPSDeck runtime</div><div class="panel-sub">Version, paths and integration settings</div></div></div>
        <div class="panel-body"><div class="kv-list">
          <div class="kv-row"><span class="kv-key">Panel version</span><span class="kv-val">${esc(data.version)}</span></div>
          <div class="kv-row"><span class="kv-key">Go runtime</span><span class="kv-val">${esc(data.go_version || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">Process started</span><span class="kv-val">${esc(relTime(data.started_at))}</span></div>
          <div class="kv-row"><span class="kv-key">Mode</span><span class="kv-val">${data.dry_run ? "dry-run (no live reloads)" : "live"}</span></div>
          <div class="kv-row"><span class="kv-key">Data directory</span><span class="kv-val">${esc(s.data_dir || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">Website root</span><span class="kv-val">${esc(s.web_root || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">Caddyfile</span><span class="kv-val">${esc(s.caddyfile || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">Caddy site dir</span><span class="kv-val">${esc(s.caddy_sites_dir || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">BIND zone dir</span><span class="kv-val">${esc(s.dns_zones_dir || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">BIND conf dir</span><span class="kv-val">${esc(s.dns_conf_dir || "—")}</span></div>
          <div class="kv-row"><span class="kv-key">Mail container</span><span class="kv-val">${esc(s.mail_container || "—")}</span></div>
        </div></div>
      </section>
    </div>

    <section class="panel section">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">System services</div><div class="panel-sub">Start, stop and restart the systemd units VPSDeck integrates with. Actions run through <code>systemctl</code>.</div></div></div>
      <div id="services-body">${servicesHTML()}</div>
    </section>

    <div class="grid-2 section">
      <section class="panel">
        <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Security posture</div><div class="panel-sub">A quick read-only look at host protections</div></div></div>
        <div class="panel-body">${securityHTML()}</div>
      </section>
      <section class="panel">
        <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Integrations</div><div class="panel-sub">Tools VPSDeck detected on this server</div></div></div>
        <div id="integrations-body">${integrationsHTML()}</div>
      </section>
    </div>`;
}

async function reload() {
  const [srv, st] = await Promise.all([api("/server"), api("/settings")]);
  data = srv;
  settings = st;
  setHostInfo(data.host);
  viewEl.querySelector("#server-body").innerHTML = bodyHTML();
}

async function serviceAction(name, action, label, btn) {
  const note = SERVICE_NOTES[name] || "";
  if (action === "stop" || action === "restart") {
    const ok = await confirmDialog({
      title: `${action === "stop" ? "Stop" : "Restart"} ${label}?`,
      message: `<strong>${esc(label)}</strong> will be ${action === "stop" ? "stopped" : "restarted"} with <code>systemctl ${action} ${esc(name)}</code>.${note ? ` ${esc(note)}` : ""}`,
      confirmText: `${action === "stop" ? "Stop" : "Restart"} service`,
      danger: action === "stop",
    });
    if (!ok) return;
  }
  setBusy(btn, true, "");
  try {
    const res = await api(`/server/services/${encodeURIComponent(name)}/${action}`, { method: "POST" });
    toast(res.message || `Service ${action} requested.`);
    data.services = res.services || data.services;
    const sb = viewEl.querySelector("#services-body");
    if (sb) sb.innerHTML = servicesHTML();
  } catch (err) {
    toast(err.message, "error");
    if (btn) setBusy(btn, false);
  }
}

export async function render(view) {
  viewEl = view;
  [data, settings] = await Promise.all([api("/server"), api("/settings")]);
  setHostInfo(data.host);
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Server</h1><p class="page-sub">Host facts, systemd service control, security checks and the tools VPSDeck is connected to.</p></div>
      <div class="page-actions"><button type="button" class="btn" data-refresh-server>${icon("refresh")}Refresh</button></div>
    </div>
    <div id="server-body">${bodyHTML()}</div>`;
  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-refresh-server]")) {
      setBusy(btn, true, "Refreshing…");
      try { await reload(); } catch (err) { toast(err.message, "error"); } finally { setBusy(btn, false); }
      return;
    }
    if (btn.matches("[data-service-action]")) {
      await serviceAction(btn.dataset.service, btn.dataset.serviceAction, btn.dataset.label, btn);
    }
  });
}
