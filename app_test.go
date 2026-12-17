package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
)

func writeFile(path, text string) error { return os.WriteFile(path, []byte(text), 0o644) }

// driver presses keys in a simulated terminal and reads the screen.
type driver struct {
	*testing.T
	app *app
	dir string
}

func start(t *testing.T, names ...string) *driver {
	t.Helper()
	isolateTrash(t)
	dir := filepath.Join(t.TempDir(), "root")
	write(t, dir, "./")
	write(t, dir, names...)
	screen, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 80, Y: 24}))
	must(t, err)
	must(t, screen.Init())
	t.Cleanup(screen.Fini)
	d := &driver{t, newApp(screen, dir, "", false), dir}
	d.app.draw()
	return d
}

var keyNames = map[string]tcell.Key{
	"<enter>": tcell.KeyEnter, "<esc>": tcell.KeyEscape, "<bs>": tcell.KeyBackspace,
	"<up>": tcell.KeyUp, "<down>": tcell.KeyDown, "<left>": tcell.KeyLeft, "<right>": tcell.KeyRight,
	"<c-u>": tcell.KeyCtrlU, "<c-w>": tcell.KeyCtrlW, "<home>": tcell.KeyHome,
}

// press sends each argument: a named key such as "<enter>", or typed text. It
// waits for background work in between.
func (d *driver) press(keys ...string) {
	d.Helper()
	for _, key := range keys {
		if named, ok := keyNames[key]; ok {
			d.app.event(tcell.NewEventKey(named, "", tcell.ModNone))
		} else {
			for _, r := range key {
				d.app.event(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
		}
		for d.app.busy != "" || d.app.gitBusy {
			select {
			case finish := <-d.app.done:
				finish()
			case <-time.After(10 * time.Second):
				d.Fatalf("still busy after %q: %s", key, d.app.busy)
			}
		}
		d.app.draw()
	}
}

// goTo puts the cursor on a path below the root.
func (d *driver) goTo(name string) {
	d.Helper()
	d.app.tree.reveal(filepath.Join(d.dir, name))
	d.app.tree.flatten()
	i := d.app.tree.index(filepath.Join(d.dir, name))
	if i < 0 {
		d.Fatalf("%s is not in the tree", name)
	}
	d.app.cursor = i
}

func (d *driver) at() string {
	rel, _ := filepath.Rel(d.dir, d.app.current().path)
	return rel
}

func (d *driver) wantAt(name string) {
	d.Helper()
	if d.at() != name {
		d.Errorf("cursor on %q, want %q", d.at(), name)
	}
}

// wantFiles compares everything below the root.
func (d *driver) wantFiles(want ...string) {
	d.Helper()
	var got []string
	must(d.T, filepath.WalkDir(d.dir, func(path string, entry os.DirEntry, err error) error {
		if err == nil && path != d.dir {
			rel, _ := filepath.Rel(d.dir, path)
			if entry.IsDir() {
				rel += "/"
			}
			got = append(got, rel)
		}
		return err
	}))
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		d.Errorf("files:\n got %q\nwant %q", got, want)
	}
}

func (d *driver) screen() string {
	width, height := d.app.screen.Size()
	var b strings.Builder
	for y := range height {
		for x := 0; x < width; {
			text, _, cells := d.app.screen.Get(x, y)
			if text == "" {
				text = " "
			}
			b.WriteString(text)
			x += max(cells, 1)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (d *driver) wantScreen(parts ...string) {
	d.Helper()
	screen := d.screen()
	for _, part := range parts {
		if !strings.Contains(screen, part) {
			d.Errorf("%q is not on the screen:\n%s", part, screen)
		}
	}
}

func TestNavigation(t *testing.T) {
	d := start(t, "b/inner/deep", "a.txt", "C.txt", ".hidden")
	d.wantAt("b") // folders first
	d.press("l")
	d.wantAt("b")
	d.press("<right>")
	d.wantAt("b/inner")
	d.press("h")
	d.wantAt("b")
	d.press("h")
	if len(d.app.tree.rows) != 5 {
		t.Errorf("folder did not close:\n%s", d.screen())
	}
	d.press("j")
	d.wantAt(".hidden")
	d.press("<down>", "j")
	d.wantAt("C.txt")
	d.press("j")
	d.wantAt("C.txt")
	d.press("gg")
	d.wantAt(".")
	d.press("G", "<up>")
	d.wantAt("a.txt")
	d.press("H")
	d.wantAt("a.txt")
	if strings.Contains(d.screen(), ".hidden") {
		t.Error("dotfile is still shown")
	}
}

func TestRootUpAndDown(t *testing.T) {
	d := start(t, "a/b/c", "x")
	d.goTo("a/b")
	d.press("+")
	if d.app.tree.root.path != filepath.Join(d.dir, "a/b") {
		t.Fatalf("root %s", d.app.tree.root.path)
	}
	d.press("-", "-")
	if d.app.tree.root.path != d.dir {
		t.Fatalf("root %s", d.app.tree.root.path)
	}
	d.wantScreen("▾ a", "▾ b", "c", "x")
	d.press("-")
	d.wantScreen("▾ root")
}

func TestCreate(t *testing.T) {
	d := start(t, "src/main.go", "z.txt")
	d.press("g", "a", "asda/asd/asda", "<enter>")
	d.wantAt("asda/asd/asda")
	d.wantScreen("Created asda/asd/asda", "▾ asda", "▾ asd")

	d.goTo("src") // closed folder: goes inside
	d.press("a", "lib/", "<enter>")
	d.wantAt("src/lib")
	d.goTo("src/main.go") // file: goes next to it
	d.press("a", "util.go", "<enter>")
	d.wantAt("src/util.go")
	d.press("a", "nothing", "<esc>")
	d.wantFiles("asda/", "asda/asd/", "asda/asd/asda", "src/", "src/lib/", "src/main.go", "src/util.go", "z.txt")
}

func TestCreateErrorKeepsInput(t *testing.T) {
	d := start(t, "taken.txt")
	d.press("a", "taken.txt", "<enter>")
	d.wantScreen("already exists", "taken.txt")
	d.press("<c-u>", "free.txt", "<enter>")
	d.wantFiles("taken.txt", "free.txt")
}

func TestRenameStartsBeforeExtension(t *testing.T) {
	d := start(t, "old.tar.gz", "z")
	d.goTo("old.tar.gz")
	d.press("r", "X", "<enter>")
	d.wantAt("old.tarX.gz")
	d.press("r", "<c-w>", "<c-w>", "neu", "<enter>")
	d.wantAt("neu.gz")
	d.press("g", "r")
	d.wantScreen("Not possible for the top folder")
}

func TestCopyPaste(t *testing.T) {
	d := start(t, "docs/a.txt", "src/b.txt", "top.txt")
	d.goTo("top.txt")
	d.press("c")
	d.goTo("docs")
	d.press("p")
	d.wantAt("docs/top.txt")
	d.goTo("src") // the clipboard stays for another paste
	d.press("p")
	d.wantFiles("docs/", "docs/a.txt", "docs/top.txt", "src/", "src/b.txt", "src/top.txt", "top.txt")
	if content(t, filepath.Join(d.dir, "src/top.txt")) != "top.txt" {
		t.Error("content differs")
	}
}

func TestCutPasteFolder(t *testing.T) {
	d := start(t, "a/deep/file", "b/")
	d.goTo("a")
	d.press("x")
	d.goTo("b")
	d.press("p")
	d.wantAt("b/a")
	d.wantFiles("b/", "b/a/", "b/a/deep/", "b/a/deep/file")
	d.press("p")
	d.wantScreen("Nothing to paste")
}

func TestPasteAsksInsteadOfReplacing(t *testing.T) {
	d := start(t, "a/one", "a/two", "b/one", "b/two")
	d.goTo("a/one")
	d.press("  ", "c") // marks one and two
	d.goTo("b")
	d.press("p")
	d.wantScreen("one exists, paste as: one copy")
	d.press("<enter>")
	d.wantScreen("two exists, paste as: two copy")
	d.press("<esc>") // skip this one
	d.wantFiles("a/", "a/one", "a/two", "b/", "b/one", "b/one copy", "b/two")
	if content(t, filepath.Join(d.dir, "b/one")) != "b/one" {
		t.Error("existing file was replaced")
	}
}

func TestPasteIntoItself(t *testing.T) {
	d := start(t, "a/b/")
	d.press("c")
	d.goTo("a/b")
	d.press("p")
	d.wantScreen("cannot put a folder into itself")
	d.wantFiles("a/", "a/b/")
}

func TestDuplicateInPlace(t *testing.T) {
	d := start(t, "a.txt")
	d.press("cp", "<enter>")
	d.wantAt("a copy.txt")
	d.goTo("a.txt")
	d.press("xp")
	d.wantScreen("Nothing pasted")
	d.wantFiles("a.txt", "a copy.txt")
}

func TestTrashAsksFirst(t *testing.T) {
	d := start(t, "a", "b", "c/d")
	d.goTo("a")
	d.press("d", "n")
	d.press("d", "<enter>")
	d.wantFiles("a", "b", "c/", "c/d")
	d.press("d", "y")
	d.wantFiles("b", "c/", "c/d")
	d.press("g", "d")
	d.wantScreen("Not possible for the top folder")
}

func TestDeleteMarked(t *testing.T) {
	d := start(t, "a", "b", "c/d", "e")
	d.goTo("c/d")
	d.press(" ")
	d.goTo("c")
	d.press(" ")
	d.goTo("b")
	d.press(" ", "D")
	d.wantScreen("PERMANENTLY delete 2 items?") // d is part of c
	d.press("y")
	d.wantFiles("a", "e")
	if len(d.app.marks) != 0 {
		t.Error("marks are left")
	}
}

func TestSearch(t *testing.T) {
	d := start(t, "alpha", "beta", "gamma", "Beton")
	d.press("/", "BET")
	d.wantAt("beta")
	d.press("<enter>", "n")
	d.wantAt("Beton")
	d.press("n")
	d.wantAt("beta")
	d.press("N")
	d.wantAt("Beton")
	d.press("g", "/", "gam", "<esc>")
	d.wantAt(".")
	d.press("/", "zzz", "<enter>")
	d.wantScreen("not found")
}

func TestNoticesOutsideChanges(t *testing.T) {
	d := start(t, "a/file", "b", "z")
	d.goTo("a/file")
	write(t, d.dir, "a/new", "0")
	must(t, os.Remove(filepath.Join(d.dir, "b")))
	past := time.Now().Add(-time.Minute) // independent of the clock resolution
	must(t, os.Chtimes(d.dir, past, past))
	must(t, os.Chtimes(filepath.Join(d.dir, "a"), past, past))
	d.app.poll()
	d.press("j")
	d.wantAt("a/new")
	if d.app.tree.index(filepath.Join(d.dir, "b")) >= 0 || d.app.tree.index(filepath.Join(d.dir, "0")) < 0 {
		t.Errorf("tree is outdated:\n%s", d.screen())
	}
}

func TestExpandAllSkipsLinksAndGit(t *testing.T) {
	d := start(t, "a/b/c/file", ".git/objects/")
	must(t, os.Symlink(d.dir, filepath.Join(d.dir, "a/loop")))
	d.press("R", "g", "E")
	d.wantScreen("file", "loop → ")
	if strings.Contains(d.screen(), "objects") {
		t.Error(".git was opened")
	}
	d.press("W")
	if len(d.app.tree.rows) != 3 {
		t.Errorf("not collapsed:\n%s", d.screen())
	}
}

func TestEditorGetsPath(t *testing.T) {
	d := start(t, "mit leer.txt")
	t.Setenv("VISUAL", "printf %s")
	var out []byte
	d.app.openFile = func(command *exec.Cmd) (err error) {
		out, err = command.Output()
		return err
	}
	d.press("<enter>")
	if string(out) != filepath.Join(d.dir, "mit leer.txt") {
		t.Errorf("editor got %q", out)
	}
}

func TestQuit(t *testing.T) {
	d := start(t, "a/b")
	d.goTo("a/b")
	d.press("Q")
	if !d.app.quit || d.app.chosen != filepath.Join(d.dir, "a") {
		t.Errorf("quit %v, chosen %q", d.app.quit, d.app.chosen)
	}
	d = start(t, "a")
	d.app.busy = "copying"
	d.app.event(tcell.NewEventKey(tcell.KeyRune, "q", tcell.ModNone))
	if d.app.quit || d.app.prompt == nil {
		t.Error("quit without asking while copying")
	}
	d.app.busy = ""
}

func TestUnsafeNamesAndSmallScreens(t *testing.T) {
	d := start(t, "evil\x1b[2J\u202e.txt", "wide-世界-"+strings.Repeat("x", 100))
	d.wantScreen("evil?[2J?.txt", "wide-世", "…")
	for _, size := range [][2]int{{1, 1}, {4, 3}, {12, 5}, {200, 60}} {
		d.app.screen.SetSize(size[0], size[1])
		d.press("a", "some longer name", "<esc>", "?", "?", "G")
	}
}

func TestPastedTextIsNoCommand(t *testing.T) {
	d := start(t, "a", "b")
	paste := func(text string) {
		d.app.event(tcell.NewEventPaste(true))
		d.press(text, "<enter>")
		d.app.event(tcell.NewEventPaste(false))
	}
	paste("Dy")
	d.press("D")
	paste("y")
	d.wantFiles("a", "b")
	d.press("<esc>", "a")
	paste("new/file")
	d.wantFiles("a", "b")
	d.wantScreen("new/file")
	d.press("<enter>")
	d.wantFiles("a", "b", "new/", "new/file")
}

func TestMarkedFolderThatBecameRoot(t *testing.T) {
	d := start(t, "a/b/c")
	d.press(" ")
	d.goTo("a/b")
	for range 2 {
		d.press("+", "D")
		d.wantScreen("a is marked and contains the top folder")
		d.press("y")
		d.wantFiles("a/", "a/b/", "a/b/c")
	}
}

func TestSearchSurvivesShrinkingList(t *testing.T) {
	d := start(t, "a", "b", "c", "d")
	d.press("G", "/")
	for _, name := range []string{"b", "c", "d"} {
		must(t, os.Remove(filepath.Join(d.dir, name)))
	}
	d.app.tree.root.refresh(true)
	d.app.rebuild()
	d.press("zzz", "<enter>")
	d.wantAt("a")
}

func TestLongWideInputStaysVisible(t *testing.T) {
	d := start(t, "a")
	d.press("a", strings.Repeat("世界", 40)+"ende")
	d.wantScreen("世界ende")
}

func TestLongListScrolls(t *testing.T) {
	var names []string
	for i := range 100 {
		names = append(names, "f"+string(rune('0'+i/10))+string(rune('0'+i%10)))
	}
	d := start(t, names...)
	d.press("G")
	d.wantScreen("f99", "f78", "100/100")
	d.press("g")
	d.wantScreen("f00", "f21", "0/100")
}
