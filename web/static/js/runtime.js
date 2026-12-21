// Shared client runtime: state, API access, navigation and lifecycle hooks.

export const state = {
  user: null,
  csrf: null,
  auth: null,
  query: {},
  page: "dashboard",
  timers: [],
  cleanups: [],
  host: null,
  dockerTab: "containers",
  dbEngine: "mysql",
  mailDomain: null,
  dnsZone: null,
  fmRoot: null,
  fmPath: "",
};

export const hooks = {
  unauthorized: null,
};

export async function api(path, opts = {}) {
  const method = (opts.method || "GET").toUpperCase();
  const headers = { Accept: "application/json" };
  const init = { method, headers, credentials: "same-origin" };
  if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(opts.body);
  }
  if (method !== "GET" && state.csrf) {
    headers["X-CSRF-Token"] = state.csrf;
  }
  let res;
  try {
    res = await fetch("/api" + path, init);
  } catch (err) {
    throw new Error("Cannot reach the VPSDeck server. Check that the service is running.");
  }
  let data = null;
  const text = await res.text();
  if (text) {
    try {
      data = JSON.parse(text);
    } catch (err) {
      data = null;
    }
  }
  if (!res.ok) {
    if (res.status === 401 && !opts.noRedirect) {
      if (hooks.unauthorized) hooks.unauthorized();
    }
    const message = (data && data.error) || `Request failed (${res.status}).`;
    const error = new Error(message);
    error.status = res.status;
    error.data = data;
    throw error;
  }
  return data;
}

export function navigate(path) {
  const target = "#/" + path.replace(/^#\/?/, "");
  if (location.hash === target) {
    if (hooks.reroute) hooks.reroute();
  } else {
    location.hash = target;
  }
}

export function replacePath(path) {
  history.replaceState(null, "", "#/" + path.replace(/^#\/?/, ""));
}

export function parseHash() {
  const raw = location.hash.replace(/^#\/?/, "");
  const [pathPart, queryPart] = raw.split("?");
  const page = (pathPart || "dashboard").replace(/\/+$/, "") || "dashboard";
  const query = {};
  if (queryPart) {
    new URLSearchParams(queryPart).forEach((value, key) => {
      query[key] = value;
    });
  }
  return { page, query };
}

export function addTimer(id) {
  state.timers.push(id);
  return id;
}

export function clearTimers() {
  for (const id of state.timers) clearInterval(id);
  state.timers = [];
}

export function onCleanup(fn) {
  state.cleanups.push(fn);
}

export function runCleanups() {
  for (const fn of state.cleanups) {
    try {
      fn();
    } catch (err) {
      /* ignore cleanup errors */
    }
  }
  state.cleanups = [];
}

export function setHostInfo(host) {
  if (!host) return;
  state.host = host;
  const set = (id, value) => {
    const el = document.getElementById(id);
    if (el && value !== undefined && value !== null) el.textContent = value;
  };
  set("topbar-host", host.hostname);
  set("side-host", host.hostname);
  const ip = host.ipv4 || host.ipv6 || "no public IP";
  set("topbar-ip", ip);
  set("side-ip", ip);
}

export function setDocumentTitle(title) {
  document.title = title ? `${title} · VPSDeck` : "VPSDeck · Server control panel";
}

export function showLoading() {
  const page = document.getElementById("page");
  if (!page) return;
  page.innerHTML = `<div class="page-skeleton"><div class="skeleton sk-head"></div><div class="skeleton sk-panel"></div><div class="sk-row"><div class="skeleton"></div><div class="skeleton"></div><div class="skeleton"></div></div></div>`;
}

export function randomPassword(length = 24) {
  const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%_-+";
  const bytes = new Uint32Array(length);
  crypto.getRandomValues(bytes);
  let out = "";
  for (let i = 0; i < length; i++) out += alphabet[bytes[i] % alphabet.length];
  return out;
}
