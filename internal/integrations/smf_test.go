package integrations

import "testing"

func TestSMFCatalogEntry(t *testing.T) {
	app, ok := AppByID("smf")
	if !ok {
		t.Fatal("smf missing from app catalog")
	}
	if app.Name != "Simple Machines Forum" || app.Kind != "php" || app.Category != "Forums" || app.Version != "2.1.8" || app.PHPVersionMin != "8.1" {
		t.Errorf("smf metadata wrong: %+v", app)
	}
	if app.ArchiveFormat != "tar.gz" || app.ArchiveStrip != 1 || app.DBPrefix != "smf" || app.AdminPath != "/index.php?action=admin" {
		t.Errorf("smf installer metadata wrong: %+v", app)
	}
	u, err := AppDownloadURL(app, "8.4")
	if err != nil || u != "https://github.com/SimpleMachines/SMF/archive/refs/tags/v2.1.8.tar.gz" {
		t.Errorf("smf download URL = %q, %v", u, err)
	}
}
