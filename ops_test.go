package main

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// write creates files below dir. Names that end with a slash become folders;
// other files contain their own name.
func write(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name)
		if strings.HasSuffix(name, "/") {
			must(t, os.MkdirAll(path, 0o755))
			continue
		}
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(name), 0o644))
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return string(data)
}

func TestParseName(t *testing.T) {
	for _, tc := range []struct {
		input, name string
		dir, ok     bool
	}{
		{"file.txt", "file.txt", false, true},
		{"asda/asd/asda", "asda/asd/asda", false, true},
		{"a//b/", "a/b", true, true},
		{".env", ".env", false, true},
		{"...", "...", false, true},
		{" a b ", " a b ", false, true},
		{"", "", false, false},
		{"/", "", false, false},
		{"/etc/x", "", false, false},
		{"../x", "", false, false},
		{"a/../../x", "", false, false},
		{"./x", "", false, false},
		{"a\x00b", "", false, false},
	} {
		name, dir, err := parseName(tc.input)
		if name != tc.name || (tc.ok && dir != tc.dir) || (err == nil) != tc.ok {
			t.Errorf("parseName(%q) = %q, %v, %v", tc.input, name, dir, err)
		}
	}
}

func TestCreateNested(t *testing.T) {
	dir := t.TempDir()
	path, err := create(dir, "asda/asd/asda")
	must(t, err)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		t.Errorf("nested file missing: %v", err)
	}
	path, err = create(dir, "asda/neu/")
	must(t, err)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Errorf("nested folder missing: %v", err)
	}
}

func TestCreateNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "file", "folder/")
	for _, input := range []string{"file", "folder", "folder/", "file/"} {
		if _, err := create(dir, input); !errors.Is(err, errExists) {
			t.Errorf("create(%q): %v", input, err)
		}
	}
	if _, err := create(dir, "file/below"); err == nil {
		t.Error("created something below a file")
	}
	if content(t, filepath.Join(dir, "file")) != "file" {
		t.Error("content changed")
	}
}

func TestRename(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "one", "two", "folder/inner")

	path, err := rename(filepath.Join(dir, "one"), "new/place/uno")
	must(t, err)
	if content(t, path) != "one" || exists(filepath.Join(dir, "one")) {
		t.Error("file was not moved into the new folders")
	}
	if _, err := rename(path, "two/"); err == nil {
		t.Error("a file got a folder name")
	}
	if _, err := rename(filepath.Join(dir, "two"), "folder"); !errors.Is(err, errExists) {
		t.Errorf("rename onto a folder: %v", err)
	}
	if _, err := rename(filepath.Join(dir, "folder"), "folder/below"); !errors.Is(err, errInside) {
		t.Errorf("rename into itself: %v", err)
	}
	if content(t, filepath.Join(dir, "folder/inner")) != "folder/inner" {
		t.Error("folder changed")
	}
}

func TestRenameChangesCase(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "readme")
	_, err := rename(filepath.Join(dir, "readme"), "README")
	must(t, err)
	entries, err := os.ReadDir(dir)
	must(t, err)
	if len(entries) != 1 || entries[0].Name() != "README" {
		t.Errorf("entries: %v", entries)
	}
}

func TestMoveNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a", "b", "empty/", "full/x")
	for _, pair := range [][2]string{{"a", "b"}, {"full", "empty"}, {"a", "empty"}} {
		err := move(filepath.Join(dir, pair[0]), filepath.Join(dir, pair[1]))
		if !errors.Is(err, errExists) {
			t.Errorf("move %v: %v", pair, err)
		}
	}
	if content(t, filepath.Join(dir, "b")) != "b" || content(t, filepath.Join(dir, "a")) != "a" {
		t.Error("content changed")
	}
}

func TestCopyTree(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "src/run.sh", "src/deep/er/file", "src/locked/file")
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	must(t, os.Chmod(filepath.Join(src, "run.sh"), 0o755))
	must(t, os.Symlink("missing", filepath.Join(src, "link")))
	must(t, os.Chmod(filepath.Join(src, "locked"), 0o555))
	t.Cleanup(func() {
		os.Chmod(filepath.Join(src, "locked"), 0o755)
		os.Chmod(filepath.Join(dst, "locked"), 0o755)
	})
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	must(t, os.Chtimes(filepath.Join(src, "run.sh"), old, old))

	skipped, err := copyTree(src, dst)
	must(t, err)
	if skipped != 0 {
		t.Errorf("skipped %d", skipped)
	}
	if content(t, filepath.Join(dst, "deep/er/file")) != "src/deep/er/file" {
		t.Error("nested file differs")
	}
	info, err := os.Stat(filepath.Join(dst, "run.sh"))
	must(t, err)
	if info.Mode().Perm() != 0o755 || !info.ModTime().Equal(old) {
		t.Errorf("mode %v, time %v", info.Mode(), info.ModTime())
	}
	if target, _ := os.Readlink(filepath.Join(dst, "link")); target != "missing" {
		t.Errorf("link target %q", target)
	}
	if info, err := os.Stat(filepath.Join(dst, "locked")); err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("folder permissions: %v %v", info, err)
	}

	if _, err := copyTree(filepath.Join(src, "run.sh"), filepath.Join(dst, "deep")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("copy onto a folder: %v", err)
	}
	if _, err := copyTree(src, dst); !errors.Is(err, fs.ErrExist) {
		t.Errorf("copy onto an existing folder: %v", err)
	}
	if !exists(filepath.Join(dst, "deep/er/file")) {
		t.Error("a refused copy removed the existing folder")
	}
}

func TestCopyRemovesPartialResult(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may read everything")
	}
	dir := t.TempDir()
	write(t, dir, "src/a", "src/z")
	must(t, os.Chmod(filepath.Join(dir, "src/z"), 0))
	if _, err := copyTree(filepath.Join(dir, "src"), filepath.Join(dir, "dst")); err == nil {
		t.Fatal("unreadable file was copied")
	}
	if exists(filepath.Join(dir, "dst")) {
		t.Error("partial copy was left behind")
	}

	// A read-only folder that is already complete must go as well.
	write(t, dir, "src/locked/file")
	must(t, os.Chmod(filepath.Join(dir, "src/locked"), 0o555))
	defer os.Chmod(filepath.Join(dir, "src/locked"), 0o755)
	if _, err := copyTree(filepath.Join(dir, "src"), filepath.Join(dir, "dst")); err == nil {
		t.Fatal("unreadable file was copied")
	}
	if exists(filepath.Join(dir, "dst")) {
		t.Error("partial copy with a read-only folder was left behind")
	}
}

func TestReservedRename(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a", "b", "folder/x", "empty/")
	in := func(name string) string { return filepath.Join(dir, name) }
	for _, pair := range [][2]string{{"a", "b"}, {"a", "folder"}, {"folder", "empty"}, {"folder", "b"}} {
		if err := reservedRename(in(pair[0]), in(pair[1])); !errors.Is(err, fs.ErrExist) {
			t.Errorf("%v: %v", pair, err)
		}
	}
	if content(t, in("b")) != "b" {
		t.Error("existing file was replaced")
	}
	must(t, reservedRename(in("a"), in("c")))
	must(t, reservedRename(in("folder"), in("moved")))
	if content(t, in("c")) != "a" || content(t, in("moved/x")) != "folder/x" || exists(in("a")) {
		t.Error("not renamed")
	}
	if err := reservedRename(in("c"), in("missing/c")); err == nil || !exists(in("c")) {
		t.Errorf("rename into a missing folder: %v", err)
	}
}

func TestCopySkipsSockets(t *testing.T) {
	// Socket paths are limited to about 100 bytes, so no t.TempDir here.
	dir, err := os.MkdirTemp("/tmp", "kraxl")
	must(t, err)
	defer os.RemoveAll(dir)
	write(t, dir, "src/file")
	socket, err := net.Listen("unix", filepath.Join(dir, "src/socket"))
	must(t, err)
	defer socket.Close()
	skipped, err := copyTree(filepath.Join(dir, "src"), filepath.Join(dir, "dst"))
	must(t, err)
	if skipped != 1 || !exists(filepath.Join(dir, "dst/file")) {
		t.Errorf("skipped %d", skipped)
	}
}

func TestWithin(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a/b/", "ab/", "file")
	must(t, os.Symlink(filepath.Join(dir, "a/b"), filepath.Join(dir, "link")))
	for _, tc := range []struct {
		src, dir string
		want     bool
	}{
		{"a", "a", true}, {"a", "a/b", true}, {"a", "link", true},
		{"a", "ab", false}, {"a/b", "a", false}, {"link", "a", false}, {"file", ".", false},
	} {
		if got := within(filepath.Join(dir, tc.src), filepath.Join(dir, tc.dir)); got != tc.want {
			t.Errorf("within(%s, %s) = %v", tc.src, tc.dir, got)
		}
	}
}

func TestFreeName(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "notes.txt", "notes copy.txt", ".env", "folder/")
	for name, want := range map[string]string{
		"notes.txt": "notes copy 2.txt",
		".env":      ".env copy",
		"folder":    "folder copy",
	} {
		if got := filepath.Base(freeName(filepath.Join(dir, name))); got != want {
			t.Errorf("freeName(%s) = %s", name, got)
		}
	}
}

func TestOutermost(t *testing.T) {
	got := outermost([]string{"/a", "/a/b", "/a/b/c", "/ab", "/d/e"})
	if want := []string{"/a", "/ab", "/d/e"}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

// isolateTrash sends everything trashed in a test to a temporary folder.
func isolateTrash(t *testing.T) (files string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	saved := trashCommand
	trashCommand = ""
	t.Cleanup(func() { trashCommand = saved })
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, ".Trash")
	}
	return filepath.Join(home, ".local/share/Trash/files")
}

func TestTrashKeepsBothOfTheSameName(t *testing.T) {
	files := isolateTrash(t)
	dir := t.TempDir()
	write(t, dir, "one/notes.txt", "two/notes.txt")
	must(t, trash(filepath.Join(dir, "one/notes.txt")))
	must(t, trash(filepath.Join(dir, "two/notes.txt")))
	if content(t, filepath.Join(files, "notes.txt")) != "one/notes.txt" ||
		content(t, filepath.Join(files, "notes 2.txt")) != "two/notes.txt" {
		t.Error("trash lost a file")
	}
	if exists(filepath.Join(dir, "one/notes.txt")) {
		t.Error("original still there")
	}
}

func TestRemovingLinkKeepsTarget(t *testing.T) {
	isolateTrash(t)
	dir := t.TempDir()
	write(t, dir, "target/file")
	for _, remove := range []func(string) error{trash, os.RemoveAll} {
		link := filepath.Join(dir, "link")
		must(t, os.Symlink(filepath.Join(dir, "target"), link))
		must(t, remove(link))
		if exists(link) || !exists(filepath.Join(dir, "target/file")) {
			t.Error("removed the target instead of the link")
		}
	}
}

func TestTrashXDGRecordsOrigin(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	dir := t.TempDir()
	write(t, dir, "mit Leerzeichen/ü.txt")
	path := filepath.Join(dir, "mit Leerzeichen/ü.txt")
	must(t, trashXDG(path, time.Date(2026, 12, 17, 14, 30, 0, 0, time.Local)))
	info := content(t, filepath.Join(data, "Trash/info/ü.txt.trashinfo"))
	want := "[Trash Info]\nPath=" + dir + "/mit%20Leerzeichen/%C3%BC.txt\nDeletionDate=2026-12-17T14:30:00\n"
	if info != want {
		t.Errorf("info file:\n%s", info)
	}
	for _, path := range []string{data, data + "/Trash", data + "/Trash/files", data + "/Trash/info"} {
		if err := trashXDG(path, time.Now()); err == nil {
			t.Errorf("the trash was moved into itself: %s", path)
		}
	}
	if err := trashXDG(filepath.Join(dir, "missing"), time.Now()); err == nil {
		t.Error("no error for a missing file")
	}
	if exists(filepath.Join(data, "Trash/info/missing.trashinfo")) {
		t.Error("info file without a trashed file")
	}
}
