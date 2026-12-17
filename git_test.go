package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseGit(t *testing.T) {
	out := "## main...origin/main [ahead 1]\x00" +
		" M sub/changed.go\x00" +
		"M  sub/staged.go\x00" +
		"MM sub/both.go\x00" +
		"R  sub/deep/new.go\x00sub/old.go\x00" +
		"UU sub/conflict.go\x00" +
		"?? sub/untracked/\x00" +
		"!! sub/node_modules/\x00" +
		" M elsewhere.go\x00"
	state := parseGit("/repo/sub", "sub/", out)
	if state.branch != "main" {
		t.Errorf("branch %q", state.branch)
	}
	for path, want := range map[string]byte{
		"changed.go":   'M',
		"staged.go":    'M',
		"both.go":      'M',
		"deep":         markInside,
		"deep/new.go":  'R',
		"old.go":       markNone,
		"conflict.go":  markConflict,
		"untracked":    markUntracked,
		"node_modules": markIgnored,
		"elsewhere.go": markNone,
	} {
		if got := state.marks[filepath.Join("/repo/sub", path)]; got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	if !state.staged["/repo/sub/staged.go"] || state.staged["/repo/sub/both.go"] {
		t.Errorf("staged: %v", state.staged)
	}
}

func TestParseBranch(t *testing.T) {
	for header, want := range map[string]string{
		"main":                       "main",
		"feat/x...origin/feat/x":     "feat/x",
		"No commits yet on main":     "main",
		"HEAD (no branch)":           "detached",
		"v1.2...origin/v1.2 [gone]":  "v1.2",
		"a...origin/a [ahead 1, b]":  "a",
		"No commits yet on x...o/x":  "x",
		"dots.in.name...origin/dots": "dots.in.name",
	} {
		if got := parseBranch(header); got != want {
			t.Errorf("parseBranch(%q) = %q", header, got)
		}
	}
}

func TestReadGit(t *testing.T) {
	dir := t.TempDir()
	if state := readGit(dir); state.branch != "" || len(state.marks) != 0 {
		t.Errorf("outside a repository: %+v", state)
	}
	must(t, exec.Command("git", "init", "-q", "-b", "trunk", dir).Run())
	write(t, dir, "sub/neu ü.txt", "sub/ignored.log", "sub/.gitignore")
	must(t, exec.Command("git", "-C", dir, "config", "core.excludesFile", "").Run())
	must(t, writeFile(filepath.Join(dir, "sub/.gitignore"), "*.log\n"))
	must(t, exec.Command("git", "-C", dir, "add", "sub/.gitignore").Run())

	root := filepath.Join(dir, "sub")
	state := readGit(root)
	if state.branch != "trunk" {
		t.Errorf("branch %q", state.branch)
	}
	for name, want := range map[string]byte{
		"neu ü.txt": markUntracked, "ignored.log": markIgnored, ".gitignore": 'A',
	} {
		if got := state.marks[filepath.Join(root, name)]; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
