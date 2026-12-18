package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// trashCommand ships with macOS 15 and later. Tests clear it to stay out of
// the real trash.
var trashCommand = "/usr/bin/trash"

// trash moves path to the trash of the desktop, from where it can be restored.
func trash(path string) error {
	if runtime.GOOS != "darwin" {
		return trashXDG(path, time.Now())
	}
	if trashCommand != "" && exists(trashCommand) {
		if out, err := exec.Command(trashCommand, path).CombinedOutput(); err != nil {
			return fmt.Errorf("trash: %s", firstLine(string(out), err))
		}
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".Trash")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for i := 1; ; i++ {
		err := move(path, filepath.Join(dir, trashName(path, i)))
		if !errors.Is(err, errExists) {
			return err
		}
	}
}

// trashXDG follows the trash specification of freedesktop.org: an info file
// that records the origin reserves the name, then the item moves to files/.
func trashXDG(path string, now time.Time) error {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	files := filepath.Join(data, "Trash", "files")
	info := filepath.Join(data, "Trash", "info")
	for _, dir := range []string{files, info} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if within(path, files) || within(path, info) {
		return errors.New("contains the trash itself")
	}
	record := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: path}).EscapedPath(), now.Format("2006-01-02T15:04:05"))
	for i := 1; ; i++ {
		name := trashName(path, i)
		infoPath := filepath.Join(info, name+".trashinfo")
		file, err := os.OpenFile(infoPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = file.WriteString(record)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = move(path, filepath.Join(files, name))
		}
		if err == nil {
			return nil
		}
		taken := errors.Is(err, errExists)
		// Between disks the trash may hold a complete copy although removing
		// the original failed. That copy keeps its record.
		if taken || !exists(filepath.Join(files, name)) {
			os.Remove(infoPath)
		}
		if !taken {
			return err
		}
	}
}

// trashName returns the i-th name to try for path in the trash.
func trashName(path string, i int) string {
	name := filepath.Base(path)
	if i == 1 {
		return name
	}
	stem, ext := splitExt(name)
	return fmt.Sprintf("%s %d%s", stem, i, ext)
}

// firstLine returns the first line of a command's output, or err without any.
func firstLine(out string, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(out), "\n"); line != "" {
		return line
	}
	return err.Error()
}
