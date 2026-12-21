import { api, state } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, bindCopyButtons, downloadFile,
} from "../ui.js";

let data = null;
let viewEl = null;
let selected = null;
let lookupSeq = 0;

const TYPE_BADGE = { A: "badge-teal", AAAA: "badge-blue", CNAME: "badge-violet", MX: "badge-amber", TXT: "badge", NS: "badge-blue", SRV: "badge-accent", CAA: "badge-accent" };

const TYPE_HELP = {
  A: { label: "IPv4 address", placeholder: "203.0.114.10", hint: "Points a hostname at an IPv4 address. Use @ for the root domain, or www for a subdomain.", area: false, priority: false },
  AAAA: { label: "IPv6 address", placeholder: "2001:db8::10", hint: "Points a hostname at an IPv6 address.", area: false, priority: false },
  CNAME: { label: "Target hostname", placeholder: "@ or target.example.com", hint: "Aliases this name to another hostname. Use @ to point at the root domain.", area: false, priority: false },
  MX: { label: "Mail server hostname", placeholder: "mail.example.com", hint: "Routes mail for this name to a mail server. Lower priority values are preferred.", area: false, priority: true },
  TXT: { label: "Text value", placeholder: "v=spf1 mx ~all", hint: "Free-form text. Used for SPF, DKIM, DMARC and domain verification. Long values are split automatically in the zone file.", area: true, priority: false },
  NS: { label: "Nameserver hostname", placeholder: "ns1.example.com", hint: "Delegates a subdomain to another nameserver. NS records on @ replace the default nameservers in the zone file.", area: false, priority: false },
  SRV: { label: "Weight, port and target", placeholder: "5 443 web.example.com", hint: "Enter weight, port and target separated by spaces. Priority is set separately.", area: false, priority: true },
  CAA: { label: "CAA value", placeholder: '0 issue "letsencrypt.org"', hint: 'Format: flags tag "value". Example: 0 issue "letsencrypt.org".', area: false, priority: false },
};

function zoneFor(name) {
  return (data?.zones || []).find((z) => z.domain.name === name) || null;
}

function fqdn(zoneDomain, name) {
  if (name === "@") return zoneDomain + ".";
  if (name === "*") return "*." + zoneDomain + ".";
  return name + "." + zoneDomain + ".";
}

function chooseZone(name) {
  const zones = data?.zones || [];
  if (name && zoneFor(name)) return name;
  if (name === undefined && state.dnsZone && zoneFor(state.dnsZone)) return state.dnsZone;
  try {
    const stored = localStorage.getItem("vpsdeck_dns_zone");
    if (stored && zoneFor(stored)) return stored;
  } catch (err) { /* ignore */ }
  return zones[0]?.domain.name || null;
}

function zoneAreaHTML() {
  const z = zoneFor(selected);
  if (!z) {
    return `<div class="panel"><div class="empty"><div class="empty-icon">${icon("layers")}</div><h3>No zone selected</h3><p>Add a domain first, then come back to manage its DNS records.</p><a class="btn btn-primary" href="#/domains">${icon("plus")}Add a domain</a></div></div>`;
  }
  const recs = z.records || [];
  const fq = z.domain.name;
  if (recs.length === 0) {
    return `<div class="panel">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">${esc(fq)}</div><div class="panel-sub">0 records · no records in this zone yet</div></div><button type="button" class="btn btn-primary btn-sm" data-new-record>${icon("plus")}Add record</button></div>
      <div class="empty compact"><div class="empty-icon">${icon("layers")}</div><h3>This zone is empty</h3><p>Add an A record to point ${esc(fq)} at your server, or a CNAME to send it somewhere else.</p><button type="button" class="btn btn-primary" data-new-record>${icon("plus")}Add first record</button></div>
    </div>`;
  }
  return `<div class="panel">
    <div class="panel-head">
      <div class="panel-title-row"><div class="panel-title">${esc(fq)}</div><div class="panel-sub">${recs.length} record${recs.length === 1 ? "" : "s"} · changes are saved instantly and published when you apply</div></div>
      <button type="button" class="btn btn-primary btn-sm" data-new-record>${icon("plus")}Add record</button>
    </div>
    <div class="table-wrap"><table class="data">
      <thead><tr><th>Type</th><th>Name</th><th>Content</th><th>TTL</th><th>Priority</th><th class="right">Actions</th></tr></thead>
      <tbody>${recs.map((r) => `<tr>
        <td><span class="badge ${TYPE_BADGE[r.type] || "badge"}">${esc(r.type)}</span></td>
        <td><div class="dns-cell-name"><b>${esc(r.name)}</b><span>${esc(fqdn(fq, r.name))}</span></div></td>
        <td><div class="content-copy wide"><code title="${esc(r.content)}">${esc(r.content)}</code><button type="button" class="copy-btn" data-copy="${esc(r.content)}" aria-label="Copy record content">${icon("copy")}</button></div></td>
        <td><span class="mono muted">${r.ttl}</span></td>
        <td>${(r.type === "MX" || r.type === "SRV") ? `<span class="mono">${r.priority}</span>` : `<span class="faint">—</span>`}</td>
        <td><div class="row-actions">
          <button type="button" class="btn btn-sm btn-icon btn-ghost" data-edit-record="${r.id}" title="Edit record" aria-label="Edit ${esc(r.name)} ${esc(r.type)}">${icon("edit")}</button>
          <button type="button" class="btn btn-sm btn-icon btn-ghost" data-delete-record="${r.id}" title="Delete record" aria-label="Delete ${esc(r.name)} ${esc(r.type)}" style="color:var(--red)">${icon("trash")}</button>
        </div></td>
      </tr>`).join("")}</tbody>
    </table></div>
    <div class="panel-foot">${icon("info")}<span>Zone file target: <code class="mono">${esc(data.zones_dir)}/db.${esc(fq)}</code>${z.domain.nameservers ? ` · registrar nameservers: ${esc(z.domain.nameservers)}` : ""}</span></div>
  </div>`;
}

function drawZone() {
  const area = viewEl?.querySelector("#dns-zone-area");
  const select = viewEl?.querySelector("#dns-zone");
  if (area) {
    area.innerHTML = zoneAreaHTML();
    bindCopyButtons(area);
  }
  if (select && selected) select.value = selected;
  const exportBtn = viewEl?.querySelector("[data-export-zone]");
  if (exportBtn) exportBtn.disabled = !selected;
}

async function reload(preferred) {
  data = await api("/dns");
  selected = chooseZone(preferred ?? selected);
  if (selected) {
    state.dnsZone = selected;
    try { localStorage.setItem("vpsdeck_dns_zone", selected); } catch (err) { /* ignore */ }
    history.replaceState(null, "", "#/dns?domain=" + encodeURIComponent(selected));
  }
  const select = viewEl.querySelector("#dns-zone");
  if (select) {
    select.innerHTML = (data.zones || []).map((z) => `<option value="${esc(z.domain.name)}">${esc(z.domain.name)} · ${z.records.length} record${z.records.length === 1 ? "" : "s"}</option>`).join("");
  }
  drawZone();
}

function openRecordModal(record) {
  const z = zoneFor(selected);
  if (!z) return;
  const editing = Boolean(record);
  const r = record || { name: "", type: "A", content: "", ttl: 3600, priority: 10 };
  const types = Object.keys(TYPE_HELP);
  const ttls = [300, 600, 1800, 3600, 14400, 86400];
  const ttlList = ttls.includes(Number(r.ttl)) ? ttls : [...ttls, Number(r.ttl)].sort((a, b) => a - b);
  const body = `<form id="record-form" novalidate>
    <div class="form-error" id="record-error" role="alert"></div>
    <div class="form-grid">
      <div class="field"><label for="rf-type">Record type</label><select class="input" id="rf-type">${types.map((t) => `<option value="${t}" ${r.type === t ? "selected" : ""}>${t}</option>`).join("")}</select></div>
      <div class="field"><label for="rf-name">Name <span class="req">*</span></label><input class="input mono" id="rf-name" value="${esc(r.name)}" placeholder="@ or www" spellcheck="false" autocapitalize="off"><div class="hint">Relative to <code>${esc(z.domain.name)}</code>. Use <code>@</code> for the root, <code>*</code> for a wildcard.</div></div>
      <div class="field span-2"><label for="rf-content" id="rf-content-label">Value <span class="req">*</span></label><textarea class="input mono" id="rf-content" rows="2" placeholder="" spellcheck="false">${esc(r.content)}</textarea><div class="hint" id="rf-hint"></div></div>
      <div class="field"><label for="rf-ttl">TTL (seconds)</label><select class="input" id="rf-ttl">${ttlList.map((v) => `<option value="${v}" ${Number(r.ttl) === v ? "selected" : ""}>${v === 300 ? "5 minutes" : v === 600 ? "10 minutes" : v === 1800 ? "30 minutes" : v === 3600 ? "1 hour" : v === 14400 ? "4 hours" : v === 86400 ? "1 day" : v + " seconds"}</option>`).join("")}</select></div>
      <div class="field hidden" id="rf-priority-field"><label for="rf-priority">Priority</label><input class="input" id="rf-priority" type="number" min="0" max="65535" value="${Number(r.priority) || 0}"><div class="hint">Lower values are preferred. MX example: 10.</div></div>
    </div>
  </form>`;
  const m = openModal({
    title: editing ? "Edit DNS record" : "Add DNS record",
    sub: `Zone <code>${esc(z.domain.name)}</code>. The record is saved to VPSDeck first; apply the zone when you are ready to publish it.`,
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="record-save">${editing ? "Save record" : "Add record"}</button>`,
  });
  const q = (s) => m.bodyEl.querySelector(s);
  const err = q("#record-error");
  const sync = () => {
    const h = TYPE_HELP[q("#rf-type").value] || TYPE_HELP.A;
    q("#rf-content-label").innerHTML = `${h.label} <span class="req">*</span>`;
    q("#rf-content").placeholder = h.placeholder;
    q("#rf-hint").innerHTML = h.hint;
    q("#rf-priority-field").classList.toggle("hidden", !h.priority);
  };
  sync();
  q("#rf-type").addEventListener("change", sync);
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  const save = m.footerEl.querySelector("#record-save");
  save.addEventListener("click", async () => {
    hideFormError(err);
    const payload = {
      name: q("#rf-name").value.trim().toLowerCase(),
      type: q("#rf-type").value,
      content: q("#rf-content").value.trim(),
      ttl: Number(q("#rf-ttl").value),
      priority: Number(q("#rf-priority").value || 0),
    };
    if (!payload.name) return showFormError(err, "Enter a record name: @ for the root or a subdomain like www.");
    if (!payload.content) return showFormError(err, "Enter the record value.");
    setBusy(save, true, "Saving record…");
    try {
      const res = await api(editing ? `/dns/records/${r.id}` : `/dns/${encodeURIComponent(z.domain.name)}/records`, { method: editing ? "PUT" : "POST", body: payload });
      m.close();
      toast(res.message || "DNS record saved.");
      await reload(z.domain.name);
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function deleteRecord(rec) {
  const ok = await confirmDialog({
    title: "Delete DNS record?",
    message: `Delete <strong>${esc(rec.name)} ${esc(rec.type)}</strong> from <strong>${esc(selected)}</strong>? The change is saved immediately and takes effect after you apply the zone.`,
    confirmText: "Delete record",
    danger: true,
  });
  if (!ok) return;
  try {
    const res = await api(`/dns/records/${rec.id}`, { method: "DELETE" });
    toast(res.message || "DNS record deleted.");
    await reload(selected);
  } catch (err) {
    toast(err.message, "error");
  }
}

async function applyZone(btn) {
  setBusy(btn, true, "Validating and applying…");
  try {
    const res = await api("/dns/apply", { method: "POST" });
    toast(res.message, res.apply && res.apply.dry_run ? "warn" : "success");
  } catch (err) {
    toast(err.message, "error");
  } finally {
    setBusy(btn, false);
  }
}

async function exportZone() {
  if (!selected) return;
  try {
    await downloadFile(`/api/dns/${encodeURIComponent(selected)}/export`, `db.${selected}`);
  } catch (err) {
    toast(err.message, "error");
  }
}

function openLookupModal() {
  const body = `<form id="lookup-form" novalidate>
    <div class="form-grid">
      <div class="field span-2"><label for="lk-name">Hostname</label><input class="input mono" id="lk-name" placeholder="example.com" spellcheck="false" autocapitalize="off" autocomplete="off"></div>
      <div class="field"><label for="lk-type">Record type</label><select class="input" id="lk-type">${["A", "AAAA", "CNAME", "MX", "TXT", "NS", "SRV", "CAA"].map((t) => `<option>${t}</option>`).join("")}</select></div>
      <div class="field" style="justify-content:flex-end"><button type="submit" class="btn btn-primary" id="lk-run" style="height:40px">${icon("search")}Run lookup</button></div>
    </div>
  </form>
  <div id="lookup-result"></div>`;
  const m = openModal({
    title: "DNS lookup",
    sub: "Resolve a hostname from this server's DNS resolver. Useful for checking what the world sees after a change.",
    body,
    footer: `<button type="button" class="btn" data-done>Close</button>`,
  });
  m.footerEl.querySelector("[data-done]").addEventListener("click", m.close);
  const form = m.bodyEl.querySelector("#lookup-form");
  const result = m.bodyEl.querySelector("#lookup-result");
  const btn = m.bodyEl.querySelector("#lk-run");
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const name = m.bodyEl.querySelector("#lk-name").value.trim();
    const type = m.bodyEl.querySelector("#lk-type").value;
    if (!name) { result.innerHTML = `<div class="sql-error">Enter a hostname such as example.com.</div>`; return; }
    const seq = ++lookupSeq;
    setBusy(btn, true, "Looking up…");
    result.innerHTML = "";
    try {
      const res = await api(`/dns/lookup?name=${encodeURIComponent(name)}&type=${encodeURIComponent(type)}`);
      if (seq !== lookupSeq) return;
      const answers = res.answers || [];
      result.innerHTML = `<div class="sql-result-head"><b>${esc(res.name)}</b><span class="badge badge-mono">${esc(res.type)}</span><span>${answers.length} answer${answers.length === 1 ? "" : "s"} · ${res.duration_ms} ms</span></div>
        ${answers.length ? `<div class="dns-lookup-answers">${answers.map((a) => `<div class="dns-answer">${esc(a)}</div>`).join("")}</div>` : `<div class="notice" style="margin-top:12px">${icon("info")}<div>No records of this type were returned.</div></div>`}`;
    } catch (err) {
      if (seq !== lookupSeq) return;
      result.innerHTML = `<div class="sql-error">${esc(err.message)}</div>`;
    } finally {
      setBusy(btn, false);
    }
  });
}

export async function render(view, query) {
  viewEl = view;
  data = await api("/dns");
  selected = chooseZone(query.domain ?? null);
  if (selected) {
    state.dnsZone = selected;
    try { localStorage.setItem("vpsdeck_dns_zone", selected); } catch (err) { /* ignore */ }
  }
  const zones = data.zones || [];
  view.innerHTML = `
    <div class="page-head">
      <div><h1>DNS</h1><p class="page-sub">Edit zone records, validate them with BIND and export a zone file for any external DNS provider.</p></div>
      <div class="page-actions">
        <button type="button" class="btn" data-lookup>${icon("search")}Lookup</button>
        <button type="button" class="btn" data-export-zone ${selected ? "" : "disabled"}>${icon("download")}Export zone</button>
        <button type="button" class="btn btn-primary" data-apply-zone ${selected ? "" : "disabled"}>${icon("refresh")}Apply zone</button>
      </div>
    </div>
    ${zones.length === 0 ? `<div class="panel"><div class="empty"><div class="empty-icon">${icon("layers")}</div><h3>No DNS zones yet</h3><p>Every domain you add under Domains gets a zone here. Start by adding a domain.</p><a class="btn btn-primary" href="#/domains">${icon("plus")}Add a domain</a></div></div>` : `
      <div class="panel">
        <div class="zone-bar">
          <div class="field-inline"><label for="dns-zone">Zone</label><select class="input" id="dns-zone">${zones.map((z) => `<option value="${esc(z.domain.name)}" ${z.domain.name === selected ? "selected" : ""}>${esc(z.domain.name)} · ${z.records.length} record${z.records.length === 1 ? "" : "s"}</option>`).join("")}</select></div>
          <div class="zone-meta">
            ${data.dry_run ? `<span class="badge badge-amber">Dry-run</span>` : ""}
            <span class="badge ${data.dns_available ? "badge-teal" : "badge-amber"}">${icon("shield")}${data.dns_available ? "BIND tools ready" : "BIND not installed"}</span>
          </div>
        </div>
      </div>
      <div class="section" id="dns-zone-area"></div>
      <div class="notice dns-info">${icon("info")}<div><strong>How publishing works.</strong> Records live in VPSDeck immediately. <em>Apply zone</em> renders a BIND primary zone, checks it with <code>named-checkzone</code>, writes it to <code>${esc(data.zones_dir)}</code> and reloads BIND. If your DNS is hosted elsewhere, use <em>Export zone</em> or copy the records to your provider. Without an NS record on <code>@</code>, the zone uses <code>ns1</code> and <code>ns2</code> under the domain as its nameservers.</div></div>
    `}`;

  data._refreshSelect = () => {
    const select = viewEl.querySelector("#dns-zone");
    if (select) select.innerHTML = (data.zones || []).map((z) => `<option value="${esc(z.domain.name)}">${esc(z.domain.name)} · ${z.records.length} record${z.records.length === 1 ? "" : "s"}</option>`).join("");
  };

  const select = view.querySelector("#dns-zone");
  if (select) {
    select.addEventListener("change", () => {
      selected = select.value;
      state.dnsZone = selected;
      try { localStorage.setItem("vpsdeck_dns_zone", selected); } catch (err) { /* ignore */ }
      history.replaceState(null, "", "#/dns?domain=" + encodeURIComponent(selected));
      drawZone();
    });
  }
  data._refreshSelect();
  drawZone();

  view.addEventListener("click", (e) => {
    const t = e.target.closest("button");
    if (!t) return;
    if (t.matches("[data-new-record]")) { openRecordModal(null); return; }
    if (t.matches("[data-apply-zone]")) { applyZone(t); return; }
    if (t.matches("[data-export-zone]")) { exportZone(); return; }
    if (t.matches("[data-lookup]")) { openLookupModal(); return; }
    const z = zoneFor(selected);
    if (!z) return;
    const rec = (id) => (z.records || []).find((r) => String(r.id) === String(id));
    if (t.matches("[data-edit-record]")) { const r = rec(t.dataset.editRecord); if (r) openRecordModal(r); return; }
    if (t.matches("[data-delete-record]")) { const r = rec(t.dataset.deleteRecord); if (r) deleteRecord(r); return; }
  });
}
