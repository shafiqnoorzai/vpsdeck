package integrations

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestCleanRelPathAndValidateFileName(t *testing.T) {
	good := map[string]string{
		"":                  "",
		".":                 "",
		"a":                 "a",
		"a/b.txt":           "a/b.txt",
		"a//b":              "a/b",
		"./a/./b":           "a/b",
		"with spa ce/x.txt": "with spa ce/x.txt",
	}
	for in, want := range good {
		got, err := CleanRelPath(in)
		if err != nil || got != want {
			t.Errorf("CleanRelPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{"/etc/passwd", "../x", "a/../b", "a/..", "a\\b", "bad\x00name", "bad\nname", "a/" + strings.Repeat("x", 256)}
	for _, in := range bad {
		if _, err := CleanRelPath(in); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("CleanRelPath(%q) error = %v, want ErrInvalidPath", in, err)
		}
	}

	for _, name := range []string{"index.html", "my file.txt", "café.txt", ".htaccess", ".env.local", "archive.tar.gz", "a_b-c.1"} {
		if err := ValidateFileName(name); err != nil {
			t.Errorf("ValidateFileName(%q) unexpected error: %v", name, err)
		}
	}
	for _, name := range []string{"", ".", "..", "a/b", "a\\b", " leading", "trailing ", "bad\nname", "bad\x00", strings.Repeat("x", 256)} {
		if err := ValidateFileName(name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("ValidateFileName(%q) error = %v, want ErrInvalidName", name, err)
		}
	}
	for name, want := range map[string]bool{
		"index.html": true, "app.js": true, "style.CSS": true, "config.php": true, ".htaccess": true, ".env": true, ".env.production": true,
		"README.md": true, "photo.png": false, "video.mp4": false, "archive.tar.gz": false, "font.woff2": false, "unknown": false,
	} {
		if got := IsEditableFileName(name); got != want {
			t.Errorf("IsEditableFileName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestListAndReadText(t *testing.T) {
	root := t.TempDir()
	fm := &FileManager{}
	mustWrite(t, filepath.Join(root, "index.html"), "<h1>Hello</h1>\n", 0o644)
	mustWrite(t, filepath.Join(root, "assets", "logo.png"), "\x89PNG\r\n", 0o644)
	mustWrite(t, filepath.Join(root, "data.bin"), "abc\x00def", 0o644)
	mustWrite(t, filepath.Join(root, "big.txt"), strings.Repeat("a", MaxEditableSize+10), 0o644)
	mustWrite(t, filepath.Join(root, "notes.md"), "# Notes\n", 0o600)
	mustWrite(t, filepath.Join(root, ".env"), "APP_ENV=production\n", 0o640)
	outside := t.TempDir()
	mustWrite(t, filepath.Join(outside, "secret.txt"), "top secret", 0o600)
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}

	entries, exists, err := fm.List(root, "")
	if err != nil || !exists {
		t.Fatalf("List root: exists=%v err=%v", exists, err)
	}
	if len(entries) != 8 {
		t.Fatalf("expected 8 entries, got %d: %+v", len(entries), entries)
	}
	if entries[0].Type != "dir" || entries[0].Name != "assets" || entries[0].Path != "assets" || entries[0].Mode != "0755" {
		t.Errorf("directories should sort first: %+v", entries[0])
	}
	// symlinks come next (sorted by name: escape, link.txt), then files.
	if entries[1].Type != "symlink" || entries[1].Name != "escape" || entries[1].Editable {
		t.Errorf("symlink entry wrong: %+v", entries[1])
	}
	if entries[2].Type != "symlink" || entries[2].Name != "link.txt" {
		t.Errorf("symlink entry wrong: %+v", entries[2])
	}
	byName := map[string]FileEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if e := byName["index.html"]; e.Type != "file" || !e.Editable || e.Mode != "0644" || e.Size != 15 {
		t.Errorf("index.html entry wrong: %+v", e)
	}
	if e := byName["big.txt"]; e.Editable {
		t.Errorf("big.txt should not be editable: %+v", e)
	}
	if e := byName["notes.md"]; e.Mode != "0600" || !e.Editable {
		t.Errorf("notes.md entry wrong: %+v", e)
	}
	if e := byName[".env"]; !e.Editable {
		t.Errorf(".env should be editable: %+v", e)
	}

	sub, exists, err := fm.List(root, "assets")
	if err != nil || !exists || len(sub) != 1 || sub[0].Path != "assets/logo.png" || sub[0].Editable {
		t.Errorf("subdirectory listing wrong: exists=%v err=%v entries=%+v", exists, err, sub)
	}
	if _, _, err := fm.List(root, "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing directory error = %v", err)
	}
	if _, _, err := fm.List(root, "escape"); !errors.Is(err, ErrSymlink) {
		t.Errorf("listing symlink dir error = %v, want ErrSymlink", err)
	}
	if _, _, err := fm.List(root, "index.html"); !errors.Is(err, ErrNotDir) {
		t.Errorf("listing a file error = %v, want ErrNotDir", err)
	}
	missingRoot := filepath.Join(t.TempDir(), "not-created")
	if entries, exists, err := fm.List(missingRoot, ""); err != nil || exists || len(entries) != 0 {
		t.Errorf("missing root listing = %v, %v, %v; want empty/nil", entries, exists, err)
	}
	if _, _, err := fm.List(missingRoot, "sub"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing root subdir error = %v", err)
	}

	content, entry, err := fm.ReadText(root, "index.html")
	if err != nil || content != "<h1>Hello</h1>\n" || entry.Path != "index.html" || !entry.Editable {
		t.Errorf("ReadText = %q, %+v, %v", content, entry, err)
	}
	for path, want := range map[string]error{
		"big.txt":           ErrTooLarge,
		"data.bin":          ErrNotText,
		"escape/secret.txt": ErrSymlink,
		"link.txt":          ErrSymlink,
		"assets":            ErrIsDir,
		"":                  ErrIsDir,
		"missing.txt":       os.ErrNotExist,
	} {
		if _, _, err := fm.ReadText(root, path); !errors.Is(err, want) {
			t.Errorf("ReadText(%q) error = %v, want %v", path, err, want)
		}
	}
}

func TestWriteTextPreservesModeAndIsAtomic(t *testing.T) {
	root := t.TempDir()
	fm := &FileManager{}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, "sub", "edit.txt")
	mustWrite(t, old, "old", 0o600)

	created, size, err := fm.WriteText(root, "sub/edit.txt", "new content\n")
	if err != nil || created || size != int64(len("new content\n")) {
		t.Fatalf("WriteText existing: created=%v size=%d err=%v", created, size, err)
	}
	info, _ := os.Stat(old)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("existing file mode = %o, want 600", info.Mode().Perm())
	}
	got, _ := os.ReadFile(old)
	if string(got) != "new content\n" {
		t.Errorf("file content = %q", got)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "sub"))
	if len(entries) != 1 || entries[0].Name() != "edit.txt" {
		t.Errorf("atomic write left temp files behind: %v", entries)
	}

	created, _, err = fm.WriteText(root, "sub/new.html", "<p>hi</p>")
	if err != nil || !created {
		t.Fatalf("WriteText new: created=%v err=%v", created, err)
	}
	info, _ = os.Stat(filepath.Join(root, "sub", "new.html"))
	if info.Mode().Perm() != 0o644 {
		t.Errorf("new file mode = %o, want 644", info.Mode().Perm())
	}
	if _, _, err := fm.WriteText(root, "missing/sub.txt", "x"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing parent error = %v", err)
	}
	if _, _, err := fm.WriteText(root, "sub", "x"); !errors.Is(err, ErrIsDir) {
		t.Errorf("write onto directory error = %v", err)
	}
	if _, _, err := fm.WriteText(root, "", "x"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("write root error = %v", err)
	}
	if _, _, err := fm.WriteText(root, "sub/nul.txt", "a\x00b"); !errors.Is(err, ErrNotText) {
		t.Errorf("NUL content error = %v", err)
	}
	if _, _, err := fm.WriteText(root, "sub/bad.txt", string([]byte{0xff, 0xfe})); !errors.Is(err, ErrNotText) {
		t.Errorf("invalid utf8 content error = %v", err)
	}
	if _, _, err := fm.WriteText(root, "sub/huge.txt", strings.Repeat("a", MaxWriteSize+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversized content error = %v", err)
	}
	// A missing location root is created on first write.
	freshRoot := filepath.Join(t.TempDir(), "new-site")
	if created, _, err := fm.WriteText(freshRoot, "index.html", "hello"); err != nil || !created {
		t.Errorf("WriteText fresh root: created=%v err=%v", created, err)
	}
	if !fm.RootExists(freshRoot) {
		t.Error("fresh root was not created")
	}

	// Symlinks are rejected for both parent directories and final files.
	outside := t.TempDir()
	mustWrite(t, filepath.Join(outside, "secret.txt"), "secret", 0o600)
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fm.WriteText(root, "escape/evil.txt", "x"); !errors.Is(err, ErrSymlink) {
		t.Errorf("write through symlink dir error = %v", err)
	}
	if _, _, err := fm.WriteText(root, "link.txt", "x"); !errors.Is(err, ErrSymlink) {
		t.Errorf("write through symlink file error = %v", err)
	}
	secret, _ := os.ReadFile(filepath.Join(outside, "secret.txt"))
	if string(secret) != "secret" {
		t.Errorf("outside file was modified through symlink: %q", secret)
	}
}

func TestMkdirRenameDeleteAndDownload(t *testing.T) {
	root := t.TempDir()
	fm := &FileManager{}
	if err := fm.Mkdir(root, "folder"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "folder")); err != nil || !info.IsDir() {
		t.Fatalf("folder not created: %v", err)
	}
	if err := fm.Mkdir(root, "folder"); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate mkdir error = %v", err)
	}
	if err := fm.Mkdir(root, "missing/child"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("mkdir missing parent error = %v", err)
	}
	if err := fm.Mkdir(root, ""); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("mkdir root error = %v", err)
	}

	if _, _, err := fm.WriteText(root, "folder/a.txt", "A"); err != nil {
		t.Fatal(err)
	}
	newRel, err := fm.Rename(root, "folder/a.txt", "b.txt")
	if err != nil || newRel != "folder/b.txt" {
		t.Fatalf("Rename = %q, %v", newRel, err)
	}
	if _, err := os.Stat(filepath.Join(root, "folder", "a.txt")); !os.IsNotExist(err) {
		t.Error("old name still exists after rename")
	}
	if _, err := os.Stat(filepath.Join(root, "folder", "b.txt")); err != nil {
		t.Error("new name missing after rename")
	}
	if _, _, err := fm.WriteText(root, "folder/c.txt", "C"); err != nil {
		t.Fatal(err)
	}
	if _, err := fm.Rename(root, "folder/b.txt", "c.txt"); !errors.Is(err, ErrExists) {
		t.Errorf("rename conflict error = %v", err)
	}
	if _, err := fm.Rename(root, "folder/b.txt", "bad/name"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("rename invalid name error = %v", err)
	}
	if _, err := fm.Rename(root, "", "anything"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("rename root error = %v", err)
	}
	newRel, err = fm.Rename(root, "folder", "renamed")
	if err != nil || newRel != "renamed" {
		t.Fatalf("rename folder = %q, %v", newRel, err)
	}
	if _, err := os.Stat(filepath.Join(root, "renamed", "b.txt")); err != nil {
		t.Error("renamed folder content missing")
	}
	// Same-name rename is a no-op.
	if rel, err := fm.Rename(root, "renamed/b.txt", "b.txt"); err != nil || rel != "renamed/b.txt" {
		t.Errorf("same-name rename = %q, %v", rel, err)
	}

	if err := fm.Delete(root, "", true); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("delete root error = %v", err)
	}
	if err := fm.Delete(root, "renamed", false); !errors.Is(err, ErrDirNotEmpty) {
		t.Errorf("non-empty delete error = %v", err)
	}
	if err := fm.Delete(root, "renamed", true); err != nil {
		t.Errorf("recursive delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "renamed")); !os.IsNotExist(err) {
		t.Error("recursive delete left folder behind")
	}
	if _, _, err := fm.WriteText(root, "one.txt", "1"); err != nil {
		t.Fatal(err)
	}
	if err := fm.Delete(root, "one.txt", false); err != nil {
		t.Errorf("delete file: %v", err)
	}

	// Download + symlink deletion safety.
	outside := t.TempDir()
	mustWrite(t, filepath.Join(outside, "secret.txt"), "secret", 0o600)
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fm.WriteText(root, "serve.txt", "download me"); err != nil {
		t.Fatal(err)
	}
	full, info, err := fm.DownloadFile(root, "serve.txt")
	if err != nil || info.Name() != "serve.txt" || !strings.HasSuffix(full, "serve.txt") {
		t.Errorf("DownloadFile = %q, %+v, %v", full, info, err)
	}
	if _, _, err := fm.DownloadFile(root, "link.txt"); !errors.Is(err, ErrSymlink) {
		t.Errorf("download symlink file error = %v", err)
	}
	if _, _, err := fm.DownloadFile(root, "escape/secret.txt"); !errors.Is(err, ErrSymlink) {
		t.Errorf("download through symlink dir error = %v", err)
	}
	if _, _, err := fm.DownloadFile(root, ""); !errors.Is(err, ErrIsDir) {
		t.Errorf("download root error = %v", err)
	}
	if err := fm.Delete(root, "link.txt", false); err != nil {
		t.Errorf("delete symlink: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Error("deleting symlink removed the target")
	}
}

func TestUploadConflictsOverwriteAndSafety(t *testing.T) {
	root := t.TempDir()
	fm := &FileManager{}
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := fm.Upload(root, "", []UploadItem{{Name: "hello.txt", Data: []byte("hello")}, {Name: "café.txt", Data: []byte("bonjour")}}, false)
	if err != nil || len(res.Uploaded) != 2 || res.Uploaded[0].Size != 5 {
		t.Fatalf("Upload = %+v, %v", res, err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "café.txt")); string(data) != "bonjour" {
		t.Errorf("uploaded unicode file content = %q", data)
	}
	if info, _ := os.Stat(filepath.Join(root, "hello.txt")); info.Mode().Perm() != 0o644 {
		t.Errorf("uploaded file mode = %o, want 644", info.Mode().Perm())
	}

	// Conflicts are detected before writing, so the fresh file in the same batch is not created.
	res, err = fm.Upload(root, "", []UploadItem{{Name: "hello.txt", Data: []byte("replacement")}, {Name: "fresh.txt", Data: []byte("new")}}, false)
	if !errors.Is(err, ErrUploadExists) || len(res.Conflicts) != 1 || res.Conflicts[0] != "hello.txt" {
		t.Fatalf("conflict result = %+v, %v", res, err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "fresh.txt")); !os.IsNotExist(statErr) {
		t.Error("conflicting upload must not create other files in the batch")
	}
	if data, _ := os.ReadFile(filepath.Join(root, "hello.txt")); string(data) != "hello" {
		t.Errorf("conflicting upload changed original content: %q", data)
	}

	// Overwrite replaces content and preserves the existing file's mode.
	if err := os.Chmod(filepath.Join(root, "hello.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err = fm.Upload(root, "", []UploadItem{{Name: "hello.txt", Data: []byte("replacement")}, {Name: "fresh.txt", Data: []byte("new")}}, true)
	if err != nil || len(res.Uploaded) != 2 {
		t.Fatalf("overwrite upload = %+v, %v", res, err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "hello.txt")); string(data) != "replacement" {
		t.Errorf("overwrite content = %q", data)
	}
	if info, _ := os.Stat(filepath.Join(root, "hello.txt")); info.Mode().Perm() != 0o600 {
		t.Errorf("overwritten file mode = %o, want 600", info.Mode().Perm())
	}

	res, err = fm.Upload(root, "assets", []UploadItem{{Name: "style.css", Data: []byte("body{}")}}, false)
	if err != nil || len(res.Uploaded) != 1 {
		t.Errorf("upload into subfolder = %+v, %v", res, err)
	}
	if _, err := fm.Upload(root, "missing", []UploadItem{{Name: "a.txt", Data: []byte("x")}}, false); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("upload into missing folder error = %v", err)
	}
	if _, err := fm.Upload(root, "", []UploadItem{{Name: "../evil.txt", Data: []byte("x")}}, false); !errors.Is(err, ErrInvalidName) {
		t.Errorf("upload traversal name error = %v", err)
	}
	if _, err := fm.Upload(root, "", []UploadItem{{Name: "a.txt", Data: []byte("1")}, {Name: "a.txt", Data: []byte("2")}}, false); !errors.Is(err, ErrInvalidName) {
		t.Errorf("duplicate upload names error = %v", err)
	}
	if _, err := fm.Upload(root, "", []UploadItem{{Name: "assets", Data: []byte("x")}}, true); !errors.Is(err, ErrIsDir) {
		t.Errorf("overwriting a folder with a file error = %v", err)
	}
	if _, err := fm.Upload(root, "", nil, false); err == nil {
		t.Error("empty upload accepted")
	}

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := fm.Upload(root, "escape", []UploadItem{{Name: "evil.txt", Data: []byte("x")}}, false); !errors.Is(err, ErrSymlink) {
		t.Errorf("upload into symlink dir error = %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Error("upload escaped through symlink into outside directory")
	}
}
