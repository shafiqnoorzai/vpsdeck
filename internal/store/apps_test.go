package store

import (
	"database/sql"
	"errors"
	"testing"
)

func TestAppInstallRecords(t *testing.T) {
	st := openTestStore(t)
	if list, err := st.ListAppInstalls(); err != nil || len(list) != 0 {
		t.Fatalf("initial installs = %v, %v", list, err)
	}
	rec, err := st.CreateAppInstall(AppInstall{
		AppID: "wordpress", AppName: "WordPress", Domain: "blog.example.com", SiteID: 3,
		RootPath: "/var/www/vpsdeck/blog.example.com", DBName: "wp_abc123", DBUser: "wp_abc123",
		AdminUser: "admin", AdminPath: "/wp-admin/", Status: "installed", Detail: "PHP 8.4",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.ID == 0 || rec.CreatedAt == 0 || rec.Status != "installed" {
		t.Errorf("created record wrong: %+v", rec)
	}
	if _, err := st.CreateAppInstall(AppInstall{AppID: "phpbb", AppName: "phpBB", Domain: "blog.example.com"}); err == nil {
		t.Error("duplicate app domain accepted")
	}
	if _, err := st.CreateAppInstall(AppInstall{AppID: "uptime-kuma", AppName: "Uptime Kuma", Domain: "status.example.com", StackSlug: "uptime-kuma-abcd", AdminPath: "/", Status: ""}); err != nil {
		t.Fatalf("second install: %v", err)
	}
	list, err := st.ListAppInstalls()
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %v, %v", list, err)
	}
	// Newest first; status default applied.
	if list[0].AppID != "uptime-kuma" || list[0].Status != "installed" || list[0].StackSlug != "uptime-kuma-abcd" {
		t.Errorf("newest install wrong: %+v", list[0])
	}
	got, err := st.AppInstallByID(rec.ID)
	if err != nil || got.Domain != "blog.example.com" || got.DBName != "wp_abc123" || got.AdminUser != "admin" {
		t.Errorf("AppInstallByID = %+v, %v", got, err)
	}
	if _, err := st.AppInstallByID(9999); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("missing install error = %v", err)
	}
	if err := st.UpdateAppInstallStatus(rec.ID, "failed", "broken"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.AppInstallByID(rec.ID)
	if got.Status != "failed" || got.Detail != "broken" {
		t.Errorf("status not updated: %+v", got)
	}
	if err := st.UpdateAppInstallStatus(9999, "x", "y"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("update missing error = %v", err)
	}
	if err := st.DeleteAppInstall(rec.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAppInstall(rec.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("delete missing error = %v", err)
	}
	if list, _ := st.ListAppInstalls(); len(list) != 1 {
		t.Errorf("delete left %d installs", len(list))
	}
}
