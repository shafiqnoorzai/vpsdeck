import { api, state, replacePath } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, bindCopyButtons, fmtBytes, fmtDateTime, listInput, splitArgs,
} from "../ui.js";

let data = null;
let viewEl = null;
let tab = "containers";
let openedNew = false;

const STATE_CLASS = { running: "running", exited: "exited", created: "created", paused: "paused", restarting: "restarting", dead: "dead" };

function clamp(v) { return Math.max(0, Math.min(100, Number(v) || 0)); }

function shortId(id) { return String(id || "").slice(0, 12); }

function statusBadge(status) {
  const s = String(status || "").toLowerCase();
  if (s.includes("running")) return `<span class="badge badge-green">${icon("play")}${esc(status)}</span>`;
  if (s.includes("exited") || s.includes("stopped")) return `<span class="badge badge-amber">${esc(status)}</span>`;
  if (s.includes("not created")) return `<span class="badge">${esc(status)}</span>`;
  return `<span class="badge badge-blue">${esc(status)}</span>`;
}

function summaryHTML() {
  const c = data.containers || [], stacks = data.compose || [];
  const running = c.filter((x) => x.state === "running").length;
  const managed = stacks.filter((s) => s.managed).length;
  return `<div class="count-item"><div class="count-icon blue">${icon("box")}</div><div><div class="count-val">${running}<small> / ${c.length}</small></div><div class="count-label">Containers running</div></div></div>
    <div class="count-item"><div class="count-icon teal">${icon("layers")}</div><div><div class="count-val">${stacks.length}</div><div class="count-label">Compose stacks · ${managed} managed</div></div></div>
    <div class="count-item"><div class="count-icon amber">${icon("file")}</div><div><div class="count-val">${(data.images || []).length}</div><div class="count-label">Local images</div></div></div>
    <div class="count-item"><div class="count-icon violet">${icon("archive")}</div><div><div class="count-val">${(data.volumes || []).length}</div><div class="count-label">Volumes</div></div></div>
    <div class="count-item"><div class="count-icon coral">${icon("network")}</div><div><div class="count-val">${(data.networks || []).length}</div><div class="count-label">Networks</div></div></div>`;
}

function tabsHTML() {
  const defs = [
    ["containers", "Containers", "box", (data.containers || []).length],
    ["compose", "Compose", "layers", (data.compose || []).length],
    ["images", "Images", "file", (data.images || []).length],
    ["volumes", "Volumes", "archive", (data.volumes || []).length],
    ["networks", "Networks", "network", (data.networks || []).length],
  ];
  return defs.map(([k, label, ic, n]) => `<button type="button" class="tab ${tab === k ? "active" : ""}" data-dtab="${k}">${icon(ic)}${label}<em>${n}</em></button>`).join("");
}

function containerActionsHTML(c) {
  const ref = encodeURIComponent(c.id || c.name);
  const stateCls = STATE_CLASS[c.state] || "exited";
  let lifecycle = "";
  if (c.state === "running") {
    lifecycle = `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-cact="stop" data-ref="${esc(ref)}" title="Stop container" aria-label="Stop ${esc(c.name)}">${icon("stop")}</button>
      <button type="button" class="btn btn-sm btn-icon btn-ghost" data-cact="restart" data-ref="${esc(ref)}" title="Restart container" aria-label="Restart ${esc(c.name)}">${icon("restart")}</button>`;
  } else if (c.state === "paused") {
    lifecycle = `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-cact="unpause" data-ref="${esc(ref)}" title="Resume container" aria-label="Resume ${esc(c.name)}">${icon("play")}</button>`;
  } else {
    lifecycle = `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-cact="start" data-ref="${esc(ref)}" title="Start container" aria-label="Start ${esc(c.name)}">${icon("play")}</button>`;
  }
  return `${lifecycle}
    <button type="button" class="btn btn-sm btn-icon btn-ghost" data-clogs="${esc(c.id || c.name)}" title="View logs" aria-label="View logs for ${esc(c.name)}">${icon("terminal")}</button>
    <button type="button" class="btn btn-sm btn-icon btn-ghost" data-cdel="${esc(c.id || c.name)}" title="Remove container" aria-label="Remove ${esc(c.name)}" style="color:var(--red)">${icon("trash")}</button>`;
}

function containersHTML() {
  const list = data.containers || [];
  if (list.length === 0) {
    return `<div class="panel"><div class="empty"><div class="empty-icon">${icon("box")}</div><h3>No containers yet</h3><p>Run a container from any public or private image, or deploy a Compose stack. Pulled images are cached locally by Docker.</p><div class="row"><button type="button" class="btn btn-primary" data-new-container>${icon("plus")}Run container</button><button type="button" class="btn" data-new-stack>${icon("layers")}New Compose stack</button></div></div></div>`;
  }
  return `<div class="panel"><div class="table-wrap"><table class="data">
    <thead><tr><th>Container</th><th>Image</th><th>State</th><th>Usage</th><th>Ports</th><th class="right">Actions</th></tr></thead>
    <tbody>${list.map((c) => {
      const ref = encodeURIComponent(c.id || c.name);
      const usage = c.state === "running"
        ? `<div class="usage-meter"><div class="usage-top"><span>${Number(c.cpu_percent || 0).toFixed(1)}%</span><span>${esc(fmtBytes(c.mem_bytes || 0))}</span></div><div class="usage-bar"><i style="width:${clamp(c.cpu_percent)}%;background:var(--teal)"></i></div><div class="usage-bar"><i style="width:${clamp(c.mem_percent)}%;background:var(--accent)"></i></div></div>`
        : `<span class="faint">—</span>`;
      return `<tr class="clickable-row" data-inspect="${esc(ref)}">
        <td><div class="cell-main"><span class="tile tile-proxy">${icon("box")}</span><div class="cell-text"><span class="cell-title">${esc(c.name)}</span><span class="cell-sub">${c.compose_project ? "compose: " + esc(c.compose_project) : shortId(c.id)}</span></div></div></td>
        <td><span class="mono muted" title="${esc(c.image)}">${esc(c.image)}</span></td>
        <td><span class="state-cell state-${STATE_CLASS[c.state] || "exited"}"><span class="status-dot"></span>${esc(c.state)}</span></td>
        <td>${usage}</td>
        <td><span class="mono muted" title="${esc(c.ports || "")}">${esc(c.ports || "—")}</span></td>
        <td><div class="row-actions">${containerActionsHTML(c)}</div></td>
      </tr>`;
    }).join("")}</tbody>
  </table></div></div>`;
}

function composeHTML() {
  const list = data.compose || [];
  if (list.length === 0) {
    return `<div class="panel"><div class="empty"><div class="empty-icon">${icon("layers")}</div><h3>No Compose stacks</h3><p>Describe one or more services in a Compose file and VPSDeck runs it as a managed project. Stacks from other folders appear here as read-only.</p><button type="button" class="btn btn-primary" data-new-stack>${icon("plus")}New Compose stack</button></div></div>`;
  }
  return `<div class="stack-grid">${list.map((s) => {
    const display = s.managed && s.slug ? s.slug : (s.name.startsWith("vpsdeck-") ? s.name.slice(8) : s.name);
    const status = String(s.status || "");
    const notCreated = status.includes("not created");
    const actions = s.managed
      ? `${notCreated ? `<button type="button" class="btn btn-sm btn-primary" data-stack-action="up" data-slug="${esc(display)}">${icon("play")}Deploy</button>` : `<button type="button" class="btn btn-sm" data-stack-action="restart" data-slug="${esc(display)}">${icon("restart")}Restart</button><button type="button" class="btn btn-sm" data-stack-action="down" data-slug="${esc(display)}">${icon("stop")}Stop</button>`}
         <button type="button" class="btn btn-sm btn-ghost" data-edit-stack="${esc(display)}">${icon("edit")}Edit YAML</button>
         <button type="button" class="btn btn-sm btn-icon btn-ghost" data-delete-stack="${esc(display)}" title="Remove stack" aria-label="Remove stack ${esc(display)}" style="color:var(--red);margin-left:auto">${icon("trash")}</button>`
      : `<span class="form-note">Manage this project from its own directory.</span>`;
    return `<article class="stack-card">
      <div class="stack-top"><span class="tile tile-violet" style="background:var(--violet-soft);color:var(--violet)">${icon("layers")}</span><div style="min-width:0;flex:1"><div class="stack-name">${esc(display)}</div><div class="cell-sub">${s.managed ? "vpsdeck-" + esc(s.slug || display) : esc(s.name)}</div></div></div>
      <div class="row wrap">${statusBadge(s.status || "unknown")}${s.managed ? `<span class="badge badge-accent">Managed here</span>` : `<span class="badge">External project</span>`}</div>
      <div class="stack-path" title="${esc(s.config_files || "")}">${esc(s.config_files || "No compose file path reported")}</div>
      <div class="stack-actions">${actions}</div>
    </article>`;
  }).join("")}</div>`;
}

function imagesHTML() {
  const list = data.images || [];
  return `<div class="panel">
    <div class="panel-head">
      <div class="inline-form"><input class="input mono" id="pull-image-input" placeholder="nginx:alpine or ghcr.io/org/app:tag" aria-label="Image to pull" autocomplete="off" spellcheck="false"><button type="button" class="btn btn-primary" data-pull-image>${icon("download")}Pull image</button></div>
      <div class="form-note">${list.length} local image${list.length === 1 ? "" : "s"}. Pulls can take a while on slow connections.</div>
    </div>
    ${list.length === 0 ? `<div class="empty compact"><div class="empty-icon">${icon("file")}</div><h3>No local images</h3><p>Pull an image or start a container, and it will show up here.</p></div>` : `<div class="table-wrap"><table class="data">
      <thead><tr><th>Repository</th><th>Tag</th><th>Image ID</th><th>Size</th><th>Created</th><th class="right">Actions</th></tr></thead>
      <tbody>${list.map((img) => `<tr>
        <td><div class="cell-main"><span class="tile tile-proxy">${icon("file")}</span><div class="cell-text"><span class="cell-title mono">${esc(img.repository)}</span><span class="cell-sub">${img.digest && img.digest !== "<none>" ? "digest " + esc(String(img.digest).slice(0, 19)) + "…" : "local build"}</span></div></div></td>
        <td><span class="badge badge-mono">${esc(img.tag)}</span></td>
        <td><span class="mono muted">${esc(shortId(img.id))}</span></td>
        <td><span class="mono">${esc(img.size)}</span></td>
        <td><span class="muted nowrap">${esc(img.created_at)}</span></td>
        <td><div class="row-actions"><button type="button" class="btn btn-sm btn-icon btn-ghost" data-remove-image="${esc(img.id)}" data-image-ref="${esc(img.repository === "<none>" ? img.id : img.repository + ":" + img.tag)}" title="Remove image" aria-label="Remove image ${esc(img.repository)}:${esc(img.tag)}" style="color:var(--red)">${icon("trash")}</button></div></td>
      </tr>`).join("")}</tbody>
    </table></div>`}
  </div>`;
}

function volumesHTML() {
  const list = data.volumes || [];
  return `<div class="panel">
    <div class="panel-head">
      <div class="inline-form"><input class="input mono" id="new-volume-input" placeholder="volume-name" aria-label="New volume name" autocomplete="off" spellcheck="false"><button type="button" class="btn btn-primary" data-create-volume>${icon("plus")}Create volume</button></div>
      <div class="form-note">Volumes must not be attached to a container to be removed.</div>
    </div>
    ${list.length === 0 ? `<div class="empty compact"><div class="empty-icon">${icon("archive")}</div><h3>No volumes</h3><p>Create a named volume to keep container data between runs.</p></div>` : `<div class="table-wrap"><table class="data">
      <thead><tr><th>Name</th><th>Driver</th><th>Mountpoint</th><th>Scope</th><th class="right">Actions</th></tr></thead>
      <tbody>${list.map((v) => `<tr>
        <td><div class="cell-main"><span class="tile tile-domain">${icon("archive")}</span><span class="cell-title mono">${esc(v.name)}</span></div></td>
        <td><span class="badge">${esc(v.driver || "local")}</span></td>
        <td><span class="mono muted" title="${esc(v.mountpoint || "")}">${esc(v.mountpoint || "—")}</span></td>
        <td><span class="muted">${esc(v.scope || "local")}</span></td>
        <td><div class="row-actions"><button type="button" class="btn btn-sm btn-icon btn-ghost" data-remove-volume="${esc(v.name)}" title="Remove volume" aria-label="Remove volume ${esc(v.name)}" style="color:var(--red)">${icon("trash")}</button></div></td>
      </tr>`).join("")}</tbody>
    </table></div>`}
  </div>`;
}

function networksHTML() {
  const list = data.networks || [];
  const system = new Set(["bridge", "host", "none"]);
  return `<div class="panel">
    <div class="panel-head">
      <div class="inline-form"><input class="input mono" id="new-network-input" placeholder="network-name" aria-label="New network name" autocomplete="off" spellcheck="false"><button type="button" class="btn btn-primary" data-create-network>${icon("plus")}Create network</button></div>
      <div class="form-note">Bridge networks created here can be attached to new containers.</div>
    </div>
    ${list.length === 0 ? `<div class="empty compact"><div class="empty-icon">${icon("network")}</div><h3>No networks</h3><p>Docker normally creates bridge, host and none automatically.</p></div>` : `<div class="table-wrap"><table class="data">
      <thead><tr><th>Network</th><th>Driver</th><th>Scope</th><th>Flags</th><th class="right">Actions</th></tr></thead>
      <tbody>${list.map((n) => `<tr>
        <td><div class="cell-main"><span class="tile tile-static">${icon("network")}</span><div class="cell-text"><span class="cell-title mono">${esc(n.name)}</span><span class="cell-sub">${esc(n.id)}</span></div></div></td>
        <td><span class="badge">${esc(n.driver || "bridge")}</span></td>
        <td><span class="muted">${esc(n.scope || "local")}</span></td>
        <td><div class="row wrap" style="gap:4px">${n.ipv6 === "true" ? `<span class="badge badge-blue">IPv6</span>` : ""}${n.internal === "true" ? `<span class="badge badge-amber">Internal</span>` : ""}${n.ipv6 !== "true" && n.internal !== "true" ? `<span class="faint">—</span>` : ""}</div></td>
        <td><div class="row-actions">${system.has(n.name) ? `<span class="faint">System</span>` : `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-remove-network="${esc(n.id)}" data-network-name="${esc(n.name)}" title="Remove network" aria-label="Remove network ${esc(n.name)}" style="color:var(--red)">${icon("trash")}</button>`}</div></td>
      </tr>`).join("")}</tbody>
    </table></div>`}
  </div>`;
}

function tabContentHTML() {
  switch (tab) {
    case "compose": return composeHTML();
    case "images": return imagesHTML();
    case "volumes": return volumesHTML();
    case "networks": return networksHTML();
    default: return containersHTML();
  }
}

function paintBody() {
  const body = viewEl?.querySelector("#docker-body");
  if (!body) return;
  if (!data.available) {
    body.innerHTML = `<div class="panel"><div class="empty"><div class="empty-icon">${icon("box")}</div><h3>Docker isn't reachable</h3><p>${esc(data.error || "The Docker daemon did not answer.")}</p><div class="code-block" style="text-align:left;margin-top:8px"># Debian 12 / 13 (the CLI is a separate package)\nsudo apt install docker.io docker-cli docker-compose\n# Ubuntu 22.04 / 24.04 / 26.04\nsudo apt install docker.io docker-compose-v2\n# Start the daemon on either\nsudo systemctl enable --now docker</div><p style="margin-top:12px;font-size:12.5px">Or re-run <code>vpsdeck-install.sh</code>; it installs the right Docker packages for your distribution.</p></div></div>`;
    return;
  }
  body.innerHTML = `<div class="count-strip">${summaryHTML()}</div>
    <div class="section">
      <div class="tabs">${tabsHTML()}</div>
      <div id="docker-tab">${tabContentHTML()}</div>
    </div>`;
}

async function reload() {
  data = await api("/docker");
  paintBody();
}

function findContainer(ref) {
  return (data.containers || []).find((c) => c.id === ref || c.name === ref || shortId(c.id) === ref);
}

async function containerAction(ref, action, btn) {
  if (btn) setBusy(btn, true, "");
  try {
    const res = await api(`/docker/containers/${encodeURIComponent(ref)}/action`, { method: "POST", body: { action } });
    toast(res.message || `Container ${action} requested.`);
    await reload();
    return true;
  } catch (err) {
    toast(err.message, "error");
    if (btn) setBusy(btn, false);
    return false;
  }
}

async function removeContainer(ref) {
  const c = findContainer(ref);
  if (!c) return;
  const ok = await confirmDialog({
    title: "Remove container?",
    message: `Remove <strong>${esc(c.name)}</strong> (${esc(c.image)})? ${c.state === "running" ? "It is running, so it will be stopped and removed with <code>docker rm -f</code>." : "The container and its writable layer will be deleted."} Named volumes and the image are kept.`,
    confirmText: "Remove container",
    danger: true,
    typed: c.state === "running" ? c.name : null,
  });
  if (!ok) return;
  try {
    const force = c.state === "running" || c.state === "paused" || c.state === "restarting" ? "1" : "0";
    const res = await api(`/docker/containers/${encodeURIComponent(c.id || c.name)}?force=${force}`, { method: "DELETE" });
    toast(res.message || "Container removed.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

function openLogs(c) {
  const m = openModal({
    title: `Logs · ${c.name}`,
    sub: `Last 300 lines from <code>${esc(c.image)}</code>, newest at the bottom.`,
    drawer: true,
    size: "wide",
    body: `<div class="row" style="margin-bottom:10px"><button type="button" class="btn btn-sm" data-reload-logs>${icon("refresh")}Reload logs</button><span class="form-note">stdout and stderr merged by Docker</span></div><pre class="logs-pre" id="container-logs">Loading logs…</pre>`,
    footer: `<button type="button" class="btn btn-primary" data-done>Close</button>`,
  });
  m.footerEl.querySelector("[data-done]").addEventListener("click", m.close);
  const pre = m.bodyEl.querySelector("#container-logs");
  const load = async () => {
    pre.textContent = "Loading logs…";
    try {
      const res = await api(`/docker/containers/${encodeURIComponent(c.id || c.name)}/logs?tail=300`);
      pre.textContent = res.logs || "(no log output)";
      pre.scrollTop = pre.scrollHeight;
    } catch (err) {
      pre.textContent = err.message;
    }
  };
  m.bodyEl.querySelector("[data-reload-logs]").addEventListener("click", load);
  load();
}

const SENSITIVE_RE = /(PASS|PASSWORD|TOKEN|SECRET|KEY|CREDENTIAL|AUTH)/i;

function inspectHTML(d, maskEnv) {
  const env = (d.env || []).map((line) => {
    const i = line.indexOf("=");
    return i >= 0 ? [line.slice(0, i), line.slice(i + 1)] : [line, ""];
  });
  const hasSecret = env.some(([k]) => SENSITIVE_RE.test(k));
  const ports = Object.entries(d.ports || {});
  const info = [
    ["Container ID", d.id],
    ["Image", d.image],
    ["State", `${d.state}${d.exit_code ? ` · exit ${d.exit_code}` : ""}`],
    ["Restart policy", d.restart_policy || "no"],
    ["Created", d.created ? fmtDateTime(Math.floor(new Date(d.created).getTime() / 1000)) : "—"],
    ["Started", d.started_at && !d.started_at.startsWith("0001") ? fmtDateTime(Math.floor(new Date(d.started_at).getTime() / 1000)) : "—"],
    ["Working directory", d.working_dir || "—"],
    ["Command", (d.cmd || []).join(" ") || "—"],
  ];
  return `<div class="machine-grid">${info.map(([k, v]) => `<div class="machine-fact"><span>${esc(k)}</span><b class="${k === "Container ID" || k === "Image" || k === "Command" ? "mono" : ""}" style="font-size:12px">${esc(v)}</b></div>`).join("")}</div>
    <div class="form-section-label">Ports</div>
    ${ports.length ? `<div class="creds-box">${ports.map(([cp, hp]) => `<div class="cred-row"><span style="width:110px">${esc(cp)}</span><code>${esc(hp)}</code></div>`).join("")}</div>` : `<div class="form-note">No published ports.</div>`}
    <div class="form-section-label">Networks</div>
    ${(d.networks || []).length ? `<div class="row wrap">${d.networks.map((n) => `<span class="badge badge-teal">${esc(n)}</span>`).join("")}</div>` : `<div class="form-note">No attached networks.</div>`}
    <div class="form-section-label">Mounts</div>
    ${(d.mounts || []).length ? `<div class="creds-box">${d.mounts.map((x) => `<div class="cred-row"><code>${esc(x)}</code></div>`).join("")}</div>` : `<div class="form-note">No mounts.</div>`}
    <div class="form-section-label" style="display:flex;align-items:center;justify-content:space-between">Environment variables ${hasSecret ? `<button type="button" class="btn btn-sm btn-ghost" data-toggle-env>${maskEnv ? "Show values" : "Hide values"}</button>` : ""}</div>
    ${env.length ? `<div style="overflow-x:auto"><table class="env-table">${env.map(([k, v]) => `<tr><td>${esc(k)}</td><td>${maskEnv && SENSITIVE_RE.test(k) && v ? "••••••••••••" : esc(v)}</td></tr>`).join("")}</table></div>` : `<div class="form-note">No environment variables.</div>`}`;
}

async function openInspect(ref) {
  let d;
  try {
    d = await api(`/docker/containers/${encodeURIComponent(ref)}`);
  } catch (err) {
    toast(err.message, "error");
    return;
  }
  let maskEnv = true;
  const m = openModal({
    title: d.name || ref,
    sub: `<code>${esc(d.image || "")}</code> · inspect overview`,
    drawer: true,
    size: "wide",
    body: `<div id="inspect-body">${inspectHTML(d, maskEnv)}</div>`,
    footer: `<button type="button" class="btn btn-primary" data-done>Close</button>`,
  });
  m.footerEl.querySelector("[data-done]").addEventListener("click", m.close);
  m.bodyEl.addEventListener("click", (e) => {
    if (e.target.closest("[data-toggle-env]")) {
      maskEnv = !maskEnv;
      m.bodyEl.querySelector("#inspect-body").innerHTML = inspectHTML(d, maskEnv);
    }
  });
}

function envTextToPairs(text) {
  const out = [];
  for (const raw of String(text || "").split("\n")) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    const i = line.indexOf("=");
    if (i <= 0) throw new Error(`Environment line "${line}" needs to be KEY=VALUE.`);
    out.push({ key: line.slice(0, i).trim(), value: line.slice(i + 1).trim() });
  }
  return out;
}

function openContainerModal() {
  const nets = (data.networks || []).filter((n) => n.name !== "host" && n.name !== "none");
  const body = `<form id="container-form" novalidate>
    <div class="form-error" id="container-error" role="alert"></div>
    <div class="form-grid">
      <div class="field span-2"><label for="cf-image">Image <span class="req">*</span></label><input class="input mono" id="cf-image" placeholder="nginx:alpine" autocomplete="off" spellcheck="false"><div class="hint">Any Docker image reference. If it is not local, Docker pulls it before starting.</div></div>
      <div class="field"><label for="cf-name">Container name</label><input class="input mono" id="cf-name" placeholder="my-web" autocomplete="off" spellcheck="false"><div class="hint">Optional. Letters, digits, dot, dash and underscore.</div></div>
      <div class="field"><label for="cf-restart">Restart policy</label><select class="input" id="cf-restart"><option value="unless-stopped">Unless stopped</option><option value="always">Always</option><option value="on-failure">On failure</option><option value="no">Never</option></select></div>
      <div class="field"><label for="cf-hostname">Hostname</label><input class="input mono" id="cf-hostname" placeholder="optional" autocomplete="off" spellcheck="false"></div>
      <div class="field"><label for="cf-network">Network</label><select class="input" id="cf-network"><option value="">Default bridge network</option>${nets.map((n) => `<option value="${esc(n.name)}">${esc(n.name)}</option>`).join("")}</select></div>
    </div>
    <div class="form-section-label">Published ports</div>
    <div class="field"><textarea class="input mono" id="cf-ports" rows="2" placeholder="8080:80&#10;127.0.0.1:5432:5432" spellcheck="false"></textarea><div class="hint">One mapping per line or comma separated: <code>host:container</code>, optionally with a host IP.</div></div>
    <details class="advanced" style="margin-top:14px"><summary>${icon("chevronRight")}Environment, volumes and command</summary>
      <div class="advanced-body">
        <div class="form-grid one">
          <div class="field"><label for="cf-env">Environment variables</label><textarea class="input mono" id="cf-env" rows="3" placeholder="TZ=UTC&#10;APP_ENV=production" spellcheck="false"></textarea><div class="hint">One <code>KEY=VALUE</code> per line. Values are passed straight to Docker, never through a shell.</div></div>
          <div class="field"><label for="cf-volumes">Volumes</label><textarea class="input mono" id="cf-volumes" rows="2" placeholder="app-data:/var/lib/app&#10;/srv/uploads:/uploads:ro" spellcheck="false"></textarea><div class="hint">One mapping per line: <code>volume-name:/container/path</code> or <code>/host/path:/container/path</code>.</div></div>
          <div class="field"><label for="cf-command">Command arguments</label><input class="input mono" id="cf-command" placeholder='optional, e.g. --port 8080' autocomplete="off" spellcheck="false"><div class="hint">Optional arguments appended to the image's command. Quotes group words with spaces.</div></div>
        </div>
      </div>
    </details>
  </form>`;
  const m = openModal({
    title: "Run container",
    sub: "Docker validates the options and starts the container detached. The image is pulled automatically when missing.",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="container-save">${icon("play")}Pull and run container</button>`,
  });
  const err = m.bodyEl.querySelector("#container-error");
  const save = m.footerEl.querySelector("#container-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  save.addEventListener("click", async () => {
    hideFormError(err);
    const q = (s) => m.bodyEl.querySelector(s);
    let payload;
    try {
      payload = {
        image: q("#cf-image").value.trim(),
        name: q("#cf-name").value.trim(),
        restart: q("#cf-restart").value,
        hostname: q("#cf-hostname").value.trim(),
        network: q("#cf-network").value,
        ports: listInput(q("#cf-ports").value),
        volumes: listInput(q("#cf-volumes").value),
        env: envTextToPairs(q("#cf-env").value),
        command: splitArgs(q("#cf-command").value),
      };
    } catch (e) {
      return showFormError(err, e.message);
    }
    if (!payload.image) return showFormError(err, "Enter an image reference such as nginx:alpine.");
    setBusy(save, true, "Pulling image and starting…");
    try {
      const res = await api("/docker/containers", { method: "POST", body: payload });
      m.close();
      toast(res.message || "Container started.");
      tab = "containers";
      state.dockerTab = tab;
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

const SAMPLE_COMPOSE = `services:
  web:
    image: nginx:alpine
    ports:
      - "9000:80"
    restart: unless-stopped
`;

async function openComposeModal(slug = null) {
  let yamlText = SAMPLE_COMPOSE;
  const editing = Boolean(slug);
  if (editing) {
    try {
      const res = await api(`/docker/compose/${encodeURIComponent(slug)}`);
      yamlText = res.yaml || "";
    } catch (err) {
      toast(err.message, "error");
      return;
    }
  }
  const body = `<form id="compose-form" novalidate>
    <div class="form-error" id="compose-error" role="alert"></div>
    <div class="form-grid one">
      <div class="field"><label for="cmp-name">Stack name <span class="req">*</span></label><input class="input mono" id="cmp-name" value="${esc(slug || "")}" ${editing ? "disabled" : ""} placeholder="my-app" autocomplete="off" spellcheck="false"><div class="hint">Lowercase letters, digits, dash or underscore (2-31 chars). Docker Compose project: <code>vpsdeck-${esc(slug || "<name>")}</code>.</div></div>
      <div class="field"><label for="cmp-yaml">docker-compose.yml</label><textarea class="input mono" id="cmp-yaml" rows="16" spellcheck="false" autocapitalize="off">${esc(yamlText)}</textarea><div class="hint">Validated with <code>docker compose config</code> before anything starts. Stored under the VPSDeck data directory with mode 0600.</div></div>
    </div>
  </form>`;
  const m = openModal({
    title: editing ? "Edit Compose stack" : "New Compose stack",
    sub: editing ? `Update <code>vpsdeck-${esc(slug)}</code> and redeploy. Changed images are pulled.` : "Write a Compose file and VPSDeck validates the YAML, starts the project and tracks it for you.",
    size: "xl",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="compose-save">${icon("play")}${editing ? "Save and redeploy" : "Validate and deploy"}</button>`,
  });
  const err = m.bodyEl.querySelector("#compose-error");
  const save = m.footerEl.querySelector("#compose-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  save.addEventListener("click", async () => {
    hideFormError(err);
    const name = m.bodyEl.querySelector("#cmp-name").value.trim().toLowerCase();
    const yaml = m.bodyEl.querySelector("#cmp-yaml").value;
    if (!name) return showFormError(err, "Give the stack a name, for example my-app.");
    if (!yaml.trim()) return showFormError(err, "Paste a Compose file to deploy.");
    setBusy(save, true, "Deploying stack…");
    try {
      const res = await api("/docker/compose", { method: "POST", body: { name, yaml } });
      m.close();
      toast(res.message || "Compose stack deployed.", "success");
      tab = "compose";
      state.dockerTab = tab;
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function composeAction(slug, action, btn) {
  if (action === "down") {
    const ok = await confirmDialog({
      title: "Stop Compose stack?",
      message: `Run <code>docker compose down</code> for <strong>${esc(slug)}</strong>? Containers and the default network are removed. Named volumes and the compose file are kept.`,
      confirmText: "Stop stack",
      danger: true,
    });
    if (!ok) return;
  }
  setBusy(btn, true, action === "up" ? "Deploying…" : "Working…");
  try {
    const res = await api(`/docker/compose/${encodeURIComponent(slug)}/action`, { method: "POST", body: { action } });
    toast(res.message || `Stack ${action} requested.`);
    await reload();
  } catch (err) {
    toast(err.message, "error");
    if (btn) setBusy(btn, false);
  }
}

async function deleteStack(slug) {
  const ok = await confirmDialog({
    title: "Remove Compose stack?",
    message: `Stop <strong>${esc(slug)}</strong> with <code>docker compose down</code> and delete its managed compose file? Named volumes are kept.`,
    confirmText: "Remove stack",
    danger: true,
    typed: slug,
  });
  if (!ok) return;
  try {
    const res = await api(`/docker/compose/${encodeURIComponent(slug)}`, { method: "DELETE" });
    toast(res.message || "Compose stack removed.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

async function pullImage(btn) {
  const input = viewEl.querySelector("#pull-image-input");
  const image = (input?.value || "").trim();
  if (!image) { toast("Enter an image name such as nginx:alpine.", "warn"); input?.focus(); return; }
  setBusy(btn, true, "Pulling image…");
  try {
    const res = await api("/docker/images/pull", { method: "POST", body: { image } });
    toast(res.message || "Image pulled.");
    tab = "images";
    state.dockerTab = tab;
    await reload();
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
}

async function removeImage(id, ref) {
  const ok = await confirmDialog({
    title: "Remove image?",
    message: `Remove image <strong class="mono">${esc(ref)}</strong> from local Docker storage? Containers using it must be removed first.`,
    confirmText: "Remove image",
    danger: true,
  });
  if (!ok) return;
  try {
    const res = await api(`/docker/images/${encodeURIComponent(ref)}`, { method: "DELETE" });
    toast(res.message || "Image removed.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

async function createVolume(btn) {
  const input = viewEl.querySelector("#new-volume-input");
  const name = (input?.value || "").trim();
  if (!name) { toast("Enter a volume name.", "warn"); input?.focus(); return; }
  setBusy(btn, true, "Creating…");
  try {
    const res = await api("/docker/volumes", { method: "POST", body: { name } });
    toast(res.message || "Volume created.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
}

async function removeVolume(name) {
  const ok = await confirmDialog({
    title: "Remove volume?",
    message: `Remove Docker volume <strong class="mono">${esc(name)}</strong>? Data stored in it is permanently deleted. Docker refuses if any container still uses it.`,
    confirmText: "Remove volume",
    danger: true,
    typed: name,
  });
  if (!ok) return;
  try {
    const res = await api(`/docker/volumes/${encodeURIComponent(name)}`, { method: "DELETE" });
    toast(res.message || "Volume removed.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

async function createNetwork(btn) {
  const input = viewEl.querySelector("#new-network-input");
  const name = (input?.value || "").trim();
  if (!name) { toast("Enter a network name.", "warn"); input?.focus(); return; }
  setBusy(btn, true, "Creating…");
  try {
    const res = await api("/docker/networks", { method: "POST", body: { name } });
    toast(res.message || "Network created.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
}

async function removeNetwork(id, name) {
  const ok = await confirmDialog({
    title: "Remove network?",
    message: `Remove Docker network <strong class="mono">${esc(name)}</strong>? Networks with connected containers cannot be removed.`,
    confirmText: "Remove network",
    danger: true,
  });
  if (!ok) return;
  try {
    const res = await api(`/docker/networks/${encodeURIComponent(id)}`, { method: "DELETE" });
    toast(res.message || "Network removed.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

export async function render(view, query) {
  viewEl = view;
  openedNew = false;
  tab = ["containers", "compose", "images", "volumes", "networks"].includes(query.tab) ? query.tab : (state.dockerTab || "containers");
  data = await api("/docker");
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Docker</h1><p class="page-sub">Run containers, deploy Compose stacks and keep an eye on images, volumes and networks${data.available ? ` · Engine ${esc(data.version)}` : ""}.</p></div>
      <div class="page-actions">
        <button type="button" class="btn" data-refresh-docker>${icon("refresh")}Refresh</button>
        ${data.available ? `<button type="button" class="btn" data-new-stack>${icon("layers")}New stack</button><button type="button" class="btn btn-primary" data-new-container>${icon("plus")}Run container</button>` : ""}
      </div>
    </div>
    <div id="docker-body"></div>`;
  paintBody();

  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (btn) {
      if (btn.matches("[data-new-container]")) { openContainerModal(); return; }
      if (btn.matches("[data-new-stack]")) { openComposeModal(null); return; }
      if (btn.matches("[data-dtab]")) { tab = btn.dataset.dtab; state.dockerTab = tab; paintBody(); return; }
      if (btn.matches("[data-refresh-docker]")) {
        setBusy(btn, true, "Refreshing…");
        try { await reload(); } catch (err) { toast(err.message, "error"); } finally { setBusy(btn, false); }
        return;
      }
      if (btn.matches("[data-cact]")) {
        await containerAction(decodeURIComponent(btn.dataset.ref), btn.dataset.cact, btn);
        return;
      }
      if (btn.matches("[data-clogs]")) { const c = findContainer(btn.dataset.clogs); if (c) openLogs(c); return; }
      if (btn.matches("[data-cdel]")) { await removeContainer(btn.dataset.cdel); return; }
      if (btn.matches("[data-stack-action]")) { await composeAction(btn.dataset.slug, btn.dataset.stackAction, btn); return; }
      if (btn.matches("[data-edit-stack]")) { await openComposeModal(btn.dataset.editStack); return; }
      if (btn.matches("[data-delete-stack]")) { await deleteStack(btn.dataset.deleteStack); return; }
      if (btn.matches("[data-pull-image]")) { await pullImage(btn); return; }
      if (btn.matches("[data-remove-image]")) { await removeImage(btn.dataset.removeImage, btn.dataset.imageRef); return; }
      if (btn.matches("[data-create-volume]")) { await createVolume(btn); return; }
      if (btn.matches("[data-remove-volume]")) { await removeVolume(btn.dataset.removeVolume); return; }
      if (btn.matches("[data-create-network]")) { await createNetwork(btn); return; }
      if (btn.matches("[data-remove-network]")) { await removeNetwork(btn.dataset.removeNetwork, btn.dataset.networkName); return; }
      return;
    }
    const row = e.target.closest("tr[data-inspect]");
    if (row) {
      e.preventDefault();
      openInspect(decodeURIComponent(row.dataset.inspect));
    }
  });

  view.addEventListener("keydown", (e) => {
    if (e.key !== "Enter") return;
    const id = e.target.id;
    if (id === "pull-image-input") { e.preventDefault(); const b = view.querySelector("[data-pull-image]"); if (b) pullImage(b); }
    if (id === "new-volume-input") { e.preventDefault(); const b = view.querySelector("[data-create-volume]"); if (b) createVolume(b); }
    if (id === "new-network-input") { e.preventDefault(); const b = view.querySelector("[data-create-network]"); if (b) createNetwork(b); }
  });

  if (query.new && !openedNew) {
    openedNew = true;
    replacePath("docker");
    if (data.available) openContainerModal();
  }
}
