package integrations

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureDirAndUploadHelpers(t *testing.T) {
	root := t.TempDir()
	fm := &FileManager{}
	if err := fm.EnsureDir(root, "a/b/c"); err != nil {
		t.Fatalf("EnsureDir nested: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(root, "a", "b", "c")); err != nil || !fi.IsDir() {
		t.Fatalf("nested dirs missing: %v", err)
	}
	if err := fm.EnsureDir(root, "a/b/c"); err != nil {
		t.Errorf("EnsureDir existing: %v", err)
	}
	if err := fm.EnsureDir(root, "../escape"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("EnsureDir traversal error = %v", err)
	}
	mustWrite(t, filepath.Join(root, "file.txt"), "x", 0o644)
	if err := fm.EnsureDir(root, "file.txt/child"); !errors.Is(err, ErrNotDir) {
		t.Errorf("EnsureDir through file error = %v", err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := fm.EnsureDir(root, "link/sub"); !errors.Is(err, ErrSymlink) {
		t.Errorf("EnsureDir through symlink error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "sub")); !os.IsNotExist(err) {
		t.Error("EnsureDir created a folder outside the root through a symlink")
	}

	// UploadTargetExists
	exists, err := fm.UploadTargetExists(root, "", "file.txt")
	if err != nil || !exists {
		t.Errorf("UploadTargetExists(file.txt) = %v, %v", exists, err)
	}
	exists, err = fm.UploadTargetExists(root, "", "nope.txt")
	if err != nil || exists {
		t.Errorf("UploadTargetExists(nope.txt) = %v, %v", exists, err)
	}
	if _, err := fm.UploadTargetExists(root, "missing", "x.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("UploadTargetExists missing dir error = %v", err)
	}
	if _, err := fm.UploadTargetExists(root, "link", "x.txt"); !errors.Is(err, ErrSymlink) {
		t.Errorf("UploadTargetExists symlink dir error = %v", err)
	}
	if _, err := fm.UploadTargetExists(root, "a/b", "bad/name"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("UploadTargetExists invalid name error = %v", err)
	}

	// CommitUpload
	src := filepath.Join(t.TempDir(), "src.bin")
	mustWrite(t, src, "new content", 0o600)
	if _, _, err := fm.CommitUpload(root, "a/b/c", "one.txt", src, false); err != nil {
		t.Fatalf("CommitUpload new: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(root, "a", "b", "c", "one.txt"))
	if string(got) != "new content" {
		t.Errorf("committed content = %q", got)
	}
	if st, _ := os.Stat(filepath.Join(root, "a", "b", "c", "one.txt")); st.Mode().Perm() != 0o644 {
		t.Errorf("new committed file mode = %o, want 644", st.Mode().Perm())
	}
	// Conflict and overwrite with mode preservation.
	mustWrite(t, filepath.Join(root, "a", "b", "c", "one.txt"), "old", 0o640)
	if err := os.Chmod(filepath.Join(root, "a", "b", "c", "one.txt"), 0o640); err != nil {
		t.Fatal(err)
	}
	_, conflicts, err := fm.CommitUpload(root, "a/b/c", "one.txt", src, false)
	if !errors.Is(err, ErrUploadExists) || len(conflicts) != 1 || conflicts[0] != "one.txt" {
		t.Errorf("CommitUpload conflict = %v %v", conflicts, err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a", "b", "c", "one.txt")); string(got) != "old" {
		t.Errorf("conflict overwrote file: %q", got)
	}
	if _, _, err := fm.CommitUpload(root, "a/b/c", "one.txt", src, true); err != nil {
		t.Errorf("CommitUpload overwrite: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a", "b", "c", "one.txt")); string(got) != "new content" {
		t.Errorf("overwritten content = %q", got)
	}
	if st, _ := os.Stat(filepath.Join(root, "a", "b", "c", "one.txt")); st.Mode().Perm() != 0o640 {
		t.Errorf("overwritten file mode = %o, want 640", st.Mode().Perm())
	}
	if _, _, err := fm.CommitUpload(root, "missing/dir", "x.txt", src, false); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("CommitUpload missing dir error = %v", err)
	}
}

func TestArchiveHelpersAndExtractFile(t *testing.T) {
	for name, want := range map[string]string{"a.zip": "zip", "b.tar.gz": "tar.gz", "c.tgz": "tar.gz", "d.txt": "", "e.ZIP": "zip"} {
		got, ok := ArchiveFormatForName(name)
		if got != want || ok != (want != "") {
			t.Errorf("ArchiveFormatForName(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if ArchiveBaseName("site.tar.gz") != "site" || ArchiveBaseName("site.zip") != "site" || ArchiveBaseName("plain.txt") != "plain.txt" {
		t.Error("ArchiveBaseName wrong")
	}

	root := t.TempDir()
	fm := &FileManager{}
	zipData := makeZip(t, []zipEntry{
		{name: "index.html", mode: 0o644, body: "<h1>packed</h1>"},
		{name: "sub/", mode: os.ModeDir | 0o755},
		{name: "sub/app.js", mode: 0o644, body: "console.log(1)"},
	})
	archivePath := filepath.Join(root, "bundle.zip")
	if err := os.WriteFile(archivePath, zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	target, err := fm.ExtractFile(root, "bundle.zip", "")
	if err != nil || target != "bundle" {
		t.Fatalf("ExtractFile = %q, %v", target, err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "bundle", "index.html")); string(got) != "<h1>packed</h1>" {
		t.Errorf("extracted index.html = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "bundle", "sub", "app.js")); string(got) != "console.log(1)" {
		t.Errorf("extracted nested file = %q", got)
	}
	// Existing target folder is a conflict.
	if _, err := fm.ExtractFile(root, "bundle.zip", ""); !errors.Is(err, ErrExists) {
		t.Errorf("extract existing target error = %v", err)
	}
	// Explicit target name works when its parent exists.
	if err := os.Mkdir(filepath.Join(root, "custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	if target, err := fm.ExtractFile(root, "bundle.zip", "custom/dir"); err != nil || target != "custom/dir" {
		t.Errorf("ExtractFile explicit target = %q, %v", target, err)
	}
	// Missing parent for explicit target.
	if _, err := fm.ExtractFile(root, "bundle.zip", "missing/dir"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ExtractFile missing parent error = %v", err)
	}
	// Unsupported archive type.
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := fm.ExtractFile(root, "notes.txt", ""); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("ExtractFile unsupported type error = %v", err)
	}
	// Traversal archive must fail and leave no partial folder or temp dir.
	badZip := makeZip(t, []zipEntry{{name: "../../evil.txt", mode: 0o644, body: "evil"}})
	if err := os.WriteFile(filepath.Join(root, "bad.zip"), badZip, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := fm.ExtractFile(root, "bad.zip", ""); err == nil {
		t.Fatal("traversal archive was extracted")
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.Name() == "bad" || strings.HasPrefix(e.Name(), ".vpsdeck-extract-") {
			t.Errorf("failed extraction left %q behind", e.Name())
		}
	}
	// Archive deleted/renamed after extraction doesn't matter; missing archive 404s.
	if _, err := fm.ExtractFile(root, "missing.zip", ""); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing archive error = %v", err)
	}
}
