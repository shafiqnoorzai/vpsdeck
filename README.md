# VPSDeck

**A modern server control panel for Debian and Ubuntu.** App store, websites, file manager, Docker, email, DNS, domains, databases and backups in one focused, single-binary panel.

[![CI](https://github.com/shafiqnoorzai/vpsdeck/actions/workflows/ci.yml/badge.svg)](https://github.com/shafiqnoorzai/vpsdeck/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/shafiqnoorzai/vpsdeck)](https://github.com/shafiqnoorzai/vpsdeck/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-16837a.svg)](LICENSE)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B-0b1e2b.svg)](go.mod)

![VPSDeck dashboard](docs/screenshots/dashboard.png)

VPSDeck is for people who run a VPS and want a clean control panel without giving up the real Linux tools underneath. It writes and validates Caddy site configs, BIND zones, Docker Compose stacks, database objects and Docker Mailserver accounts, manages website files, and shows every change in an audit log.

- **Single 11 MB binary** with the full frontend, fonts and SQLite embedded. No Node.js, no external CDN, no separate database server.
- **Real integrations, not mock-ups:** Caddy, BIND 9, Docker + Compose, MariaDB/MySQL, PostgreSQL and Docker Mailserver.
- **Safe by construction:** commands run without a shell, generated configs are validated before reload and rolled back on failure, and destructive actions ask for typed confirmation.
- **App store with one-click installers:** WordPress, phpBB, Flarum, **Simple Machines Forum**, **Roundcube webmail**, **Adminer**, Uptime Kuma, Vaultwarden, Gitea and n8n. VPSDeck downloads official archives or deploys managed Compose stacks, creates databases, publishes HTTPS sites and shows admin credentials once.
- **Built-in panel updates:** the dashboard checks GitHub for a newer VPSDeck release, shows an Update button, verifies the official checksum, replaces the binary atomically and restarts the panel automatically.
- **Two-factor authentication:** set up TOTP in Settings (Google Authenticator, Bitwarden, 1Password, Aegis, …) with 8 one-time recovery codes; sign-in then requires the password plus a 6-digit code or recovery code.
- **Alerts & notifications:** email (SMTP) and Telegram alerts for service down/recovery, disk or memory above 85% (configurable), backup failures and new admin logins, with test buttons and a delivery log under System → Notifications.
- **File manager included:** browse website roots, upload with drag-and-drop, edit text files, rename, download and delete — confined to managed web roots and protected against path traversal and symlink escapes.
- **Light and dark themes**, responsive down to mobile, keyboard-friendly dialogs.

## A look inside

| Overview | App store |
| --- | --- |
| ![Dashboard](docs/screenshots/dashboard.png) | ![App store](docs/screenshots/apps.png) |
| **File manager** | **Docker** |
| ![File manager](docs/screenshots/files.png) | ![Docker](docs/screenshots/docker.png) |
| **Databases** | **Email** |
| ![Databases](docs/screenshots/databases.png) | ![Email](docs/screenshots/email.png) |
| **Websites** | **DNS** |
| ![Websites](docs/screenshots/websites.png) | ![DNS](docs/screenshots/dns.png) |
| **Domains** | **Backups** |
| ![Domains](docs/screenshots/domains.png) | ![Backups](docs/screenshots/backups.png) |

More screenshots: [server](docs/screenshots/server.png), [SQL console](docs/screenshots/sql-console.png), [dark dashboard](docs/screenshots/dashboard-dark.png), [mobile](docs/screenshots/mobile.png), [login](docs/screenshots/login.png).

> UI screenshots use demo data in dry-run mode; the container list on the Docker page comes from a real Docker host.

## Features

### Websites
- Static sites, PHP apps (PHP-FPM 8.x socket) and reverse proxies, with domain aliases.
- **PHP-FPM ready:** the installer installs `php-fpm`, `php-cli` and common extensions (MySQL, curl, mbstring, XML, zip, GD, intl, bcmath, SQLite) and starts the distro's FPM pool. The website dialog reads the live FPM sockets and only offers versions that are actually running; saving a PHP site without its socket returns a clear install hint instead of a 502.
- Automatic HTTPS via Caddy (Let's Encrypt), internal self-signed TLS, custom certificate files, or HTTP only.
- `caddy validate` before every reload; a bad config is rolled back so other sites stay online during validation, and reload failures restore the previous snippets.
- Starter page created for new static/PHP roots; view the generated Caddy block from the UI; enable/disable sites with one click.
- "Apply all configs" re-syncs Caddy from panel state at any time.

### File manager
- A **Files** page under Hosting lists every location you can manage: the base website root (`VPSDECK_WEB_ROOT`) and each static/PHP site's document root. Proxy sites are excluded.
- Browse folders with breadcrumbs, filter the current folder, toggle hidden dotfiles, and sort-by-name listing (folders, symlinks, files).
- **Upload** multiple files with the Upload button or by dragging and dropping onto the panel (64 MB per request). Existing filenames trigger an overwrite confirmation before anything is written.
- **Edit text files** in the browser: HTML, CSS, JS/TS, JSON, PHP, Python, Go, Markdown, YAML, `.htaccess`, `.env` and similar files up to 1 MB load in an editor with line/byte count, Tab indentation and Ctrl/Cmd+S saves (up to 2 MB). Binary or larger files are shown as non-editable and can be downloaded.
- Create files and folders, rename items inside their folder, download files, delete files, and delete folders recursively with typed confirmation.
- New and edited files keep their permissions and owner; new files inherit their parent folder's owner so PHP-FPM/Caddy can keep working normally. Writes are atomic (temp file + rename).
- Access is confined to the listed roots. Absolute paths, `..`, backslashes, NUL/control characters and symlinks in any parent component are rejected; deleting a symlink only removes the link, never its target.
- **Files** buttons in the Websites table jump straight to that site's document root. Every write, upload, rename, mkdir and delete is recorded in the activity log.
- **Online uploader (0.5.0):** an Uploads dock shows per-file progress, percentage, transferred/total size and speed for queued and active transfers (two concurrent uploads). Finished/failed items can be dismissed, cleared, retried or cancelled, and the dock can be minimised.
- **Large resumable uploads:** files larger than 8 MB automatically use 4 MB chunked uploads (`/api/files/upload/init` → `/chunk` → `/complete`) up to 2 GB, with offset validation, automatic resume from the last received byte on retry, overwrite confirmation and server-side session cleanup on cancel (24 h expiry).
- **Folder uploads and clipboard paste:** pick a folder with the folder picker or drag-and-drop folders to preserve their directory structure (folders are created safely via `mkdirs`); paste images or files from the clipboard with Ctrl/Cmd+V into the current folder.
- **Upload from URL:** download an external file directly into the current folder (256 MB limit) with optional filename override. Only `http://`/`https://` without embedded credentials are allowed; DNS results that resolve to loopback, private, link-local, CGNAT, multicast or reserved IPs are refused at dial time, redirects are capped at 5, and the same overwrite flow applies.
- **Extract archives online:** `.zip`, `.tar.gz` and `.tgz` files get an Extract action that unpacks them into a new folder named after the archive (safe extraction in a temp dir, atomic rename, conflict if the folder exists, no leftover partial files on failure).

### App store
- A curated catalog with one-click installs for **WordPress**, **phpBB**, **Flarum**, **Simple Machines Forum**, **Roundcube**, **Adminer**, **Uptime Kuma**, **Vaultwarden**, **Gitea** and **n8n**.
- **PHP apps** (WordPress, phpBB, Flarum, Simple Machines Forum): VPSDeck downloads the official archive, verifies and safely extracts it, creates a dedicated MariaDB database and user with generated credentials, writes the app config and runs the app's own installer as `www-data` to create the tables and admin account. No manual browser setup step.
- **Docker apps** (Roundcube, Uptime Kuma, Vaultwarden, Gitea, n8n): deploy as managed VPSDeck Compose stacks with persistent volumes, bound to a free loopback port and published at `https://<domain>` through Caddy. Secrets such as Vaultwarden's admin token live in the stack's `0600` `.env`, never in the compose file. Roundcube runs the latest 1.7 security release with persistent SQLite and config volumes; its IMAP (`ssl://mail.<domain>:993`) and SMTP (`tls://mail.<domain>:587`) settings are derived from the install domain (e.g. `webmail.forum.af` → `mail.forum.af`).
- The install dialog checks live PHP-FPM sockets, only offers compatible versions (Flarum requires PHP 8.3+), accepts an optional admin password (blank generates a strong 20-character one) and validates domains/usernames/emails before doing any work.
- After installation, a one-time credentials dialog shows the admin URL, username, generated password and database details with copy buttons; passwords are never written to the panel database. The installed-apps table links straight to the app admin, its files (PHP) or the Docker page (Compose).
- Archive handling rejects path traversal, symlinks/hard links, special files and oversized archives; failed installs roll back the domain, site, database and files they created. Every install is recorded in the activity log.

### Docker & Compose
- Containers with live CPU/memory usage, state, ports and Compose project labels.
- Run containers from any image with ports, env vars, volumes, restart policy, hostname, network and command arguments.
- Start, stop, restart, pause/unpause, inspect, view logs and remove (with force option when running).
- Inspect drawer shows ports, networks, mounts, command and environment variables — secret-like keys are masked until revealed.
- Manage images (pull/remove), volumes (create/remove) and networks (create/remove).
- Compose stacks: write or edit YAML in the browser, validate with `docker compose config`, deploy as a managed project under `vpsdeck-<name>`, restart, stop or remove. External host stacks are listed read-only.

### Databases
- **MariaDB / MySQL** and **PostgreSQL** side by side with availability, version, databases, sizes and users.
- Create a database with a dedicated user, generated 24-character password and optional remote access for MySQL.
- Reset user passwords, drop users, drop databases.
- SQL console per database (1,000-row cap, 20 s timeout) with tabular results and clear error output.
- One-click database dump to local backups; connection credentials are shown once and never stored.

### Email
- Deploys a managed **Docker Mailserver** stack (Postfix + Dovecot + Rspamd) with persistent volumes, quotas, spoof protection and manual TLS.
- Generates a self-signed certificate for the mail hostname, or uses Let's Encrypt files if already present at `/etc/letsencrypt/live/<hostname>/`.
- Manage mail domains, mailboxes (password + quota) and aliases/forwarders through the official `setup` CLI; changes roll back cleanly if DMS rejects them.
- Generate/rotate Rspamd DKIM keys and read the ready-to-publish TXT value.
- Per-domain DNS checklist for MX, SPF, DMARC, DKIM and the mail host A record, with copy buttons and **Add missing records to zone** (adds them to the local DNS zone and applies BIND).
- Connection cheat sheet for IMAP (993), SMTP submission (465/587) and inbound MX (25).

### Domains & DNS
- Track domain registrar, renewal date, nameservers and notes, with expiry warnings.
- DNS records: `A`, `AAAA`, `CNAME`, `MX`, `TXT`, `NS`, `SRV`, `CAA` with validation, deduplication and TTL/priority controls.
- BIND zone rendering: SOA, automatic serials, apex NS defaults or explicit NS records, 255-byte TXT splitting, fully-qualified targets.
- `named-checkzone` validation, single aggregate `zones.conf` include, `named-checkconf` + reload with full rollback.
- One-click zone file export for external DNS providers, plus a live DNS lookup tool (A/AAAA/CNAME/MX/TXT/NS/SRV/CAA).

### Backups
- **Panel state:** consistent SQLite snapshot (`VACUUM INTO`) packed as `.tar.gz`.
- **Website files:** `.tar.gz` of a static/PHP document root.
- **Database dumps:** `.sql` from MariaDB/MySQL or PostgreSQL.
- Download or delete from the browser; backups live in `<data>/backups` with mode `0600`.
- **Automatic backups:** schedule a daily or weekly run at a server-local time, pick any combination of panel state, website files and database dumps, and keep automatic backups for 1–365 days (retention prunes only `Auto` backups; manual backups are kept). A background scheduler checks every 30 seconds, catches up missed slots after downtime, avoids overlapping runs and shows next/last-run status on the Backups page. **Run now** executes the saved backup set immediately.
- Scheduled backups are labelled `Auto` in the list and audited as `backup.schedule`; backups remain local, so download anything critical off the server.

- **Mobile-friendly sidebar and quick links:** the sidebar now starts with a 2-column Quick links grid (Websites, App store, Files, Databases, Email, Docker, Backups, Server) and has a close button, scrim, Escape-to-close, scroll lock, safe-area padding and auto-close after navigation on phones. The topbar toggle opens/closes the mobile drawer and collapses/expands the sidebar on desktop with the choice saved locally.

### Control panel updates
- The dashboard has a **VPSDeck updates** panel that checks the latest GitHub release and shows either "vX is up to date" or an **Update to vY** button, plus a link to the release notes.
- Clicking update asks for confirmation, downloads the release archive for this CPU architecture (`vpsdeck-linux-amd64.tar.gz` or `arm64`), downloads `checksums.txt` and verifies the SHA-256 checksum before doing anything else.
- The release archive is safely extracted, the new binary is checked to be a Linux ELF executable, and it is written to a temp file beside the current binary, fsynced and atomically renamed over it (mode 0755).
- The panel then re-execs itself with the new binary in the same process (no SSH, no manual systemctl). Sessions and SQLite data survive; the dashboard polls `/api/health` until the new version answers and reloads.
- Update checks are cached for 10 minutes; the "Check for updates" button forces a fresh check. Self-update is disabled in dry-run mode and when the binary directory is not writable. Every attempt is recorded in Activity as `update.apply`.

### Server, security & auditing
- Live CPU, memory and disk gauges plus 30-minute CPU/memory history sampled every 5 seconds.
- Systemd service control for Docker, Caddy, BIND, MariaDB, PostgreSQL, Fail2ban and OpenSSH (start/stop/restart, with confirmations; the panel cannot stop its own unit).
- Read-only security posture: UFW, Fail2ban, SSH root login and password authentication.
- Integration status for Caddy, Docker, BIND, database clients and the mail container.
- Audit log of sign-ins and changes with search, IP, status and timestamps.
- First-run admin setup, bcrypt hashes, HTTP-only sessions, CSRF protection, login rate limiting, CSP and security headers, profile/password management and light/dark themes.

## Install on Debian or Ubuntu

**Supported:** Debian 12 (bookworm), Debian 13 (trixie), Ubuntu 22.04 LTS, 24.04 LTS and 26.04 LTS on `amd64` or `arm64`.

```bash
curl -fsSL https://raw.githubusercontent.com/shafiqnoorzai/vpsdeck/main/scripts/install.sh -o vpsdeck-install.sh
sudo VPSDECK_DOMAIN=panel.example.com VPSDECK_ACME_EMAIL=you@example.com bash vpsdeck-install.sh
```

Omit `VPSDECK_DOMAIN` to serve the panel on `http://<server-ip>:8080` (useful before DNS is pointed). With a domain, the installer writes `/etc/caddy/vpsdeck/panel.caddy`, gets a certificate automatically and binds the panel to loopback. The panel's own snippet is named `panel.caddy`; VPSDeck only rewrites `site-*.caddy` files.

The installer is idempotent and:

1. Installs base utilities (`curl`, `openssl`, `tar`, `gzip`, `gnupg`, `iproute2`).
2. Installs feature packages on a fresh server — Docker Engine + Compose, PHP-FPM with common extensions, Caddy, BIND 9, MariaDB, PostgreSQL — unless skipped (see flags below).
3. Downloads the release binary for your architecture (or uses `VPSDECK_BIN=/path/to/vpsdeck`), verifies `checksums.txt`, and installs `/usr/local/bin/vpsdeck`.
4. Creates `/var/lib/vpsdeck`, `/var/www/vpsdeck`, `/etc/vpsdeck/vpsdeck.env` and `vpsdeck.service`.
5. Adds `import /etc/caddy/vpsdeck/*.caddy` to `/etc/caddy/Caddyfile` and `include "/etc/bind/vpsdeck/zones.conf";` to `/etc/bind/named.conf.local`, validating each and restoring a backup on failure.
6. Starts `vpsdeck.service`, waits for `GET /api/health`, and prints the panel URL.

Then open the panel URL and create the administrator account. Setup only works once, and there are no default credentials.

| Installer variable | Effect |
| --- | --- |
| `VPSDECK_DOMAIN` | Panel FQDN for Caddy HTTPS reverse proxy |
| `VPSDECK_ACME_EMAIL` | ACME account email for that site |
| `VPSDECK_VERSION` | `latest` | Release tag or version to download (for example `0.18.1`); `latest` follows GitHub's newest release |
| `VPSDECK_BIN` | Install this local binary instead of downloading |
| `VPSDECK_SKIP_DOCKER=1` | Skip Docker / Compose packages |
| `VPSDECK_SKIP_PHP=1` | Skip PHP-FPM and common PHP extensions |
| `VPSDECK_SKIP_CADDY=1` | Skip Caddy |
| `VPSDECK_SKIP_DNS=1` | Skip BIND 9 |
| `VPSDECK_SKIP_DATABASES=1` | Skip MariaDB and PostgreSQL |
| `VPSDECK_SKIP_PACKAGES=1` | Skip all optional package installation |

Check the host after installation:

```bash
vpsdeck doctor
systemctl status vpsdeck
journalctl -u vpsdeck -f
```

> **Upgrading from a checkout:** `make release` creates the same `vpsdeck-linux-amd64.tar.gz` / `arm64` archives and `checksums.txt`.

### Manual installation

<details>
<summary>Install without the script</summary>

```bash
# 1. Build (or download a release binary)
make build                 # -> bin/vpsdeck

# 2. Binary + directories
sudo install -m 0755 bin/vpsdeck /usr/local/bin/vpsdeck
sudo mkdir -p /etc/vpsdeck /var/lib/vpsdeck /var/www/vpsdeck /etc/caddy/vpsdeck /etc/bind/vpsdeck /var/lib/bind/vpsdeck
sudo chmod 700 /etc/vpsdeck /var/lib/vpsdeck

# 3. Configuration (see packaging/vpsdeck.env.example for every option)
sudo cp packaging/vpsdeck.env.example /etc/vpsdeck/vpsdeck.env

# 4. systemd
sudo cp packaging/vpsdeck.service /etc/systemd/system/vpsdeck.service
sudo systemctl daemon-reload && sudo systemctl enable --now vpsdeck

# 5. Caddy include (Caddyfile must exist and be valid before adding this line)
echo 'import /etc/caddy/vpsdeck/*.caddy' | sudo tee -a /etc/caddy/Caddyfile
sudo caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile && sudo systemctl reload caddy

# 6. BIND include (only if you want the panel to publish zones)
printf '// Managed by VPSDeck\n' | sudo tee /etc/bind/vpsdeck/zones.conf
echo 'include "/etc/bind/vpsdeck/zones.conf";' | sudo tee -a /etc/bind/named.conf.local
sudo named-checkconf && sudo systemctl reload named
```

The panel runs as root by design: Docker, systemd, Caddy/BIND reloads and local database socket/peer authentication need it. See [SECURITY.md](SECURITY.md).
</details>

## How the integrations work

| Area | Tool used | What VPSDeck manages |
| --- | --- | --- |
| Websites | **Caddy** | `site-<id>.caddy` snippets in `/etc/caddy/vpsdeck`, validation via `caddy validate`, reload via `systemctl reload caddy`; rollback restores previous snippets; document roots are managed through the Files page |
| App store | **Official archives + PHP CLI**, **Docker Compose** | PHP apps download official packages, create databases via `mysql`, run the app installers as `www-data` and sync Caddy; Compose apps deploy managed stacks under `/var/lib/vpsdeck/stacks/<slug>/` with loopback ports and Caddy HTTPS proxy sites |
| File manager | **Go `os` stdlib** | Confined to `VPSDECK_WEB_ROOT` and static/PHP site roots; symlink and traversal safe, atomic writes, owner/mode preservation, 64 MB multipart uploads, 2 GB chunked/resumable uploads, 256 MB SSRF-protected URL downloads, folder uploads, clipboard paste, archive extraction, 1 MB text edits |
| DNS | **BIND 9** | `db.<domain>` files in `/var/lib/bind/vpsdeck`, aggregate `/etc/bind/vpsdeck/zones.conf`, checks with `named-checkzone` and `named-checkconf`, reloads `named`; rollback restores files |
| Docker | **Docker CLI + Compose v2** | Containers, images, volumes, networks; managed stacks in `/var/lib/vpsdeck/stacks/<name>/docker-compose.yml` as project `vpsdeck-<name>` |
| Databases | **MariaDB/MySQL**, **PostgreSQL** | `mysql`/`mariadb` client (root socket) and `runuser -u postgres -- psql`; dumps via `mysqldump`/`mariadb-dump` and `pg_dump` |
| Email | **Docker Mailserver** | Stack in `/var/lib/vpsdeck/mail/`, container `vpsdeck-mail`, accounts via `docker exec … setup`, Rspamd DKIM via `setup config dkim` |
| Server & audit | **systemd**, `/proc`, **ufw/fail2ban checks** | Metrics collector, service actions, security posture, SQLite audit log |

### Wiring Caddy

The main Caddyfile must import the VPSDeck sites directory:

```caddyfile
import /etc/caddy/vpsdeck/*.caddy
```

VPSDeck refuses to write site snippets in live mode if the import is missing. When all sites are disabled, the generated dry-run Caddyfile simply drops the import.

### Wiring BIND

`named.conf.local` includes one generated file:

```bind
include "/etc/bind/vpsdeck/zones.conf";
```

VPSDeck rewrites `zones.conf` with every zone declaration on each apply. No globbing is required from BIND. The zone files use `ns1.<domain>` and `ns2.<domain>` as nameservers unless you add explicit `NS` records on `@`. Delegating your domain to this server (or an external DNS provider) remains a manual step at your registrar; use **Export zone** to move records elsewhere.

### Email requirements

- A hostname such as `mail.example.com` with an A record pointing to the VPS; set a matching PTR record at your VPS provider.
- Free ports **25, 143, 465, 587, 993** (many providers block outbound 25 by default).
- Publish the MX, SPF, DMARC, DKIM and mail host A records — the Email page prepares all of them.
- **TLS:** VPSDeck generates a self-signed certificate by default so SMTP/IMAP are encrypted immediately. For a trusted certificate, put Let's Encrypt `fullchain.pem` and `privkey.pem` in `/etc/letsencrypt/live/<mail-hostname>/` before the first deploy, or replace the files in `<data>/mail/certs/` and restart the mail container.
- **ClamAV is disabled** in the generated env file to keep memory use modest; enable it in `<data>/mail/mailserver.env` if you want antivirus scanning.
- Webmail is not bundled. Deploy Roundcube or SnappyMail as a Compose stack from the Docker page, or connect any IMAP/SMTP client.

## Configuration

All settings are environment variables read by `vpsdeck serve`. The installer writes them to `/etc/vpsdeck/vpsdeck.env`.

| Variable | Default | Purpose |
| --- | --- | --- |
| `VPSDECK_ADDR` | `:8080` (`127.0.0.1:8080` with a panel domain) | HTTP listen address |
| `VPSDECK_DATA_DIR` | `/var/lib/vpsdeck` | SQLite DB, backups, Compose stacks, mail data, generated dry-run configs |
| `VPSDECK_WEB_ROOT` | `/var/www/vpsdeck` | Default/parent directory for static and PHP site roots |
| `VPSDECK_CADDYFILE` | `/etc/caddy/Caddyfile` | Main Caddyfile validated before reload |
| `VPSDECK_CADDY_SITES_DIR` | `/etc/caddy/vpsdeck` | Directory for `site-*.caddy` snippets |
| `VPSDECK_CADDY_BIN` | `caddy` | Caddy binary |
| `VPSDECK_DNS_ZONES_DIR` | `/var/lib/bind/vpsdeck` | Rendered zone files (`db.<domain>`) |
| `VPSDECK_DNS_CONF_DIR` | `/etc/bind/vpsdeck` | Aggregate `zones.conf` include file |
| `VPSDECK_NAMED_CHECKZONE` | `named-checkzone` | Zone syntax checker |
| `VPSDECK_NAMED_CHECKCONF` | `named-checkconf` | BIND configuration checker |
| `VPSDECK_DOCKER_BIN` | `docker` | Docker CLI |
| `VPSDECK_MAIL_CONTAINER` | `vpsdeck-mail` | Name of the managed Docker Mailserver container |
| `VPSDECK_PHP_SOCKET_DIR` | `/run/php` | Directory scanned for running `php<version>-fpm.sock` pools |
| `VPSDECK_UPDATE_API_URL` | GitHub latest release API for `shafiqnoorzai/vpsdeck` | Release metadata endpoint used by the dashboard update checker (overridable for mirrors/tests) |
| `VPSDECK_MYSQL_USER` / `VPSDECK_MYSQL_PASSWORD` / `VPSDECK_MYSQL_HOST` | `root` / empty / empty (socket) | MariaDB/MySQL admin credentials (optional overrides) |
| `VPSDECK_PSQL_OS_USER` | `postgres` | OS account used via `runuser` for `psql`/`pg_dump`; set `none` to call clients directly |
| `VPSDECK_PG_PASSWORD` | empty | Optional `PGPASSWORD` when not using `runuser` |
| `VPSDECK_SECURE_COOKIES` | `0` | Force the `Secure` cookie flag (HTTPS is auto-detected from `X-Forwarded-Proto`) |
| `VPSDECK_ALLOW_EXTERNAL_ROOTS` | `0` | Allow website document roots outside `VPSDECK_WEB_ROOT` |
| `VPSDECK_DRY_RUN` | `0` | Generate configs under `<data>/generated`, skip Caddy/BIND reloads and Compose starts |

### Dry-run mode

`VPSDECK_DRY_RUN=1` is intended for development, demos and CI: Caddy snippets and BIND zones are written under `<data>/generated`, downloads and backups work, and no service is reloaded. Direct Docker container/image/volume actions still talk to the real Docker daemon. Never use dry-run as a security boundary.

## CLI

```text
vpsdeck serve      Start the panel (default)
vpsdeck doctor     Check OS, tools, root privileges and Docker reachability
vpsdeck version    Print the version
vpsdeck help       Show help
```

## API overview

All `/api/*` endpoints except auth bootstrap require a session cookie; state-changing requests also require `X-CSRF-Token`. Errors are `{"error":"…"}`.

| Group | Endpoints |
| --- | --- |
| Auth | `GET /api/auth/status`, `POST /api/auth/setup`, `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me`, `POST /api/auth/password`, `PUT /api/auth/profile` |
| System | `GET /api/health`, `GET /api/dashboard`, `GET /api/server`, `POST /api/server/services/{name}/{action}`, `GET /api/settings`, `GET /api/activity` |
| Websites | `GET|POST /api/sites`, `PUT|DELETE /api/sites/{id}`, `GET /api/sites/{id}/config`, `POST /api/sites/apply`, `GET /api/php` |
| Files | `GET /api/files/roots`, `GET /api/files`, `GET /api/files/read`, `GET /api/files/download`, `PUT /api/files/write`, `POST /api/files/mkdir`, `POST /api/files/rename`, `POST /api/files/upload`, `POST /api/files/upload/init`, `PUT /api/files/upload/chunk`, `POST /api/files/upload/complete`, `DELETE /api/files/upload`, `POST /api/files/upload-url`, `POST /api/files/extract`, `DELETE /api/files` |
| App store | `GET /api/apps`, `POST /api/apps/install` |
| Panel updates | `GET /api/update/check`, `POST /api/update/apply` |
| Domains & DNS | `GET|POST /api/domains`, `PUT|DELETE /api/domains/{id}`, `GET /api/dns`, `POST /api/dns/{domain}/records`, `PUT|DELETE /api/dns/records/{id}`, `POST /api/dns/apply`, `GET /api/dns/{domain}/export`, `GET /api/dns/lookup` |
| Docker | `GET /api/docker`, `POST /api/docker/containers`, `GET|DELETE /api/docker/containers/{ref}`, `GET …/logs`, `POST …/action`, `POST /api/docker/images/pull`, `DELETE /api/docker/images/{ref}`, `POST|DELETE /api/docker/volumes…`, `POST|DELETE /api/docker/networks…`, `GET|POST|DELETE /api/docker/compose…` |
| Databases | `GET|POST /api/databases`, `DELETE /api/databases/{engine}/{name}`, `POST /api/databases/{engine}/{name}/backup`, `POST …/users/{user}/password`, `DELETE …/users/{user}`, `POST /api/databases/query` |
| Email | `GET /api/email`, `POST /api/email/deploy`, `POST|DELETE /api/email/domains…`, `POST …/dkim`, `POST …/dns`, `POST /api/email/mailboxes`, `DELETE …/mailboxes/{id}`, `POST …/mailboxes/{id}/password`, `POST|DELETE /api/email/aliases…` |
| Backups | `GET|POST /api/backups`, `GET /api/backups/{id}/download`, `DELETE /api/backups/{id}`, `GET|PUT /api/backups/schedule`, `POST /api/backups/schedule/run` |

## Development

```bash
git clone https://github.com/shafiqnoorzai/vpsdeck.git
cd vpsdeck
go test ./...
make check      # gofmt + go vet + go test
make build      # bin/vpsdeck
make run        # dry-run on http://127.0.0.1:18080, data under /tmp/vpsdeck-dev
```

- **Backend:** Go 1.24+, `modernc.org/sqlite` (pure Go), `golang.org/x/crypto/bcrypt`. No CGO needed for release builds.
- **Frontend:** vanilla ES modules and CSS in `web/static`, embedded with `go:embed`. Edit files, rebuild, reload. No npm or bundler. Fonts are self-hosted WOFF2 (Bricolage Grotesque, DM Sans, IBM Plex Mono).
- **Tests:** unit and integration tests across `integrations`, `panel`, `store` and `system`, including an `httptest` end-to-end flow, app-store catalog/PHP detection/Compose deploy tests, archive-extraction safety tests, file-manager confinement/upload/editor tests, and fake-runner tests for config rollback, Docker argv, SQL quoting and Mailserver commands.
- During development the full UI was driven in headless Chromium (Puppeteer) across all pages, modals, CRUD flows, app-store install flows, file-manager uploads/edits/conflicts/deletes, SQL console, email DNS/DKIM flows, backups, dark theme and a 390×844 mobile viewport. Local shims were used for Docker Mailserver and database clients; host Docker was exercised read-only.

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for request flow, schema and sync algorithms, and [docs/FEATURES.md](docs/FEATURES.md) for the research-backed feature matrix.

## Limitations & roadmap

VPSDeck 0.18.1 is a complete single-admin panel, not a hosting billing platform. Known gaps:

- No 2FA, API tokens, multi-user roles/resellers, web terminal, cron editor or firewall/fail2ban rule editor.
- The file manager is intentionally limited to `VPSDECK_WEB_ROOT` and static/PHP site roots; it does not browse the whole server filesystem, and there is no archive/zip extraction or folder download yet.
- DNS publishing targets the local BIND server; Cloudflare/Route 53 integrations are not built in (export and copy-ready records are).
- Backups are local with manual restore; scheduling and S3/SFTP targets are future work.
- Mail data/account state lives in Docker Mailserver; changes made outside VPSDeck are not imported back.
- Restoring a panel snapshot or website archive is documented/manual.
- The app store ships ten curated apps; every installer creates a fresh database and document root (in-place migration of existing apps is not supported). Roundcube logs in with your existing mailbox credentials; the other Docker apps (Uptime Kuma, Vaultwarden, Gitea, n8n) may ask you to create their first admin account in the browser on first visit.

Planned next steps: two-factor authentication, scheduled **off-server** backup uploads (local scheduling and retention are in 0.6.0), Cloudflare DNS, firewall/fail2ban rule management, more app-catalog entries, and a restore workflow.

## Research & prior art

The feature set was cross-checked against [CloudPanel](https://www.cloudpanel.io/features/), [HestiaCP](https://hestiacp.com/features.html), [Virtualmin](https://www.virtualmin.com/features/), [1Panel](https://1panel.pro/), [Coolify](https://github.com/coollabsio/coolify) and the [Docker Mailserver documentation](https://docker-mailserver.github.io/docker-mailserver/latest/). Details and the resulting matrix are in [docs/FEATURES.md](docs/FEATURES.md).

## Project status

VPSDeck 0.18.1 was built and verified on Debian 13:

- `go test ./...` passes across `integrations`, `panel`, `store` and `system`; `go vet` and `gofmt` are clean.
- The embedded UI was driven in headless Chromium across every page and flow with zero console or network errors, including file-manager create/edit/upload/conflict/rename/delete flows, light/dark themes and a 390×844 mobile viewport.
- Caddy config validation ran against a real Caddy binary. BIND reloads, live database servers and the Docker Mailserver `setup` CLI were exercised with fake runners/shims so the build machine's host services were not modified; Docker container listing, stats, inspect and logs ran against the real Docker daemon.
- `scripts/install.sh` passed `bash -n` and its download/checksum URLs match the published release assets; it has not been executed end-to-end on a clean VPS from this environment. Run it on a fresh Debian/Ubuntu VPS (or a snapshot) first and report anything it misses.

## Changelog

### 0.18.1

- Fixed UFW status parsing: `Status: inactive` was misread as active because “inactive” contains “active”; now only an exact `active` status word counts. Added a regression test.
- Version 0.18.1.

### 0.18.0

- New **Security** page (System → Security) with four panels:
  - **Firewall (UFW):** active/default-policy status, parsed rules from `ufw show added`, add allow rules (port, TCP/UDP, optional IP/CIDR source), delete rules, enable/disable. Enabling is refused unless the effective SSH port has an allow rule. Missing UFW is reported with install hint.
  - **SSH hardening:** effective `sshd -T` values, root authorized_keys presence, and validated edits written to `/etc/ssh/sshd_config.d/99-vpsdeck.conf` (`PasswordAuthentication`, `PermitRootLogin`, `PubkeyAuthentication yes`). Validates with `sshd -t`, reloads `ssh`, rolls back on failure, and refuses access-reducing changes when root has no authorized keys.
  - **Fail2ban:** installed/active status, jails with currently/total banned counts, banned IP list and one-click unban.
  - **Unattended updates:** service status, upgradable and security-update counts (`apt-get -s upgrade`), reboot-required flag and recent unattended-upgrades log.
- New APIs: `GET /api/security`, `POST /api/security/firewall/allow`, `DELETE /api/security/firewall/rule`, `POST /api/security/firewall/enable|disable`, `POST /api/security/fail2ban/unban`, `PUT /api/security/ssh`. Mutating endpoints are disabled in dry-run and audited (`security.firewall`, `security.ssh`, `security.fail2ban`).
- Integration tests for UFW/SSH/fail2ban/updates parsing, command construction and rollback; panel dry-run/API tests. Version 0.18.0.

### 0.17.0

- **Off-site backups:** configure **WebDAV** (Nextcloud/ownCloud/Apache/Storage Box) or **S3-compatible** storage (AWS S3, Backblaze B2, Cloudflare R2, MinIO) on the Backups page. New backups created by scheduled/manual runs upload automatically; an **Upload pending** button syncs existing archives and **Test connection** verifies the destination.
- Optional **client-side encryption**: AES-256-GCM with a scrypt-derived key (random salt + nonce, `VPSDECK-ENC1` header); encrypted uploads get a `.enc` suffix while local archives stay unchanged.
- WebDAV creates missing collections with MKCOL and Basic Auth; S3 uses path-style AWS SigV4. Secrets (WebDAV password, S3 keys, encryption passphrase) are stored in panel settings and never returned by the API; blank fields keep saved values.
- Backups record `offsite_at` / `offsite_error` (additive migration), show Off-site / Off-site pending badges, and include per-upload audit entries. APIs: `GET|PUT /api/backups/offsite`, `POST /api/backups/offsite/test`, `POST /api/backups/offsite/run`. Version 0.17.0.

### 0.16.0

- **One-click restore for website and database backups:** a Restore button on ready site/database backup rows calls `POST /api/backups/{id}/restore` with explicit `{confirm:true}`. Site restores extract the tar.gz to a temp directory beside the site root, preserve ownership/mode, and atomically swap it into place; database restores import the `.sql` dump (MySQL/MariaDB directly, PostgreSQL resets the public schema first).
- Every restore first creates an automatic **safety backup** of the current state and reports its filename; restores are audited as `backup.restore`. Panel snapshot restore remains manual (stop VPSDeck and replace `vpsdeck.db`).
- Unit/httptest coverage for restore command construction, site restore swap/safety/cleanup/audit. Version 0.16.0.

### 0.15.0

- Fixed stale UI on iOS Chrome and other aggressive-cache browsers: frontend assets were served with `Cache-Control: public, max-age=3600`, so phones kept an old `app.js`/page modules for an hour and never showed newly released routes and buttons.
- Static files now always revalidate with `Cache-Control: no-cache, must-revalidate` and content ETags (304 on match). The server automatically rewrites `/app.js` and `/app.css` in index.html and all relative ES-module imports with `?v=<version>`, so every release loads a fresh module graph immediately (also bypassing Cloudflare/browser caches).
- Added static-asset tests for versioned URLs/imports, no-cache headers and ETag 304 handling. Version 0.15.0.

### 0.14.0

- New **Clear cache** button in the dashboard’s System usage panel (with confirmation dialog): flushes dirty buffers (`sync`), drops Linux page cache/dentries/inodes (`/proc/sys/vm/drop_caches`), clears VPSDeck’s cached update check, and gracefully reloads `php8.4-fpm` to reset PHP OPcache. Reports freed memory and whether PHP-FPM reloaded; dry-run simulates it; audited as `cache.clear`.
- New API `POST /api/cache/clear`; unit tests for meminfo parsing and the dry-run endpoint/auth; Chromium verifies the confirmation flow and audit. Version 0.14.0.

### 0.13.0

- New **Notifications** page (System → Notifications): configure **Email (SMTP)** and **Telegram** channels, enable alerts, pick events, set disk/memory thresholds (default 85%), send test messages, and review the last 60 delivery attempts.
- Alert monitor runs every 30 seconds and after startup: service down/recovery for installed systemd services (Caddy, PHP-FPM 8.4, Docker, BIND, MariaDB, PostgreSQL, Fail2ban, SSH), disk/memory over threshold with 6-hour repeat and recovery (5-point hysteresis), backup failures from scheduled/manual backup-set runs, and new admin logins (password or 2FA, with IP, method and user agent).
- Service alerts repeat every 30 minutes while down; recovery notifications clear active states. Deduplicated state stored in `alert_state`; deliveries logged in `notification_log`.
- SMTP supports STARTTLS (587), implicit TLS (465) and unencrypted local relays; Telegram uses the Bot API with `chat_id`. Secrets are stored on the server and never returned by the API (blank fields keep existing values).
- New API: `GET|PUT /api/notifications`, `POST /api/notifications/test`; audit entries `notifications.update`, `notifications.test`; unit/httptest and Chromium coverage. Version 0.13.0.

### 0.12.1

- 2FA setup now shows a **scannable QR code** (generated locally as a PNG data URL via `github.com/skip2/go-qrcode`; no external QR service) for the `otpauth://` URI, alongside the manual setup key, copy button and URI fallback. Modal uses a wider layout; image scales responsively.
- Panel tests validate the QR is a real PNG; Chromium verifies the image loads and the manual secret remains visible. Version 0.12.1.

### 0.12.0

- **Two-factor authentication (TOTP):** Settings gains a Two-factor authentication panel. Set up 2FA by adding the generated secret/`otpauth://` URI to any TOTP app, confirm a 6-digit code, and receive 8 one-time recovery codes (shown once, stored only as SHA-256 hashes).
- Password login for a 2FA-enabled account now returns a short-lived, single-use challenge (5 minutes, 5 attempts) instead of a session. The login screen switches to a two-step verification form accepting a TOTP code (RFC 6238 SHA-1, 6 digits, 30s, ±1 period skew) or a recovery code; each recovery code works once.
- Disabling 2FA requires the current password plus a valid TOTP or recovery code. Enable/disable events are audited as `auth.2fa`.
- New endpoints: `POST /api/auth/2fa` (verify login challenge), `GET /api/auth/2fa`, `POST /api/auth/2fa/setup`, `/enable`, `/disable`. Additive migrations add `users.totp_secret`, `totp_enabled`, `recovery_codes`.
- Unit tests cover RFC 6238 vectors, recovery-code consumption, full enable/login/recovery/disable API flow; Chromium test covers Settings setup, TOTP login, recovery-code login, reuse rejection and disable. Version 0.12.0.

### 0.11.0

- Added **Site files** quick link in the sidebar (plus a Dashboard quick link): `#/files?root=site` opens the File manager directly inside a website's document root, reusing the last site root opened this session or falling back to the first website. The Site files tile highlights while active, normal Files still opens the standard file manager, and the left panel lets you switch sites.
- Version 0.11.0.

### 0.10.0

- New **Quick links** grid in the sidebar: Websites, App store, Files, Databases, Email, Docker, Backups and Server tiles with active highlighting.
- Mobile-friendly navigation drawer: larger touch targets (48 px), close button, scrim, Escape-to-close, body scroll lock, safe-area padding, hidden drawer no longer blocks the toggle during its slide-out animation, and auto-close after navigating.
- One-click sidebar toggle is now visible on desktop too: collapses/expands the sidebar and remembers the choice in `localStorage`; on mobile it opens/closes the drawer with synced `aria-expanded` and labels.
- Version 0.10.0.

### 0.9.0

- New dashboard **System usage** panel: live CPU %, memory used/total/available, swap usage with zram detection (device + active compression algorithm like `zram0 zstd`), disk used/total/free, 1/5/15-minute load average and uptime.
- `GET /api/dashboard` now includes a `usage` object from `internal/system/usage.go`; panel refreshes every 5 seconds via the existing polling loop.
- Unit tests for zram algorithm parsing and usage snapshot; responsive 4/2/1-column layout; version 0.9.0.

### 0.8.2

- New App Store entry: **Adminer 6.3.4** (single-file database manager for MySQL/MariaDB and PostgreSQL) under Databases. VPSDeck downloads the official `adminer-6.3.4.php`, installs it as `index.php` in a new PHP site with automatic HTTPS, and skips database/admin-account fields since Adminer authenticates with your existing database credentials.
- Single-file PHP app support in the app installer/UI (`no_admin`, raw `.php` download, no database provisioned); App Store now has 10 curated apps.
- New Adminer catalog test; version 0.8.2.

### 0.8.1

- Fix SMF installer: omit `db_type` from the forum-settings POST so SMF 2.1.8 runs `load_database()` and initializes `$db_connection` before `normalize_iri()` and its MySQL version check. Verified full installer flow (database → forum settings → population → admin → congratulations) on Debian 13.
- Version 0.8.1.

### 0.8.0

- New App Store entry: **Simple Machines Forum (SMF) 2.1.8** under Forums. VPSDeck downloads the official v2.1.8 release source, copies its bundled installer/Settings template/SQL schema, creates a MariaDB database and drives the SMF web installer over HTTPS (database, forum settings with HTTPS board URL, database population, admin account), then removes the installer files.
- PHP app installs now bring the website up through Caddy before running the app installer, enabling HTTP-based installers such as SMF; rollback still removes the site, database and files on failure.
- New SMF catalog/error-extraction tests; version 0.8.0.

### 0.7.0

- New App Store entry: **Roundcube webmail** (latest 1.7 security release, official `roundcube/roundcubemail` Docker image) under a new **Email** category.
- Compose app templates now support multiple persistent volumes; Roundcube persists both its SQLite database (`/var/roundcube/db`) and generated config (`/var/roundcube/config`).
- Roundcube preconfigures IMAP (`ssl://mail.<domain>` port 993) and SMTP (`tls://mail.<domain>` port 587) from the install domain, sets the Elastic skin, archive/zipdownload plugins and 25 MB uploads. Users log in with their full mailbox address and password.
- Unit tests for Roundcube metadata, volume layout and mail-host derivation; version 0.7.0.

### 0.6.0

- New **automatic backups scheduler**: configure a daily or weekly schedule with a server-local time, choose scopes (panel state, static/PHP website files, MariaDB/PostgreSQL dumps), set retention (1–365 days) and enable/disable it from the Backups page.
- A background scheduler checks every 30 seconds, catches up on missed slots at startup, records running/last-run status, and prevents overlapping runs. “Run now” executes the configured scopes immediately.
- Automatic backups are marked `Auto` in the backups list and stored with the same `0600` local archives; retention prunes only automatic backups older than the configured days (manual backups are never pruned).
- New API: `GET /api/backups/schedule`, `PUT /api/backups/schedule`, `POST /api/backups/schedule/run`; new `backup_schedule` table and additive `backups.auto` migration; audit entry `backup.schedule`.
- New Backups page panel with schedule summary, next/last run, scope badges, configure modal and run-now action; unit/httptest and Chromium coverage; version 0.6.0.

### 0.5.1

- Packaging fix: include the updated `internal/panel/files_test.go` test helper in the release commit so `go vet`/tests pass in CI and the `v0.5.0` source tree is superseded. No runtime changes to the online uploader.
- Version 0.5.1.

### 0.5.0

- **Online uploader for the File manager:** floating Uploads dock with per-file progress/speed, two concurrent transfers, retry/cancel/dismiss/clear controls, minimizable panel, and automatic overwrite confirmation.
- **Large resumable uploads:** files over 8 MB use 4 MB chunked uploads (up to 2 GB) via `/api/files/upload/init`, `/chunk`, `/complete` and cancel via `DELETE /api/files/upload`; offsets are validated and retries resume from the last received byte. Multipart uploads support `mkdirs=1` for nested folder uploads.
- **Folder uploads and clipboard paste:** folder picker and drag-and-dropped directories preserve subfolders; pasted clipboard files/images are queued into the current folder.
- **Upload from URL:** `POST /api/files/upload-url` downloads external files (256 MB cap) with SSRF protections: http/https only, no embedded credentials, private/loopback/link-local/CGNAT/multicast/reserved IPs refused at dial time, max 5 redirects, filename from override/Content-Disposition/URL path.
- **Archive extraction:** `POST /api/files/extract` and an Extract row action for `.zip`, `.tar.gz`, `.tgz`, extracting safely into a new folder via a temp dir + atomic rename.
- New limits returned by `/api/files/roots` (`max_chunked_mb`, `max_url_mb`, `chunk_kb`); audit entries for URL uploads and extraction; unit/httptest and Chromium coverage; version 0.5.0.

### 0.4.0

- New **control panel self-update** on the dashboard: checks GitHub for the latest release, shows an Update button with release notes link, downloads the matching architecture archive, verifies the SHA-256 checksum from `checksums.txt`, extracts safely, atomically replaces the binary and re-execs the panel so the new version starts automatically.
- New API: `GET /api/update/check` (cached 10 minutes, `?force=1` for fresh checks) and `POST /api/update/apply` (auth + CSRF, disabled in dry-run); audit entry `update.apply`.
- New `VPSDECK_UPDATE_API_URL` setting; update panel shows current/latest versions and handles offline/error states.
- Unit/httptest coverage for version comparison, release lookup, checksum verification, binary replacement, failures and re-exec scheduling.
- Version 0.4.0.

### 0.3.1

- phpBB installer: download requests now use a CLI user agent accepted by `download.phpbb.com` (the previous custom agent was rejected with HTTP 403 from datacenter IPs).
- Flarum installer: `php flarum install` now receives a relative `--config=config.php` path (Flarum joins it with the install base directory), fixing the config-not-found exception during extension setup.
- Installer error summaries now include both the start and end of command output, so PHP CLI failures are readable in the panel.
- Version 0.3.1.

### 0.3.0

- New **App store** page under Hosting with one-click installers for WordPress, phpBB, Flarum, Uptime Kuma, Vaultwarden, Gitea and n8n.
- PHP installers: official archive download with safe extraction (strip root, reject symlinks/traversal/special files, 250 MB download / 450 MB unpack caps), automatic MariaDB database and user, generated credentials, app configuration, unattended install via the app's own CLI (`wp_install`, `phpbbcli.php install`, `php flarum install`) and Caddy HTTPS site creation.
- Docker installers: managed Compose stacks with persistent volumes, loopback-only ports, Caddy reverse-proxy HTTPS sites, and secrets stored in `0600` stack `.env` files.
- New API: `GET /api/apps`, `POST /api/apps/install`; new `app_installs` table; install modal with live PHP-FPM compatibility checks; installed-apps table; one-time credentials dialog; audit log entries (`app.install`).
- Version 0.3.0.

### 0.2.1

- **PHP-FPM setup:** the installer installs and starts `php-fpm`, `php-cli` and common extensions (mysql, curl, mbstring, xml, zip, gd, intl, bcmath, sqlite3), with `VPSDECK_SKIP_PHP=1` to opt out.
- **No more silent 502s:** `GET /api/php` reports which PHP-FPM sockets are running; the website dialog marks uninstalled versions and rejects missing ones with an `apt install` hint. Server-side validation refuses to save a PHP site when its FPM socket is absent, and the default version follows the highest installed pool (PHP 8.4 on Debian 13).
- Version 0.2.1.

### 0.2.0

- New **File manager** page: browse website roots, upload files (button or drag-and-drop, overwrite confirmation), create and edit text files in an in-browser editor, create folders, rename, download and delete (recursive folder delete requires typed confirmation).
- Confinement and safety: access limited to `VPSDECK_WEB_ROOT` and static/PHP site roots; traversal and symlink escapes rejected; atomic writes; existing mode/owner preserved and parent ownership inherited; uploads capped at 64 MB per request.
- Files shortcuts from the Websites table, hidden-file toggle and folder filtering, activity-log entries for file operations, and responsive/mobile layout.
- Version 0.2.0.

### 0.1.1

- Installer now installs Debian 13's split Docker packages (`docker.io`, `docker-cli`, `docker-compose`) and picks the right Compose package per distribution.
- Fixed the installer reading Debian's `VERSION` from `/etc/os-release` instead of the requested VPSDeck release (which produced a malformed download URL).
- Installer now downloads the latest GitHub release by default (`VPSDECK_VERSION` can still pin a tag) and `--help` works when piped through `bash`.
- Docker's "not reachable" panel now shows the correct package commands for Debian and Ubuntu.

### 0.1.0

- Initial public release: websites (Caddy), Docker/Compose, MariaDB/MySQL and PostgreSQL tooling, Docker Mailserver email + DNS helpers, domains, BIND DNS, backups, dashboard, service control, audit log and embedded web UI.

## Security

VPSDeck is root-equivalent administration. Put it behind HTTPS, restrict who can reach it, keep the host patched, and back up off-server. Read [SECURITY.md](SECURITY.md) before exposing it to the internet.

## License

[MIT](LICENSE) © 2026 Shafiq Noorzai
