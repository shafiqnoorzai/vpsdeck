import { api } from "../runtime.js";
import {
  icon, esc, toast, openModal, confirmDialog, setBusy, showFormError, hideFormError, fmtDateOnly, daysUntil,
} from "../ui.js";

let data = null;
let viewEl = null;
let openedNew = false;

function expiryBadge(d) {
  if (!d.expires_at) return `<span class="muted">Not tracked</span>`;
  const days = daysUntil(d.expires_at);
  if (days === null) return `<span class="muted">${esc(d.expires_at)}</span>`;
  let badge = `<span class="badge badge-teal">${days}d left</span>`;
  if (days < 0) badge = `<span class="badge badge-red">Expired ${Math.abs(days)}d ago</span>`;
  else if (days <= 14) badge = `<span class="badge badge-red">${days}d left</span>`;
  else if (days <= 45) badge = `<span class="badge badge-amber">${days}d left</span>`;
  return `${badge}<div class="cell-sub">${esc(fmtDateOnly(d.expires_at))}</div>`;
}

function nsCell(ns) {
  const list = String(ns || "").split(",").map((x) => x.trim()).filter(Boolean);
  if (list.length === 0) return `<span class="muted">Default zone NS</span>`;
  return `<div class="row wrap" style="gap:4px">${list.slice(0, 2).map((n) => `<span class="badge badge-mono">${esc(n)}</span>`).join("")}${list.length > 2 ? `<span class="badge">+${list.length - 2}</span>` : ""}</div>`;
}

function statsHTML() {
  const items = data.items || [];
  const soon = items.filter((d) => {
    if (!d.expires_at) return false;
    const n = daysUntil(d.expires_at);
    return n !== null && n <= 45;
  }).length;
  const records = items.reduce((sum, d) => sum + (d.record_count || 0), 0);
  const linked = items.filter((d) => d.site_count > 0).length;
  return `<div class="count-item"><div class="count-icon coral">${icon("network")}</div><div><div class="count-val">${items.length}</div><div class="count-label">Domains tracked</div></div></div>
    <div class="count-item"><div class="count-icon amber">${icon("clock")}</div><div><div class="count-val">${soon}</div><div class="count-label">Expiring within 45 days</div></div></div>
    <div class="count-item"><div class="count-icon teal">${icon("layers")}</div><div><div class="count-val">${records}</div><div class="count-label">DNS records · ${linked} linked to websites</div></div></div>`;
}

function tableHTML() {
  if (!data.items || data.items.length === 0) {
    return `<div class="panel"><div class="empty">
      <div class="empty-icon">${icon("network")}</div>
      <h3>No domains yet</h3>
      <p>Add a domain to track its registrar and renewal date, and give it a DNS zone you can edit and export.</p>
      <button type="button" class="btn btn-primary" data-new-domain>${icon("plus")}Add domain</button>
    </div></div>`;
  }
  return `<div class="panel"><div class="table-wrap"><table class="data">
    <thead><tr><th>Domain</th><th>Registrar</th><th>Expires</th><th>Nameservers</th><th>DNS</th><th>Website</th><th class="right">Actions</th></tr></thead>
    <tbody>${data.items.map((d) => `<tr>
      <td><div class="cell-main"><span class="tile tile-domain">${esc((d.name || "?")[0].toUpperCase())}</span><div class="cell-text"><span class="cell-title mono">${esc(d.name)}</span>${d.notes ? `<span class="cell-sub" title="${esc(d.notes)}">${esc(d.notes)}</span>` : `<span class="cell-sub">${d.record_count} DNS record${d.record_count === 1 ? "" : "s"}</span>`}</div></div></td>
      <td>${d.registrar ? esc(d.registrar) : `<span class="muted">—</span>`}</td>
      <td>${expiryBadge(d)}</td>
      <td>${nsCell(d.nameservers)}</td>
      <td><span class="badge badge-mono">${d.record_count}</span></td>
      <td>${d.site_count > 0 ? `<span class="badge badge-teal">${icon("globe")}${d.site_count} site${d.site_count === 1 ? "" : "s"}</span>` : `<span class="muted">Not linked</span>`}</td>
      <td><div class="row-actions">
        <a class="btn btn-sm" href="#/dns?domain=${encodeURIComponent(d.name)}">${icon("layers")}DNS</a>
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-edit-domain="${d.id}" title="Edit domain" aria-label="Edit ${esc(d.name)}">${icon("edit")}</button>
        <button type="button" class="btn btn-sm btn-icon btn-ghost" data-delete-domain="${d.id}" title="Delete domain" aria-label="Delete ${esc(d.name)}" style="color:var(--red)">${icon("trash")}</button>
      </div></td>
    </tr>`).join("")}</tbody>
  </table></div></div>`;
}

function renderAll() {
  if (!viewEl) return;
  viewEl.querySelector("#domain-stats").innerHTML = statsHTML();
  viewEl.querySelector("#domains-area").innerHTML = tableHTML();
}

async function reload() {
  data = await api("/domains");
  renderAll();
}

function openDomainModal(domain) {
  const editing = Boolean(domain);
  const d = domain || { name: "", registrar: "", expires_at: "", nameservers: "", notes: "" };
  const hasIP = Boolean(data.server_ip);
  const body = `<form id="domain-form" novalidate>
    <div class="form-error" id="domain-error" role="alert"></div>
    <div class="form-grid">
      <div class="field span-2"><label for="df-name">Domain name <span class="req">*</span></label><input class="input mono" id="df-name" value="${esc(d.name)}" placeholder="example.com" required spellcheck="false" autocapitalize="off" autocomplete="off">${editing ? `<div class="hint">Renaming a domain that is attached to a website or mail domain is blocked.</div>` : ""}</div>
      <div class="field"><label for="df-registrar">Registrar</label><input class="input" id="df-registrar" value="${esc(d.registrar)}" placeholder="e.g. Namecheap, Hetzner" maxlength="120"></div>
      <div class="field"><label for="df-expires">Renewal date</label><input class="input" id="df-expires" type="date" value="${esc(d.expires_at)}"><div class="hint">Used to warn you before the domain expires.</div></div>
      <div class="field span-2"><label for="df-ns">Nameservers</label><input class="input mono" id="df-ns" value="${esc(d.nameservers)}" placeholder="ns1.example.com, ns2.example.com" spellcheck="false"><div class="hint">Optional. The nameservers you set at your registrar, comma separated.</div></div>
      <div class="field span-2"><label for="df-notes">Notes</label><textarea class="input" id="df-notes" placeholder="Renewal account, project owner, anything useful…" maxlength="2000">${esc(d.notes)}</textarea></div>
      ${!editing ? `<div class="field span-2" style="padding-top:2px"><label class="check"><input type="checkbox" id="df-default" ${hasIP ? "checked" : ""}><span class="check-text"><span>Create starter DNS records</span><span class="check-sub">${hasIP ? `A record for <code>@</code> → ${esc(data.server_ip)} and a <code>www</code> CNAME → <code>@</code>.` : "No public IPv4 was detected; you can add records manually after creating the domain."}</span></span></label></div>` : ""}
    </div>
  </form>`;
  const m = openModal({
    title: editing ? "Edit domain" : "Add domain",
    sub: editing ? `Update registration details for <code>${esc(d.name)}</code>.` : "Domains hold DNS zones and link to websites. Nothing is registered with a registrar from here.",
    size: "wide",
    body,
    footer: `<button type="button" class="btn" data-cancel>Cancel</button><button type="button" class="btn btn-primary" id="domain-save">${editing ? "Save changes" : "Add domain"}</button>`,
  });
  const err = m.bodyEl.querySelector("#domain-error");
  const save = m.footerEl.querySelector("#domain-save");
  m.footerEl.querySelector("[data-cancel]").addEventListener("click", m.close);
  save.addEventListener("click", async () => {
    hideFormError(err);
    const name = m.bodyEl.querySelector("#df-name").value.trim().toLowerCase();
    if (!name) return showFormError(err, "Enter a domain name such as example.com.");
    const payload = {
      name,
      registrar: m.bodyEl.querySelector("#df-registrar").value.trim(),
      expires_at: m.bodyEl.querySelector("#df-expires").value,
      nameservers: m.bodyEl.querySelector("#df-ns").value.trim(),
      notes: m.bodyEl.querySelector("#df-notes").value.trim(),
    };
    const cb = m.bodyEl.querySelector("#df-default");
    if (cb) payload.create_default_records = cb.checked;
    setBusy(save, true, editing ? "Saving…" : "Adding domain…");
    try {
      const res = await api(editing ? `/domains/${d.id}` : "/domains", { method: editing ? "PUT" : "POST", body: payload });
      m.close();
      toast(res.message || "Domain saved.");
      await reload();
    } catch (e) {
      setBusy(save, false);
      showFormError(err, e.message);
    }
  });
}

async function deleteDomain(d) {
  const ok = await confirmDialog({
    title: "Delete domain?",
    message: `Remove <strong>${esc(d.name)}</strong> and its <strong>${d.record_count || 0} DNS record(s)</strong> from VPSDeck? This cannot be undone. The domain registration itself is not affected.`,
    confirmText: "Delete domain",
    danger: true,
    typed: d.name,
  });
  if (!ok) return;
  try {
    const res = await api(`/domains/${d.id}`, { method: "DELETE" });
    toast(res.message || "Domain deleted.");
    await reload();
  } catch (err) {
    toast(err.message, "error");
  }
}

export async function render(view, query) {
  viewEl = view;
  openedNew = false;
  data = await api("/domains");
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Domains</h1><p class="page-sub">Keep registrars, renewal dates and nameservers in one place. Every domain gets a DNS zone you can manage in the DNS section.</p></div>
      <div class="page-actions"><button type="button" class="btn btn-primary" data-new-domain>${icon("plus")}Add domain</button></div>
    </div>
    <div class="count-strip three" id="domain-stats">${statsHTML()}</div>
    <div class="section" id="domains-area">${tableHTML()}</div>`;
  view.addEventListener("click", (e) => {
    const t = e.target.closest("button");
    if (!t) return;
    if (t.matches("[data-new-domain]")) { openDomainModal(null); return; }
    const find = (id) => (data.items || []).find((d) => String(d.id) === String(id));
    if (t.matches("[data-edit-domain]")) { const d = find(t.dataset.editDomain); if (d) openDomainModal(d); return; }
    if (t.matches("[data-delete-domain]")) { const d = find(t.dataset.deleteDomain); if (d) deleteDomain(d); return; }
  });
  if (query.new && !openedNew) {
    openedNew = true;
    history.replaceState(null, "", "#/domains");
    openDomainModal(null);
  }
}
