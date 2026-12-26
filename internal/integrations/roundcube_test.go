package integrations

import (
	"strings"
	"testing"
)

func TestRoundcubeCatalogAndCompose(t *testing.T) {
	app, ok := AppByID("roundcube")
	if !ok {
		t.Fatal("roundcube missing from app catalog")
	}
	if app.Kind != "compose" || app.Category != "Email" || app.Image != "roundcube/roundcubemail:latest" || app.ContainerPort != 80 {
		t.Errorf("roundcube metadata wrong: %+v", app)
	}
	if len(app.VolumePaths) != 2 || app.VolumePaths[0] != "/var/roundcube/db" || app.VolumePaths[1] != "/var/roundcube/config" {
		t.Errorf("roundcube volumes wrong: %v", app.VolumePaths)
	}
	for domain, wantHost := range map[string]string{
		"webmail.forum.af":    "ssl://mail.forum.af",
		"forum.af":            "ssl://mail.forum.af",
		"webmail.example.com": "ssl://mail.example.com",
	} {
		yaml, envFile, creds, err := BuildAppCompose(app, "roundcube-test", domain, "", "unused-secret")
		if err != nil {
			t.Fatalf("compose for %s: %v", domain, err)
		}
		if len(envFile) != 0 || len(creds) != 0 {
			t.Errorf("roundcube should not create secrets: %v %v", envFile, creds)
		}
		for _, want := range []string{
			`image: "roundcube/roundcubemail:latest"`,
			`ROUNDCUBEMAIL_DEFAULT_HOST: "` + wantHost + `"`,
			`ROUNDCUBEMAIL_DEFAULT_PORT: "993"`,
			`ROUNDCUBEMAIL_SMTP_SERVER: "tls://` + strings.TrimPrefix(wantHost, "ssl://") + `"`,
			`ROUNDCUBEMAIL_SMTP_PORT: "587"`,
			`ROUNDCUBEMAIL_DB_TYPE: "sqlite"`,
			`ROUNDCUBEMAIL_UPLOAD_MAX_FILESIZE: "25M"`,
			`"data:/var/roundcube/db"`,
			`"data2:/var/roundcube/config"`,
			"volumes:\n  data:\n  data2:\n",
		} {
			if !strings.Contains(yaml, want) {
				t.Errorf("roundcube %s YAML missing %q:\n%s", domain, want, yaml)
			}
		}
	}
}
