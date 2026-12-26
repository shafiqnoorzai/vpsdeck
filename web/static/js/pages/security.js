import { api } from "../runtime.js";
import {
  icon, esc, toast, confirmDialog, setBusy, showFormError, hideFormError,
} from "../ui.js";

let security = null;
let viewEl = null;

function badge(ok, yes, no, warn = false) {
  const cls = ok ? "badge-green" : (warn ? "badge-amber" : "badge-red");
  return `<span class="badge ${cls}">${esc(ok ? yes : no)}</span>`;
}

function firewallHTML() {
  const fw = security?.firewall || {};
  if (!fw.installed) {
    return `<section class="panel" id="sec-firewall">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Firewall</div><div class="panel-sub">Host firewall rules (UFW)</div></div><span class="badge badge-amber">Not installed</span></div>
      <div class="panel-body"><p class="form-note">UFW is not installed on this server. Install <code>ufw</code> (for example <code>apt-get install ufw</code>), then refresh this page to add allow rules and enable the firewall here.</p></div>
    </section>`;
  }
  const rules = fw.rules || [];
  const ruleRows = rules.length ? rules.map((r) => `<div class="sec-rule">
      <span class="badge ${r.action === "allow" || r.action === "limit" ? "badge-green" : r.action === "deny" ? "badge-red" : "badge-teal"}">${esc(r.action || "rule")}</span>
      <code class="mono">${esc(r.raw || "")}</code>
      <span class="spacer"></span>
      ${r.deletable ? `<button type="button" class="btn btn-sm btn-icon btn-ghost" data-fw-del="${esc(String(r.port || ""))}" data-proto="${esc(r.proto || "")}" data-source="${esc(r.source || "")}" title="Remove rule" aria-label="Remove firewall rule" style="color:var(--red)">${icon("trash")}</button>` : `<span class="form-note">managed manually</span>`}
    </div>`).join("") : `<p class="form-note">No user rules yet.</p>`;
  const sshAllowed = rules.some((r) => r.port === (security.ssh?.port || 22) && (r.proto === "tcp" || r.proto === "any") && !r.source && (r.action === "allow" || r.action === "limit"));
  return `<section class="panel" id="sec-firewall">
    <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Firewall</div><div class="panel-sub">Host firewall rules via UFW${fw.default_incoming ? ` · incoming ${esc(fw.default_incoming)}, outgoing ${esc(fw.default_outgoing || "-")}` : ""}</div></div>${badge(fw.active, "Active", "Inactive", true)}</div>
    <div class="panel-body">
      <div class="row wrap" style="gap:8px;margin-bottom:12px">
        ${fw.active ? `<button type="button" class="btn btn-sm" data-fw-disable>${icon("shield")}Disable firewall</button>` : `<button type="button" class="btn btn-sm btn-primary" data-fw-enable ${sshAllowed ? "" : "title=\"Allow SSH first\""}>${icon("shield")}Enable firewall</button>`}
        <span class="form-note">${fw.active ? "The firewall is enforcing the rules below." : (sshAllowed ? "Enabling uses default deny incoming / allow outgoing." : `Allow TCP ${security.ssh?.port || 22} (SSH) before enabling to avoid locking yourself out.`)}</span>
      </div>
      <div class="form-error" id="fw-error" role="alert"></div>
      <div class="row wrap" style="align-items:flex-end;gap:8px">
        <div class="field" style="flex:0 0 110px;margin:0"><label for="fw-port">Port</label><input class="input mono" id="fw-port" type="number" min="1" max="65535" placeholder="443"></div>
        <div class="field" style="flex:0 0 110px;margin:0"><label for="fw-proto">Protocol</label><select class="input" id="fw-proto"><option value="tcp">TCP</option><option value="udp">UDP</option></select></div>
        <div class="field" style="flex:1 1 170px;margin:0"><label for="fw-source">Source <span class="muted">(optional IP/CIDR)</span></label><input class="input mono" id="fw-source" placeholder="Anywhere" autocomplete="off" spellcheck="false"></div>
        <button type="button" class="btn btn-sm btn-primary" data-fw-add>${icon("plus")}Allow rule</button>
      </div>
      <div class="sec-rules">${ruleRows}</div>
      <p class="form-note" style="margin-top:10px">Rules apply to host traffic. Docker-published container ports use Docker's own NAT rules — restrict those in the stack configuration as well.</p>
    </div>
  </section>`;
}

function sshHTML() {
  const s = security?.ssh || {};
  return `<section class="panel" id="sec-ssh">
    <div class="panel-head"><div class="panel-title-row"><div class="panel-title">SSH hardening</div><div class="panel-sub">Effective sshd configuration, with validated drop-in changes</div></div>${s.error ? `<span class="badge badge-red">Unavailable</span>` : `<span class="badge badge-mono">Port ${esc(String(s.port || 22))}</span>`}</div>
    <div class="panel-body">
      ${s.error ? `<p class="form-note">${esc(s.error)}</p>` : `<div class="sec-kv-grid">
        <div><span class="backup-sched-label">Password authentication</span><b>${esc(s.password_authentication || "—")}</b></div>
        <div><span class="backup-sched-label">Permit root login</span><b>${esc(s.permit_root_login || "—")}</b></div>
        <div><span class="backup-sched-label">Public key authentication</span><b>${esc(s.pubkey_authentication || "—")}</b></div>
        <div><span class="backup-sched-label">Root authorized keys</span><b>${s.authorized_keys_present ? "present" : "none found"}</b></div>
      </div>
      <div class="form-error" id="ssh-error" role="alert" style="margin-top:12px"></div>
      <div class="form-grid" style="margin-top:12px">
        <div class="field"><label for="ssh-pw">PasswordAuthentication</label><select class="input" id="ssh-pw"><option value="yes" ${s.password_authentication !== "no" ? "selected" : ""}>yes — allow passwords</option><option value="no" ${s.password_authentication === "no" ? "selected" : ""}>no — keys only</option></select></div>
        <div class="field"><label for="ssh-root">PermitRootLogin</label><select class="input" id="ssh-root"><option value="yes" ${s.permit_root_login === "yes" ? "selected" : ""}>yes</option><option value="prohibit-password" ${s.permit_root_login === "prohibit-password" ? "selected" : ""}>prohibit-password (keys only)</option><option value="no" ${s.permit_root_login === "no" ? "selected" : ""}>no</option></select></div>
      </div>
      <div class="row wrap" style="margin-top:12px;gap:8px">
        <button type="button" class="btn btn-sm btn-primary" data-ssh-save>${icon("save")}Apply SSH settings</button>
        <span class="form-note">Writes <code>/etc/ssh/sshd_config.d/99-vpsdeck.conf</code>, validates with <code>sshd -t</code>, reloads SSH and rolls back on failure. Changes that disable password/root login are refused unless root has authorized keys.</span>
      </div>`}
    </div>
  </section>`;
}

function fail2banHTML() {
  const f = security?.fail2ban || {};
  if (!f.installed) {
    return `<section class="panel" id="sec-fail2ban">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Fail2ban</div><div class="panel-sub">Automatic IP banning for failed logins</div></div><span class="badge badge-amber">Not installed</span></div>
      <div class="panel-body"><p class="form-note">Fail2ban is not installed on this server. Install <code>fail2ban</code> to see jails, banned IPs and unban them here.</p></div>
    </section>`;
  }
  const jails = f.jails || [];
  const jailHTML = jails.length ? jails.map((j) => `<div class="sec-jail">
      <div class="sec-jail-head"><b>${esc(j.name)}</b><span class="badge badge-amber">${esc(String(j.currently_banned))} banned now</span><span class="form-note">total ${esc(String(j.total_banned))}</span></div>
      <div class="row wrap" style="gap:6px;margin-top:7px">${(j.banned_ips || []).length ? j.banned_ips.map((ip) => `<span class="sec-ip"><code class="mono">${esc(ip)}</code><button type="button" class="btn btn-sm btn-ghost" data-f2b-unban data-jail="${esc(j.name)}" data-ip="${esc(ip)}" title="Unban ${esc(ip)}">Unban</button></span>`).join("") : `<span class="form-note">No banned IPs.</span>`}</div>
    </div>`).join("") : `<p class="form-note">${f.error ? esc(f.error) : "No jails are configured."}</p>`;
  return `<section class="panel" id="sec-fail2ban">
    <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Fail2ban</div><div class="panel-sub">Jails and currently banned IPs</div></div>${badge(f.active, "Active", "Inactive", true)}</div>
    <div class="panel-body">${f.error ? `<p class="form-note">${esc(f.error)}</p>` : jailHTML}</div>
  </section>`;
}

function updatesHTML() {
  const u = security?.updates || {};
  const logs = (u.last_log_lines || []).slice(-4).join("\n");
  return `<section class="panel" id="sec-updates">
    <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Unattended updates</div><div class="panel-sub">Automatic security updates and pending package upgrades</div></div>${badge(u.active, "Active", "Inactive", true)}</div>
    <div class="panel-body">
      <div class="sec-kv-grid three">
        <div><span class="backup-sched-label">Upgradable packages</span><b>${esc(String(u.upgradable ?? 0))}</b></div>
        <div><span class="backup-sched-label">Security updates</span><b>${esc(String(u.security_updates ?? 0))}</b></div>
        <div><span class="backup-sched-label">Reboot required</span><b>${u.reboot_required ? `<span class="badge badge-amber">Yes</span>` : "No"}</b></div>
      </div>
      ${u.upgrade_check_error ? `<p class="form-note" style="margin-top:10px">Could not check pending upgrades: ${esc(u.upgrade_check_error)}</p>` : ""}
      <div class="sec-log"><span class="backup-sched-label">Recent unattended-upgrades log</span><pre class="mono">${esc(logs || "No recent log lines.")}</pre></div>
    </div>
  </section>`;
}

function paint() {
  if (!viewEl) return;
  const q = (sel) => viewEl.querySelector(sel);
  q("#sec-firewall-slot").innerHTML = firewallHTML();
  q("#sec-ssh-slot").innerHTML = sshHTML();
  q("#sec-f2b-slot").innerHTML = fail2banHTML();
  q("#sec-updates-slot").innerHTML = updatesHTML();
  const note = q("#sec-dryrun-note");
  if (note) note.classList.toggle("hidden", !security?.dry_run);
}

async function reload(showToast = false) {
  security = await api("/security");
  paint();
  if (showToast) toast("Security status refreshed.");
}

export async function render(view) {
  viewEl = view;
  security = await api("/security");
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Security</h1><p class="page-sub">Firewall rules, fail2ban jails, SSH hardening and unattended updates in one place.</p></div>
      <div class="page-actions"><button type="button" class="btn" data-sec-refresh>${icon("refresh")}Refresh</button></div>
    </div>
    <div class="notice" id="sec-dryrun-note"><div>${icon("info")}<strong>Dry-run mode:</strong> security status is shown, but changes are disabled.</div></div>
    <div class="grid-2">
      <div class="stack">
        <div id="sec-firewall-slot"></div>
        <div id="sec-updates-slot"></div>
      </div>
      <div class="stack">
        <div id="sec-ssh-slot"></div>
        <div id="sec-f2b-slot"></div>
      </div>
    </div>`;
  // fix nested notice class safely
  const dn = view.querySelector("#sec-dryrun-note");
  if (dn) dn.classList.add("dns-info");
  paint();

  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-sec-refresh]")) {
      setBusy(btn, true, "Refreshing…");
      try { await reload(true); } catch (err) { toast(err.message, "error"); } finally { setBusy(btn, false); }
      return;
    }
    if (btn.matches("[data-fw-add]")) {
      const err = view.querySelector("#fw-error");
      hideFormError(err);
      const port = Number(view.querySelector("#fw-port").value);
      const proto = view.querySelector("#fw-proto").value;
      const source = view.querySelector("#fw-source").value.trim();
      if (!Number.isInteger(port) || port < 1 || port > 65535) { showFormError(err, "Enter a port between 1 and 65535."); return; }
      setBusy(btn, true, "Adding…");
      try {
        const res = await api("/security/firewall/allow", { method: "POST", body: { port, proto, source } });
        toast(res.message || "Firewall rule added.");
        await reload();
      } catch (ex) { setBusy(btn, false); showFormError(view.querySelector("#fw-error"), ex.message); }
      return;
    }
    if (btn.matches("[data-fw-del]")) {
      const port = Number(btn.dataset.fwDel), proto = btn.dataset.proto || "tcp", source = btn.dataset.source || "";
      const ok = await confirmDialog({ title: "Remove firewall rule?", message: `Remove the <code>allow ${port}/${esc(proto)}${source ? " from " + esc(source) : ""}</code> rule?`, confirmText: "Remove rule", danger: true });
      if (!ok) return;
      try { const res = await api("/security/firewall/rule", { method: "DELETE", body: { port, proto, source } }); toast(res.message || "Rule removed."); await reload(); } catch (ex) { toast(ex.message, "error"); }
      return;
    }
    if (btn.matches("[data-fw-enable]")) {
      const ok = await confirmDialog({ title: "Enable the firewall?", message: "UFW will enforce the rules shown with default deny incoming traffic. Make sure SSH is allowed before continuing.", confirmText: "Enable firewall", danger: true });
      if (!ok) return;
      setBusy(btn, true, "Enabling…");
      try { const res = await api("/security/firewall/enable", { method: "POST", body: {} }); toast(res.message || "Firewall enabled."); await reload(); } catch (ex) { setBusy(btn, false); toast(ex.message, "error"); }
      return;
    }
    if (btn.matches("[data-fw-disable]")) {
      const ok = await confirmDialog({ title: "Disable the firewall?", message: "All host firewall rules will stop being enforced until UFW is enabled again.", confirmText: "Disable firewall", danger: true });
      if (!ok) return;
      setBusy(btn, true, "Disabling…");
      try { const res = await api("/security/firewall/disable", { method: "POST", body: {} }); toast(res.message || "Firewall disabled."); await reload(); } catch (ex) { setBusy(btn, false); toast(ex.message, "error"); }
      return;
    }
    if (btn.matches("[data-f2b-unban]")) {
      const jail = btn.dataset.jail, ip = btn.dataset.ip;
      try { const res = await api("/security/fail2ban/unban", { method: "POST", body: { jail, ip } }); toast(res.message || "IP unbanned."); await reload(); } catch (ex) { toast(ex.message, "error"); }
      return;
    }
    if (btn.matches("[data-ssh-save]")) {
      const err = view.querySelector("#ssh-error");
      hideFormError(err);
      const pw = view.querySelector("#ssh-pw").value === "yes";
      const root = view.querySelector("#ssh-root").value;
      const current = security.ssh || {};
      if ((!pw && current.password_authentication !== "no") || (root !== "yes" && current.permit_root_login === "yes")) {
        const ok = await confirmDialog({ title: "Apply SSH hardening?", message: "This can prevent password-based SSH login on the next connection. VPSDeck validates the config and refuses access-reducing changes when root has no authorized keys.", confirmText: "Apply SSH settings", danger: true });
        if (!ok) return;
      }
      setBusy(btn, true, "Applying…");
      try { const res = await api("/security/ssh", { method: "PUT", body: { password_authentication: pw, permit_root_login: root } }); toast(res.message || "SSH configuration updated."); await reload(); } catch (ex) { setBusy(btn, false); showFormError(view.querySelector("#ssh-error"), ex.message); }
      return;
    }
  });
}
