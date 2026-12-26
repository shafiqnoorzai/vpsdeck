package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"strings"
	"syscall"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/panel"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		runServe()
	case "doctor":
		runDoctor()
	case "version", "--version", "-v":
		fmt.Printf("VPSDeck %s\n", config.Version)
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`VPSDeck — server control panel for Debian and Ubuntu

Usage:
  vpsdeck serve       Start the panel (default)
  vpsdeck doctor      Check the host for required and optional dependencies
  vpsdeck version     Print the version
  vpsdeck help        Show this help

Configuration is read from environment variables; see README.md for the full list.
`)
}

func runServe() {
	cfg := config.Load()
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	metrics := system.NewCollector()
	go metrics.Run(ctx, 5*time.Second)

	srv := panel.New(cfg, st, system.LocalRunner{}, metrics)
	if !cfg.DryRun {
		srv.StartBackupScheduler(ctx)
		srv.StartAlertMonitor(ctx)
	}
	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("VPSDeck %s listening on %s (data %s, dry-run=%v)", config.Version, cfg.Addr, cfg.DataDir, cfg.DryRun)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Printf("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		log.Fatalf("server error: %v", err)
	}
}

func runDoctor() {
	cfg := config.Load()
	runner := system.LocalRunner{}
	fmt.Printf("VPSDeck %s doctor\n\n", config.Version)
	host := system.GetHostInfo()
	fmt.Printf("Host      %s (%s)\n", host.Hostname, host.OS)
	fmt.Printf("Kernel    %s / %s, %d CPUs\n", host.Kernel, host.Arch, host.CPUCores)
	fmt.Printf("Address   IPv4 %s, IPv6 %s\n", dash(host.IPv4), dash(host.IPv6))
	fmt.Printf("Data dir  %s\n", cfg.DataDir)
	fmt.Printf("Web root  %s\n\n", cfg.WebRoot)
	if host.OSID != "debian" && host.OSID != "ubuntu" {
		fmt.Printf("[warn] %s is not Debian or Ubuntu; VPSDeck targets Debian 12/13 and Ubuntu 22.04/24.04/26.04.\n\n", host.OS)
	}
	u, _ := user.Current()
	uid := ""
	if u != nil {
		uid = u.Uid
	}
	checks := []struct {
		label    string
		required bool
		bin      string
		hint     string
	}{
		{"Docker Engine", true, cfg.DockerBin, "apt install docker.io docker-compose-v2 (or docker-compose)"},
		{"Caddy web server", true, cfg.CaddyBin, "apt install caddy"},
		{"BIND zone tools", false, cfg.NamedCheckZone, "apt install bind9 bind9-utils"},
		{"MariaDB / MySQL client", false, "mysql", "apt install mariadb-server mariadb-client"},
		{"PostgreSQL client", false, "psql", "apt install postgresql postgresql-client"},
		{"pg_dump", false, "pg_dump", "apt install postgresql-client"},
		{"mysqldump / mariadb-dump", false, "mysqldump", "apt install mariadb-client"},
		{"runuser (util-linux)", false, "runuser", "required for PostgreSQL peer authentication"},
		{"dig", false, "dig", "apt install bind9-dnsutils"},
		{"fail2ban-client", false, "fail2ban-client", "apt install fail2ban"},
		{"ufw", false, "ufw", "apt install ufw"},
	}
	failures := 0
	for _, c := range checks {
		path, err := runner.LookPath(c.bin)
		if err == nil {
			fmt.Printf("[ ok ] %-26s %s\n", c.label, path)
			continue
		}
		tag := "warn"
		if c.required {
			tag = "fail"
			failures++
		}
		fmt.Printf("[%s] %-26s missing — %s\n", tag, c.label, c.hint)
	}
	fmt.Println()
	if uid != "0" {
		fmt.Println("[warn] Not running as root. Docker, Caddy reloads, BIND reloads and local database admin need root (the systemd unit runs as root).")
	} else {
		fmt.Println("[ ok ] Running as root")
	}
	// Quick reachability checks.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if d := checkDocker(ctx, runner, cfg.DockerBin); d != "" {
		fmt.Printf("[ ok ] Docker daemon reachable (Engine %s)\n", d)
	} else {
		fmt.Println("[warn] Docker daemon is not reachable")
	}
	fmt.Println()
	if failures > 0 {
		fmt.Printf("%d required dependency check(s) failed.\n", failures)
		os.Exit(1)
	}
	fmt.Println("Required dependencies are present.")
}

func dash(s string) string {
	if s == "" {
		return "not detected"
	}
	return s
}

// checkDocker asks the Docker CLI for its server version.
func checkDocker(ctx context.Context, r system.Runner, bin string) string {
	out, stderr, err := r.Run(ctx, "", nil, bin, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(out))
	if v == "" {
		v = strings.TrimSpace(string(stderr))
	}
	return v
}
