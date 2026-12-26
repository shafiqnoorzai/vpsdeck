# Security policy

VPSDeck is an administrator control panel: anyone who can sign in can change websites, DNS, containers, databases and mail on the host, and service actions run through `systemctl` as root. Treat the panel endpoint with the same care as root SSH access.

## Reporting a vulnerability

Open a private security advisory through GitHub ("Security" → "Report a vulnerability") on `shafiqnoorzai/vpsdeck`, or contact the maintainer directly. Please include reproduction steps, affected version and impact. Do not open a public issue for an unpatched vulnerability.

## Design controls in 0.17.0

- Passwords are hashed with bcrypt (cost 11) and never logged. The first admin password must be at least 12 characters.
- Session tokens are 256-bit random values; only their SHA-256 hash is stored. Cookies are `HttpOnly`, `SameSite=Lax`, and `Secure` when HTTPS is detected. Sessions expire after 12 hours (7 days with "keep me signed in").
- Every state-changing API call requires a per-session CSRF token in `X-CSRF-Token`, compared in constant time.
- Sign-in attempts are rate limited per client IP (8 per 5 minutes) with a generic error for bad credentials.
- Responses set a strict Content-Security-Policy (no inline or third-party scripts), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, and `Permissions-Policy`.
- Host commands are executed with `exec.CommandContext` and explicit argument arrays. User input is never passed through a shell. Container refs, image refs, domains, DNS values, identifiers, paths, ports, keys and hostnames are validated.
- Website document roots are confined to the configured web root by default. Caddy and BIND configurations are validated before reload and restored if validation or reload fails.
- The file manager only exposes `VPSDECK_WEB_ROOT` and static/PHP site roots. Paths are strictly parsed (no `..`, absolute paths, backslashes, NUL or control characters), every parent component is checked with `Lstat` and symlinks are never followed for browsing, reading, editing, uploading or downloading; deleting a symlink removes only the link. Editor reads are capped at 1 MB, editor saves at 2 MB and uploads at 64 MB per request; all file mutations are audited.
- The app store downloads only fixed official HTTPS URLs and caps downloads at 250 MB and extracted content at 450 MB / 25,000 files. Archive extraction rejects path traversal, absolute paths, symlinks, hard links and special files, normalises permissions, and strips the top-level archive directory. PHP apps get a dedicated database/user, run their installer as `www-data`, and return generated admin/database credentials once without storing passwords in VPSDeck's database. Docker app stacks bind only to `127.0.0.1` and store generated secrets in `0600` stack `.env` files; Caddy exposes them through HTTPS.
- File manager uploads are confined to allowed roots. Multipart uploads are capped at 64 MB per request, chunked uploads at 2 GB with 4 MB chunks, and URL downloads at 256 MB. Upload sessions live under `<data>/uploads` (0700, files 0600) with 128-bit random IDs, are bound to an allowed root, reject invalid names/paths and expire after 24 hours. URL uploads refuse schemes other than http/https, embedded credentials, and connections whose resolved IP is loopback, private, link-local, CGNAT, multicast or reserved; the check is enforced in the dialer to prevent DNS rebinding, and redirects are capped at five. Archive extraction uses the same traversal/symlink/size protections as the app store and extracts to a temp directory renamed into place only after success.
- **Scheduled automatic backups** only create local archives under `<data>/backups` (0600). The scheduler requires the authenticated admin session for API changes/run-now; background runs are serialized with a mutex and audited with IP `scheduler`. Retention deletes only automatic backups older than the configured 1–365 days, never manual backups. Schedule API input is validated (frequency, weekday/time ranges, scope non-empty, retention bounds).
- **Notifications (0.13.0):** email uses SMTP with STARTTLS/implicit TLS/none, optional AUTH and 30 s deadlines; Telegram uses the HTTPS Bot API. SMTP passwords and bot tokens are stored in the panel settings DB, never returned by the API, and blank form fields preserve saved values. The alert monitor runs only when explicitly enabled, uses per-event cooldowns and `alert_state` deduplication to prevent spam, and logs every delivery attempt to `notification_log`. Login alerts include IP, method and user agent.
- **Off-site backups (0.17.0):** uploads go only to the configured WebDAV or S3-compatible endpoint over HTTP(S) (use HTTPS in production); WebDAV uses Basic Auth and MKCOL for missing folders, S3 uses path-style SigV4. When encryption is enabled, backups are encrypted locally with AES-256-GCM using a scrypt-derived key (N=32768, r=8, p=1) and random salt/nonce before upload; the passphrase is stored in panel settings, never returned by the API, and cannot be recovered. WebDAV passwords, S3 keys and passphrases are never echoed in API responses; blank form fields retain existing values. Upload attempts to ready backups are audited.
- **Backup restore (0.16.0):** restore requires an authenticated session + CSRF and an explicit `{confirm:true}` body. Before any restore VPSDeck creates an automatic safety backup of the current site files or database; a failure to create that safety copy aborts the restore. Site archives are extracted with the same path/symlink/size protections as app installs into a temp directory beside the document root, chowned to the site root's owner, then atomically swapped in; the old directory is removed only after a successful swap. Database restore runs the SQL through the configured mysql/psql client with the configured credentials and 15-minute timeout. All restores are audited as `backup.restore`; panel-state restore is intentionally manual.
- **Two-factor authentication (0.12.0):** TOTP secrets are 160-bit random (base32), verified with RFC 6238 SHA-1/6-digit/30s and ±1 period skew using constant-time compare. Login with 2FA enabled returns only a random 5-minute single-use challenge token (stored as SHA-256 hash in memory, 5 attempts max) and creates no session until a valid TOTP or recovery code is supplied. Eight recovery codes (80-bit random each) are shown once and stored only as SHA-256 hashes; each is invalidated on use. Disabling requires the account password and a valid TOTP/recovery code. Setup, enable, login rate-limiting and failures are audited.
- Self-update is authenticated + CSRF protected, downloads only the latest release assets reported by the configured GitHub release API over HTTPS, verifies the archive SHA-256 against the release's `checksums.txt`, rejects non-ELF binaries, and replaces the executable via a same-directory temp file + atomic rename. It requires a writable binary directory (the root-run systemd service normally satisfies this) and is disabled in dry-run mode. All attempts are audited as `update.apply`.
- The container inspect view masks common secret-like environment variables until explicitly revealed.
- Database, mailbox and user passwords are generated with `crypto/rand`, returned once, and not persisted by VPSDeck.
- Every sign-in and change is written to the audit log with user, IP, status and detail.

## Deployment checklist

- Put the panel behind HTTPS. Either install with `VPSDECK_DOMAIN=panel.example.com` (Caddy obtains a certificate) or reverse-proxy the panel's HTTP port through your own TLS terminator. Set `VPSDECK_SECURE_COOKIES=1` if your proxy does not send `X-Forwarded-Proto: https`.
- Do not expose port 8080 directly to the public internet when using a domain. Restrict it with a firewall or bind it to loopback.
- Restrict access by IP allowlist or a VPN where possible. 2FA and user roles are not part of 0.17.0.
- Keep the host patched (`unattended-upgrades`), enable a firewall (for example UFW: allow 22, 80, 443; only 25/143/465/587/993 if running mail) and fail2ban.
- Sign in over a trusted network. The SQL console intentionally executes administrator-level SQL and the terminal-style actions are powerful.
- VPSDeck needs root for Docker, Caddy/BIND reloads, systemd control and local database socket/peer auth. Run it only on a server you control and do not expose the data directory (`/var/lib/vpsdeck`) to other users; it is created with mode 0700.
- Back up `/var/lib/vpsdeck` (panel database, backups and mail data) and the website roots. Local backups are not a substitute for off-server copies.
- Mail: open only the ports you need, publish SPF/DKIM/DMARC, set a matching PTR record, and replace the generated self-signed mail certificate with a trusted certificate before relying on it.

## Known limitations

- No two-factor authentication, multi-user roles or API tokens yet.
- Session and login rate-limit state is in process memory for the limiter (sessions persist in SQLite); it resets on restart.
- Dry-run mode is for demos/tests, not a security boundary.
- The panel does not automatically configure host firewalls, SSH hardening, unattended upgrades, fail2ban jails, or DNS delegation at registrars.
- Mailbox and DNS data mirrors rely on the panel being the only writer to those systems; changes made directly in Docker Mailserver or BIND are not imported back.
