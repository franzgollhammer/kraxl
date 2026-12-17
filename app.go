package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
)

const (
	pollInterval = 2 * time.Second
	// "git status" costs more than looking at folder times. It pauses for
	// gitInterval, and longer in repositories where it is slow.
	gitInterval = 5 * time.Second
	gitPause    = 20
)

// clipboard holds what "copy" or "cut" picked up until it is pasted.
type clipboard struct {
	paths []string
	cut   bool
}

// app is the whole state. Only the event loop touches it; background work hands
// its result back as a function through done.
type app struct {
	screen tcell.Screen
	tree   tree
	icons  bool

	cursor int // index into tree.rows
	offset int // first row shown below the root

	marks  map[string]bool
	clip   clipboard
	prompt *prompt
	paste  bool // the terminal is sending pasted text
	search string
	help   bool

	message string
	failed  bool // message reports an error

	done     chan func()
	busy     string // what runs in the background, for the status line
	gitBusy  bool
	gitNext  time.Time
	quit     bool
	chosen   string // folder to print on exit
	openFile func(command *exec.Cmd) error
}

func newApp(screen tcell.Screen, root, focus string, icons bool) *app {
	a := &app{
		screen: screen,
		tree:   tree{root: newRoot(root)},
		icons:  icons,
		marks:  map[string]bool{},
		done:   make(chan func(), 16),
	}
	a.openFile = a.runInTerminal
	a.tree.flatten()
	if focus != "" {
		a.show(focus)
	} else if len(a.tree.rows) > 1 {
		a.cursor = 1
	}
	return a
}

func (a *app) run() {
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	a.loadGit()
	for !a.quit {
		a.draw()
		select {
		case ev := <-a.screen.EventQ():
			a.event(ev)
		case finish := <-a.done:
			finish()
		case <-tick.C:
			a.poll()
		}
	}
}

func (a *app) event(ev tcell.Event) {
	switch ev := ev.(type) {
	case nil, *tcell.EventError: // the terminal is gone
		a.quit = true
	case *tcell.EventResize:
		a.screen.Sync()
	case *tcell.EventPaste:
		a.paste = ev.Start()
	case *tcell.EventKey:
		switch {
		case !ev.Pressed():
		case a.paste:
			a.pastedKey(ev)
		default:
			a.key(ev)
		}
	}
}

// pastedKey takes pasted characters as text only. They never act as commands
// and never submit or confirm anything.
func (a *app) pastedKey(ev *tcell.EventKey) {
	if a.prompt != nil && !a.prompt.confirm && ev.Key() == tcell.KeyRune {
		a.promptKey(ev)
	}
}

// poll picks up changes made by other programs.
func (a *app) poll() {
	if a.tree.root.refresh(false) {
		a.rebuild()
	}
	if time.Now().After(a.gitNext) {
		a.loadGit()
	}
}

// loadGit asks Git in the background, as that can take a while.
func (a *app) loadGit() {
	if a.gitBusy {
		return
	}
	a.gitBusy = true
	root := a.tree.root.path
	go func() {
		start := time.Now()
		state := readGit(root)
		took := time.Since(start)
		a.done <- func() {
			a.gitBusy = false
			a.gitNext = time.Now().Add(max(gitInterval, took*gitPause))
			if root != a.tree.root.path {
				a.loadGit() // the root changed meanwhile
				return
			}
			a.tree.git = state
			if a.tree.hideIgnored {
				a.rebuild()
			}
		}
	}()
}

// background runs work without blocking the keyboard, then calls finish.
func (a *app) background(label string, work func() error, finish func(error)) {
	a.busy = label
	go func() {
		err := work()
		a.done <- func() {
			a.busy = ""
			finish(err)
		}
	}()
}

func (a *app) current() *node { return a.tree.rows[a.cursor].node }

func (a *app) moveTo(row int) {
	a.cursor = min(max(row, 0), len(a.tree.rows)-1)
}

// rebuild lists the rows again and keeps the cursor on its file. When that is
// no longer visible, the closest visible folder above it is next, unless the
// file is gone; then the cursor stays where it is.
func (a *app) rebuild() {
	old := a.current()
	a.tree.flatten()
	for n := old; n != nil; n = n.parent {
		if i := a.tree.index(n.path); i >= 0 {
			a.cursor = i
			return
		}
		if !exists(n.path) {
			break
		}
	}
	a.moveTo(a.cursor)
}

// show reads the tree again and puts the cursor on path.
func (a *app) show(path string) {
	a.tree.root.refresh(true)
	a.tree.reveal(path)
	a.rebuild()
	if i := a.tree.index(path); i >= 0 {
		a.cursor = i
	}
}

func (a *app) say(format string, args ...any) {
	a.message, a.failed = fmt.Sprintf(format, args...), false
}

func (a *app) fail(err error) {
	a.message, a.failed = reason(err), true
}

func (a *app) key(ev *tcell.EventKey) {
	if a.prompt != nil {
		a.promptKey(ev)
		return
	}
	a.message = ""
	if a.help {
		a.help = false
		return
	}

	_, height := a.screen.Size()
	page := max(height-3, 2)
	switch ev.Key() {
	case tcell.KeyUp, tcell.KeyCtrlP:
		a.moveTo(a.cursor - 1)
	case tcell.KeyDown, tcell.KeyCtrlN:
		a.moveTo(a.cursor + 1)
	case tcell.KeyLeft:
		a.left()
	case tcell.KeyRight:
		a.right()
	case tcell.KeyHome:
		a.moveTo(0)
	case tcell.KeyEnd:
		a.moveTo(len(a.tree.rows))
	case tcell.KeyCtrlU:
		a.moveTo(a.cursor - page/2)
	case tcell.KeyCtrlD:
		a.moveTo(a.cursor + page/2)
	case tcell.KeyPgUp, tcell.KeyCtrlB:
		a.moveTo(a.cursor - page)
	case tcell.KeyPgDn, tcell.KeyCtrlF:
		a.moveTo(a.cursor + page)
	case tcell.KeyEnter:
		a.enter()
	case tcell.KeyDelete:
		a.askTrash()
	case tcell.KeyEscape:
		clear(a.marks)
		a.clip = clipboard{}
		a.search = ""
	case tcell.KeyCtrlC:
		a.askQuit("")
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt|tcell.ModMeta) == 0 {
			a.command(ev.Str())
		}
	}
}

func (a *app) command(key string) {
	switch key {
	case "j":
		a.moveTo(a.cursor + 1)
	case "k":
		a.moveTo(a.cursor - 1)
	case "h":
		a.left()
	case "l":
		a.right()
	case "g":
		a.moveTo(0)
	case "G":
		a.moveTo(len(a.tree.rows))
	case "-":
		a.rootUp()
	case "+":
		a.rootDown()
	case "E":
		a.expandAll()
	case "W":
		a.tree.root.collapseAll()
		a.rebuild()
	case "/":
		a.askSearch()
	case "n":
		a.find(a.cursor+1, 1)
	case "N":
		a.find(a.cursor-1, -1)
	case " ":
		a.toggleMark()
	case "a":
		a.askCreate()
	case "r":
		a.askRename()
	case "c":
		a.pick(false)
	case "x":
		a.pick(true)
	case "p":
		a.pasteFiles()
	case "d":
		a.askTrash()
	case "D":
		a.askDelete()
	case "y":
		a.copyPath(false)
	case "Y":
		a.copyPath(true)
	case "o":
		a.openExternal()
	case "H":
		a.tree.hideDotfiles = !a.tree.hideDotfiles
		a.rebuild()
		a.say("Dotfiles %s", shownOrHidden(a.tree.hideDotfiles))
	case "I":
		a.tree.hideIgnored = !a.tree.hideIgnored
		a.rebuild()
		a.say("Git-ignored files %s", shownOrHidden(a.tree.hideIgnored))
	case "R":
		a.reload()
	case "?":
		a.help = true
	case "q":
		a.askQuit("")
	case "Q":
		a.askQuit(a.folder().path)
	}
}

func shownOrHidden(hidden bool) string {
	if hidden {
		return "hidden"
	}
	return "shown"
}

func (a *app) reload() {
	a.tree.root.refresh(true)
	a.rebuild()
	a.loadGit()
}

// Moving around.

func (a *app) left() {
	n := a.current()
	if n.dir && n.open && n.parent != nil {
		n.open = false
		a.tree.flatten()
	} else if n.parent != nil {
		a.moveTo(a.tree.index(n.parent.path))
	}
}

func (a *app) right() {
	n := a.current()
	if !n.dir {
		return
	}
	if !n.open {
		n.expand()
		a.tree.flatten()
	} else if a.cursor+1 < len(a.tree.rows) && a.tree.rows[a.cursor+1].parent == n {
		a.cursor++
	}
}

// enter opens or closes a folder, or opens a file in the editor.
func (a *app) enter() {
	n := a.current()
	switch {
	case !n.dir:
		a.edit(n.path)
	case n.open:
		a.left()
	default:
		a.right()
	}
}

func (a *app) rootUp() {
	path := a.current().path
	if a.tree.up() {
		a.rerooted(path)
	}
}

func (a *app) rootDown() {
	n := a.folder()
	if n == a.tree.root {
		return
	}
	a.tree.enter(n)
	a.rerooted(a.current().path)
}

func (a *app) rerooted(path string) {
	a.tree.git = gitState{}
	a.tree.flatten()
	a.offset = 0
	a.moveTo(a.tree.index(path))
	a.loadGit()
}

func (a *app) expandAll() {
	if !a.tree.expandAll(a.folder()) {
		a.say("Stopped after %d folders", expandLimit)
	}
	a.rebuild()
}

// folder is where new and pasted items go: the folder under the cursor, or the
// one that holds the file under the cursor.
func (a *app) folder() *node {
	n := a.current()
	if n.dir {
		return n
	}
	return n.parent
}

// Searching.

func (a *app) askSearch() {
	start := a.cursor
	a.prompt = newPrompt("/", "", func(text string) {
		if text != "" && !a.matches(a.current()) {
			a.fail(fmt.Errorf("not found in the open folders: %s", text))
		}
	})
	a.prompt.change = func(text string) {
		a.search = text
		a.moveTo(start) // the list may have become shorter meanwhile
		a.find(start, 1)
	}
	a.prompt.cancel = func() {
		a.search = ""
		a.moveTo(start)
	}
}

func (a *app) matches(n *node) bool {
	return a.search != "" && strings.Contains(strings.ToLower(n.name), strings.ToLower(a.search))
}

// find moves to the next match from the row start on, around the end.
func (a *app) find(start, step int) {
	rows := a.tree.rows
	for i := range rows {
		at := (start + i*step + 2*len(rows)) % len(rows)
		if at != 0 && a.matches(rows[at].node) {
			a.cursor = at
			return
		}
	}
}

// Choosing files.

func (a *app) toggleMark() {
	if a.cursor == 0 {
		return
	}
	path := a.current().path
	if a.marks[path] {
		delete(a.marks, path)
	} else {
		a.marks[path] = true
	}
	a.moveTo(a.cursor + 1)
}

// targets are the marked files, or else the file under the cursor. The root is
// never one of them, nor a folder above it that was marked before the root
// changed.
func (a *app) targets() []string {
	var paths []string
	for path := range a.marks {
		if strings.HasPrefix(a.tree.root.path+"/", path+"/") {
			a.fail(fmt.Errorf("%s is marked and contains the top folder; Esc clears the marks", clean(filepath.Base(path))))
			return nil
		}
		if exists(path) {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		if a.cursor == 0 {
			a.say("Not possible for the top folder")
			return nil
		}
		return []string{a.current().path}
	}
	slices.Sort(paths)
	return outermost(paths)
}

// count describes paths in a few words.
func count(paths []string) string {
	if len(paths) == 1 {
		return clean(filepath.Base(paths[0]))
	}
	return fmt.Sprintf("%d items", len(paths))
}

func (a *app) pick(cut bool) {
	paths := a.targets()
	if paths == nil {
		return
	}
	a.clip = clipboard{paths: paths, cut: cut}
	clear(a.marks)
	verb := "Copy"
	if cut {
		verb = "Move"
	}
	a.say("%s %s: go to a folder and press p", verb, count(paths))
}

func (a *app) copyPath(absolute bool) {
	path := a.current().path
	if !absolute {
		if rel, err := filepath.Rel(a.tree.root.path, path); err == nil {
			path = rel
		}
	}
	a.screen.SetClipboard([]byte(path))
	a.say("Path copied: %s", clean(path))
}

// Changing files.

// ready reports whether files may be changed, which waits for a running copy.
func (a *app) ready() bool {
	if a.busy != "" {
		a.fail(fmt.Errorf("wait: %s", a.busy))
	}
	return a.busy == ""
}

func (a *app) askCreate() {
	if !a.ready() {
		return
	}
	base := a.folder()
	var ask func(text string)
	ask = func(text string) {
		a.prompt = newPrompt("New in "+clean(base.name)+"/ (end with / for a folder): ", text, func(input string) {
			if input == "" {
				return
			}
			path, err := create(base.path, input)
			if err != nil {
				ask(input)
				a.fail(err)
				return
			}
			base.expand()
			a.changed(path)
			a.say("Created %s", clean(input))
		})
	}
	ask("")
}

func (a *app) askRename() {
	if !a.ready() {
		return
	}
	n := a.current()
	if n.parent == nil {
		a.say("Not possible for the top folder")
		return
	}
	var ask func(text string)
	ask = func(text string) {
		a.prompt = newPrompt("Rename: ", text, func(input string) {
			if input == "" {
				return
			}
			path, err := rename(n.path, input)
			if err != nil {
				ask(input)
				a.fail(err)
				return
			}
			delete(a.marks, n.path)
			a.changed(path)
			a.say("Renamed to %s", clean(input))
		})
	}
	ask(n.name)
	if !n.dir {
		stem, _ := splitExt(n.name)
		a.prompt.pos = len([]rune(stem))
	}
}

// changed shows the result of an operation at path.
func (a *app) changed(path string) {
	a.show(path)
	a.loadGit()
}

func (a *app) askTrash() {
	a.askRemove("Move %s to the trash?", "Trashed %s", false, trash)
}

func (a *app) askDelete() {
	a.askRemove("PERMANENTLY delete %s?", "Deleted %s", true, os.RemoveAll)
}

func (a *app) askRemove(question, finished string, danger bool, remove func(string) error) {
	if !a.ready() {
		return
	}
	paths := a.targets()
	if paths == nil {
		return
	}
	what := count(paths)
	a.prompt = &prompt{
		label:   fmt.Sprintf(question, what) + " (y/N) ",
		confirm: true,
		danger:  danger,
		submit: func(string) {
			a.background("removing "+what, func() error {
				for _, path := range paths {
					if err := remove(path); err != nil {
						return err
					}
				}
				return nil
			}, func(err error) {
				clear(a.marks)
				a.reload()
				if err != nil {
					a.fail(err)
					return
				}
				a.say(finished, what)
			})
		},
	}
}

// transfer is one file or folder to paste.
type transfer struct{ src, dst string }

func (a *app) pasteFiles() {
	if len(a.clip.paths) == 0 {
		a.say("Nothing to paste: press c to copy or x to cut first")
		return
	}
	if a.ready() {
		a.plan(a.folder().path, a.clip.paths, nil)
	}
}

// plan finds a target for each path before anything is copied. A name that is
// taken is never replaced; it asks for another one.
func (a *app) plan(dir string, paths []string, planned []transfer) {
	for i, src := range paths {
		dst := filepath.Join(dir, filepath.Base(src))
		if a.clip.cut && dst == src {
			continue // already there
		}
		if within(src, dir) {
			a.fail(fmt.Errorf("%s: %w", clean(filepath.Base(src)), errInside))
			return
		}
		taken := func(path string) bool {
			return exists(path) || slices.ContainsFunc(planned, func(t transfer) bool {
				return strings.EqualFold(t.dst, path)
			})
		}
		if !taken(dst) {
			planned = append(planned, transfer{src, dst})
			continue
		}

		var ask func(text string)
		ask = func(text string) {
			label := clean(filepath.Base(src)) + " exists, paste as: "
			a.prompt = newPrompt(label, text, func(input string) {
				name, _, err := parseName(input)
				if err == nil && strings.Contains(name, "/") {
					err = fmt.Errorf("name must not contain /")
				}
				if err == nil && taken(filepath.Join(dir, name)) {
					err = errExists
				}
				if err != nil {
					ask(input)
					a.fail(err)
					return
				}
				a.plan(dir, paths[i+1:], append(planned, transfer{src, filepath.Join(dir, name)}))
			})
			// Escape leaves out this one and goes on with the others.
			a.prompt.cancel = func() { a.plan(dir, paths[i+1:], planned) }
		}
		ask(filepath.Base(freeName(dst)))
		return
	}
	if len(planned) == 0 {
		a.say("Nothing pasted")
		return
	}
	a.transfer(planned, a.clip.cut)
}

func (a *app) transfer(planned []transfer, cut bool) {
	label, finished := "copying", "Copied"
	if cut {
		label, finished = "moving", "Moved"
	}
	var names []string
	for _, t := range planned {
		names = append(names, t.src)
	}
	what := count(names)
	skipped := 0
	a.background(label+" "+what, func() error {
		for _, t := range planned {
			if cut {
				if err := move(t.src, t.dst); err != nil {
					return err
				}
				continue
			}
			n, err := copyTree(t.src, t.dst)
			skipped += n
			if err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if cut {
			a.clip = clipboard{}
		}
		a.changed(planned[0].dst)
		switch {
		case err != nil:
			a.fail(err)
		case skipped > 0:
			a.say("%s %s without %d special files", finished, what, skipped)
		default:
			a.say("%s %s", finished, what)
		}
	})
}

// Opening files and leaving.

// edit opens path in $VISUAL or $EDITOR. The variable may contain arguments,
// so the shell reads it, as Git does.
func (a *app) edit(path string) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	command := exec.Command("/bin/sh", "-c", editor+` "$@"`, editor, path)
	command.Dir = a.tree.root.path
	if err := a.openFile(command); err != nil {
		a.fail(fmt.Errorf("%s: %w", editor, err))
	}
	a.reload()
}

// runInTerminal hands the terminal to command until it ends. It uses the
// terminal device because standard output may be captured by a shell function.
func (a *app) runInTerminal(command *exec.Cmd) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer tty.Close()
	command.Stdin, command.Stdout, command.Stderr = tty, tty, tty
	if err := a.screen.Suspend(); err != nil {
		return err
	}
	runErr := command.Run()
	if err := a.screen.Resume(); err != nil {
		return err
	}
	return runErr
}

// openExternal opens the file or folder with the program of the desktop.
func (a *app) openExternal() {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	path := a.current().path
	go func() {
		out, err := exec.Command(opener, path).CombinedOutput()
		if err != nil {
			a.done <- func() { a.fail(fmt.Errorf("%s: %s", opener, firstLine(string(out), err))) }
		}
	}()
}

// askQuit leaves; chosen is printed for the shell. It asks while files are
// still being copied.
func (a *app) askQuit(chosen string) {
	leave := func(string) { a.quit, a.chosen = true, chosen }
	if a.busy == "" {
		leave("")
		return
	}
	a.prompt = &prompt{
		label:   "Still " + a.busy + ". Quit anyway? (y/N) ",
		confirm: true,
		danger:  true,
		submit:  leave,
	}
}

func (a *app) promptKey(ev *tcell.EventKey) {
	p := a.prompt
	a.message = ""
	key := ev.Key()
	switch {
	case key == tcell.KeyEscape || key == tcell.KeyCtrlC || (p.confirm && ev.Str() != "y"):
		a.prompt = nil
		if p.cancel != nil {
			p.cancel()
		}
	case p.confirm || key == tcell.KeyEnter:
		a.prompt = nil
		p.submit(string(p.text))
	default:
		if p.edit(ev) && p.change != nil {
			p.change(string(p.text))
		}
	}
}
