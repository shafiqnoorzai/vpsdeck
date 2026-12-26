// Icons, formatting, dialogs, toasts and other small UI helpers.

const ICONS = {
  dashboard: '<rect x="3" y="3" width="7" height="7" rx="1.6"/><rect x="14" y="3" width="7" height="7" rx="1.6"/><rect x="3" y="14" width="7" height="7" rx="1.6"/><rect x="14" y="14" width="7" height="7" rx="1.6"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14.5 14.5 0 0 1 0 18M12 3a14.5 14.5 0 0 0 0 18"/>',
  network: '<rect x="3" y="4" width="18" height="6" rx="2"/><rect x="3" y="14" width="18" height="6" rx="2"/><path d="M7 7h.01M7 17h.01M11 7h5M11 17h5"/>',
  mail: '<rect x="3" y="5" width="18" height="14" rx="2.2"/><path d="m4 7 8 6 8-6"/>',
  bell: '<path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9"/><path d="M10 21h4"/>',
  send: '<path d="m22 2-7 20-4-9-9-4Z"/><path d="M22 2 11 13"/>',
  box: '<path d="m12 3 8 4.5v9L12 21l-8-4.5v-9L12 3Z"/><path d="M12 12 4 7.5M12 12l8-4.5M12 12v9"/>',
  database: '<ellipse cx="12" cy="5.5" rx="8" ry="3"/><path d="M4 5.5v6.5c0 1.7 3.6 3 8 3s8-1.3 8-3V5.5M4 12v6.5c0 1.7 3.6 3 8 3s8-1.3 8-3V12"/>',
  archive: '<rect x="3" y="4" width="18" height="4" rx="1.2"/><path d="M5 8v10.5A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5V8M10 12h4"/>',
  server: '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01M11 7.5h4M11 16.5h4"/>',
  activity: '<path d="M3 12h4l2.5-7 5 14L17 12h4"/>',
  sliders: '<path d="M4 6h9M17 6h3M4 12h2M10 12h10M4 18h6M14 18h6"/><circle cx="15" cy="6" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="12" cy="18" r="2"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  x: '<path d="M6 6l12 12M18 6 6 18"/>',
  check: '<path d="m5 12.5 4.2 4.2L19 7"/>',
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1"/>',
  refresh: '<path d="M20 11a8 8 0 0 0-14.5-4.5L4 8M4 4v4h4M4 13a8 8 0 0 0 14.5 4.5L20 16m0 4v-4h-4"/>',
  play: '<path d="M7 5.5v13l11-6.5-11-6.5Z"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="2"/>',
  restart: '<path d="M3 12a9 9 0 0 1 15.5-6.2L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.5 6.2L3 16M3 21v-5h5"/>',
  trash: '<path d="M4 7h16M9 7V4.5A1.5 1.5 0 0 1 10.5 3h3A1.5 1.5 0 0 1 15 4.5V7M6.5 7l.8 12.1A1.9 1.9 0 0 0 9.2 21h5.6a1.9 1.9 0 0 0 1.9-1.9L17.5 7M10 11v6M14 11v6"/>',
  edit: '<path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16v4Z"/><path d="m13.5 6.5 4 4"/>',
  external: '<path d="M14 4h6v6M20 4l-9 9M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4"/>',
  chevronDown: '<path d="m6 9 6 6 6-6"/>',
  chevronRight: '<path d="m9 6 6 6-6 6"/>',
  logout: '<path d="M10 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h4M15 8l4 4-4 4M19 12H9"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8.5 8.5 0 0 1 9.5 4 8.5 8.5 0 1 0 20 14.5Z"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  terminal: '<rect x="3" y="4" width="18" height="16" rx="2.2"/><path d="m7 9 3 3-3 3M13 15h4"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  file: '<path d="M7 3h7l5 5v11a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z"/><path d="M14 3v5h5"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/>',
  folderPlus: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/><path d="M12 11v6M9 14h6"/>',
  filePlus: '<path d="M7 3h7l5 5v11a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z"/><path d="M14 3v5h5M12 12v6M9 15h6"/>',
  upload: '<path d="M12 16V5M7.5 9.5 12 5l4.5 4.5M4 20h16"/>',
  save: '<path d="M5 3h11l3 3v13a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z"/><path d="M8 3v6h7V3M8 21v-7h8v7"/>',
  arrowUp: '<path d="M12 19V5M6 11l6-6 6 6"/>',
  code: '<path d="m8 8-4 4 4 4M16 8l4 4-4 4M14 5l-4 14"/>',
  shield: '<path d="M12 3 5 6v5.5c0 4.2 2.9 7.7 7 9.5 4.1-1.8 7-5.3 7-9.5V6l-7-3Z"/><path d="m9 12 2 2 4-4"/>',
  alert: '<path d="M12 4 2.8 19.5h18.4L12 4Z"/><path d="M12 10v4M12 17h.01"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>',
  lock: '<rect x="4.5" y="10" width="15" height="10.5" rx="2.2"/><path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v3"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M17 6l3 3M14 9l2 2"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>',
  download: '<path d="M12 4v11M7.5 10.5 12 15l4.5-4.5M4 20h16"/>',
  filter: '<path d="M4 5h16l-6 7v6l-4 2v-8L4 5Z"/>',
  layers: '<path d="m12 3 9 5-9 5-9-5 9-5ZM3 13l9 5 9-5M3 17l9 5 9-5"/>',
  cpu: '<rect x="7" y="7" width="10" height="10" rx="2"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/>',
  drive: '<path d="M4 14h16M6 14l1.5-8h9L18 14M8 14v4H5a2 2 0 0 1-2-2v-2h3M16 14v4h3a2 2 0 0 0 2-2v-2h-3"/><path d="M7 17.5h.01M10 17.5h.01"/>',
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.2 1.2M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.2-1.2"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  eye: '<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z"/><circle cx="12" cy="12" r="3"/>',
  arrowRight: '<path d="M5 12h14M13 6l6 6-6 6"/>',
  arrowUpRight: '<path d="M7 17 17 7M8 7h9v9"/>',
  inbox: '<path d="M4 5h16v14H4z"/><path d="M4 13h5l1.5 2.5h3L15 13h5"/>',
  type: '<path d="M5 6V4h14v2M12 4v16M9 20h6"/>',
  gauge: '<path d="M4.2 17a9 9 0 1 1 15.6 0"/><path d="m12 13 4-4M12 13h.01"/>',
  wrench: '<path d="M14.5 6.5a4.5 4.5 0 0 0-6 6L3 18l3 3 5.5-5.5a4.5 4.5 0 0 0 6-6L14 13l-3-3 3.5-3.5Z"/>',
  rocket: '<path d="M12 15c5-3 7-7 7-12-5 0-9 2-12 7l-3 2 3 3 2 3 3-3Z"/><path d="M9 15l-3 3M5.5 13.5 3 14l2 2 2 2 .5-2.5M15 8h.01"/>',
  power: '<path d="M12 3v9M6.3 6.3a8 8 0 1 0 11.4 0"/>',
  scale: '<path d="M12 3v18M5 7h14M7 7l-3 7h6L7 7ZM17 7l-3 7h6l-3-7Z"/>',
};

export function icon(name, cls = "") {
  const body = ICONS[name] || ICONS.info;
  return `<svg class="icon ${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
}

export function brandMark(size = 32) {
  return `<svg class="brand-mark" width="${size}" height="${size}" viewBox="0 0 64 64" aria-hidden="true"><rect x="8" y="11" width="48" height="11" rx="5.5" fill="#e45d36"/><rect x="8" y="26" width="38" height="11" rx="5.5" fill="#2aa198"/><rect x="8" y="41" width="28" height="11" rx="5.5" fill="#eaf2ef"/><circle cx="49" cy="46.5" r="4.5" fill="#e45d36"/></svg>`;
}

export function esc(value) {
  return String(value ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

export function fmtBytes(n, digits = 1) {
  if (n === null || n === undefined || Number.isNaN(Number(n))) return "—";
  n = Number(n);
  if (n === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.min(units.length - 1, Math.floor(Math.log(Math.abs(n)) / Math.log(1024)));
  const value = n / Math.pow(1024, i);
  return `${value.toFixed(i === 0 ? 0 : value >= 100 ? 0 : digits)} ${units[i]}`;
}

export function fmtRate(bytes) {
  return `${fmtBytes(bytes || 0, 1)}/s`;
}

export function fmtUptime(seconds) {
  seconds = Number(seconds) || 0;
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

export function fmtDateTime(ts, opts = {}) {
  if (!ts) return "—";
  const date = new Date(Number(ts) * 1000);
  return new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", year: opts.year ? "numeric" : undefined, hour: "2-digit", minute: "2-digit", ...opts }).format(date);
}

export function fmtDateOnly(value) {
  if (!value) return "—";
  const date = typeof value === "number" ? new Date(value * 1000) : new Date(value + "T00:00:00");
  if (Number.isNaN(date.getTime())) return String(value);
  return new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", year: "numeric" }).format(date);
}

export function relTime(ts) {
  if (!ts) return "—";
  const diff = Math.floor(Date.now() / 1000 - Number(ts));
  if (diff < 10) return "just now";
  if (diff < 60) return `${diff}s ago`;
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
  if (diff < 86400 * 7) return `${Math.floor(diff / 86400)}d ago`;
  return fmtDateOnly(ts);
}

export function daysUntil(dateStr) {
  if (!dateStr) return null;
  const target = new Date(dateStr + "T00:00:00");
  if (Number.isNaN(target.getTime())) return null;
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  return Math.round((target - today) / 86400000);
}

export function initials(name) {
  const parts = String(name || "A").trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return "A";
  return (parts[0][0] + (parts[1] ? parts[1][0] : "")).toUpperCase();
}

export function randomPassword(length = 24) {
  const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%_-+";
  const bytes = new Uint32Array(length);
  crypto.getRandomValues(bytes);
  let out = "";
  for (let i = 0; i < length; i++) out += alphabet[bytes[i] % alphabet.length];
  return out;
}

export function debounce(fn, ms = 200) {
  let t;
  return (...args) => {
    clearTimeout(t);
    t = setTimeout(() => fn(...args), ms);
  };
}

export function listInput(value) {
  return String(value || "").split(/[\s,]+/).map((x) => x.trim()).filter(Boolean);
}

export function splitArgs(value) {
  const out = [];
  let cur = "", quote = null, has = false;
  for (const ch of String(value || "")) {
    if (quote) {
      if (ch === quote) quote = null;
      else cur += ch;
      has = true;
    } else if (ch === '"' || ch === "'") {
      quote = ch;
      has = true;
    } else if (/\s/.test(ch)) {
      if (has) { out.push(cur); cur = ""; has = false; }
    } else {
      cur += ch;
      has = true;
    }
  }
  if (has) out.push(cur);
  return out;
}

// ---------- toasts ----------

export function toast(message, type = "success", ms = 4200) {
  const stack = document.getElementById("toasts");
  if (!stack) return;
  const el = document.createElement("div");
  el.className = `toast ${type}`;
  const ic = type === "error" ? "alert" : type === "warn" ? "alert" : type === "info" ? "info" : "check";
  el.innerHTML = `${icon(ic)}<div>${esc(message)}</div>`;
  el.addEventListener("click", () => dismiss());
  stack.appendChild(el);
  let timer = setTimeout(dismiss, type === "error" ? Math.max(ms, 6500) : ms);
  function dismiss() {
    clearTimeout(timer);
    if (!el.isConnected) return;
    el.classList.add("leaving");
    setTimeout(() => el.remove(), 180);
  }
}

// ---------- modal system ----------

const modalStack = [];

export function openModal({ title = "", sub = "", body = "", footer = "", size = "", drawer = false, onClose = null, dismissible = true } = {}) {
  const root = document.getElementById("modal-root");
  const backdrop = document.createElement("div");
  backdrop.className = "modal-backdrop" + (drawer ? " drawer-backdrop" : "");
  backdrop.innerHTML = `<div class="modal ${size} ${drawer ? "drawer" : ""}" role="dialog" aria-modal="true" aria-label="${esc(title || "Dialog")}">
    <div class="modal-head"><div><h3>${esc(title)}</h3>${sub ? `<div class="modal-sub">${sub}</div>` : ""}</div><button type="button" class="modal-close" aria-label="Close dialog">${icon("x")}</button></div>
    <div class="modal-body">${body}</div>
    ${footer ? `<div class="modal-foot">${footer}</div>` : ""}
  </div>`;
  root.appendChild(backdrop);
  const modalEl = backdrop.querySelector(".modal");
  const entry = { backdrop, modalEl, onClose, closed: false, dismissible };
  modalStack.push(entry);
  document.body.style.overflow = "hidden";

  const close = () => {
    if (entry.closed) return;
    entry.closed = true;
    const idx = modalStack.indexOf(entry);
    if (idx >= 0) modalStack.splice(idx, 1);
    backdrop.remove();
    if (modalStack.length === 0) document.body.style.overflow = "";
    if (typeof onClose === "function") onClose();
  };
  entry.close = close;
  backdrop.querySelector(".modal-close").addEventListener("click", close);
  backdrop.addEventListener("mousedown", (e) => {
    if (e.target === backdrop && dismissible) close();
  });
  setTimeout(() => {
    const focusable = modalEl.querySelector("[autofocus], input:not([type=hidden]):not([disabled]), select, textarea, button.btn-primary");
    if (focusable && !entry.closed) focusable.focus({ preventScroll: true });
  }, 40);
  return { ...entry, root: backdrop, bodyEl: backdrop.querySelector(".modal-body"), footerEl: backdrop.querySelector(".modal-foot"), close };
}

export function closeAllModals() {
  while (modalStack.length > 0) {
    modalStack[modalStack.length - 1].close();
  }
  document.body.style.overflow = "";
}

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && modalStack.length > 0) {
    const top = modalStack[modalStack.length - 1];
    if (top.dismissible) top.close();
  }
});

export function setBusy(btn, busy, text = "Working…") {
  if (!btn) return;
  if (busy) {
    if (!btn.dataset.original) btn.dataset.original = btn.innerHTML;
    btn.disabled = true;
    btn.classList.add("is-busy");
    btn.innerHTML = `<span class="spinner"></span>${esc(text)}`;
  } else {
    btn.disabled = false;
    btn.classList.remove("is-busy");
    if (btn.dataset.original) {
      btn.innerHTML = btn.dataset.original;
      delete btn.dataset.original;
    }
  }
}

export function confirmDialog({ title = "Are you sure?", message = "", confirmText = "Confirm", cancelText = "Cancel", danger = false, typed = null } = {}) {
  return new Promise((resolve) => {
    let settled = false;
    const finish = (value) => {
      if (settled) return;
      settled = true;
      resolve(value);
      m.close();
    };
    const body = `<div class="confirm-message">${message}</div>
      ${typed ? `<div class="field"><label for="confirm-typed">Type <code class="mono">${esc(typed)}</code> to confirm</label><input id="confirm-typed" class="input mono" autocomplete="off" spellcheck="false" placeholder="${esc(typed)}"></div>` : ""}`;
    const m = openModal({
      title: esc(title),
      body,
      footer: `<button type="button" class="btn" data-cancel>${esc(cancelText)}</button><button type="button" class="btn ${danger ? "btn-danger" : "btn-primary"}" data-confirm ${typed ? "disabled" : ""}>${esc(confirmText)}</button>`,
      onClose: () => { if (!settled) { settled = true; resolve(false); } },
    });
    const okBtn = m.footerEl.querySelector("[data-confirm]");
    m.footerEl.querySelector("[data-cancel]").addEventListener("click", () => finish(false));
    okBtn.addEventListener("click", () => finish(true));
    if (typed) {
      const inp = m.bodyEl.querySelector("#confirm-typed");
      inp.addEventListener("input", () => { okBtn.disabled = inp.value !== typed; });
      inp.addEventListener("keydown", (e) => { if (e.key === "Enter" && inp.value === typed) finish(true); });
    } else {
      setTimeout(() => okBtn.focus({ preventScroll: true }), 50);
    }
  });
}

export async function copyText(text, btn = null) {
  let ok = false;
  try {
    await navigator.clipboard.writeText(text);
    ok = true;
  } catch (err) {
    try {
      const ta = document.createElement("textarea");
      ta.value = text;
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      ok = document.execCommand("copy");
      ta.remove();
    } catch (err2) {
      ok = false;
    }
  }
  if (ok) {
    toast("Copied to clipboard.", "success", 1800);
    if (btn) {
      const old = btn.innerHTML;
      btn.innerHTML = icon("check");
      setTimeout(() => { if (btn.isConnected) btn.innerHTML = old; }, 1200);
    }
  } else {
    toast("Could not copy automatically. Select the text and copy it manually.", "warn");
  }
}

export function bindCopyButtons(root = document) {
  root.querySelectorAll("[data-copy]").forEach((btn) => {
    if (btn.dataset.copyBound) return;
    btn.dataset.copyBound = "1";
    btn.addEventListener("click", (e) => {
      e.preventDefault();
      e.stopPropagation();
      copyText(btn.getAttribute("data-copy"), btn);
    });
  });
}

export async function downloadFile(url, fallbackName = "download") {
  let res;
  try {
    res = await fetch(url, { credentials: "same-origin" });
  } catch (err) {
    throw new Error("Download failed. Check the server connection.");
  }
  if (!res.ok) {
    let msg = `Download failed (${res.status}).`;
    try {
      const data = await res.json();
      if (data && data.error) msg = data.error;
    } catch (err) { /* ignore */ }
    throw new Error(msg);
  }
  const blob = await res.blob();
  let name = fallbackName;
  const cd = res.headers.get("Content-Disposition") || "";
  const match = cd.match(/filename="?([^";]+)"?/i);
  if (match) name = match[1];
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(href), 1500);
}

export function showCredentials({ title = "Credentials", sub = "", rows = [], note = "", extra = "" }) {
  const body = `<div class="creds-box">${rows.map((r) => `<div class="cred-row"><span>${esc(r.label)}</span><code>${esc(r.value)}</code><button type="button" class="copy-btn" data-copy="${esc(r.value)}" aria-label="Copy ${esc(r.label)}">${icon("copy")}</button></div>`).join("")}</div>
    ${extra || ""}
    ${note ? `<div class="notice" style="margin-top:14px">${icon("info")}<div>${esc(note)}</div></div>` : ""}`;
  const m = openModal({ title, sub, body, footer: `<button type="button" class="btn btn-primary" data-done>Done</button>` });
  bindCopyButtons(m.bodyEl);
  m.footerEl.querySelector("[data-done]").addEventListener("click", m.close);
  return m;
}

const ACTION_LABELS = {
  "auth.login": "Signed in",
  "auth.logout": "Signed out",
  "auth.setup": "Panel initialized",
  "auth.password": "Changed password",
  "auth.profile": "Updated profile",
  "site.create": "Created website",
  "site.update": "Updated website",
  "site.delete": "Deleted website",
  "site.apply": "Applied Caddy config",
  "domain.create": "Added domain",
  "domain.update": "Updated domain",
  "domain.delete": "Deleted domain",
  "dns.create": "Added DNS record",
  "dns.update": "Updated DNS record",
  "dns.delete": "Deleted DNS record",
  "dns.apply": "Applied DNS zones",
  "docker.container.create": "Started container",
  "docker.container.start": "Started container",
  "docker.container.stop": "Stopped container",
  "docker.container.restart": "Restarted container",
  "docker.container.kill": "Killed container",
  "docker.container.pause": "Paused container",
  "docker.container.unpause": "Resumed container",
  "docker.container.remove": "Removed container",
  "docker.image.pull": "Pulled image",
  "docker.image.remove": "Removed image",
  "docker.volume.create": "Created volume",
  "docker.volume.remove": "Removed volume",
  "docker.network.create": "Created network",
  "docker.network.remove": "Removed network",
  "docker.compose.deploy": "Deployed Compose stack",
  "docker.compose.up": "Started Compose stack",
  "docker.compose.down": "Stopped Compose stack",
  "docker.compose.restart": "Restarted Compose stack",
  "docker.compose.delete": "Removed Compose stack",
  "database.create": "Created database",
  "database.drop": "Dropped database",
  "database.query": "Ran SQL query",
  "database.password": "Reset database password",
  "database.user.drop": "Removed database user",
  "email.deploy": "Deployed mail server",
  "email.domain.add": "Added mail domain",
  "email.domain.delete": "Removed mail domain",
  "email.dkim": "Generated DKIM key",
  "email.dns": "Configured mail DNS",
  "email.mailbox.add": "Created mailbox",
  "email.mailbox.delete": "Deleted mailbox",
  "email.mailbox.password": "Reset mailbox password",
  "email.alias.add": "Created alias",
  "email.alias.delete": "Deleted alias",
  "backup.create": "Created backup",
  "backup.delete": "Deleted backup",
  "file.upload": "Uploaded file(s)",
  "file.write": "Saved file",
  "file.mkdir": "Created folder",
  "file.rename": "Renamed file",
  "file.delete": "Deleted file",
  "app.install": "Installed app",
  "update.apply": "Updated VPSDeck",
  "backup.schedule": "Automatic backup",
  "backup.restore": "Restored backup",
  "backup.offsite": "Off-site backup",
  "security.firewall": "Firewall",
  "security.ssh": "SSH hardening",
  "security.fail2ban": "Fail2ban",
  "auth.2fa": "Two-factor authentication",
  "notifications.update": "Updated alert settings",
  "notifications.test": "Sent test notification",
  "cache.clear": "Cleared cache",
  "service.start": "Started service",
  "service.stop": "Stopped service",
  "service.restart": "Restarted service",
  "service.reload": "Reloaded service",
};

export function actionLabel(action) {
  if (ACTION_LABELS[action]) return ACTION_LABELS[action];
  const parts = String(action || "").split(".");
  return parts[parts.length - 1].replace(/[_-]/g, " ").replace(/^\w/, (c) => c.toUpperCase());
}

export function actionIcon(action) {
  if (!action) return "activity";
  if (action.startsWith("auth.")) return "user";
  if (action.startsWith("site.")) return "globe";
  if (action.startsWith("domain.") || action.startsWith("dns.")) return "network";
  if (action.startsWith("docker.")) return "box";
  if (action.startsWith("database.")) return "database";
  if (action.startsWith("email.")) return "mail";
  if (action.startsWith("backup.")) return "archive";
  if (action.startsWith("file.")) return "folder";
  if (action.startsWith("app.")) return "grid";
  if (action.startsWith("update.")) return "download";
  if (action.startsWith("cache.")) return "trash";
  if (action.startsWith("service.")) return "wrench";
  return "activity";
}

export function showFormError(el, message) {
  if (!el) return;
  el.textContent = message;
  el.classList.add("show");
}

export function hideFormError(el) {
  if (!el) return;
  el.textContent = "";
  el.classList.remove("show");
}
