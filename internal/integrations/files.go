package integrations

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"
)

// File-manager limits. Text editing is intentionally bounded; larger or binary
// files can still be downloaded (and uploaded up to MaxUploadBytes per request).
const (
	MaxEditableSize = 1 << 20  // 1 MiB for the text editor
	MaxWriteSize    = 2 << 20  // 2 MiB saved from the editor
	MaxUploadBytes  = 64 << 20 // 64 MiB per multipart upload request

	UploadChunkBytes     = 4 << 20   // 4 MiB chunks for resumable uploads
	MaxChunkedUploadSize = 2 << 30   // 2 GiB maximum chunked upload
	MaxURLUploadSize     = 256 << 20 // 256 MiB maximum remote URL upload
)

// Sentinel errors returned by the file manager. Handlers map these to HTTP
// statuses and friendly messages.
var (
	ErrInvalidPath  = errors.New("invalid path")
	ErrInvalidName  = errors.New("invalid file name")
	ErrNotText      = errors.New("not a text file")
	ErrTooLarge     = errors.New("file is too large")
	ErrIsDir        = errors.New("path is a directory")
	ErrNotDir       = errors.New("path is not a directory")
	ErrSymlink      = errors.New("symbolic links are not followed")
	ErrExists       = errors.New("already exists")
	ErrDirNotEmpty  = errors.New("directory is not empty")
	ErrUploadExists = errors.New("some files already exist")
)

// FileEntry is one row in a directory listing.
type FileEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Type     string `json:"type"` // dir, file, symlink, other
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Mode     string `json:"mode"`
	Editable bool   `json:"editable"`
}

// UploadItem is one in-memory uploaded file.
type UploadItem struct {
	Name string
	Data []byte
}

// UploadedFile describes a successfully written upload.
type UploadedFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// UploadFailure describes a file that could not be written.
type UploadFailure struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// UploadResult is returned by Upload.
type UploadResult struct {
	Uploaded  []UploadedFile  `json:"uploaded"`
	Conflicts []string        `json:"conflicts"`
	Failed    []UploadFailure `json:"failed"`
}

// FileManager performs confined filesystem operations beneath an allowed root.
// The zero value is ready to use.
type FileManager struct{}

type fileOwner struct {
	uid, gid int
	ok       bool
}

func ownerOf(info os.FileInfo) fileOwner {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fileOwner{uid: int(st.Uid), gid: int(st.Gid), ok: true}
	}
	return fileOwner{}
}

// CleanRelPath validates a slash-separated path relative to a root. Empty and
// "." resolve to the root. "..", absolute paths, backslashes, NUL and control
// characters are rejected rather than normalised, which keeps every request
// unambiguous.
func CleanRelPath(rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", nil
	}
	if strings.ContainsAny(rel, "\x00\\") {
		return "", fmt.Errorf("%w: path contains invalid characters", ErrInvalidPath)
	}
	if strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%w: path must be relative to the selected location", ErrInvalidPath)
	}
	parts := make([]string, 0, 4)
	for _, p := range strings.Split(rel, "/") {
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", fmt.Errorf("%w: '..' is not allowed", ErrInvalidPath)
		}
		for _, r := range p {
			if r < 0x20 || r == 0x7f {
				return "", fmt.Errorf("%w: path contains control characters", ErrInvalidPath)
			}
		}
		if len(p) > 255 {
			return "", fmt.Errorf("%w: a path component is longer than 255 bytes", ErrInvalidPath)
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "/"), nil
}

// ValidateFileName checks a single new file or folder name.
func ValidateFileName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidName)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("%w: reserved name", ErrInvalidName)
	}
	if len(name) > 255 {
		return fmt.Errorf("%w: name must be 255 bytes or fewer", ErrInvalidName)
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("%w: name cannot start or end with whitespace", ErrInvalidName)
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("%w: name cannot contain slashes or NUL", ErrInvalidName)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: name contains control characters", ErrInvalidName)
		}
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: name must be valid UTF-8", ErrInvalidName)
	}
	return nil
}

var editableExt = map[string]bool{
	".html": true, ".htm": true, ".css": true, ".scss": true, ".sass": true, ".less": true,
	".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".ts": true, ".tsx": true, ".vue": true, ".svelte": true,
	".json": true, ".txt": true, ".md": true, ".markdown": true, ".rst": true, ".php": true, ".phtml": true,
	".py": true, ".rb": true, ".go": true, ".rs": true, ".java": true, ".c": true, ".h": true, ".cpp": true, ".hpp": true, ".cs": true,
	".sh": true, ".bash": true, ".zsh": true, ".yml": true, ".yaml": true, ".toml": true, ".ini": true, ".conf": true, ".cfg": true,
	".env": true, ".xml": true, ".svg": true, ".sql": true, ".csv": true, ".tsv": true, ".log": true, ".twig": true, ".liquid": true,
	".tpl": true, ".service": true, ".lock": true, ".gitignore": true, ".htaccess": true, ".htpasswd": true, ".editorconfig": true,
	".user.ini": true, ".npmrc": true, ".babelrc": true,
}

// IsEditableFileName reports whether a file name looks like editable text.
func IsEditableFileName(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, ".env") {
		return true
	}
	return editableExt[filepath.Ext(lower)] || editableExt[lower]
}

func cleanRootAbs(rootAbs string) (string, error) {
	rootAbs = filepath.Clean(rootAbs)
	if !filepath.IsAbs(rootAbs) {
		return "", fmt.Errorf("%w: location root must be absolute", ErrInvalidPath)
	}
	return rootAbs, nil
}

func withinRoot(rootAbs, full string) bool {
	rel, err := filepath.Rel(rootAbs, full)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// lstatParentChain walks from the trusted root through every parent component
// using Lstat, refusing symlinks. It returns the real parent directory and the
// final (not-yet-inspected) path. The root itself may be behind a symlink
// because it comes from trusted configuration, not user input.
func lstatParentChain(rootAbs, rel string) (parent, final string, err error) {
	rootAbs, err = cleanRootAbs(rootAbs)
	if err != nil {
		return "", "", err
	}
	rootInfo, err := os.Stat(rootAbs)
	if err != nil {
		return "", "", err
	}
	if !rootInfo.IsDir() {
		return "", "", fmt.Errorf("%w: location root is not a directory", ErrNotDir)
	}
	if rel == "" {
		return rootAbs, rootAbs, nil
	}
	parts := strings.Split(rel, "/")
	cur := rootAbs
	for i, part := range parts {
		next := filepath.Join(cur, part)
		if !withinRoot(rootAbs, next) {
			return "", "", fmt.Errorf("%w: path escapes the location root", ErrInvalidPath)
		}
		if i == len(parts)-1 {
			return cur, next, nil
		}
		fi, lerr := os.Lstat(next)
		if lerr != nil {
			return "", "", lerr
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("%w: %s is a symbolic link", ErrSymlink, part)
		}
		if !fi.IsDir() {
			return "", "", fmt.Errorf("%w: %s", ErrNotDir, part)
		}
		cur = next
	}
	return cur, cur, nil
}

// ensureRoot creates the allowed root directory (and missing parents) when a
// mutation needs it, inheriting the parent directory's owner so web-server
// processes keep access.
func ensureRoot(rootAbs string) error {
	rootAbs, err := cleanRootAbs(rootAbs)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(rootAbs); err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("%w: location root is not a directory", ErrNotDir)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(rootAbs)
	parentInfo, _ := os.Stat(parent)
	if err := os.MkdirAll(rootAbs, 0o755); err != nil {
		return err
	}
	if parentInfo != nil {
		_ = os.Chown(rootAbs, ownerOf(parentInfo).uid, ownerOf(parentInfo).gid)
	}
	return nil
}

// RootExists reports whether an allowed root currently exists on disk.
func (fm *FileManager) RootExists(rootAbs string) bool {
	fi, err := os.Stat(rootAbs)
	return err == nil && fi.IsDir()
}

// List returns directory entries for rel under rootAbs. When the root itself
// does not exist yet, it returns an empty list with exists=false.
func (fm *FileManager) List(rootAbs, rel string) (entries []FileEntry, exists bool, err error) {
	rel, err = CleanRelPath(rel)
	if err != nil {
		return nil, false, err
	}
	entries = []FileEntry{}
	if !fm.RootExists(rootAbs) {
		if rel == "" {
			return entries, false, nil
		}
		return nil, false, fmt.Errorf("%w: location root does not exist", os.ErrNotExist)
	}
	parent, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		return nil, false, err
	}
	dir := final
	if rel != "" {
		fi, lerr := os.Lstat(final)
		if lerr != nil {
			return nil, false, lerr
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, false, fmt.Errorf("%w: cannot open symbolic link", ErrSymlink)
		}
		if !fi.IsDir() {
			return nil, false, fmt.Errorf("%w: %s", ErrNotDir, rel)
		}
		_ = parent
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	for _, de := range dirEntries {
		info, ierr := de.Info() // Lstat semantics for ReadDir entries
		if ierr != nil {
			continue
		}
		typ := "other"
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			typ = "symlink"
		case info.IsDir():
			typ = "dir"
		case info.Mode().IsRegular():
			typ = "file"
		}
		childRel := info.Name()
		if rel != "" {
			childRel = rel + "/" + info.Name()
		}
		entries = append(entries, FileEntry{
			Name:     info.Name(),
			Path:     childRel,
			Type:     typ,
			Size:     info.Size(),
			Modified: info.ModTime().Unix(),
			Mode:     fmt.Sprintf("%04o", info.Mode().Perm()),
			Editable: typ == "file" && info.Size() <= MaxEditableSize && IsEditableFileName(info.Name()),
		})
	}
	rank := map[string]int{"dir": 0, "symlink": 1, "file": 2, "other": 3}
	sort.SliceStable(entries, func(i, j int) bool {
		if rank[entries[i].Type] != rank[entries[j].Type] {
			return rank[entries[i].Type] < rank[entries[j].Type]
		}
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, true, nil
}

// ReadText loads an editable UTF-8 text file (at most MaxEditableSize).
func (fm *FileManager) ReadText(rootAbs, rel string) (string, FileEntry, error) {
	rel, err := CleanRelPath(rel)
	if err != nil {
		return "", FileEntry{}, err
	}
	if rel == "" {
		return "", FileEntry{}, fmt.Errorf("%w: choose a file to edit", ErrIsDir)
	}
	_, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		return "", FileEntry{}, err
	}
	fi, err := os.Lstat(final)
	if err != nil {
		return "", FileEntry{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", FileEntry{}, fmt.Errorf("%w: cannot read a symbolic link", ErrSymlink)
	}
	if fi.IsDir() {
		return "", FileEntry{}, ErrIsDir
	}
	if !fi.Mode().IsRegular() {
		return "", FileEntry{}, fmt.Errorf("%w: not a regular file", ErrNotText)
	}
	if fi.Size() > MaxEditableSize {
		return "", FileEntry{}, fmt.Errorf("%w: files larger than 1 MB cannot be edited here; download instead", ErrTooLarge)
	}
	f, err := os.Open(final)
	if err != nil {
		return "", FileEntry{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxEditableSize+1))
	if err != nil {
		return "", FileEntry{}, err
	}
	if len(data) > MaxEditableSize {
		return "", FileEntry{}, fmt.Errorf("%w: files larger than 1 MB cannot be edited here; download instead", ErrTooLarge)
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", FileEntry{}, fmt.Errorf("%w: this looks like a binary file; download it instead", ErrNotText)
	}
	entry := FileEntry{
		Name: fi.Name(), Path: rel, Type: "file", Size: fi.Size(), Modified: fi.ModTime().Unix(),
		Mode: fmt.Sprintf("%04o", fi.Mode().Perm()), Editable: true,
	}
	return string(data), entry, nil
}

// writeAtomic writes data to a temp file in the target directory, applies the
// requested mode/owner and renames it over target. Rename replaces a symlink
// itself rather than following it.
func writeAtomic(dir, target string, data []byte, mode os.FileMode, owner fileOwner) error {
	return writeAtomicReader(dir, target, bytes.NewReader(data), mode, owner)
}

func writeAtomicReader(dir, target string, r io.Reader, mode os.FileMode, owner fileOwner) error {
	tmp, err := os.CreateTemp(dir, ".vpsdeck-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := io.Copy(tmp, r); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if owner.ok {
		if err := tmp.Chown(owner.uid, owner.gid); err != nil {
			cleanup()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// WriteText creates or updates a UTF-8 text file. Existing files keep their
// mode and owner; new files inherit the parent directory's owner and use 0644.
func (fm *FileManager) WriteText(rootAbs, rel, content string) (created bool, size int64, err error) {
	rel, err = CleanRelPath(rel)
	if err != nil {
		return false, 0, err
	}
	if rel == "" {
		return false, 0, fmt.Errorf("%w: choose a file path", ErrInvalidPath)
	}
	if len(content) > MaxWriteSize {
		return false, 0, fmt.Errorf("%w: editor saves are limited to 2 MB", ErrTooLarge)
	}
	if strings.IndexByte(content, 0) >= 0 || !utf8.ValidString(content) {
		return false, 0, fmt.Errorf("%w: file contents must be UTF-8 text", ErrNotText)
	}
	if err := ensureRoot(rootAbs); err != nil {
		return false, 0, err
	}
	parent, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		if os.IsNotExist(err) {
			return false, 0, fmt.Errorf("%w: parent folder does not exist", os.ErrNotExist)
		}
		return false, 0, err
	}
	parentInfo, err := os.Stat(parent)
	if err != nil {
		return false, 0, err
	}
	mode := os.FileMode(0o644)
	owner := ownerOf(parentInfo)
	exists := false
	if fi, lerr := os.Lstat(final); lerr == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return false, 0, fmt.Errorf("%w: cannot overwrite a symbolic link", ErrSymlink)
		}
		if fi.IsDir() {
			return false, 0, fmt.Errorf("%w: a folder with that name already exists", ErrIsDir)
		}
		if !fi.Mode().IsRegular() {
			return false, 0, fmt.Errorf("%w: target is not a regular file", ErrInvalidPath)
		}
		exists = true
		mode = fi.Mode().Perm()
		owner = ownerOf(fi)
	} else if !os.IsNotExist(lerr) {
		return false, 0, lerr
	}
	data := []byte(content)
	if err := writeAtomic(parent, final, data, mode, owner); err != nil {
		return false, 0, err
	}
	return !exists, int64(len(data)), nil
}

// Mkdir creates a new folder at rel; its parent must already exist.
func (fm *FileManager) Mkdir(rootAbs, rel string) error {
	rel, err := CleanRelPath(rel)
	if err != nil {
		return err
	}
	if rel == "" {
		return fmt.Errorf("%w: folder path is required", ErrInvalidPath)
	}
	if err := ensureRoot(rootAbs); err != nil {
		return err
	}
	parent, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%w: parent folder does not exist", os.ErrNotExist)
		}
		return err
	}
	if _, err := os.Lstat(final); err == nil {
		return fmt.Errorf("%w: a file or folder with that name already exists", ErrExists)
	} else if !os.IsNotExist(err) {
		return err
	}
	parentInfo, err := os.Stat(parent)
	if err != nil {
		return err
	}
	if err := os.Mkdir(final, 0o755); err != nil {
		return err
	}
	if o := ownerOf(parentInfo); o.ok {
		_ = os.Chown(final, o.uid, o.gid)
	}
	return nil
}

// Rename renames the final component of rel inside its parent folder.
func (fm *FileManager) Rename(rootAbs, rel, newName string) (string, error) {
	rel, err := CleanRelPath(rel)
	if err != nil {
		return "", err
	}
	if rel == "" {
		return "", fmt.Errorf("%w: the location root cannot be renamed", ErrInvalidPath)
	}
	if err := ValidateFileName(newName); err != nil {
		return "", err
	}
	parent, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(final); err != nil {
		return "", err
	}
	newFinal := filepath.Join(parent, newName)
	if newFinal == final {
		return rel, nil
	}
	if _, err := os.Lstat(newFinal); err == nil {
		return "", fmt.Errorf("%w: %s already exists in this folder", ErrExists, newName)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(final, newFinal); err != nil {
		return "", err
	}
	dir := path.Dir(rel)
	if dir == "." || dir == "" {
		return newName, nil
	}
	return dir + "/" + newName, nil
}

// Delete removes a file, symlink or folder. Non-empty folders need recursive.
func (fm *FileManager) Delete(rootAbs, rel string, recursive bool) error {
	rel, err := CleanRelPath(rel)
	if err != nil {
		return err
	}
	if rel == "" {
		return fmt.Errorf("%w: the location root cannot be deleted", ErrInvalidPath)
	}
	_, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(final)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		if recursive {
			return os.RemoveAll(final)
		}
		if err := os.Remove(final); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "not empty") {
				return fmt.Errorf("%w: delete the files inside it first, or confirm recursive delete", ErrDirNotEmpty)
			}
			return err
		}
		return nil
	}
	return os.Remove(final)
}

// DownloadFile resolves a regular file for streaming to the browser.
func (fm *FileManager) DownloadFile(rootAbs, rel string) (string, os.FileInfo, error) {
	rel, err := CleanRelPath(rel)
	if err != nil {
		return "", nil, err
	}
	if rel == "" {
		return "", nil, ErrIsDir
	}
	_, final, err := lstatParentChain(rootAbs, rel)
	if err != nil {
		return "", nil, err
	}
	fi, err := os.Lstat(final)
	if err != nil {
		return "", nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("%w: cannot download a symbolic link", ErrSymlink)
	}
	if fi.IsDir() {
		return "", nil, fmt.Errorf("%w: folders cannot be downloaded directly", ErrIsDir)
	}
	if !fi.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%w: not a regular file", ErrInvalidPath)
	}
	return final, fi, nil
}

// Upload writes a batch of uploaded files into relDir. Conflicts are checked
// before anything is written, so a 409 response leaves the folder untouched.
func (fm *FileManager) Upload(rootAbs, relDir string, items []UploadItem, overwrite bool) (UploadResult, error) {
	res := UploadResult{Uploaded: []UploadedFile{}, Conflicts: []string{}, Failed: []UploadFailure{}}
	relDir, err := CleanRelPath(relDir)
	if err != nil {
		return res, err
	}
	if len(items) == 0 {
		return res, fmt.Errorf("%w: no files were uploaded", ErrInvalidName)
	}
	seen := map[string]bool{}
	for _, it := range items {
		if err := ValidateFileName(it.Name); err != nil {
			return res, err
		}
		if seen[it.Name] {
			return res, fmt.Errorf("%w: duplicate file name %q in upload", ErrInvalidName, it.Name)
		}
		seen[it.Name] = true
	}
	if err := ensureRoot(rootAbs); err != nil {
		return res, err
	}
	dir := filepath.Clean(rootAbs)
	if relDir != "" {
		parent, final, err := lstatParentChain(rootAbs, relDir)
		if err != nil {
			return res, err
		}
		_ = parent
		fi, err := os.Lstat(final)
		if err != nil {
			return res, err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return res, fmt.Errorf("%w: upload folder is a symbolic link", ErrSymlink)
		}
		if !fi.IsDir() {
			return res, fmt.Errorf("%w: upload target %s is not a folder", ErrNotDir, relDir)
		}
		dir = final
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		return res, err
	}
	// Check every target before writing so conflicts never cause partial uploads.
	existingMode := map[string]os.FileMode{}
	existingOwner := map[string]fileOwner{}
	for _, it := range items {
		target := filepath.Join(dir, it.Name)
		fi, lerr := os.Lstat(target)
		if lerr == nil {
			if fi.IsDir() {
				return res, fmt.Errorf("%w: a folder named %q already exists", ErrIsDir, it.Name)
			}
			if !overwrite {
				res.Conflicts = append(res.Conflicts, it.Name)
				continue
			}
			if fi.Mode().IsRegular() {
				existingMode[it.Name] = fi.Mode().Perm()
				existingOwner[it.Name] = ownerOf(fi)
			}
		} else if !os.IsNotExist(lerr) {
			return res, lerr
		}
	}
	if len(res.Conflicts) > 0 {
		return res, ErrUploadExists
	}
	for _, it := range items {
		target := filepath.Join(dir, it.Name)
		mode, ok := existingMode[it.Name]
		if !ok {
			mode = 0o644
		}
		owner, ok := existingOwner[it.Name]
		if !ok {
			owner = ownerOf(dirInfo)
		}
		if err := writeAtomic(dir, target, it.Data, mode, owner); err != nil {
			res.Failed = append(res.Failed, UploadFailure{Name: it.Name, Error: err.Error()})
			continue
		}
		res.Uploaded = append(res.Uploaded, UploadedFile{Name: it.Name, Size: int64(len(it.Data))})
	}
	return res, nil
}
