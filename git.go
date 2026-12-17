package main

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// Marks use the letters of "git status"; markInside is a folder with changes.
const (
	markNone      = byte(0)
	markIgnored   = byte('!')
	markUntracked = byte('?')
	markConflict  = byte('U')
	markInside    = byte('.')
)

// gitState is what Git reports for the folder shown. The zero value stands for
// a folder outside any repository.
type gitState struct {
	branch string
	marks  map[string]byte // by absolute path
	staged map[string]bool // paths whose change is only in the index
}

// readGit asks Git about everything below root.
func readGit(root string) gitState {
	prefix, err := git(root, "rev-parse", "--show-prefix")
	if err != nil {
		return gitState{}
	}
	out, err := git(root, "status", "--porcelain=v1", "-z", "--branch",
		"--untracked-files=normal", "--ignored=matching", "--", ".")
	if err != nil {
		return gitState{}
	}
	return parseGit(root, strings.TrimSuffix(prefix, "\n"), out)
}

// git runs a read-only command. It takes no locks, so it never gets in the way
// of other Git commands, and starts no fsmonitor hook a repository configures.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{
		"--no-optional-locks", "-c", "core.fsmonitor=false", "-C", dir}, args...)...)
	out, err := cmd.Output()
	return string(out), err
}

// parseGit reads "git status --porcelain=v1 -z --branch". Git names paths from
// the top of the repository; prefix is the path from there to root.
func parseGit(root, prefix, out string) gitState {
	state := gitState{marks: map[string]byte{}, staged: map[string]bool{}}
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if branch, ok := strings.CutPrefix(field, "## "); ok {
			state.branch = parseBranch(branch)
			continue
		}
		if len(field) < 4 {
			continue
		}
		index, worktree, name := field[0], field[1], field[3:]
		if index == 'R' || index == 'C' || worktree == 'R' || worktree == 'C' {
			i++ // the original name follows
		}
		name, ok := strings.CutPrefix(name, prefix)
		if !ok || name == "" {
			continue
		}
		path := filepath.Join(root, name)
		switch {
		case index == '!':
			state.marks[path] = markIgnored
			continue
		case index == '?':
			state.marks[path] = markUntracked
		case index == 'U' || worktree == 'U' || (index == worktree && (index == 'A' || index == 'D')):
			state.marks[path] = markConflict
		case worktree != ' ':
			state.marks[path] = worktree
		default:
			state.marks[path] = index
			state.staged[path] = true
		}
		for dir := filepath.Dir(path); len(dir) > len(root); dir = filepath.Dir(dir) {
			if state.marks[dir] != markNone {
				break
			}
			state.marks[dir] = markInside
		}
	}
	return state
}

// parseBranch reads the header "main...origin/main [ahead 1]".
func parseBranch(header string) string {
	if branch, ok := strings.CutPrefix(header, "No commits yet on "); ok {
		header = branch
	}
	if strings.HasPrefix(header, "HEAD (no branch)") {
		return "detached"
	}
	branch, _, _ := strings.Cut(header, "...")
	return branch
}

// mark returns the mark of n. What lies in an untracked or ignored folder is
// not listed by Git and shares the mark of that folder.
func (g *gitState) mark(n *node) byte {
	for p := n; p != nil; p = p.parent {
		if p.name == ".git" {
			return markIgnored
		}
		mark := g.marks[p.path]
		if p == n && mark != markNone {
			return mark
		}
		if mark == markIgnored || mark == markUntracked {
			return mark
		}
	}
	return markNone
}
