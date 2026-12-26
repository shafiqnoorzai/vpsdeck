import { api, state, setHostInfo, addTimer, navigate } from "../runtime.js";
import { icon, esc, fmtBytes, fmtUptime, relTime, fmtDateTime, actionLabel, toast, setBusy, confirmDialog } from "../ui.js";

let updateInfo = null;
let updateError = "";
let updatePhase = "";

const GAUGE_COLORS = { cpu: "#32b3a6", memory: "#ff8a66", disk: "#f0c070" };
const GAUGE_R = 44;
const GAUGE_C = 2 * Math.PI * GAUGE_R;

function clampPercent(v) {
  v = Number(v) || 0;
  return Math.max(0, Math.min(100, v));
}

function gaugeMarkup(key, label, value, sub) {
  const v = clampPercent(value);
  const dash = (v / 100) * GAUGE_C;
  return `<div class="gauge" data-gauge="${key}">
    <div class="gauge-ring">
      <svg viewBox="0 0 112 112" aria-hidden="true"><circle class="gauge-track" cx="56" cy="56" r="${GAUGE_R}"/><circle class="gauge-fill" cx="56" cy="56" r="${GAUGE_R}" stroke-dasharray="${dash.toFixed(1)} ${GAUGE_C.toFixed(1)}" style="--gc:${GAUGE_COLORS[key]}"/></svg>
      <div class="gauge-center"><b><span data-gauge-val="${key}">${Math.round(v)}</span><small>%</small></b></div>
    </div>
    <div class="gauge-label">${label}</div>
    <div class="gauge-sub" data-gauge-sub="${key}">${esc(sub)}</div>
  </div>`;
}

function heroSub(host) {
  const parts = [];
  if (host.ipv4) parts.push(`<span class="mono">${esc(host.ipv4)}</span>`);
  if (host.cpu_cores) parts.push(`${host.cpu_cores} vCPU`);
  if (host.mem_total) parts.push(`${fmtBytes(host.mem_total)} RAM`);
  parts.push(`up ${fmtUptime(host.uptime)}`);
  return parts.join(" · ");
}

function heroLoad(host) {
  return `<div><span>Load 1m</span><b>${Number(host.load1 || 0).toFixed(2)}</b></div>
    <div><span>Load 5m</span><b>${Number(host.load5 || 0).toFixed(2)}</b></div>
    <div><span>Load 15m</span><b>${Number(host.load15 || 0).toFixed(2)}</b></div>
    <div><span>Kernel</span><b>${esc(host.kernel || "—")}</b></div>`;
}

function gaugeSubs(d) {
  const h = d.host, m = d.metrics;
  return {
    cpu: `${h.cpu_cores} vCPU · ${h.cpu_model || h.arch}`.slice(0, 46),
    memory: `${fmtBytes(h.mem_total - h.mem_available)} of ${fmtBytes(h.mem_total)}`,
    disk: `${fmtBytes(h.disk_used)} of ${fmtBytes(h.disk_total)}`,
  };
}

function countStrip(d) {
  const c = d.counts;
  return `<div class="count-item"><div class="count-icon teal">${icon("globe")}</div><div><div class="count-val">${c.sites}</div><div class="count-label">Websites</div></div></div>
    <div class="count-item"><div class="count-icon coral">${icon("network")}</div><div><div class="count-val">${c.domains}</div><div class="count-label">Domains · ${c.dns_records} DNS records</div></div></div>
    <div class="count-item"><div class="count-icon blue">${icon("box")}</div><div><div class="count-val">${c.containers_running}<small> / ${c.containers_total}</small></div><div class="count-label">Containers running</div></div></div>
    <div class="count-item"><div class="count-icon violet">${icon("mail")}</div><div><div class="count-val">${c.mailboxes}</div><div class="count-label">Mailboxes</div></div></div>
    <div class="count-item"><div class="count-icon amber">${icon("archive")}</div><div><div class="count-val">${c.backups}</div><div class="count-label">Backups</div></div></div>`;
}

function usageBody(d) {
  const h = d.host || {}, u = d.usage || {};
  const memTotal = Number(u.memory_total || h.mem_total || 0);
  const memUsed = Number(u.memory_used != null ? u.memory_used : Math.max(0, (h.mem_total || 0) - (h.mem_available || 0)));
  const memPct = clampPercent(u.memory_percent != null ? u.memory_percent : d.metrics?.memory);
  const cpuPct = clampPercent(d.metrics?.cpu);
  const swapTotal = Number(u.swap_total || h.swap_total || 0);
  const swapUsed = Number(u.swap_used != null ? u.swap_used : Math.max(0, (h.swap_total || 0) - (h.swap_free || 0)));
  const swapPct = clampPercent(u.swap_percent != null ? u.swap_percent : (swapTotal ? (swapUsed / swapTotal) * 100 : 0));
  const diskTotal = Number(u.disk_total || h.disk_total || 0);
  const diskUsed = Number(u.disk_used || h.disk_used || 0);
  const diskPct = clampPercent(u.disk_percent != null ? u.disk_percent : d.metrics?.disk);
  const load1 = Number(u.load1 ?? h.load1 ?? 0), load5 = Number(u.load5 ?? h.load5 ?? 0), load15 = Number(u.load15 ?? h.load15 ?? 0);
  const row = (key, label, pct, main, sub) => `<div class="usage-row" data-usage="${key}">
      <div class="usage-top"><span class="usage-label">${label}</span><b class="usage-pct mono">${pct.toFixed(1)}%</b></div>
      <div class="usage-bar ${key}"><span style="width:${pct.toFixed(1)}%"></span></div>
      <div class="usage-main" title="${esc(main)}">${esc(main)}</div>
      <div class="usage-sub" title="${esc(sub)}">${esc(sub)}</div>
    </div>`;
  const swapLabel = u.zram ? "Swap / zram" : "Swap";
  const swapMain = swapTotal ? `${fmtBytes(swapUsed)} used` : "No swap configured";
  const swapSub = swapTotal
    ? `${fmtBytes(swapTotal)} total${u.zram ? ` · ${u.zram_device || "zram"} ${u.zram_algorithm || ""}`.trimEnd() : ""}`
    : "zram or swap not enabled";
  return row("cpu", "CPU", cpuPct, `${h.cpu_cores || u.cpu_cores || "—"} vCPU · load ${load1.toFixed(2)} / ${load5.toFixed(2)} / ${load15.toFixed(2)}`, `up ${fmtUptime(u.uptime ?? h.uptime ?? 0)}`)
    + row("memory", "Memory", memPct, `${fmtBytes(memUsed)} used`, `${fmtBytes(memTotal)} total · ${fmtBytes(Math.max(0, memTotal - memUsed))} available`)
    + row("swap", swapLabel, swapPct, swapMain, swapSub)
    + row("disk", "Disk", diskPct, `${fmtBytes(diskUsed)} used`, `${fmtBytes(diskTotal)} total · ${fmtBytes(Math.max(0, diskTotal - diskUsed))} free`);
}

function chartSVG(history) {
  const H = 196, W = 640, L = 36, R = 14, T = 14, B = 26;
  const pts = (history || []).slice(-360);
  if (pts.length < 2) {
    return `<div class="chart-empty">Collecting samples… resource history appears after a few seconds.</div>`;
  }
  const x0 = pts[0].ts, x1 = pts[pts.length - 1].ts;
  const span = Math.max(1, x1 - x0);
  const xAt = (ts) => L + ((ts - x0) / span) * (W - L - R);
  const yAt = (v) => T + (1 - clampPercent(v) / 100) * (H - T - B);
  const line = (key) => pts.map((p, i) => `${i === 0 ? "M" : "L"}${xAt(p.ts).toFixed(1)},${yAt(p[key]).toFixed(1)}`).join(" ");
  const area = (key) => `${line(key)} L${xAt(x1).toFixed(1)},${H - B} L${xAt(x0).toFixed(1)},${H - B} Z`;
  const cpuLast = pts[pts.length - 1].cpu, memLast = pts[pts.length - 1].memory;
  const grid = [0, 25, 50, 75, 100].map((v) => `<line x1="${L}" x2="${W - R}" y1="${yAt(v)}" y2="${yAt(v)}" stroke="var(--line)" stroke-width="1" stroke-dasharray="${v === 0 ? "0" : "3 5"}"/><text x="${L - 8}" y="${yAt(v) + 3.5}" text-anchor="end" font-size="10" font-family="var(--font-mono)" fill="var(--muted)">${v}</text>`).join("");
  const axisLabel = (ts, anchor) => {
    const d = new Date(ts * 1000);
    const opts = span < 600
      ? { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false }
      : span < 86400
        ? { hour: "2-digit", minute: "2-digit", hour12: false }
        : { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false };
    return `<text x="${xAt(ts)}" y="${H - 7}" text-anchor="${anchor}" font-size="10" font-family="var(--font-mono)" fill="var(--muted)">${new Intl.DateTimeFormat(undefined, opts).format(d)}</text>`;
  };
  const mid = pts[Math.floor(pts.length / 2)];
  return `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="CPU and memory usage history chart" preserveAspectRatio="none">
    <defs>
      <linearGradient id="cpuArea" x1="0" x2="0" y1="0" y2="1"><stop offset="0%" stop-color="#16837a" stop-opacity="0.28"/><stop offset="100%" stop-color="#16837a" stop-opacity="0"/></linearGradient>
      <linearGradient id="memArea" x1="0" x2="0" y1="0" y2="1"><stop offset="0%" stop-color="#df5b35" stop-opacity="0.18"/><stop offset="100%" stop-color="#df5b35" stop-opacity="0"/></linearGradient>
    </defs>
    ${grid}
    <path d="${area("memory")}" fill="url(#memArea)"/>
    <path d="${area("cpu")}" fill="url(#cpuArea)"/>
    <path d="${line("memory")}" fill="none" stroke="#df5b35" stroke-width="2.1" stroke-linejoin="round" stroke-linecap="round"/>
    <path d="${line("cpu")}" fill="none" stroke="#16837a" stroke-width="2.4" stroke-linejoin="round" stroke-linecap="round"/>
    <circle cx="${xAt(x1)}" cy="${yAt(memLast)}" r="3.4" fill="#df5b35" stroke="var(--surface)" stroke-width="2"/>
    <circle cx="${xAt(x1)}" cy="${yAt(cpuLast)}" r="3.6" fill="#16837a" stroke="var(--surface)" stroke-width="2"/>
    ${axisLabel(x0, "start")}${axisLabel(mid.ts, "middle")}${axisLabel(x1, "end")}
  </svg>`;
}

function chartLegend(d) {
  const m = d.metrics;
  return `<span><i class="legend-dot" style="background:#16837a"></i>CPU <b class="mono">${Number(m.cpu).toFixed(1)}%</b></span><span><i class="legend-dot" style="background:#df5b35"></i>Memory <b class="mono">${Number(m.memory).toFixed(1)}%</b></span><span class="muted">${(d.history || []).length} samples · 5s interval</span>`;
}

function servicesBody(d) {
  const list = (d.services || []).filter((s) => (s.installed || s.required) && !(s.name === "vpsdeck" && !s.installed)).slice(0, 8);
  if (list.length === 0) return `<div class="service-row muted">No managed services found.</div>`;
  return list.map((s) => {
    const dot = !s.installed ? "idle" : s.active ? "ok" : "bad";
    const meta = !s.installed ? "Not installed" : s.active ? "Running" : s.state || "Inactive";
    return `<div class="service-row"><span class="status-dot ${dot}"></span><b>${esc(s.label)}</b><span class="service-meta">${esc(meta)}</span></div>`;
  }).join("");
}

function activityBody(d) {
  const items = d.recent_activity || [];
  if (items.length === 0) return `<div class="activity-item"><div class="activity-body"><b>No activity yet</b><span>Actions you take will show up here.</span></div></div>`;
  return items.map((a) => `<div class="activity-item"><span class="activity-dot ${a.status === "failed" ? "failed" : ""}"></span><div class="activity-body"><b>${esc(actionLabel(a.action))}${a.target ? ` <span class="muted" style="font-weight:500">${esc(a.target)}</span>` : ""}</b><span>${esc(a.detail || (a.status === "failed" ? "Failed" : "Completed"))}</span></div><span class="activity-time">${esc(relTime(a.created_at))}</span></div>`).join("");
}

function paintGauges(view, d) {
  const m = d.metrics, subs = gaugeSubs(d);
  for (const key of ["cpu", "memory", "disk"]) {
    const el = view.querySelector(`[data-gauge="${key}"]`);
    if (!el) continue;
    const v = clampPercent(m[key]);
    const fill = el.querySelector(".gauge-fill");
    fill.setAttribute("stroke-dasharray", `${((v / 100) * GAUGE_C).toFixed(1)} ${GAUGE_C.toFixed(1)}`);
    el.querySelector("[data-gauge-val]").textContent = Math.round(v);
    el.querySelector("[data-gauge-sub]").textContent = subs[key];
  }
}

function paint(view, d, full = true) {
  setHostInfo(d.host);
  const host = d.host;
  const requiredDown = (d.services || []).filter((s) => s.required && s.installed && !s.active).length;
  const subEl = view.querySelector("#dash-sub");
  if (subEl) subEl.textContent = requiredDown === 0 ? `Everything required is running on ${host.hostname}. Pick up where you left off or start something new.` : `${requiredDown} required service${requiredDown === 1 ? " is" : "s are"} not running on ${host.hostname}. Open Server to take a look.`;
  if (!full) {
    paintGauges(view, d);
    const subs = gaugeSubs(d);
    view.querySelector("#hero-sub").innerHTML = heroSub(host);
    view.querySelector("#hero-load").innerHTML = heroLoad(host);
    view.querySelector("#count-strip").innerHTML = countStrip(d);
    const usageEl = view.querySelector("#sys-usage-body");
    if (usageEl) usageEl.innerHTML = usageBody(d);
    view.querySelector("#chart-body").innerHTML = chartSVG(d.history);
    view.querySelector("#chart-legend").innerHTML = chartLegend(d);
    view.querySelector("#services-body").innerHTML = servicesBody(d);
    view.querySelector("#activity-body").innerHTML = activityBody(d);
    void subs;
  }
}

function heroMarkup(d) {
  const host = d.host, subs = gaugeSubs(d);
  return `<section class="hero">
    <div class="hero-copy">
      <div class="hero-eyebrow"><span class="pulse-dot"></span>${esc(host.os || "Linux")} · kernel ${esc(host.kernel || "—")}</div>
      <h2 class="hero-host">${esc(host.hostname)}</h2>
      <div class="hero-sub" id="hero-sub">${heroSub(host)}</div>
      <div class="hero-actions">
        <button type="button" class="btn btn-primary" data-quick="websites">${icon("plus")}New website</button>
        <button type="button" class="btn btn-glass" data-quick="docker">${icon("box")}Run a container</button>
        <button type="button" class="btn btn-glass" data-quick="databases">${icon("database")}New database</button>
        <button type="button" class="btn btn-glass" data-quick="email">${icon("mail")}Set up mail</button>
      </div>
      <div class="hero-load" id="hero-load">${heroLoad(host)}</div>
    </div>
    <div class="hero-gauges" id="hero-gauges">
      ${gaugeMarkup("cpu", "CPU", d.metrics.cpu, subs.cpu)}
      ${gaugeMarkup("memory", "Memory", d.metrics.memory, subs.memory)}
      ${gaugeMarkup("disk", "Disk", d.metrics.disk, subs.disk)}
    </div>
  </section>`;
}

function quickBody() {
  return `<div class="quick-list">
    <button type="button" class="quick-item" data-quick="websites"><span class="quick-icon">${icon("globe")}</span><span><b>New website</b><span>Static, PHP or proxy</span></span></button>
    <button type="button" class="quick-item" data-quick="docker"><span class="quick-icon">${icon("box")}</span><span><b>Run container</b><span>From any Docker image</span></span></button>
    <button type="button" class="quick-item" data-quick="domains"><span class="quick-icon">${icon("network")}</span><span><b>Add domain</b><span>Track DNS and expiry</span></span></button>
    <button type="button" class="quick-item" data-quick="backups"><span class="quick-icon">${icon("archive")}</span><span><b>Create backup</b><span>Site files or panel state</span></span></button>
  </div>`;
}

function updatePanelHTML() {
  if (updatePhase === "applying") {
    return `<div class="update-row"><span class="status-dot warn"></span><div><b>Installing update…</b><span>Downloading the official release and verifying its SHA-256 checksum.</span></div></div>`;
  }
  if (updatePhase === "restarting") {
    return `<div class="update-row"><span class="status-dot warn"></span><div><b>Restarting VPSDeck…</b><span>Waiting for v${esc(updateInfo?.latest || "the new version")} to come back online.</span></div></div>`;
  }
  if (updateError) {
    return `<div class="update-row"><span class="status-dot bad"></span><div><b>Could not check for updates</b><span>${esc(updateError)}</span></div></div><button type="button" class="btn btn-sm" data-update-check style="margin-top:10px">${icon("refresh")}Try again</button>`;
  }
  if (!updateInfo) {
    return `<div class="update-row"><span class="status-dot idle"></span><div><b>Checking for updates…</b><span>Talking to GitHub releases.</span></div></div>`;
  }
  const i = updateInfo;
  if (i.update_available) {
    return `<div class="update-row"><span class="status-dot warn"></span><div><b>Update available: v${esc(i.latest)}</b><span>You are running v${esc(i.current)}${i.published_at ? " · published " + esc(String(i.published_at).slice(0, 10)) : ""}</span></div></div>
      <div class="row wrap" style="margin-top:11px;gap:7px">
        <button type="button" class="btn btn-primary btn-sm" data-update-apply ${i.can_update ? "" : "disabled"}>${icon("download")}Update to v${esc(i.latest)}</button>
        ${i.release_url ? `<a class="btn btn-sm" href="${esc(i.release_url)}" target="_blank" rel="noopener">${icon("external")}Release notes</a>` : ""}
      </div>
      <p class="form-note" style="margin-top:9px">${i.can_update ? "Downloads the official release, verifies its checksum and restarts the panel automatically. Your sites and data are not touched." : esc(i.reason || "Self-update is not available on this server.")}</p>`;
  }
  return `<div class="update-row"><span class="status-dot ok"></span><div><b>VPSDeck v${esc(i.current)} is up to date</b><span>Latest release v${esc(i.latest)} · checked ${esc(relTime(i.checked_at))}</span></div></div>
    <button type="button" class="btn btn-sm" data-update-check style="margin-top:10px">${icon("refresh")}Check for updates</button>`;
}

function paintUpdatePanel(view) {
  const body = view.querySelector("#update-body");
  if (body) body.innerHTML = updatePanelHTML();
}

async function loadUpdateInfo(view, force = false) {
  try {
    updateInfo = await api("/update/check" + (force ? "?force=1" : ""));
    updateError = "";
  } catch (err) {
    updateError = err.message || "GitHub could not be reached.";
  }
  if (view.isConnected) paintUpdatePanel(view);
}

function sleep(ms) { return new Promise((resolve) => setTimeout(resolve, ms)); }

async function waitForUpdatedVersion(view, target) {
  const deadline = Date.now() + 60000;
  while (Date.now() < deadline) {
    await sleep(900);
    try {
      const res = await fetch("/api/health", { cache: "no-store" });
      if (res.ok) {
        const health = await res.json();
        if (health.version === target) {
          toast(`VPSDeck updated to v${target}. Reloading…`, "success");
          setTimeout(() => location.reload(), 700);
          return;
        }
      }
    } catch (_) { /* the server is briefly restarting */ }
  }
  updatePhase = "";
  updateError = `The update was installed but the panel did not report v${target} within 60 seconds. Refresh this page or check the service logs.`;
  if (view.isConnected) paintUpdatePanel(view);
}

async function applyPanelUpdate(view) {
  const i = updateInfo;
  if (!i || !i.update_available) return;
  const ok = await confirmDialog({
    title: "Update VPSDeck?",
    message: `Download and install <strong>VPSDeck v${esc(i.latest)}</strong>? The panel will restart automatically and reconnect. Websites, databases, email and settings are not changed.`,
    confirmText: `Update to v${i.latest}`,
  });
  if (!ok) return;
  updatePhase = "applying";
  updateError = "";
  paintUpdatePanel(view);
  try {
    const res = await api("/update/apply", { method: "POST", body: {} });
    updatePhase = "restarting";
    if (res && res.version && updateInfo) updateInfo.latest = res.version;
    paintUpdatePanel(view);
    await waitForUpdatedVersion(view, (res && res.version) || i.latest);
  } catch (err) {
    updatePhase = "";
    updateError = err.message || "Update failed.";
    paintUpdatePanel(view);
    toast(err.message || "Update failed.", "error");
  }
}

export async function render(view, query) {
  let data;
  try {
    data = await api("/dashboard");
  } catch (err) {
    throw err;
  }
  const first = (state.user?.name || state.user?.username || "there").split(/\s+/)[0];
  const hour = new Date().getHours();
  const greet = hour < 12 ? "Good morning" : hour < 18 ? "Good afternoon" : "Good evening";
  const host = data.host;
  view.innerHTML = `
    <div class="page-head">
      <div><h1>${esc(greet)}, ${esc(first)}</h1><p class="page-sub" id="dash-sub"></p></div>
      <div class="page-actions"><button type="button" class="btn" data-refresh>${icon("refresh")}Refresh</button></div>
    </div>
    ${heroMarkup(data)}
    <div class="count-strip" id="count-strip">${countStrip(data)}</div>
    <section class="panel usage-panel">
      <div class="panel-head">
        <div class="panel-title-row"><div class="panel-title">System usage</div><div class="panel-sub">Live CPU, memory, swap/zram and disk · refreshed every 5 seconds</div></div>
        <div class="row" style="gap:8px;align-items:center">
          <span class="badge badge-mono">${esc(data.host.hostname || "")}</span>
          <button type="button" class="btn btn-sm" data-clear-cache title="Drop Linux page/slab cache, clear update cache and reload PHP-FPM to reset OPcache">${icon("trash")}Clear cache</button>
        </div>
      </div>
      <div class="panel-body"><div class="sys-usage" id="sys-usage-body">${usageBody(data)}</div></div>
    </section>
    <div class="dash-grid">
      <div class="dash-main">
        <section class="panel">
          <div class="panel-head">
            <div class="panel-title-row"><div class="panel-title">Resource history</div><div class="panel-sub">CPU and memory over the last 30 minutes</div></div>
            <div class="chart-legend" id="chart-legend">${chartLegend(data)}</div>
          </div>
          <div class="panel-body">
            <div class="chart-box" id="chart-body">${chartSVG(data.history)}</div>
          </div>
        </section>
        <div class="grid-2">
          <section class="panel">
            <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Quick actions</div><div class="panel-sub">Common jobs, one click away</div></div></div>
            <div class="panel-body">${quickBody()}</div>
          </section>
          <section class="panel">
            <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Machine</div><div class="panel-sub">Facts about this host</div></div></div>
            <div class="panel-body">
              <div class="fact-list">
                <div class="fact-row"><span>Operating system</span><b title="${esc(host.os)}">${esc(host.os || "—")}</b></div>
                <div class="fact-row"><span>Processor</span><b title="${esc(host.cpu_model || "")}">${esc(host.cpu_model || "—")}</b></div>
                <div class="fact-row"><span>IPv4 address</span><b class="mono">${esc(host.ipv4 || "—")}</b></div>
                <div class="fact-row"><span>IPv6 address</span><b class="mono">${esc(host.ipv6 || "—")}</b></div>
                <div class="fact-row"><span>Timezone</span><b>${esc(host.timezone || "—")}</b></div>
                <div class="fact-row"><span>Uptime</span><b>${esc(fmtUptime(host.uptime))}</b></div>
              </div>
            </div>
            <div class="panel-foot"><a class="text-link" href="#/server">Open server details ${icon("arrowRight")}</a></div>
          </section>
        </div>
      </div>
      <aside class="dash-side">
        <section class="panel" id="update-panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">VPSDeck updates</div><div class="panel-sub">Control panel version</div></div>${state.version ? `<span class="badge badge-mono" title="Installed version">v${esc(state.version)}</span>` : ""}</div>
          <div class="panel-body" id="update-body">${updatePanelHTML()}</div>
        </section>
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Services</div><div class="panel-sub">Systemd units VPSDeck works with</div></div><a class="btn btn-sm btn-ghost" href="#/server">Manage</a></div>
          <div class="service-list" id="services-body">${servicesBody(data)}</div>
        </section>
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Recent activity</div><div class="panel-sub">Latest changes on this server</div></div><a class="btn btn-sm btn-ghost" href="#/activity">View all</a></div>
          <div class="activity-list" id="activity-body">${activityBody(data)}</div>
        </section>
      </aside>
    </div>`;

  updateInfo = null;
  updateError = "";
  updatePhase = "";
  paint(view, data, true);
  loadUpdateInfo(view, false);

  view.addEventListener("click", async (e) => {
    const updateCheck = e.target.closest("[data-update-check]");
    if (updateCheck) {
      setBusy(updateCheck, true, "Checking…");
      updateError = "";
      await loadUpdateInfo(view, true);
      return;
    }
    if (e.target.closest("[data-update-apply]")) {
      await applyPanelUpdate(view);
      return;
    }
    const clearCache = e.target.closest("[data-clear-cache]");
    if (clearCache) {
      const ok = await confirmDialog({
        title: "Clear system cache?",
        message: "Free reclaimable Linux page cache and slab, clear VPSDeck's cached update check, and gracefully reload PHP-FPM to reset OPcache. Running websites and containers are not stopped.",
        confirmText: "Clear cache",
      });
      if (!ok) return;
      setBusy(clearCache, true, "Clearing…");
      try {
        const res = await api("/cache/clear", { method: "POST", body: {} });
        toast(res.message || "Cache cleared.", "success");
        data = await api("/dashboard");
        paint(view, data, false);
      } catch (err) {
        toast(err.message || "Could not clear cache.", "error");
      } finally {
        setBusy(clearCache, false);
      }
      return;
    }
    const quick = e.target.closest("[data-quick]");
    if (quick) {
      const dest = quick.dataset.quick;
      if (dest === "backups") navigate("backups?new=1");
      else if (dest === "databases") navigate("databases?new=1");
      else if (dest === "email") navigate("email");
      else navigate(`${dest}?new=1`);
      return;
    }
    const refresh = e.target.closest("[data-refresh]");
    if (refresh) {
      setBusy(refresh, true, "Refreshing…");
      try {
        data = await api("/dashboard");
        paint(view, data, false);
        toast("Dashboard refreshed.", "success", 1600);
      } catch (err) {
        toast(err.message, "error");
      } finally {
        setBusy(refresh, false);
      }
    }
  });

  addTimer(setInterval(async () => {
    if (!view.isConnected || document.hidden) return;
    try {
      data = await api("/dashboard");
      paint(view, data, false);
    } catch (err) { /* polling is best-effort */ }
  }, 10000));
}
