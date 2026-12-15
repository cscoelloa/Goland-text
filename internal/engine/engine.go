// Package engine decides when and how to correct the word being typed.
//
// It is a pure state machine with no OS dependencies: the Windows layer
// translates key events into Char/Delimiter/Backspace/Reset calls and
// performs the Edit it gets back. Only the characters of the current
// whitespace-delimited token are held in memory; nothing is logged.
package engine

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"autocorrector-es/internal/dict"
	"autocorrector-es/internal/dictfmt"
)

const (
	maxToken       = 64
	minLenAccent   = 3 // "dia" -> "día"
	minLenTypo     = 4
	minLenTypoTerm = 5
)

// Characters allowed before and after the word itself in a token.
const (
	leadSet  = "¿¡(\"“'«["
	trailSet = ".,;:!?)\"”'»]…"
)

// Ignored is a set of words the user does not want corrected.
type Ignored interface {
	Has(lower string) bool
	Add(lower string)
}

// Edit is what the OS layer must type: delete Backspaces characters, then
// type Insert.
type Edit struct {
	Backspaces int
	Insert     string
}

type fix struct {
	orig, corrected string // cores, as typed / as written
	trail           string
}

// Engine tracks the token currently being typed.
type Engine struct {
	dict    *dict.Dict
	ignored Ignored

	tok    []rune
	broken bool // token content is unknown (cursor moved, long token...)

	prev      []rune // previous token, so Backspace over a space can resume it
	prevOK    bool
	sentStart bool // next token starts a sentence
	lineStart bool // next token is the first on its line
	last      *fix // correction just applied, undoable with Backspace
}

// New returns an engine using d for lookups and ign for user exceptions.
func New(d *dict.Dict, ign Ignored) *Engine {
	e := &Engine{dict: d, ignored: ign}
	e.Reset()
	return e
}

// Reset forgets the current token: the cursor moved or the context changed.
func (e *Engine) Reset() {
	e.tok = e.tok[:0]
	e.broken = false
	e.prevOK = false
	e.sentStart = true
	e.lineStart = true
	e.last = nil
}

// Char records a typed non-whitespace character.
func (e *Engine) Char(r rune) {
	e.last = nil
	e.prevOK = false
	if len(e.tok) >= maxToken {
		e.broken = true
		return
	}
	e.tok = append(e.tok, r)
}

// Backspace handles the Backspace key. If it directly follows a correction
// it undoes it and returns the edit to apply (the key must then be swallowed).
func (e *Engine) Backspace() (Edit, bool) {
	if f := e.last; f != nil {
		e.last = nil
		e.tok = e.tok[:0]
		e.prevOK = false
		e.ignored.Add(strings.ToLower(f.orig))
		p := commonPrefix([]rune(f.corrected), []rune(f.orig))
		return Edit{
			Backspaces: 1 + utf8.RuneCountInString(f.trail) + utf8.RuneCountInString(f.corrected) - p,
			Insert:     string([]rune(f.orig)[p:]) + f.trail + " ",
		}, true
	}
	switch {
	case len(e.tok) > 0:
		e.tok = e.tok[:len(e.tok)-1]
	case e.prevOK:
		e.tok = append(e.tok[:0], e.prev...)
		e.prevOK = false
	default:
		e.broken = true
	}
	return Edit{}, false
}

// Delimiter handles a whitespace key (space or Enter). When it returns an
// Edit, the key must be swallowed, the edit typed, and then the key re-sent.
func (e *Engine) Delimiter(r rune, terminal bool) (Edit, bool) {
	tok := string(e.tok)
	broken := e.broken
	sentStart, lineStart := e.sentStart, e.lineStart

	e.last = nil
	e.tok = e.tok[:0]
	e.broken = false
	e.prev = append(e.prev[:0], []rune(tok)...)
	e.prevOK = r == ' '
	if r == '\n' || r == '\r' {
		e.sentStart, e.lineStart, e.prevOK = true, true, false
	} else if tok != "" {
		e.lineStart = false
		e.sentStart = strings.ContainsRune(".?!…", lastRune(tok))
	}
	if tok == "" || broken {
		return Edit{}, false
	}

	lead, core, trail, ok := splitToken(tok)
	if !ok || (terminal && lineStart) {
		return Edit{}, false
	}
	fixed, ok := e.correct(core, sentStart, terminal)
	if !ok {
		return Edit{}, false
	}

	oldR, newR := []rune(core), []rune(fixed)
	p := commonPrefix(oldR, newR)
	edit := Edit{
		Backspaces: len(oldR) - p + utf8.RuneCountInString(trail),
		Insert:     string(newR[p:]) + trail,
	}
	e.prev = append(e.prev[:0], []rune(lead+fixed+trail)...)
	if r == ' ' {
		e.last = &fix{orig: core, corrected: fixed, trail: trail}
	}
	return edit, true
}

// correct returns the corrected spelling of core, if there is a safe one.
func (e *Engine) correct(core string, sentStart, terminal bool) (string, bool) {
	n := utf8.RuneCountInString(core)
	if n < minLenAccent {
		return "", false
	}
	var upper, lower int
	for _, r := range core {
		switch {
		case unicode.IsUpper(r):
			upper++
		case unicode.IsLower(r):
			lower++
		}
	}
	first, _ := utf8.DecodeRuneInString(core)
	title := upper == 1 && unicode.IsUpper(first)
	if upper > 0 && !title {
		return "", false // ACRONYM, camelCase, iPhone...
	}

	low := strings.ToLower(core)
	if e.dict.Has(low) || e.dict.IsEnglish(low) || e.ignored.Has(low) {
		return "", false
	}
	c, ok := e.dict.Correct(low)
	if !ok {
		return "", false
	}
	if c.Dist > 0 {
		switch {
		case n < minLenTypo,
			terminal && n < minLenTypoTerm,
			terminal && c.Dist > 1 && n < minLenTypoTerm+1,
			title && !sentStart: // probably a name
			return "", false
		}
	}

	out := c.Word
	if title || c.Mode == dictfmt.ModeTitle {
		out = upperFirst(out)
	}
	return out, true
}

// splitToken separates "¿Cómo," into lead "¿", core "Cómo" and trail ",".
// ok is false when the token is not a plain word (digits, paths, code...).
func splitToken(tok string) (lead, core, trail string, ok bool) {
	rs := []rune(tok)
	i := 0
	for i < len(rs) && strings.ContainsRune(leadSet, rs[i]) {
		i++
	}
	j := i
	for j < len(rs) && unicode.IsLetter(rs[j]) {
		j++
	}
	if j == i {
		return "", "", "", false
	}
	for k := j; k < len(rs); k++ {
		if !strings.ContainsRune(trailSet, rs[k]) {
			return "", "", "", false
		}
	}
	return string(rs[:i]), string(rs[i:j]), string(rs[j:]), true
}

func commonPrefix(a, b []rune) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
