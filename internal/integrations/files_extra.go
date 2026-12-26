package integrations

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// EnsureDir creates rel (and any missing parents) under rootAbs. Every existing
// component is checked with Lstat and symlinks are refused; new directories
// inherit their parent's owner so web-server processes keep access.
func (fm *FileManager) EnsureDir(rootAbs, rel string) error {
	rel, err := CleanRelPath(rel)
	if err != nil {
		return err
	}
	if rel == "" {
		return ensureRoot(rootAbs)
	}
	if err := ensureRoot(rootAbs); err != nil {
		return err
	}
	cur := filepath.Clean(rootAbs)
	for _, part := range strings.Split(rel, "/") {
		next := filepath.Join(cur, part)
		fi, lerr := os.Lstat(next)
		if lerr != nil {
			if !os.IsNotExist(lerr) {
				return lerr
			}
			parentInfo, _ := os.Stat(cur)
			if err := os.Mkdir(next, 0o755); err != nil {
				if os.IsExist(err) {
					fi, lerr = os.Lstat(next)
					if lerr != nil {
						return lerr
					}
				} else {
					return err
				}
			} else if parentInfo != nil {
				if o := ownerOf(parentInfo); o.ok {
					_ = os.Chown(next, o.uid, o.gid)
				}
				cur = next
				continue
			}
		}
		if fi != nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: %s is a symbolic link", ErrSymlink, part)
			}
			if !fi.IsDir() {
				return fmt.Errorf("%w: %s", ErrNotDir, part)
			}
		}
		cur = next
	}
	return nil
}

func resolveUploadDir(rootAbs, relDir string) (dir string, dirInfo os.FileInfo, err error) {
	relDir, err = CleanRelPath(relDir)
	if err != nil {
		return "", nil, err
	}
	rootAbs, err = cleanRootAbs(rootAbs)
	if err != nil {
		return "", nil, err
	}
	if relDir == "" {
		fi, serr := os.Stat(rootAbs)
		if serr != nil {
			return "", nil, serr
		}
		if !fi.IsDir() {
			return "", nil, fmt.Errorf("%w: location root is not a directory", ErrNotDir)
		}
		return rootAbs, fi, nil
	}
	_, final, err := lstatParentChain(rootAbs, relDir)
	if err != nil {
		return "", nil, err
	}
	fi, err := os.Lstat(final)
	if err != nil {
		return "", nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("%w: upload folder is a symbolic link", ErrSymlink)
	}
	if !fi.IsDir() {
		return "", nil, fmt.Errorf("%w: upload target %s is not a folder", ErrNotDir, relDir)
	}
	return final, fi, nil
}

// UploadTargetExists reports whether a file or folder named name already exists
// in relDir, without following symlinks. Invalid names/paths/folders return an
// error. A missing root reports false (it will be created by an upload).
func (fm *FileManager) UploadTargetExists(rootAbs, relDir, name string) (bool, error) {
	if err := ValidateFileName(name); err != nil {
		return false, err
	}
	relDir, err := CleanRelPath(relDir)
	if err != nil {
		return false, err
	}
	rootAbs, err = cleanRootAbs(rootAbs)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(rootAbs); err != nil {
		if os.IsNotExist(err) {
			if relDir != "" {
				return false, os.ErrNotExist
			}
			return false, nil
		}
		return false, err
	}
	dir, _, err := resolveUploadDir(rootAbs, relDir)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
		return true, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	return false, nil
}

// CommitUpload installs a completed upload (a temp file on disk) into relDir
// under rootAbs. It returns ErrUploadExists with the conflict list when the
// target exists and overwrite is false. Existing regular files keep mode/owner;
// new files inherit the directory owner and use 0644.
func (fm *FileManager) CommitUpload(rootAbs, relDir, name, srcPath string, overwrite bool) (UploadedFile, []string, error) {
	if err := ValidateFileName(name); err != nil {
		return UploadedFile{}, nil, err
	}
	dir, dirInfo, err := resolveUploadDir(rootAbs, relDir)
	if err != nil {
		return UploadedFile{}, nil, err
	}
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return UploadedFile{}, nil, err
	}
	target := filepath.Join(dir, name)
	mode := os.FileMode(0o644)
	owner := ownerOf(dirInfo)
	if fi, lerr := os.Lstat(target); lerr == nil {
		if fi.IsDir() {
			return UploadedFile{}, nil, fmt.Errorf("%w: a folder named %q already exists", ErrIsDir, name)
		}
		if !overwrite {
			return UploadedFile{}, []string{name}, ErrUploadExists
		}
		if fi.Mode().IsRegular() {
			mode = fi.Mode().Perm()
			owner = ownerOf(fi)
		}
	} else if !os.IsNotExist(lerr) {
		return UploadedFile{}, nil, lerr
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return UploadedFile{}, nil, err
	}
	defer f.Close()
	if err := writeAtomicReader(dir, target, f, mode, owner); err != nil {
		return UploadedFile{}, nil, err
	}
	return UploadedFile{Name: name, Size: srcInfo.Size()}, nil, nil
}

// ArchiveFormatForName returns the extractor format for an archive filename.
func ArchiveFormatForName(name string) (string, bool) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return "zip", true
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "tar.gz", true
	}
	return "", false
}

// ArchiveBaseName strips a recognised archive extension from name.
func ArchiveBaseName(name string) string {
	lower := strings.ToLower(name)
	for _, suf := range []string{".tar.gz", ".tgz", ".zip"} {
		if strings.HasSuffix(lower, suf) {
			return name[:len(name)-len(suf)]
		}
	}
	return name
}

func chownTreeUID(root string, o fileOwner) {
	if !o.ok {
		return
	}
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		_ = os.Lchown(p, o.uid, o.gid)
		return nil
	})
}

// ExtractFile unpacks a .zip/.tar.gz/.tgz archive inside the location root into
// a new folder (targetRel). Extraction happens in a temporary directory beside
// the target and is renamed into place only after success, so failures leave no
// partial folder behind. The target folder must not already exist.
func (fm *FileManager) ExtractFile(rootAbs, relArchive, targetRel string) (string, error) {
	relArchive, err := CleanRelPath(relArchive)
	if err != nil {
		return "", err
	}
	if relArchive == "" {
		return "", fmt.Errorf("%w: choose an archive file", ErrIsDir)
	}
	_, archivePath, err := lstatParentChain(rootAbs, relArchive)
	if err != nil {
		return "", err
	}
	afi, err := os.Lstat(archivePath)
	if err != nil {
		return "", err
	}
	if afi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: cannot extract a symbolic link", ErrSymlink)
	}
	if afi.IsDir() {
		return "", ErrIsDir
	}
	if !afi.Mode().IsRegular() {
		return "", fmt.Errorf("%w: archive is not a regular file", ErrInvalidPath)
	}
	format, ok := ArchiveFormatForName(path.Base(relArchive))
	if !ok {
		return "", fmt.Errorf("%w: only .zip, .tar.gz and .tgz archives can be extracted", ErrInvalidPath)
	}
	targetRel, err = CleanRelPath(targetRel)
	if err != nil {
		return "", err
	}
	if targetRel == "" {
		base := strings.TrimSpace(ArchiveBaseName(path.Base(relArchive)))
		if base == "" || base == "." || base == ".." {
			return "", fmt.Errorf("%w: could not derive an extraction folder name", ErrInvalidName)
		}
		parent := path.Dir(relArchive)
		if parent == "." || parent == "" {
			targetRel = base
		} else {
			targetRel = parent + "/" + base
		}
	}
	parent, targetPath, err := lstatParentChain(rootAbs, targetRel)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%w: parent folder does not exist", os.ErrNotExist)
		}
		return "", err
	}
	if _, lerr := os.Lstat(targetPath); lerr == nil {
		return "", fmt.Errorf("%w: folder %q already exists", ErrExists, targetRel)
	} else if !os.IsNotExist(lerr) {
		return "", lerr
	}
	tmpDir, err := os.MkdirTemp(parent, ".vpsdeck-extract-*")
	if err != nil {
		return "", err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = os.RemoveAll(tmpDir)
		}
	}()
	if err := os.Chmod(tmpDir, 0o755); err != nil {
		return "", err
	}
	if err := ExtractArchive(archivePath, format, tmpDir, 0); err != nil {
		return "", err
	}
	if parentInfo, perr := os.Stat(parent); perr == nil {
		chownTreeUID(tmpDir, ownerOf(parentInfo))
	}
	if err := os.Rename(tmpDir, targetPath); err != nil {
		return "", err
	}
	renamed = true
	return targetRel, nil
}
