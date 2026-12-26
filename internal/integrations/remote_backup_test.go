package integrations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBackupEncryptionRoundTrip(t *testing.T) {
	data := []byte("VPSDeck backup payload " + strings.Repeat("xyz", 1000))
	enc, err := EncryptBackup(data, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("VPSDeck backup payload")) {
		t.Error("encrypted output contains plaintext")
	}
	dec, err := DecryptBackup(enc, "correct horse battery staple")
	if err != nil || !bytes.Equal(dec, data) {
		t.Fatalf("decrypt round trip failed: %v", err)
	}
	if _, err := DecryptBackup(enc, "wrong passphrase"); err == nil {
		t.Error("wrong passphrase should fail")
	}
	if _, err := EncryptBackup(data, ""); err == nil {
		t.Error("empty passphrase should fail")
	}
}

func TestUploadRemoteBackupWebDAVAndS3(t *testing.T) {
	var davCalls []string
	var davPath string
	var davBody []byte
	var davUser, davPass string
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		davCalls = append(davCalls, r.Method+" "+r.URL.Path)
		davUser, davPass, _ = r.BasicAuth()
		if r.Method == "MKCOL" {
			if strings.HasSuffix(r.URL.Path, "/new") {
				w.WriteHeader(http.StatusCreated)
			} else {
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		}
		if r.Method == http.MethodPut {
			davPath = r.URL.Path
			davBody, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.Error(w, "unexpected", 400)
	}))
	defer dav.Close()
	cfg := RemoteConfig{Type: "webdav", URL: dav.URL + "/dav", User: "alice", Password: "secret", Prefix: "new/backups"}
	key, err := UploadRemoteBackup(context.Background(), dav.Client(), cfg, "panel-test.tar.gz", []byte("plain-data"))
	if err != nil {
		t.Fatalf("WebDAV upload: %v", err)
	}
	if key != "new/backups/panel-test.tar.gz" || davPath != "/dav/new/backups/panel-test.tar.gz" || string(davBody) != "plain-data" {
		t.Errorf("WebDAV upload wrong: key=%q path=%q body=%q calls=%v", key, davPath, davBody, davCalls)
	}
	if davUser != "alice" || davPass != "secret" {
		t.Errorf("WebDAV auth wrong: %q/%q", davUser, davPass)
	}
	if len(davCalls) < 3 || !strings.HasPrefix(davCalls[0], "MKCOL /dav/new") || !strings.HasPrefix(davCalls[2], "PUT /dav/new/backups") {
		t.Errorf("WebDAV calls unexpected: %v", davCalls)
	}
	// Encrypted upload appends .enc and encrypts the body.
	davBody = nil
	cfg.Encrypt = true
	cfg.Passphrase = "passphrase"
	encKey, err := UploadRemoteBackup(context.Background(), dav.Client(), cfg, "site-test.tar.gz", []byte("site-content"))
	if err != nil {
		t.Fatalf("encrypted WebDAV upload: %v", err)
	}
	if encKey != "new/backups/site-test.tar.gz.enc" || !bytes.HasPrefix(davBody, []byte("VPSDECK-ENC1")) {
		t.Errorf("encrypted WebDAV upload wrong: key=%q", encKey)
	}
	if plain, err := DecryptBackup(davBody, "passphrase"); err != nil || string(plain) != "site-content" {
		t.Errorf("uploaded encrypted body did not decrypt: %q %v", plain, err)
	}

	// S3-compatible path-style PUT with SigV4.
	var s3Path, s3Auth, s3Hash string
	var s3Body []byte
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "method", 405)
			return
		}
		s3Path = r.URL.Path
		s3Auth = r.Header.Get("Authorization")
		s3Hash = r.Header.Get("X-Amz-Content-Sha256")
		s3Body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer s3.Close()
	s3cfg := RemoteConfig{Type: "s3", URL: s3.URL, Bucket: "mybucket", Region: "eu-central-1", AccessKey: "AKIDTEST", SecretKey: "secretkey", Prefix: "vpsdeck"}
	payload := []byte("s3-backup-data")
	key, err = UploadRemoteBackup(context.Background(), s3.Client(), s3cfg, "site-x.tar.gz", payload)
	if err != nil {
		t.Fatalf("S3 upload: %v", err)
	}
	sum := sha256.Sum256(payload)
	if key != "vpsdeck/site-x.tar.gz" || s3Path != "/mybucket/vpsdeck/site-x.tar.gz" || !bytes.Equal(s3Body, payload) {
		t.Errorf("S3 request wrong: key=%q path=%q body=%q", key, s3Path, s3Body)
	}
	if s3Hash != hex.EncodeToString(sum[:]) {
		t.Errorf("S3 payload hash header wrong: %s", s3Hash)
	}
	if !strings.HasPrefix(s3Auth, "AWS4-HMAC-SHA256 Credential=AKIDTEST/") || !strings.Contains(s3Auth, "/eu-central-1/s3/aws4_request") || !strings.Contains(s3Auth, "SignedHeaders=content-type;host;x-amz-content-sha256;x-amz-date") {
		t.Errorf("S3 Authorization header malformed: %s", s3Auth)
	}
	// Validation errors.
	if err := ValidateRemoteConfig(RemoteConfig{Type: "webdav", URL: "ftp://x"}); err == nil {
		t.Error("ftp WebDAV URL should fail validation")
	}
	if err := ValidateRemoteConfig(RemoteConfig{Type: "s3", URL: s3.URL, Bucket: "b"}); err == nil {
		t.Error("incomplete S3 config should fail validation")
	}
}
