import { api } from "../runtime.js";
import { icon, esc, toast, setBusy, showFormError, hideFormError, fmtDateTime } from "../ui.js";

const EVENT_LABELS = {
  "service.down": "Service down",
  "disk.high": "Disk usage",
  "memory.high": "Memory usage",
  "backup.failed": "Backup failure",
  "admin.login": "Admin login",
  "test": "Test message",
};

function logRowsHTML(logs) {
  if (!logs || logs.length === 0) {
    return `<div class="empty"><div class="empty-icon">${icon("bell")}</div><h3>No notifications sent yet</h3><p>Save a channel and use a Test button, or wait for an alert condition.</p></div>`;
  }
  return `<div class="table-wrap"><table class="table">
    <thead><tr><th>When</th><th>Event</th><th>Channel</th><th>Subject</th><th>Status</th></tr></thead>
    <tbody>${logs.map((l) => `<tr>
      <td class="mono muted">${esc(fmtDateTime(l.created_at))}</td>
      <td><span class="badge badge-teal">${esc(EVENT_LABELS[l.event] || l.event)}</span></td>
      <td><span class="badge ${l.channel === "email" ? "badge-violet" : "badge-blue"}">${esc(l.channel)}</span></td>
      <td><div class="cell-main">${esc(l.subject)}</div>${l.error ? `<div class="cell-sub" style="color:var(--red)">${esc(l.error)}</div>` : ""}</td>
      <td><span class="badge ${l.status === "sent" ? "badge-green" : "badge-red"}">${esc(l.status)}</span></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

export async function render(view) {
  const data = await api("/notifications");
  const c = data.config || {};
  const logs = data.logs || [];
  view.innerHTML = `
    <div class="page-head">
      <div><h1>Notifications</h1><p class="page-sub">Email and Telegram alerts for service health, disk/memory thresholds, backup failures and administrator sign-ins.</p></div>
      <div class="page-actions"><button type="button" class="btn btn-sm" data-nt-refresh>${icon("refresh")}Refresh log</button></div>
    </div>
    <form id="notify-form" novalidate>
      <div class="form-error" id="notify-error" role="alert"></div>
      <section class="panel" style="margin-bottom:16px">
        <div class="panel-head">
          <div class="panel-title-row"><div class="panel-title">Alert delivery</div><div class="panel-sub">Choose how VPSDeck reaches you</div></div>
          <label class="check"><input type="checkbox" id="nt-enabled" ${c.enabled ? "checked" : ""}><span><strong>Alerts enabled</strong></span></label>
        </div>
        <div class="panel-body">
          <p class="form-note" style="line-height:1.55">Alerts are sent to every enabled channel. Disk and memory alerts repeat every 6 hours while usage stays high; service alerts repeat every 30 minutes while down; a recovery message is sent when the condition clears. New admin logins include IP address, method and user agent.</p>
          <div class="row wrap" style="margin-top:14px;gap:9px">
            <button type="button" class="btn btn-primary" id="nt-save">${icon("save")}Save settings</button>
            <span class="form-note" style="align-self:center">Test buttons save current settings first, then send a test message.</span>
          </div>
        </div>
      </section>

      <div class="grid-2" style="align-items:start">
        <section class="panel">
          <div class="panel-head">
            <div class="panel-title-row"><div class="panel-title">Email (SMTP)</div><div class="panel-sub">Plain-text alerts through your mail server</div></div>
            <label class="check"><input type="checkbox" id="nt-email-enabled" ${c.email_enabled ? "checked" : ""}><span>Enabled</span></label>
          </div>
          <div class="panel-body">
            <div class="form-grid">
              <div class="field"><label for="nt-smtp-host">SMTP host</label><input class="input mono" id="nt-smtp-host" value="${esc(c.smtp_host || "")}" placeholder="mail.forum.af" autocomplete="off" spellcheck="false"></div>
              <div class="field"><label for="nt-smtp-port">Port</label><input class="input mono" id="nt-smtp-port" type="number" min="1" max="65535" value="${esc(String(c.smtp_port || 587))}"></div>
              <div class="field"><label for="nt-smtp-security">Security</label><select class="input" id="nt-smtp-security">
                <option value="starttls" ${c.smtp_security !== "tls" && c.smtp_security !== "none" ? "selected" : ""}>STARTTLS (port 587)</option>
                <option value="tls" ${c.smtp_security === "tls" ? "selected" : ""}>Implicit TLS (port 465)</option>
                <option value="none" ${c.smtp_security === "none" ? "selected" : ""}>None (local relay only)</option>
              </select></div>
              <div class="field"><label for="nt-smtp-user">Username <span class="muted">(optional)</span></label><input class="input mono" id="nt-smtp-user" value="${esc(c.smtp_username || "")}" autocomplete="off" spellcheck="false"></div>
              <div class="field span-2"><label for="nt-smtp-pass">Password</label><input class="input" id="nt-smtp-pass" type="password" autocomplete="new-password" placeholder="${c.smtp_password_set ? "Saved — leave blank to keep" : "SMTP password"}"></div>
              <div class="field"><label for="nt-smtp-from">From address</label><input class="input mono" id="nt-smtp-from" value="${esc(c.smtp_from || "")}" placeholder="vpsdeck@example.com" autocomplete="off" spellcheck="false"></div>
              <div class="field"><label for="nt-smtp-to">To addresses</label><input class="input mono" id="nt-smtp-to" value="${esc(c.smtp_to || "")}" placeholder="you@example.com, ops@example.com" autocomplete="off" spellcheck="false"></div>
            </div>
            <div class="row wrap" style="margin-top:14px;gap:8px">
              <button type="button" class="btn btn-sm" data-test-channel="email">${icon("mail")}Send test email</button>
              <span class="form-note" style="align-self:center">${c.smtp_password_set ? "Password is saved." : "No password saved yet."}</span>
            </div>
          </div>
        </section>

        <div class="stack">
          <section class="panel">
            <div class="panel-head">
              <div class="panel-title-row"><div class="panel-title">Telegram</div><div class="panel-sub">Instant messages from a bot</div></div>
              <label class="check"><input type="checkbox" id="nt-tg-enabled" ${c.telegram_enabled ? "checked" : ""}><span>Enabled</span></label>
            </div>
            <div class="panel-body">
              <div class="form-grid one">
                <div class="field"><label for="nt-tg-token">Bot token</label><input class="input mono" id="nt-tg-token" type="password" autocomplete="new-password" placeholder="${c.telegram_token_set ? "Saved — leave blank to keep" : "123456:ABC-DEF…"}"><div class="hint">Create a bot with @BotFather in Telegram to get a token. Token is stored on the server and never returned by the API.</div></div>
                <div class="field"><label for="nt-tg-chat">Chat ID</label><input class="input mono" id="nt-tg-chat" value="${esc(c.telegram_chat_id || "")}" placeholder="-1001234567890" autocomplete="off" spellcheck="false"><div class="hint">Your user ID or a group/channel ID (for groups, add the bot first).</div></div>
              </div>
              <div class="row wrap" style="margin-top:14px;gap:8px">
                <button type="button" class="btn btn-sm" data-test-channel="telegram">${icon("send")}Send test message</button>
                <span class="form-note" style="align-self:center">${c.telegram_token_set ? "Bot token is saved." : "No token saved yet."}</span>
              </div>
            </div>
          </section>

          <section class="panel">
            <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Events & thresholds</div><div class="panel-sub">What triggers an alert</div></div></div>
            <div class="panel-body">
              <div class="grid-2" style="gap:8px 16px">
                <label class="check"><input type="checkbox" id="nt-ev-service" ${c.event_service_down ? "checked" : ""}><span>Service down (installed systemd services)</span></label>
                <label class="check"><input type="checkbox" id="nt-ev-disk" ${c.event_disk_high ? "checked" : ""}><span>Disk usage over threshold</span></label>
                <label class="check"><input type="checkbox" id="nt-ev-memory" ${c.event_memory_high ? "checked" : ""}><span>Memory usage over threshold</span></label>
                <label class="check"><input type="checkbox" id="nt-ev-backup" ${c.event_backup_failed ? "checked" : ""}><span>Backup failures</span></label>
                <label class="check"><input type="checkbox" id="nt-ev-login" ${c.event_admin_login ? "checked" : ""}><span>New admin login</span></label>
              </div>
              <div class="form-grid" style="margin-top:14px">
                <div class="field"><label for="nt-disk-th">Disk threshold (%)</label><input class="input mono" id="nt-disk-th" type="number" min="50" max="99" value="${esc(String(c.disk_threshold || 85))}"></div>
                <div class="field"><label for="nt-memory-th">Memory threshold (%)</label><input class="input mono" id="nt-memory-th" type="number" min="50" max="99" value="${esc(String(c.memory_threshold || 85))}"></div>
              </div>
            </div>
          </section>
        </div>
      </div>
    </form>

    <section class="panel" style="margin-top:16px">
      <div class="panel-head"><div class="panel-title-row"><div class="panel-title">Recent notifications</div><div class="panel-sub">Last 60 delivery attempts</div></div></div>
      <div id="notify-logs">${logRowsHTML(logs)}</div>
    </section>`;

  const q = (sel) => view.querySelector(sel);
  const err = q("#notify-error");
  const payload = () => ({
    enabled: q("#nt-enabled").checked,
    email_enabled: q("#nt-email-enabled").checked,
    smtp_host: q("#nt-smtp-host").value.trim(),
    smtp_port: Number(q("#nt-smtp-port").value) || 587,
    smtp_security: q("#nt-smtp-security").value,
    smtp_username: q("#nt-smtp-user").value.trim(),
    smtp_password: q("#nt-smtp-pass").value,
    smtp_from: q("#nt-smtp-from").value.trim(),
    smtp_to: q("#nt-smtp-to").value.trim(),
    telegram_enabled: q("#nt-tg-enabled").checked,
    telegram_token: q("#nt-tg-token").value.trim(),
    telegram_chat_id: q("#nt-tg-chat").value.trim(),
    event_service_down: q("#nt-ev-service").checked,
    event_disk_high: q("#nt-ev-disk").checked,
    event_memory_high: q("#nt-ev-memory").checked,
    event_backup_failed: q("#nt-ev-backup").checked,
    event_admin_login: q("#nt-ev-login").checked,
    disk_threshold: Number(q("#nt-disk-th").value) || 85,
    memory_threshold: Number(q("#nt-memory-th").value) || 85,
  });
  q("#nt-save").addEventListener("click", async (e) => {
    hideFormError(err);
    const btn = e.currentTarget;
    setBusy(btn, true, "Saving…");
    try {
      await api("/notifications", { method: "PUT", body: payload() });
      toast("Notification settings saved.");
      await render(view);
    } catch (e2) {
      setBusy(btn, false);
      showFormError(err, e2.message || "Could not save settings.");
    }
  });
  view.querySelectorAll("[data-test-channel]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      hideFormError(err);
      const channel = btn.dataset.testChannel;
      setBusy(btn, true, "Sending…");
      try {
        await api("/notifications", { method: "PUT", body: payload() });
        const res = await api("/notifications/test", { method: "POST", body: { channel } });
        toast(res.message || `Test ${channel} notification sent.`);
        await render(view);
      } catch (e2) {
        setBusy(btn, false);
        const msg = e2.message || `Test ${channel} failed.`;
        showFormError(err, msg);
        toast(msg, "error");
        err.scrollIntoView({ behavior: "smooth", block: "center" });
        // Refresh the delivery log without replacing the form, so the error stays visible.
        try {
          const latest = await api("/notifications");
          const box = view.querySelector("#notify-logs");
          if (box) box.innerHTML = logRowsHTML(latest.logs || []);
        } catch (_) { /* keep the visible error */ }
      }
    });
  });
  q("[data-nt-refresh]").addEventListener("click", async () => { await render(view); });
}
