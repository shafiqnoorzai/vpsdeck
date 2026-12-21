# Contributing to VPSDeck

Thanks for taking a look. VPSDeck is intentionally small: a Go 1.24 backend, an embedded SQLite store, an embedded vanilla-JS frontend, and integrations with Debian/Ubuntu host tools.

## Development setup

```bash
git clone https://github.com/shafiqnoorzai/vpsdeck.git
cd vpsdeck
go test ./...
make build
make run   # dry-run on http://127.0.0.1:18080 with data in /tmp/vpsdeck-dev
```

Requirements: Go 1.24+ and a browser. No Node.js or npm is needed to run or build the panel.

On first visit, create the administrator account. `make run` enables dry-run mode so Caddy/BIND configs are generated under the data directory and Compose stacks are validated without being started. Direct Docker actions (start/stop/remove) and container creation are still real Docker operations in dry-run; use a test host if you plan to exercise them.

## Project layout

- `cmd/vpsdeck` — CLI entrypoint (`serve`, `doctor`, `version`)
- `internal/config` — environment configuration
- `internal/store` — SQLite schema and queries
- `internal/system` — host metrics, metrics collector, systemd helpers, command runner interface
- `internal/integrations` — Caddy, BIND, Docker, databases and Docker Mailserver integrations
- `internal/panel` — HTTP routes, middleware, handlers
- `web/static` — embedded SPA (`app.js`, `js/`, `app.css`, fonts)
- `scripts/install.sh` — Debian/Ubuntu installer
- `docs/` — architecture, feature research and screenshots

## Guidelines

- Run `make check` (gofmt, `go vet`, `go test ./...`) before opening a pull request.
- Keep host interactions in `internal/integrations` behind `system.Runner` so they can be tested with fake runners. Never pass user input through a shell; use argument arrays and validate inputs.
- Add or update tests for behaviour changes. Config-writing code must restore previous files when validation or reload fails.
- Frontend code has no build step: use ES modules, escape all interpolated data with `esc()`, keep inline scripts out (the CSP forbids them), and test keyboard/mobile behaviour.
- Do not add external CDN dependencies unless there is a strong reason; all current assets are self-hosted.
- Database, mailbox and admin passwords must never be stored or returned more than once. Audit every state-changing action.

## Commit and pull request notes

Small, focused commits are welcome. Describe the user-visible change, how it was verified (unit tests, dry-run, real host), and any Debian/Ubuntu tool requirements. If a change touches Caddy, BIND, Docker, databases or mail, mention which integration path was exercised.
