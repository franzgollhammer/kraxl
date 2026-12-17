package main

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
)

var (
	styleText   = tcell.StyleDefault
	styleDim    = styleText.Foreground(gray)
	styleFolder = styleText.Foreground(blue).Bold(true)
	styleCursor = styleText.Foreground(blue).Reverse(true)
	styleMark   = styleText.Foreground(magenta).Bold(true)
	styleError  = styleText.Foreground(red).Bold(true)
	styleKey    = styleText.Foreground(yellow)
)

const hints = "? help  a new  r rename  c copy  x cut  p paste  d trash  q quit"

// helpText lists keys and what they do; a line without a tab is a heading.
const helpText = `Move
j k  ↓ ↑	down, up
l  →	open folder, step into it
h  ←	close folder, go to its parent
Enter	open or close folder, edit file
g G  Home End	first, last row
Ctrl+d Ctrl+u	half a page down, up
- +	parent folder, this folder as root
E W	open all below, close all
/ n N	search open folders, next, previous

Files
a	new: a/b/c.txt also creates folders, a/b/ is a folder
r	rename
c x p	copy, cut, paste
d	move to trash
D	delete permanently
Space	mark several for c, x, d and D
Esc	clear marks, clipboard and search
y Y	copy path from the root, full path
o	open with the default application

View
H I	hide dotfiles, Git-ignored files
R	read everything again
Q	quit and print the folder
q	quit`

// clean makes a name safe to print: control characters could command the
// terminal, and direction characters could disguise a name.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return '?'
		}
		return r
	}, strings.ToValidUTF8(text, "?"))
}

// put draws text from x up to the column limit, cut off with "…", and returns
// the column after it.
func (a *app) put(x, y, limit int, text string, style tcell.Style) int {
	lastX, lastWidth := x, 0
	for text != "" {
		if x >= limit {
			if lastWidth > 0 {
				a.screen.Put(lastX, y, "…", style)
				return min(lastX+1, limit)
			}
			return x
		}
		rest, width := a.screen.Put(x, y, text, style)
		if rest == text {
			break
		}
		if x+width > limit { // a wide character does not fit
			a.screen.Put(x, y, "…", style)
			return x + 1
		}
		lastX, lastWidth = x, width
		text = rest
		x += width
	}
	return x
}

func (a *app) draw() {
	a.screen.Clear()
	a.screen.HideCursor()
	width, height := a.screen.Size()
	if width < 4 || height < 3 {
		a.screen.Show()
		return
	}
	if a.help {
		a.drawHelp(width, height)
		a.screen.Show()
		return
	}

	// The root stays at the top, the other rows scroll below it.
	body := height - 2
	if a.cursor > 0 {
		at := a.cursor - 1
		a.offset = min(a.offset, at)
		a.offset = max(a.offset, at-body+1)
	} else {
		a.offset = 0
	}
	a.offset = max(min(a.offset, len(a.tree.rows)-1-body), 0)

	a.drawRoot(width)
	for y := range body {
		i := a.offset + y + 1
		if i >= len(a.tree.rows) {
			break
		}
		a.drawRow(y+1, width, i)
	}
	if len(a.tree.rows) == 1 {
		text := "empty: press a to create something"
		if err := a.tree.root.err; err != nil {
			text = reason(err)
		}
		a.put(4, 1, width, text, styleDim)
	}
	a.drawStatus(height-1, width)
	a.screen.Show()
}

// rowStyle returns a function that gives the cursor row one uniform style.
func (a *app) rowStyle(i, y, width int) func(tcell.Style) tcell.Style {
	if i != a.cursor {
		return func(style tcell.Style) tcell.Style { return style }
	}
	a.screen.FillArea(0, y, width, 1, ' ', styleCursor)
	return func(tcell.Style) tcell.Style { return styleCursor }
}

func (a *app) drawRoot(width int) {
	style := a.rowStyle(0, 0, width)
	limit := width - 1
	if branch := clean(a.tree.git.branch); branch != "" && width > 50 {
		branch = " " + branch
		if a.icons {
			branch = " \uf418" + branch
		}
		limit = max(limit-displaywidth.String(branch), width/2)
		a.put(limit, 0, width-1, branch, style(styleText.Foreground(magenta)))
	}
	a.put(1, 0, limit, shortHome(clean(a.tree.root.path)), style(styleFolder))
}

func shortHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "/" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

func (a *app) drawRow(y, width, i int) {
	r := a.tree.rows[i]
	style := a.rowStyle(i, y, width)
	git := a.tree.git.mark(r.node)
	limit := width - 3 // the last columns show the Git mark

	glyph, glyphStyle := a.gutter(r.path)
	a.put(0, y, limit, glyph, style(glyphStyle))
	x := 2
	for range r.depth - 1 {
		x = a.put(x, y, limit, "│ ", style(styleDim))
	}
	arrow := "  "
	if r.dir {
		arrow = "▸ "
		if r.open {
			arrow = "▾ "
		}
	}
	x = a.put(x, y, limit, arrow, style(styleDim))

	ignored := git == markIgnored
	if a.icons {
		found := iconFor(r.node)
		if ignored {
			found.color = gray
		}
		x = a.put(x, y, limit, found.glyph+" ", style(styleText.Foreground(found.color)))
	}

	nameStyle := styleText
	switch {
	case ignored:
		nameStyle = styleDim
	case r.dir:
		nameStyle = styleFolder
	case r.link != "":
		nameStyle = nameStyle.Foreground(cyan)
	case r.executable():
		nameStyle = nameStyle.Foreground(green)
	}
	nameStyle = style(nameStyle)
	if a.matches(r.node) {
		nameStyle = nameStyle.Underline(true)
	}
	x = a.put(x, y, limit, clean(r.name), nameStyle)
	if r.link != "" {
		x = a.put(x, y, limit, " → "+clean(r.link), style(styleDim))
	}
	if r.open && r.err != nil {
		a.put(x, y, limit, "  "+reason(r.err), style(styleError))
	}

	if text, gitStyle := gitLabel(git, a.tree.git.staged[r.path]); text != "" {
		a.put(width-2, y, width, text, style(gitStyle))
	}
}

// gutter returns the sign in the first column: marked, copied or cut.
func (a *app) gutter(path string) (string, tcell.Style) {
	if a.marks[path] {
		return "●", styleMark
	}
	for _, picked := range a.clip.paths {
		if picked != path {
			continue
		}
		if a.clip.cut {
			return "x", styleError
		}
		return "c", styleText.Foreground(green).Bold(true)
	}
	return " ", styleText
}

func gitLabel(mark byte, staged bool) (string, tcell.Style) {
	var c color.Color
	switch {
	case mark == markNone || mark == markIgnored:
		return "", styleText
	case mark == markInside:
		return "•", styleText.Foreground(yellow)
	case mark == markConflict:
		return "U", styleError
	case mark == markUntracked:
		c = magenta
	case staged:
		c = green
	default:
		c = yellow
	}
	return string(rune(mark)), styleText.Foreground(c)
}

func (a *app) drawStatus(y, width int) {
	if a.prompt != nil {
		a.drawPrompt(y, width)
		return
	}
	position := fmt.Sprintf(" %d/%d ", a.cursor, len(a.tree.rows)-1)
	limit := width - len(position)
	a.put(limit, y, width, position, styleDim)

	var parts []string
	if a.busy != "" {
		parts = append(parts, a.busy+" …")
	}
	if len(a.marks) > 0 {
		parts = append(parts, fmt.Sprintf("%d marked", len(a.marks)))
	}
	if len(a.clip.paths) > 0 {
		verb := "copy"
		if a.clip.cut {
			verb = "cut"
		}
		parts = append(parts, verb+": "+count(a.clip.paths))
	}
	x := 1
	if len(parts) > 0 {
		x = a.put(x, y, limit, "["+strings.Join(parts, ", ")+"] ", styleMark)
	}
	switch {
	case a.message == "":
		a.put(x, y, limit, hints, styleDim)
	case a.failed:
		a.put(x, y, limit, a.message, styleError)
	default:
		a.put(x, y, limit, a.message, styleText)
	}
}

func (a *app) drawPrompt(y, width int) {
	p := a.prompt
	labelStyle := styleKey.Bold(true)
	if p.danger {
		labelStyle = styleError
	}
	// The label keeps at most two thirds, so there is always room to type.
	limit := width
	if !p.confirm {
		limit = width * 2 / 3
	}
	x := a.put(1, y, limit, p.label, labelStyle)
	if p.confirm {
		a.screen.ShowCursor(min(x, width-1), y)
		return
	}
	if a.failed && a.message != "" { // why the last input was refused
		a.put(1, y-1, width, a.message+strings.Repeat(" ", width), styleError)
	}

	// Scroll long input, so the text before the cursor stays visible.
	start := p.pos
	for room := width - x - 2; start > 0; start-- {
		room -= displaywidth.Rune(p.text[start-1])
		if room < 0 {
			break
		}
	}
	at := x
	for i := start; i <= len(p.text); i++ {
		if i == p.pos {
			a.screen.ShowCursor(min(at, width-1), y)
		}
		if i < len(p.text) && at < width {
			_, w := a.screen.Put(at, y, string(p.text[i]), styleText)
			at += w
		}
	}
}

func (a *app) drawHelp(width, height int) {
	lines := strings.Split(helpText, "\n")
	for y, line := range lines {
		if y >= height-1 {
			break
		}
		keys, what, ok := strings.Cut(line, "\t")
		if !ok {
			a.put(2, y, width, line, styleFolder)
			continue
		}
		a.put(2, y, width, keys, styleKey)
		a.put(18, y, width, what, styleText)
	}
	a.put(2, height-1, width, "any key: back", styleDim)
}
