import { api } from "../runtime.js";
import { icon, esc, toast, setBusy, fmtDateTime, relTime, actionLabel, actionIcon } from "../ui.js";

let viewEl = null;
let query = "";

function rowsHTML(items) {
  if (!items.length) {
    return `<div class="empty compact"><div class="empty-icon">${icon("activity")}</div><h3>${query ? "No events match that search" : "No activity yet"}</h3><p>${query ? "Try a different word, action or target." : "Sign-ins and changes made through VPSDeck will appear here."}</p></div>`;
  }
  return `<div class="table-wrap"><table class="data">
    <thead><tr><th>Event</th><th>Target</th><th>User</th><th>IP address</th><th>Status</th><th>When</th></tr></thead>
    <tbody>${items.map((a) => `<tr>
      <td><div class="cell-main"><span class="tile ${a.status === "failed" ? "tile-danger" : "tile-proxy"}">${icon(actionIcon(a.action))}</span><div class="cell-text"><span class="cell-title">${esc(actionLabel(a.action))}</span><span class="cell-sub activity-detail" title="${esc(a.detail || "")}">${esc(a.detail || (a.status === "failed" ? "Failed" : "Completed"))}</span></div></div></td>
      <td><span class="mono muted">${esc(a.target || "—")}</span></td>
      <td>${esc(a.username || "system")}</td>
      <td><span class="mono muted">${esc(a.ip || "—")}</span></td>
      <td><span class="badge ${a.status === "failed" ? "badge-red" : "badge-green"}">${esc(a.status || "success")}</span></td>
      <td><span class="nowrap">${esc(fmtDateTime(a.created_at))}</span><div class="cell-sub">${esc(relTime(a.created_at))}</div></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

function paint(items) {
  const area = viewEl.querySelector("#activity-area");
  const meta = viewEl.querySelector("#activity-meta");
  if (area) area.innerHTML = rowsHTML(items);
  if (meta) meta.textContent = query ? `${items.length} event${items.length === 1 ? "" : "s"} matching “${query}”` : `Latest ${items.length} event${items.length === 1 ? "" : "s"} · newest first`;
}

async function load(q) {
  query = q.trim();
  const res = await api(`/activity?limit=200${query ? `&q=${encodeURIComponent(query)}` : ""}`);
  paint(res.items || []);
}

export async function render(view, q) {
  viewEl = view;
  query = (q.q || "").trim();
  const res = await api(`/activity?limit=200${query ? `&q=${encodeURIComponent(query)}` : ""}`);
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Activity</h1><p class="page-sub">An audit trail of sign-ins and changes made through VPSDeck, newest first.</p></div>
      <div class="page-actions"><button type="button" class="btn" data-refresh-activity>${icon("refresh")}Refresh</button></div>
    </div>
    <div class="panel">
      <div class="panel-head">
        <form class="activity-filter" id="activity-search-form" style="flex:1">
          <div class="search-box" style="max-width:420px;flex:1">${icon("search")}<input class="input" id="activity-search" value="${esc(query)}" placeholder="Search actions, targets, users or details…" aria-label="Search activity" autocomplete="off"></div>
          <button type="submit" class="btn btn-sm">Search</button>
          ${query ? `<button type="button" class="btn btn-sm btn-ghost" data-clear-activity>Clear</button>` : ""}
        </form>
        <div class="form-note" id="activity-meta"></div>
      </div>
      <div id="activity-area">${rowsHTML(res.items || [])}</div>
    </div>`;
  paint(res.items || []);

  const form = view.querySelector("#activity-search-form");
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const qv = view.querySelector("#activity-search").value.trim();
    try {
      history.replaceState(null, "", "#/activity" + (qv ? "?q=" + encodeURIComponent(qv) : ""));
      await load(qv);
      paintRefreshMeta();
    } catch (err) {
      toast(err.message, "error");
    }
  });

  function paintRefreshMeta() {
    // Toggle the Clear button without rebuilding the input.
    const existing = form.querySelector("[data-clear-activity]");
    if (query && !existing) form.insertAdjacentHTML("beforeend", `<button type="button" class="btn btn-sm btn-ghost" data-clear-activity>Clear</button>`);
    if (!query && existing) existing.remove();
  }

  view.addEventListener("click", async (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.matches("[data-refresh-activity]")) {
      setBusy(btn, true, "Refreshing…");
      try { await load(query); } catch (err) { toast(err.message, "error"); } finally { setBusy(btn, false); }
      return;
    }
    if (btn.matches("[data-clear-activity]")) {
      const input = view.querySelector("#activity-search");
      if (input) input.value = "";
      history.replaceState(null, "", "#/activity");
      try { await load(""); paintRefreshMeta(); } catch (err) { toast(err.message, "error"); }
    }
  });
}
