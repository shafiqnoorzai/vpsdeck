import { api } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, showCredentials, bindCopyButtons, fmtDateTime, fmtBytes, randomPassword,
} from "../ui.js";

let data = null;
let viewEl = null;
let selectedDomain = null;

function domains() { return data?.domains || []; }
function currentDomain() { return domains().find((d) => d.domain === selectedDomain) || null; }
function running() { return Boolean(data?.container?.running); }

function reqRowHTML(req) {
  const status = req.present ? "ok" : req.manageable ? "missing" : "external";
  const badge = req.present
    ? `<span class="badge badge-green">${icon("check")}In zone</span>`
    : req.manageable ? `<span class="badge badge-amber">Missing</span>` : `<span class="badge">External DNS</span>`;
  const pending = !req.content;
  const valueHTML = pending
    ? `<div class="req-value pending"><code>Add a DKIM key to generate this value</code></div>`
    : `<div class="req-value"><code title="${esc(req.content)}">${esc(req.content)}</code><button type="button" class="copy-btn" data-copy="${esc(req.content)}" aria-label="Copy ${esc(req.label)} value">${icon("copy")}</button></div>`;
  return `<div class="req-row">
    <span class="req-icon ${status}">${icon(status === "ok" ? "check" : status === "missing" ? "alert" : "globe")}</span>
    <div class="req-label"><b>${esc(req.label)}</b><span>${esc(req.name)} ${esc(req.type)}${req.priority ? ` · priority ${req.priority}` : ""}</span></div>
    <div class="req-content">${valueHTML}${req.note ? `<div class="req-note">${esc(req.note)}</div>` : `<div class="req-note">${esc(req.purpose || "")}</div>`}</div>
    <div class="req-badge">${badge}</div>
  </div>`;
}

function dnsPanelHTML(d) {
  const reqs = d.dns || [];
  const missingDKIM = !d.dkim_public_key;
  const mx = reqs.find((r) => r.key === "mx");
  const zoneManaged = mx ? mx.manageable : false;
  // Progress only counts records that live in a zone managed here. Requirements
  // pointing at another zone (for example the mail host A record) stay visible
  // with copy buttons but do not hold back the local zone score.
  const localReqs = reqs.filter((r) => r.manageable || r.present);
  const total = localReqs.length + (missingDKIM && zoneManaged ? 1 : 0);
  const solved = localReqs.filter((r) => r.present).length;
  const pct = total ? Math.round((solved / total) * 100) : 0;
  const addable = reqs.some((r) => r.manageable && !r.present && r.content);
  const disabled = !running() ? "disabled" : "";
  let inner = "";
  if (!zoneManaged) {
    inner += `<div class="notice" style="margin:0 20px 14px">${icon("info")}<div>VPSDeck doesn't manage the DNS zone for <strong>${esc(d.domain)}</strong> yet. Copy these records to your DNS provider, or add the domain under <a class="text-link" href="#/domains">Domains</a> and publish them here.</div></div>`;
  }
  inner += reqs.map(reqRowHTML).join("");
  if (missingDKIM) {
    inner += `<div class="req-row"><span class="req-icon missing">${icon("key")}</span><div class="req-label"><b>DKIM key</b><span>mail._domainkey TXT</span></div><div class="req-content"><div class="req-value pending"><code>No DKIM key generated yet</code></div><div class="req-note">Signs outbound mail for ${esc(d.domain)}. Generate a key after adding at least one mailbox to the mail server. Its DNS record can then be added to the zone.</div></div><div class="req-badge"><button type="button" class="btn btn-sm" data-gen-dkim="${esc(d.domain)}" ${disabled}>${icon("key")}Generate</button></div></div>`;
  }
  const canAdd = zoneManaged && addable && running();
  const allDone = zoneManaged && !addable && !missingDKIM;
  let actionRow = "";
  if (zoneManaged && addable) {
    actionRow += `<button type="button" class="btn btn-sm ${canAdd ? "btn-primary" : ""}" data-mail-dns="${esc(d.domain)}" ${canAdd ? "" : "disabled"}>${icon("plus")}Add missing records to zone</button>`;
  }
  if (allDone) actionRow += `<span class="badge badge-green">${icon("check")}All records are in this zone</span>`;
  if (!zoneManaged) actionRow += `<span class="badge">External DNS</span>`;
  const noteText = !zoneManaged
    ? "Copy each value into the DNS provider that hosts this domain."
    : allDone
      ? "MX, SPF, DMARC, DKIM and the mail host A record are published for this domain."
      : missingDKIM && !addable
        ? "Generate the DKIM key, then add the remaining records to the zone."
        : "Adds missing A, MX, SPF, DMARC and DKIM records to this domain's DNS zone, then applies BIND.";
  return `<section class="panel">
    <div class="panel-head">
      <div class="panel-title-row"><div class="panel-title">Email DNS records</div><div class="panel-sub">Everything ${esc(d.domain)} needs to send and receive mail</div></div>
      <div class="dns-progress"><div class="progress"><i style="width:${zoneManaged ? pct : 0}%"></i></div><span>${zoneManaged ? `${solved} / ${total} in zone` : "External DNS"}</span></div>
    </div>
    <div class="panel-body" style="padding-bottom:10px">
      <div class="row wrap">${actionRow}<span class="form-note">${noteText}</span></div>
    </div>
    <div class="req-list">${inner}</div>
  </section>`;
}

function mailboxesHTML(d) {
  const list = (data.mailboxes || []).filter((m) => m.domain === d.domain);
  if (list.length === 0) {
    return `<div class="empty compact"><div class="empty-icon">${icon("mail")}</div><h3>No mailboxes yet</h3><p>Create the first mailbox on ${esc(d.domain)}. You can set a quota and generate a strong password.</p><button type="button" class="btn btn-primary btn-sm" data-new-mailbox="${esc(d.domain)}" ${running() ? "" : "disabled"}>${icon("plus")}New mailbox</button></div>`;
  }
  return `<div class="table-wrap"><table class="data">
    <thead><tr><th>Mailbox</th><th>Quota</th><th>Created</th><th class="right">Actions</th></tr></thead>
    <tbody>${list.map((m) => `<tr>
      <td><div class="cell-main"><span class="tile tile-mail">${esc((m.display_name || m.local_part || "?").slice(0, 1).toUpperCase())}</span><div class="cell-text"><span class="cell-title">${esc(m.display_name || m.local_part)}</span><span class="cell-sub mono">${esc(m.email)}</span></div></div></td>
      <td>${m.quota_mb > 0 ? `<span class="badge badge-mono">${esc(fmtBytes(m.quota_mb * 1024 * 1024, 0))}</span>` : `<span class="muted">Unlimited</span>`}</td>
      <td><span class="muted nowrap">${esc(fmtDateTime(m.created_at))}</span></td>
      <td><div class="row-actions">
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-mailbox-pw="${m.id}" title="Reset password" aria-label="Reset password for ${esc(m.email)}" ${running() ? "" : "disabled"}>${icon("key")}</button>
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-del-mailbox="${m.id}" title="Delete mailbox" aria-label="Delete mailbox ${esc(m.email)}" style="color:var(--red)" ${running() ? "" : "disabled"}>${icon("trash")}</button>
      </div></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

function aliasesHTML(d) {
  const list = (data.aliases || []).filter((a) => a.domain === d.domain);
  if (list.length === 0) {
    return `<div class="empty compact"><div class="empty-icon">${icon("link")}</div><h3>No aliases or forwarders</h3><p>Forward an address such as <code>sales@${esc(d.domain)}</code> to a mailbox or an external inbox. A <code>@</code> alias catches every unmatched address.</p></div>`;
  }
  return `<div class="table-wrap"><table class="data">
    <thead><tr><th>Alias</th><th>Forwards to</th><th class="right">Actions</th></tr></thead>
    <tbody>${list.map((a) => `<tr>
      <td><span class="mono strong">${esc(a.source)}</span></td>
      <td><span class="mono muted">${esc(a.destination)}</span></td>
      <td><div class="row-actions"><button type="button" class="btn btn-sm btn-icon btn-ghost" data-del-alias="${a.id}" title="Delete alias" aria-label="Delete alias ${esc(a.source)}" style="color:var(--red)" ${running() ? "" : "disabled"}>${icon("trash")}</button></div></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

function sidePanelsHTML() {
  const host = data.hostname || "mail hostname not set";
  const admin = data.admin_email || "";
  return `<aside class="stack">
    <section class="panel">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Connection settings</div><div class="panel-sub">Use these in Thunderbird, Apple Mail, Outlook or a phone</div></div></div>
      <div class="panel-body">
        <div class="connect-list">
          <div class="connect-row"><span>IMAP server</span><b>${esc(host)}</b></div>
          <div class="connect-row"><span>IMAP port</span><b>993 · SSL/TLS</b></div>
          <div class="connect-row"><span>SMTP submission</span><b>${esc(host)}</b></div>
          <div class="connect-row"><span>SMTP ports</span><b>465 SSL/TLS · 587 STARTTLS</b></div>
          <div class="connect-row"><span>Incoming mail (MX)</span><b>${esc(host)} · port 25</b></div>
          <div class="connect-row"><span>Username</span><b>full email address</b></div>
          ${admin ? `<div class="connect-row"><span>Postmaster</span><b>${esc(admin)}</b></div>` : ""}
        </div>
      </div>
    </section>
    <section class="panel">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">TLS certificate</div><div class="panel-sub">Docker Mailserver uses manual certificates</div></div></div>
      <div class="panel-body">
        <div class="form-note">VPSDeck generates a self-signed certificate for the mail hostname when Let's Encrypt files are not present. For trusted TLS, put <code>fullchain.pem</code> and <code>privkey.pem</code> in:</div>
        <div class="stack-path" style="margin-top:9px" title="${esc(data.certs_dir || "")}">${esc(data.certs_dir || "")}</div>
        <div class="form-note" style="margin-top:9px">Place Let's Encrypt certificates in <code>/etc/letsencrypt/live/${esc(host)}/</code> before a fresh deploy, or replace the files above and restart the container. Publish the <code>mail</code> hostname so Caddy or certbot can issue a certificate for it.</div>
      </div>
    </section>
    <section class="panel">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Mail server stack</div><div class="panel-sub">Managed Docker Mailserver container</div></div></div>
      <div class="panel-body"><div class="connect-list">
        <div class="connect-row"><span>Container</span><b>${esc(data.container.name)}</b></div>
        <div class="connect-row"><span>State</span><b>${esc(data.container.state)}</b></div>
        <div class="connect-row"><span>Hostname</span><b>${esc(data.hostname || "—")}</b></div>
        <div class="connect-row"><span>Data directory</span><b style="max-width:65%;overflow-wrap:anywhere">${esc(data.data_dir || "")}</b></div>
      </div></div>
    </section>
  </aside>`;
}

function domainViewHTML(d) {
  const chips = domains().map((x) => `<button type="button" class="domain-chip ${x.domain === selectedDomain ? "active" : ""}" data-mail-domain="${esc(x.domain)}">${esc(x.domain)}<em>${x.mailbox_count}</em></button>`).join("");
  return `<div class="mail-domain-tabs">${chips}<button type="button" class="btn btn-sm btn-ghost" data-add-mail-domain>${icon("plus")}Add domain</button></div>
    <div class="mail-grid">
      <div class="stack">
        ${dnsPanelHTML(d)}
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Mailboxes</div><div class="panel-sub">${d.mailbox_count} mailbox${d.mailbox_count === 1 ? "" : "es"} on ${esc(d.domain)}</div></div><button type="button" class="btn btn-primary btn-sm" data-new-mailbox="${esc(d.domain)}" ${running() ? "" : "disabled"}>${icon("plus")}New mailbox</button></div>
          ${mailboxesHTML(d)}
        </section>
        <section class="panel">
          <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Aliases &amp; forwarders</div><div class="panel-sub">${d.alias_count} alias${d.alias_count === 1 ? "" : "es"} on ${esc(d.domain)}</div></div><button type="button" class="btn btn-sm" data-new-alias="${esc(d.domain)}" ${running() ? "" : "disabled"}>${icon("plus")}Add alias</button></div>
          ${aliasesHTML(d)}
          <div class="panel-foot"><button type="button" class="btn btn-sm btn-ghost" data-del-mail-domain="${esc(d.domain)}" style="color:var(--red)">${icon("trash")}Remove mail domain</button><span>Only possible when no mailboxes or aliases remain.</span></div>
        </section>
      </div>
      ${sidePanelsHTML()}
    </div>`;
}

function deployedHTML() {
  const d = currentDomain();
  const st = data.container;
  return `
    ${data.dry_run ? `<div class="notice" style="margin-bottom:14px">${icon("info")}<div><strong>Dry-run mode.</strong> Mail stack files are generated and validated, but Docker containers are not started.</div></div>` : ""}
    ${!st.running ? `<div class="notice notice-danger" style="margin-bottom:14px">${icon("alert")}<div><strong>The mail server container is ${esc(st.state)}.</strong> Account changes need it running. <button type="button" class="btn btn-sm" data-mail-container-action="start" style="margin-left:6px">${icon("play")}Start container</button></div></div>` : ""}
    <div class="panel mail-status-panel" style="margin-bottom:18px">
      <div class="mail-status-main"><span class="status-dot ${st.running ? "ok" : "bad"}"></span><div class="mail-status-text"><b>${esc(data.hostname || "Mail server")} <span class="badge ${st.running ? "badge-green" : "badge-amber"}" style="vertical-align:middle">${esc(st.state)}</span></b><span>Docker Mailserver · container ${esc(st.name)} · managed from this panel</span></div></div>
      <div class="port-chips"><span class="port-chip">SMTP 25</span><span class="port-chip">465</span><span class="port-chip">587</span><span class="port-chip">IMAP 993</span></div>
      <div class="row">${!st.running ? `<button type="button" class="btn btn-sm btn-primary" data-mail-container-action="start">${icon("play")}Start</button>` : ""}<button type="button" class="btn btn-sm" data-mail-container-action="restart">${icon("restart")}Restart</button></div>
    </div>
    ${d ? domainViewHTML(d) : `<div class="panel"><div class="empty"><div class="empty-icon">${icon("network")}</div><h3>Add your first mail domain</h3><p>The mail server is running. Add the domain you want to send and receive mail for, then create mailboxes and publish the DNS records VPSDeck prepares for you.</p><button type="button" class="btn btn-primary" data-add-mail-domain>${icon("plus")}Add mail domain</button></div></div>`}`;
}

function onboardHTML() {
  return `<div class="email-onboard">
    <div class="onboard-copy">
      <span class="auth-kicker">${icon("mail")} Self-hosted email</span>
      <h2>Your own mail server, without the wiring.</h2>
      <p>VPSDeck deploys Docker Mailserver — Postfix, Dovecot and Rspamd — then handles mailboxes, aliases, DKIM keys and DNS for you.</p>
      <div class="onboard-points">
        <div class="onboard-point">${icon("check")}<span><strong>Full stack in one container:</strong> SMTP, IMAP, submission, spam filtering and DKIM signing.</span></div>
        <div class="onboard-point">${icon("check")}<span><strong>DNS made concrete:</strong> MX, SPF, DMARC, DKIM and host A records with copy buttons and one-click publishing to your local zone.</span></div>
        <div class="onboard-point">${icon("check")}<span><strong>Yours to keep:</strong> mail data, state and config live under the VPSDeck data directory on your VPS.</span></div>
      </div>
    </div>
    <div class="onboard-form">
      <h3>Deploy mail server</h3>
      <p>First start pulls the Docker Mailserver image and can take a few minutes. Ports 25, 143, 465, 587 and 993 must be free.</p>
      <form id="mail-deploy-form" novalidate>
        <div class="form-error" id="mail-deploy-error" role="alert"></div>
        <div class="form-grid one">
          <div class="field"><label for="md-host">Mail hostname <span class="req">*</span></label><input class="input mono" id="md-host" placeholder="mail.example.com" autocomplete="off" spellcheck="false" autocapitalize="off"><div class="hint">A fully qualified hostname with an A record pointing to this server (<strong>${esc(data.server_ip || "server IPv4")}</strong>). Clients connect to this name.</div></div>
          <div class="field"><label for="md-admin">Postmaster email</label><input class="input mono" id="md-admin" placeholder="postmaster@example.com" autocomplete="off" spellcheck="false"><div class="hint">Optional. Receives postmaster mail and reports. It can be an external address.</div></div>
        </div>
        <div class="row" style="margin-top:18px"><button type="submit" class="btn btn-primary btn-lg btn-block" id="md-submit">${icon("power")}Deploy mail server</button></div>
      </form>
      <div class="form-note" style="margin-top:14px">VPSDeck writes the Compose stack, generates a TLS certificate (or uses Let's Encrypt files if present) and starts <code>vpsdeck-mail</code>. Make sure outbound port 25 is open at your VPS provider and set a PTR record for the best deliverability.</div>
    </div>
  </div>
  <div class="steps-grid">
    <div class="step-card"><div class="step-num">1</div><b>Deploy the stack</b><span>Write the Compose file, generate TLS material and start Docker Mailserver.</span></div>
    <div class="step-card"><div class="step-num">2</div><b>Add domain &amp; mailbox</b><span>Create a mailbox and alias, then generate the domain's DKIM signing key.</span></div>
    <div class="step-card"><div class="step-num">3</div><b>Publish DNS</b><span>Add MX, SPF, DMARC, DKIM and the mail host A record, then apply your zone.</span></div>
  </div>`;
}

function openAddDomainModal() {
  const body = `<form id="mail-domain-form" novalidate>
    <div class="form-error" id="mail-domain-error" role="alert"></div>
    <div class="field"><label for="md-domain">Mail domain <span class="req">*</span></label><input class="input mono" id="md-domain" placeholder="example.com" autocomplete="off" spellcheck="false" autocapitalize="off"><div class="hint">Use the bare domain, not the mail hostname. You can host several domains on the same mail server.</div></div>
  </form>`;
  const m = openModal({
    title: "Add mail domain",
    sub: "Mailboxes and aliases are grouped by domain. Adding the domain does not change DNS until you ask VPSDeck to publish the records.",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="mail-domain-save">${icon("plus")}Add domain</button>`,
  });
  const err = m.bodyEl.querySelector("#mail-domain-error");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#mail-domain-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    const domain = m.bodyEl.querySelector("#md-domain").value.trim().toLowerCase();
    if (!domain) return showFormError(err, "Enter a domain such as example.com.");
    setBusy(save, true, "Adding…");
    try {
      const res = await api("/email/domains", { method: "POST", body: { domain } });
      m.close();
      toast(res.message || "Mail domain added.");
      await reload(domain);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

function openMailboxModal(domainName) {
  const body = `<form id="mailbox-form" novalidate>
    <div class="form-error" id="mailbox-error" role="alert"></div>
    <div class="form-grid">
      <div class="field span-2"><label for="mb-local">Mailbox address <span class="req">*</span></label><div class="input-suffix"><input id="mb-local" class="mono" placeholder="hello" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="64"><span>@${esc(domainName)}</span></div><div class="hint">Lowercase letters, digits, dot, dash, underscore or plus (for sub-addressing).</div></div>
      <div class="field"><label for="mb-name">Display name</label><input class="input" id="mb-name" placeholder="e.g. Shafiq Noorzai" maxlength="100"></div>
      <div class="field"><label for="mb-quota">Quota (MB)</label><input class="input" id="mb-quota" type="number" min="0" max="10485760" value="1024"><div class="hint">0 means unlimited.</div></div>
      <div class="field span-2"><label for="mb-pass">Password</label><div class="input-group"><input class="input mono" id="mb-pass" placeholder="Leave empty to generate a strong password" autocomplete="new-password" spellcheck="false"><button type="button" class="btn btn-icon" id="mb-gen" title="Generate password" aria-label="Generate password">${icon("restart")}</button></div><div class="hint">Shown once after creation. VPSDeck does not store mailbox passwords.</div></div>
    </div>
  </form>`;
  const m = openModal({
    title: "New mailbox",
    sub: `Creates the mailbox in Docker Mailserver and applies its quota.`,
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="mailbox-save">${icon("mail")}Create mailbox</button>`,
  });
  const q = (s) => m.bodyEl.querySelector(s);
  const err = q("#mailbox-error");
  q("#mb-gen").addEventListener("click", () => { q("#mb-pass").value = randomPassword(20); });
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#mailbox-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    const payload = {
      domain: domainName,
      local_part: q("#mb-local").value.trim().toLowerCase(),
      display_name: q("#mb-name").value.trim(),
      quota_mb: Number(q("#mb-quota").value || 0),
      password: q("#mb-pass").value,
    };
    if (!payload.local_part) return showFormError(err, "Enter the part of the address before the @ sign.");
    if (!Number.isInteger(payload.quota_mb) || payload.quota_mb < 0) return showFormError(err, "Quota must be zero or a positive number of megabytes.");
    setBusy(save, true, "Creating mailbox…");
    try {
      const res = await api("/email/mailboxes", { method: "POST", body: payload });
      m.close();
      showCredentials({
        title: "Mailbox created",
        sub: "Copy the password and connection details now. VPSDeck does not store the password.",
        rows: [
          { label: "Email", value: res.mailbox.email },
          { label: "Password", value: res.password },
          { label: "IMAP", value: `${data.hostname} · port 993 · SSL/TLS` },
          { label: "SMTP", value: `${data.hostname} · port 465 SSL/TLS or 587 STARTTLS` },
        ],
        note: "Use the full email address as the username in your mail client.",
      });
      await reload(domainName);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

function openAliasModal(domainName) {
  const body = `<form id="alias-form" novalidate>
    <div class="form-error" id="alias-error" role="alert"></div>
    <div class="form-grid one">
      <div class="field"><label for="al-source">Alias address <span class="req">*</span></label><div class="input-suffix"><input id="al-source" class="mono" placeholder="info" autocomplete="off" spellcheck="false" autocapitalize="off" maxlength="64"><span>@${esc(domainName)}</span></div><div class="hint">Enter the local part (for example <code>info</code>), or <code>@</code> for a catch-all that receives mail for any unmatched address on ${esc(domainName)}.</div></div>
      <div class="field"><label for="al-dest">Forward to <span class="req">*</span></label><input class="input mono" id="al-dest" placeholder="hello@${esc(domainName)} or you@gmail.com" autocomplete="off" spellcheck="false" autocapitalize="off"><div class="hint">Can be another mailbox on this server, another alias, or an external inbox. DMS recommends a real mailbox or external address as the target.</div></div>
    </div>
  </form>`;
  const m = openModal({
    title: "Add alias or forwarder",
    sub: `Mail sent to the alias on ${esc(domainName)} is delivered to the destination.`,
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="alias-save">${icon("link")}Create alias</button>`,
  });
  const err = m.bodyEl.querySelector("#alias-error");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#alias-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    const source = m.bodyEl.querySelector("#al-source").value.trim().toLowerCase();
    const destination = m.bodyEl.querySelector("#al-dest").value.trim().toLowerCase();
    if (!source) return showFormError(err, "Enter the alias name before the @ sign.");
    if (!destination.includes("@")) return showFormError(err, "Enter the full destination email address.");
    setBusy(save, true, "Creating alias…");
    try {
      const res = await api("/email/aliases", { method: "POST", body: { domain: domainName, source, destination } });
      m.close();
      toast(res.message || "Alias created.");
      await reload(domainName);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

function openMailboxPasswordModal(mb) {
  const body = `<form id="mbpw-form" novalidate>
    <div class="form-error" id="mbpw-error" role="alert"></div>
    <div class="notice" style="margin-bottom:14px">${icon("key")}<div>Set a new password for <strong class="mono">${esc(mb.email)}</strong>. The change applies immediately in Docker Mailserver.</div></div>
    <div class="field"><label for="mbpw-new">New password</label><input class="input mono" id="mbpw-new" placeholder="Leave empty to generate a strong password" autocomplete="new-password" spellcheck="false"><div class="hint">8-128 characters. Shown once and never stored by VPSDeck.</div></div>
  </form>`;
  const m = openModal({
    title: "Reset mailbox password",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="mbpw-save">${icon("key")}Reset password</button>`,
  });
  const err = m.bodyEl.querySelector("#mbpw-error");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#mbpw-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    setBusy(save, true, "Updating password…");
    try {
      const res = await api(`/email/mailboxes/${mb.id}/password`, { method: "POST", body: { password: m.bodyEl.querySelector("#mbpw-new").value } });
      m.close();
      showCredentials({
        title: "Mailbox password updated",
        rows: [
          { label: "Email", value: mb.email },
          { label: "Password", value: res.password },
          { label: "IMAP", value: `${data.hostname} · port 993 · SSL/TLS` },
        ],
        note: "Update the password in your mail client. VPSDeck does not store it.",
      });
      await reload(selectedDomain);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function deleteMailbox(mb) {
  const ok = await confirmDialog({
    title: "Delete mailbox?",
    message: `Delete <strong class="mono">${esc(mb.email)}</strong> and its stored mail from Docker Mailserver? This cannot be undone. Associated aliases may also be removed by Docker Mailserver.`,
    confirmText: "Delete mailbox",
    danger: true,
    typed: mb.email,
  });
  if (!ok) return;
  try {
    const res = await api(`/email/mailboxes/${mb.id}`, { method: "DELETE" });
    toast(res.message || "Mailbox deleted.");
    await reload(selectedDomain);
  } catch (err) {
    toast(err.message, "error");
  }
}

async function deleteAlias(alias) {
  const ok = await confirmDialog({
    title: "Delete alias?",
    message: `Remove the forwarding rule <strong class="mono">${esc(alias.source)}</strong> → <strong class="mono">${esc(alias.destination)}</strong>?`,
    confirmText: "Delete alias",
    danger: true,
  });
  if (!ok) return;
  try {
    const res = await api(`/email/aliases/${alias.id}`, { method: "DELETE" });
    toast(res.message || "Alias removed.");
    await reload(selectedDomain);
  } catch (err) {
    toast(err.message, "error");
  }
}

async function generateDKIM(domainName, btn, rotate = false) {
  if (rotate) {
    const ok = await confirmDialog({
      title: "Rotate DKIM key?",
      message: `Generate a new DKIM key for <strong>${esc(domainName)}</strong>? The old key is replaced, so mail signed with it may fail verification until the new DNS record is published.`,
      confirmText: "Rotate key",
      danger: false,
    });
    if (!ok) return;
  }
  setBusy(btn, true, "Generating key…");
  try {
    const res = await api(`/email/domains/${encodeURIComponent(domainName)}/dkim`, { method: "POST" });
    toast(res.message || "DKIM key generated.");
    await reload(domainName);
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
}

async function configureMailDNS(domainName, btn) {
  setBusy(btn, true, "Adding records…");
  try {
    const res = await api(`/email/domains/${encodeURIComponent(domainName)}/dns`, { method: "POST" });
    if (res.warning) toast(`Records saved in VPSDeck, but publishing failed: ${res.warning}`, "warn");
    toast(res.message || "DNS records updated.", res.created && res.created.length ? "success" : "info");
    await reload(domainName);
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
}

async function removeMailDomain(domainName) {
  const ok = await confirmDialog({
    title: "Remove mail domain?",
    message: `Remove <strong>${esc(domainName)}</strong> from the mail server configuration? DNS records are kept. Mailboxes and aliases on this domain must be deleted first.`,
    confirmText: "Remove domain",
    danger: true,
    typed: domainName,
  });
  if (!ok) return;
  try {
    const res = await api(`/email/domains/${encodeURIComponent(domainName)}`, { method: "DELETE" });
    toast(res.message || "Mail domain removed.");
    await reload(null);
  } catch (err) {
    toast(err.message, "error");
  }
}

async function mailContainerAction(action, btn) {
  if (action === "restart") {
    const ok = await confirmDialog({
      title: "Restart mail server?",
      message: "Restart the Docker Mailserver container? Active IMAP and SMTP connections will drop briefly while services come back.",
      confirmText: "Restart mail server",
    });
    if (!ok) return;
  }
  setBusy(btn, true, action === "start" ? "Starting…" : "Restarting…");
  try {
    await api(`/docker/containers/${encodeURIComponent(data.container.name)}/action`, { method: "POST", body: { action } });
    toast(action === "start" ? "Mail server is starting." : "Mail server restart requested.");
    await reload(selectedDomain);
  } catch (err) {
    toast(err.message, "error");
    setBusy(btn, false);
  }
}

async function reload(preferredDomain) {
  data = await api("/email");
  const list = domains();
  if (preferredDomain === null) selectedDomain = list[0]?.domain || null;
  else if (preferredDomain && list.some((d) => d.domain === preferredDomain)) selectedDomain = preferredDomain;
  else if (selectedDomain && list.some((d) => d.domain === selectedDomain)) { /* keep */ }
  else selectedDomain = list[0]?.domain || null;
  paint();
}

function paint() {
  if (!viewEl) return;
  const body = viewEl.querySelector("#email-body");
  const headActions = viewEl.querySelector("#email-head-actions");
  if (headActions) {
    headActions.innerHTML = data.container.installed
      ? `<button type="button" class="btn" data-add-mail-domain>${icon("plus")}Add domain</button><button type="button" class="btn btn-primary" data-new-mailbox="${esc(selectedDomain || "")}" ${selectedDomain && data.container.running ? "" : "disabled"}>${icon("mail")}New mailbox</button>`
      : "";
  }
  if (!data.container.installed) {
    body.innerHTML = onboardHTML();
    const form = body.querySelector("#mail-deploy-form");
    const err = body.querySelector("#mail-deploy-error");
    const submit = body.querySelector("#md-submit");
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      hideFormError(err);
      const hostname = body.querySelector("#md-host").value.trim().toLowerCase();
      const adminEmail = body.querySelector("#md-admin").value.trim().toLowerCase();
      if (!hostname.includes(".")) return showFormError(err, "Enter a fully qualified hostname such as mail.example.com.");
      setBusy(submit, true, "Pulling image and starting mail server…");
      try {
        const res = await api("/email/deploy", { method: "POST", body: { hostname, admin_email: adminEmail } });
        toast(res.message || "Mail server deployed.", data.dry_run ? "warn" : "success", 6500);
        await reload(selectedDomain);
      } catch (e2) {
        setBusy(submit, false);
        showFormError(err, e2.message);
      }
    });
    return;
  }
  body.innerHTML = deployedHTML();
  bindCopyButtons(body);
  if (!data.hostname) {
    // A container can exist but no hostname setting was saved (for example created outside VPSDeck).
    body.insertAdjacentHTML("afterbegin", `<div class="notice notice-warn" style="margin-bottom:14px">${icon("alert")}<div>The mail container exists, but VPSDeck has no mail hostname saved. Deploy again from a fresh install to configure the hostname, or set <code>mail_hostname</code> in the panel settings.</div></div>`);
  }
}

export async function render(view, query) {
  viewEl = view;
  data = await api("/email");
  const list = domains();
  selectedDomain = (query.domain && list.some((d) => d.domain === query.domain)) ? query.domain : (list[0]?.domain || null);
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Email</h1><p class="page-sub">Manage mail domains, mailboxes, aliases, DKIM keys and the DNS records that make email deliverable.</p></div>
      <div class="page-actions">
        <button type="button" class="btn" data-refresh-email>${icon("refresh")}Refresh</button>
        <div class="row" id="email-head-actions" style="gap:8px"></div>
      </div>
    </div>
    <div id="email-body"></div>`;
  paint();

  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-refresh-email]")) {
      setBusy(btn, true, "Refreshing…");
      try { await reload(selectedDomain); } catch (err) { toast(err.message, "error"); } finally { setBusy(btn, false); }
      return;
    }
    if (btn.matches("[data-add-mail-domain]")) { openAddDomainModal(); return; }
    if (btn.matches("[data-mail-domain]")) { selectedDomain = btn.dataset.mailDomain; paint(); return; }
    if (btn.matches("[data-new-mailbox]")) {
      const d = btn.dataset.newMailbox || selectedDomain;
      if (d) openMailboxModal(d);
      return;
    }
    if (btn.matches("[data-new-alias]")) { openAliasModal(btn.dataset.newAlias); return; }
    if (btn.matches("[data-gen-dkim]")) { await generateDKIM(btn.dataset.genDkim, btn, Boolean(currentDomain()?.dkim_public_key)); return; }
    if (btn.matches("[data-mail-dns]")) { await configureMailDNS(btn.dataset.mailDns, btn); return; }
    if (btn.matches("[data-mail-container-action]")) { await mailContainerAction(btn.dataset.mailContainerAction, btn); return; }
    if (btn.matches("[data-del-mail-domain]")) { await removeMailDomain(btn.dataset.delMailDomain); return; }
    if (btn.matches("[data-mailbox-pw]")) { const mb = (data.mailboxes || []).find((m) => String(m.id) === btn.dataset.mailboxPw); if (mb) openMailboxPasswordModal(mb); return; }
    if (btn.matches("[data-del-mailbox]")) { const mb = (data.mailboxes || []).find((m) => String(m.id) === btn.dataset.delMailbox); if (mb) await deleteMailbox(mb); return; }
    if (btn.matches("[data-del-alias]")) { const al = (data.aliases || []).find((a) => String(a.id) === btn.dataset.delAlias); if (al) await deleteAlias(al); return; }
  });
}
