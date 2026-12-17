package main

import (
	"slices"
	"unicode"

	"github.com/gdamore/tcell/v3"
)

// prompt is the input line at the bottom: a text field, or a yes/no question
// when confirm is set.
type prompt struct {
	label   string
	text    []rune
	pos     int
	confirm bool
	danger  bool

	submit func(text string)
	change func(text string) // after every edit; optional
	cancel func()            // optional
}

func newPrompt(label, text string, submit func(string)) *prompt {
	runes := []rune(text)
	return &prompt{label: label, text: runes, pos: len(runes), submit: submit}
}

// edit applies a key to the text and reports whether the text changed.
func (p *prompt) edit(ev *tcell.EventKey) bool {
	start, end := p.pos, p.pos // range to delete
	switch ev.Key() {
	case tcell.KeyLeft, tcell.KeyCtrlB:
		p.pos = max(p.pos-1, 0)
	case tcell.KeyRight, tcell.KeyCtrlF:
		p.pos = min(p.pos+1, len(p.text))
	case tcell.KeyHome, tcell.KeyCtrlA:
		p.pos = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		p.pos = len(p.text)
	case tcell.KeyBackspace:
		start = max(p.pos-1, 0)
		if ev.Modifiers()&tcell.ModAlt != 0 {
			start = p.wordStart()
		}
	case tcell.KeyDelete, tcell.KeyCtrlD:
		end = min(p.pos+1, len(p.text))
	case tcell.KeyCtrlU:
		start = 0
	case tcell.KeyCtrlK:
		end = len(p.text)
	case tcell.KeyCtrlW:
		start = p.wordStart()
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt|tcell.ModMeta) != 0 {
			return false
		}
		p.insert(ev.Str())
		return true
	}
	if start == end {
		return false
	}
	p.text = slices.Delete(p.text, start, end)
	p.pos = start
	return true
}

// insert adds text at the cursor without control characters, which a paste may
// contain.
func (p *prompt) insert(text string) {
	var runes []rune
	for _, r := range text {
		if !unicode.IsControl(r) {
			runes = append(runes, r)
		}
	}
	p.text = slices.Insert(p.text, p.pos, runes...)
	p.pos += len(runes)
}

// wordStart finds the start of the word before the cursor. Words end at
// anything but letters and digits, so one part of a path goes at a time.
func (p *prompt) wordStart() int {
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	i := p.pos
	for i > 0 && !isWord(p.text[i-1]) {
		i--
	}
	for i > 0 && isWord(p.text[i-1]) {
		i--
	}
	return i
}
