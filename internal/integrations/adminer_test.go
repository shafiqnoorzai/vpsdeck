package integrations

import "testing"

func TestAdminerCatalogEntry(t *testing.T) {
	app, ok := AppByID("adminer")
	if !ok {
		t.Fatal("adminer missing from app catalog")
	}
	if app.Name != "Adminer" || app.Kind != "php" || app.Category != "Databases" || app.Version != "6.3.4" {
		t.Errorf("adminer metadata wrong: %+v", app)
	}
	if app.ArchiveFormat != "php" || !app.NoAdmin || app.DBPrefix != "" || app.PHPVersionMin != "8.1" || app.AdminPath != "/" {
		t.Errorf("adminer installer metadata wrong: %+v", app)
	}
	u, err := AppDownloadURL(app, "8.4")
	if err != nil || u != "https://github.com/vrana/adminer/releases/download/v6.3.4/adminer-6.3.4.php" {
		t.Errorf("adminer download URL = %q, %v", u, err)
	}
}
