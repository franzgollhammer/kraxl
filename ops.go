package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	errExists = errors.New("already exists")
	errInside = errors.New("cannot put a folder into itself")
)

// parseName checks what was typed for a new name. It may contain folders
// ("a/b/c"); a trailing slash asks for a folder. The result always stays below
// the folder it is joined to.
func parseName(input string) (name string, dir bool, err error) {
	dir = strings.HasSuffix(input, "/")
	if strings.HasPrefix(input, "/") {
		return "", false, errors.New("name must not start with /")
	}
	if strings.ContainsRune(input, 0) {
		return "", false, errors.New("name contains an invalid character")
	}
	var parts []string
	for part := range strings.SplitSeq(input, "/") {
		switch part {
		case "":
			continue
		case ".", "..":
			return "", false, fmt.Errorf("%q is not allowed in a name", part)
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return "", false, errors.New("name is empty")
	}
	return filepath.Join(parts...), dir, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// create makes a file or folder below base, including missing parent folders.
func create(base, input string) (string, error) {
	name, dir, err := parseName(input)
	if err != nil {
		return "", err
	}
	path := filepath.Join(base, name)
	if exists(path) {
		return "", errExists
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return "", err
	}
	if dir {
		return path, os.Mkdir(path, 0o777)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return "", err
	}
	return path, file.Close()
}

// rename gives path a new name, which may move it into folders below its own.
func rename(path, input string) (string, error) {
	name, dir, err := parseName(input)
	if err != nil {
		return "", err
	}
	target := filepath.Join(filepath.Dir(path), name)
	if target == path {
		return path, nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if dir && !info.IsDir() {
		return "", errors.New("a file name must not end with /")
	}
	if strings.HasPrefix(target, path+string(filepath.Separator)) {
		return "", errInside
	}
	if exists(target) && !sameEntry(path, target) {
		return "", errExists
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		return "", err
	}
	return target, move(path, target)
}

// sameEntry reports whether two spellings name one entry, which happens when
// only the case changes on a file system that ignores case.
func sameEntry(a, b string) bool {
	if filepath.Dir(a) != filepath.Dir(b) || !strings.EqualFold(a, b) {
		return false
	}
	infoA, errA := os.Lstat(a)
	infoB, errB := os.Lstat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// move renames src to dst and never replaces anything. Between file systems it
// copies first and removes the original only after a complete copy.
func move(src, dst string) error {
	if sameEntry(src, dst) {
		return os.Rename(src, dst)
	}
	err := renameExclusive(src, dst)
	if errors.Is(err, fs.ErrExist) {
		return errExists
	}
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	skipped, err := copyTree(src, dst)
	if err != nil {
		return err
	}
	if skipped > 0 {
		return errors.Join(errors.New("contains sockets, pipes or devices, which cannot move to another disk"), discard(dst))
	}
	return os.RemoveAll(src)
}

// reservedRename is the fallback where the system cannot rename exclusively.
// A folder never replaces anything that has content. For other files an empty
// one, created exclusively, reserves the name, and the rename replaces that.
func reservedRename(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if exists(dst) {
			return fs.ErrExist
		}
		return os.Rename(src, dst)
	}
	file, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	file.Close()
	if err := os.Rename(src, dst); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

// within reports whether dir is src or lies below it, with links resolved.
func within(src, dir string) bool {
	if info, err := os.Lstat(src); err != nil || !info.IsDir() {
		return false
	}
	realSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return false
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realSrc, realDir)
	return err == nil && filepath.IsLocal(rel)
}

// copyTree copies a file, link or folder to dst, which must not exist. Links
// stay links; permissions and times are kept. Sockets, pipes and devices cannot
// be copied and are counted in skipped. A failed copy is removed again.
func copyTree(src, dst string) (skipped int, err error) {
	info, err := os.Lstat(src)
	if err != nil {
		return 0, err
	}
	switch mode := info.Mode(); {
	case mode&fs.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return 0, err
		}
		return 0, os.Symlink(target, dst)
	case mode.IsDir():
		return copyDir(src, dst, info)
	case mode.IsRegular():
		return 0, copyFile(src, dst, info)
	default:
		return 1, nil
	}
}

func copyDir(src, dst string, info fs.FileInfo) (skipped int, err error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, err
	}
	// Writable while it is filled; the original permissions follow at the end.
	if err := os.Mkdir(dst, 0o700); err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, discard(dst))
		}
	}()
	for _, entry := range entries {
		n, err := copyTree(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name()))
		skipped += n
		if err != nil {
			return skipped, err
		}
	}
	if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
		return skipped, err
	}
	return skipped, os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// discard removes an incomplete copy, including folders that already got their
// read-only permissions. It is only called for what copyTree created.
func discard(path string) error {
	filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() {
			os.Chmod(path, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

func copyFile(src, dst string, info fs.FileInfo) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(dst)
		}
	}()
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// freeName suggests an unused path for a copy: "notes.txt" → "notes copy.txt".
func freeName(path string) string {
	dir, name := filepath.Split(path)
	stem, ext := splitExt(name)
	for i := 1; ; i++ {
		candidate := stem + " copy" + ext
		if i > 1 {
			candidate = fmt.Sprintf("%s copy %d%s", stem, i, ext)
		}
		if !exists(dir + candidate) {
			return dir + candidate
		}
	}
}

// splitExt splits off the extension; a leading dot does not start one.
func splitExt(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	if ext == name || ext == "." {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// outermost drops paths that lie below another path in the list.
func outermost(paths []string) []string {
	listed := make(map[string]bool, len(paths))
	for _, path := range paths {
		listed[path] = true
	}
	var result []string
next:
	for _, path := range paths {
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			if listed[dir] && dir != path {
				continue next
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		result = append(result, path)
	}
	return result
}

// reason shortens a system error to its cause; the path is already on screen.
func reason(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return filepath.Base(pathErr.Path) + ": " + pathErr.Err.Error()
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return filepath.Base(linkErr.Old) + ": " + linkErr.Err.Error()
	}
	return err.Error()
}
