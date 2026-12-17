package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// expandLimit stops "expand all" before it reads an endless number of folders.
const expandLimit = 2000

// node is a file or folder. Folders read their children when first opened.
type node struct {
	name   string
	path   string
	parent *node
	dir    bool // a folder, or a link to one
	mode   fs.FileMode
	link   string // target of a symbolic link
	exec   execState

	open    bool
	loaded  bool
	kids    []*node
	err     error     // why the children could not be read
	modTime time.Time // of the folder when its children were read
}

// execState caches whether a file is executable; only drawn rows need to know.
type execState uint8

const (
	execUnknown execState = iota
	execNo
	execYes
)

func newRoot(path string) *node {
	n := &node{name: filepath.Base(path), path: path, dir: true, mode: fs.ModeDir}
	n.expand()
	return n
}

func (n *node) expand() {
	if !n.dir {
		return
	}
	if !n.loaded {
		n.read()
	}
	n.open = true
}

// read loads the children and keeps known ones, so open folders stay open.
func (n *node) read() {
	// The time is taken first: a change during reading is then noticed later.
	if info, err := os.Stat(n.path); err == nil {
		n.modTime = info.ModTime()
	}
	entries, err := os.ReadDir(n.path)
	n.loaded, n.err = true, err

	known := make(map[string]*node, len(n.kids))
	for _, kid := range n.kids {
		known[kid.name] = kid
	}
	n.kids = make([]*node, 0, len(entries))
	for _, entry := range entries {
		kid := &node{
			name:   entry.Name(),
			path:   filepath.Join(n.path, entry.Name()),
			parent: n,
			dir:    entry.IsDir(),
			mode:   entry.Type(),
		}
		if kid.mode&fs.ModeSymlink != 0 {
			kid.link, _ = os.Readlink(kid.path)
			info, err := os.Stat(kid.path)
			kid.dir = err == nil && info.IsDir()
		}
		if old := known[kid.name]; old != nil && old.mode == kid.mode && old.dir == kid.dir {
			old.link, old.exec = kid.link, execUnknown
			kid = old
		}
		n.kids = append(n.kids, kid)
	}
	slices.SortFunc(n.kids, compareNodes)
}

// compareNodes sorts folders first, then by name without regard to case.
func compareNodes(a, b *node) int {
	if a.dir != b.dir {
		if a.dir {
			return -1
		}
		return 1
	}
	if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
		return c
	}
	return strings.Compare(a.name, b.name)
}

// refresh reads open folders again: all of them, or only those that changed.
func (n *node) refresh(all bool) (changed bool) {
	if !n.loaded {
		return false
	}
	if !n.open {
		n.loaded = false // read again when opened
		return false
	}
	info, err := os.Stat(n.path)
	gone := err != nil && n.err == nil
	if all || gone || (err == nil && !info.ModTime().Equal(n.modTime)) {
		n.read()
		changed = true
	}
	for _, kid := range n.kids {
		if kid.dir && kid.refresh(all) {
			changed = true
		}
	}
	return changed
}

func (n *node) collapseAll() {
	for _, kid := range n.kids {
		kid.open = false
		kid.collapseAll()
	}
}

// executable reports whether a regular file may be run.
func (n *node) executable() bool {
	if n.exec == execUnknown {
		n.exec = execNo
		if info, err := os.Lstat(n.path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			n.exec = execYes
		}
	}
	return n.exec == execYes
}

// row is one visible line of the tree.
type row struct {
	*node
	depth int
}

type tree struct {
	root         *node
	rows         []row // rows[0] is the root
	git          gitState
	hideDotfiles bool
	hideIgnored  bool
}

func (t *tree) visible(n *node) bool {
	if t.hideDotfiles && strings.HasPrefix(n.name, ".") {
		return false
	}
	return !t.hideIgnored || t.git.mark(n) != markIgnored
}

// flatten lists the visible rows after folders were opened, closed or read.
func (t *tree) flatten() {
	t.rows = append(t.rows[:0], row{node: t.root})
	var walk func(n *node, depth int)
	walk = func(n *node, depth int) {
		for _, kid := range n.kids {
			if !t.visible(kid) {
				continue
			}
			t.rows = append(t.rows, row{kid, depth})
			if kid.open {
				walk(kid, depth+1)
			}
		}
	}
	walk(t.root, 1)
}

// index returns the row that shows path, or -1.
func (t *tree) index(path string) int {
	return slices.IndexFunc(t.rows, func(r row) bool { return r.path == path })
}

// reveal opens every folder above path.
func (t *tree) reveal(path string) {
	rel, err := filepath.Rel(t.root.path, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return
	}
	n := t.root
	parts := strings.Split(rel, string(filepath.Separator))
	for _, part := range parts[:len(parts)-1] {
		i := slices.IndexFunc(n.kids, func(kid *node) bool { return kid.name == part })
		if i < 0 {
			return
		}
		n = n.kids[i]
		n.expand()
	}
}

// expandAll opens n and the folders below it, breadth first. It leaves out
// links, which may lead in circles, and everything ignored or hidden. It
// reports false when it stopped at expandLimit.
func (t *tree) expandAll(n *node) bool {
	queue := []*node{n}
	for opened := 0; len(queue) > 0; opened++ {
		if opened == expandLimit {
			return false
		}
		n, queue = queue[0], queue[1:]
		n.expand()
		for _, kid := range n.kids {
			if kid.dir && kid.mode&fs.ModeSymlink == 0 && t.visible(kid) && t.git.mark(kid) != markIgnored {
				queue = append(queue, kid)
			}
		}
	}
	return true
}

// up makes the parent folder the root and keeps the open folders.
func (t *tree) up() bool {
	old := t.root
	parent := filepath.Dir(old.path)
	if parent == old.path {
		return false
	}
	root := newRoot(parent)
	i := slices.IndexFunc(root.kids, func(kid *node) bool { return kid.name == old.name && kid.dir })
	if i >= 0 {
		old.parent, old.mode, old.link = root, root.kids[i].mode, root.kids[i].link
		root.kids[i] = old
	}
	t.root = root
	return true
}

// enter makes the folder n the root.
func (t *tree) enter(n *node) {
	n.expand()
	n.parent = nil
	t.root = n
}
