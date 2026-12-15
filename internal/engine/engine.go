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

	// A typo in a 3-letter word ("qre" -> "que") is only fixed when the
	// target is one of the most common words (see shortTypoOK).
	minFreqShortTypo = 215

	// A 3-letter token that only lacks an accent is often no typo at all
	// (max, min, pag, num, uni, oil): only the common ones (día, así, ahí)
	// are fixed.
	minFreqAccent3 = 120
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
	// Capitalize puts a capital letter on the first word of a sentence.
	Capitalize bool

	dict    *dict.Dict
	ignored Ignored

	tok    []rune
	broken bool // token content is unknown (cursor moved, long token...)

	prev      []rune // previous token, so Backspace over a space can resume it
	prevOK    bool
	prevCap   bool // capStart as it was for prev
	sentStart bool // next token starts a sentence (also assumed after Reset)
	lineStart bool // next token is the first on its line
	capStart  bool // we saw a sentence end: the next word takes a capital
	last      *fix // correction just applied, undoable with Backspace
}

// New returns an engine using d for lookups and ign for user exceptions.
func New(d *dict.Dict, ign Ignored) *Engine {
	e := &Engine{Capitalize: true, dict: d, ignored: ign}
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
	e.capStart = false // after a click or a shortcut we cannot know where we are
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
		e.capStart = e.prevCap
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
	sentStart, lineStart, capStart := e.sentStart, e.lineStart, e.capStart

	e.last = nil
	e.tok = e.tok[:0]
	e.broken = false
	e.prev = append(e.prev[:0], []rune(tok)...)
	e.prevOK = r == ' '
	e.prevCap = capStart
	if r == '\n' || r == '\r' {
		e.sentStart, e.lineStart, e.prevOK, e.capStart = true, true, false, true
	} else if tok != "" {
		e.lineStart = false
		e.sentStart = strings.ContainsRune(".?!…", lastRune(tok))
		e.capStart = !broken && endsSentence(tok)
	}
	if tok == "" || broken {
		return Edit{}, false
	}

	lead, core, trail, ok := splitToken(tok)
	if !ok || (terminal && lineStart) {
		return Edit{}, false
	}
	fixed, spelled := e.correct(core, sentStart, capStart && e.Capitalize && !terminal, terminal)
	if fixed == core {
		return Edit{}, false
	}

	oldR, newR := []rune(core), []rune(fixed)
	p := commonPrefix(oldR, newR)
	edit := Edit{
		Backspaces: len(oldR) - p + utf8.RuneCountInString(trail),
		Insert:     string(newR[p:]) + trail,
	}
	e.prev = append(e.prev[:0], []rune(lead+fixed+trail)...)
	// Only a changed spelling can be undone with Backspace: right after a
	// capital letter alone, Backspace must keep meaning "delete the space".
	if r == ' ' && spelled {
		e.last = &fix{orig: core, corrected: fixed, trail: trail}
	}
	return edit, true
}

// correct returns core as it should be written. spelled is true when the
// spelling itself changed (accents, a typo, a Shift slip) and false when core
// is left alone or only gets the capital letter that opens a sentence.
// capStart says that core opens a sentence.
func (e *Engine) correct(core string, sentStart, capStart, terminal bool) (out string, spelled bool) {
	n := utf8.RuneCountInString(core)
	if n < minLenAccent {
		return e.sentenceCase(core, capStart), false // "y", "no", "es"
	}

	// A Shift slip ("serIa", "TEngo") is undone first; the result then goes
	// through the same checks as any other word.
	word, stray := core, -1
	if !terminal {
		if w, at, ok := accidentalCase(core); ok {
			word, stray = w, at
		}
	}

	upper := 0
	for _, r := range word {
		if unicode.IsUpper(r) {
			upper++
		}
	}
	first, _ := utf8.DecodeRuneInString(word)
	title := upper == 1 && unicode.IsUpper(first)
	if upper > 0 && !title {
		return core, false // ACRONYM, camelCase, iPhone...
	}

	low := strings.ToLower(word)
	if cur, ok := e.dict.Lookup(low); ok && !e.ignored.Has(low) {
		if stray >= 0 {
			word = e.accentedAt(word, stray, cur)
		}
		return e.sentenceCase(word, capStart), word != core
	}
	if e.dict.IsEnglish(low) || e.ignored.Has(low) {
		return core, false
	}
	c, ok := e.dict.Correct(low)
	if !ok || (c.Dist == 0 && n == minLenAccent && c.Freq < minFreqAccent3) {
		return core, false
	}
	if c.Dist > 0 {
		switch {
		case n < minLenTypo && !shortTypoOK(low, c),
			terminal && n < minLenTypoTerm,
			terminal && c.Dist > 1 && n < minLenTypoTerm+1,
			title && !sentStart: // probably a name
			return core, false
		}
	}

	word = c.Word
	if title || c.Mode == dictfmt.ModeTitle {
		word = upperFirst(word)
	}
	return e.sentenceCase(word, capStart), true
}

// sentenceCase capitalizes word when it opens a sentence. Only words in the
// dictionary are touched (not commands, handles or identifiers), and not the
// ones that are normally written in capitals or mixed case.
func (e *Engine) sentenceCase(word string, capStart bool) string {
	if !capStart {
		return word
	}
	if first, _ := utf8.DecodeRuneInString(word); !unicode.IsLower(first) {
		return word
	}
	low := strings.ToLower(word)
	c, ok := e.dict.Lookup(low)
	if !ok || c.Mode == dictfmt.ModeUpper || c.Mode == dictfmt.ModeMixed || e.ignored.Has(low) {
		return word
	}
	return upperFirst(word)
}

var accents = map[rune]rune{'a': 'á', 'e': 'é', 'i': 'í', 'o': 'ó', 'u': 'ú'}

// accentedAt returns word with the vowel at rune index at accented, if that
// is a more common word than word itself ("seria" -> "sería"). It is only
// used where a stray capital sat on that vowel: a capital that landed in the
// middle of a word is where the accent key was meant to be as often as not.
func (e *Engine) accentedAt(word string, at int, cur dict.Candidate) string {
	rs := []rune(word)
	acc, ok := accents[rs[at]]
	if !ok {
		return word
	}
	rs[at] = acc
	if c, ok := e.dict.Lookup(string(rs)); ok && c.Freq > cur.Freq {
		return string(rs)
	}
	return word
}

// accidentalCase recognizes a Shift slip: one capital in the middle of a
// lowercase word ("serIa") or two capitals opening a word ("TEngo"). It
// returns the word as it should have been typed and the rune index of the
// letter that was lowered. Every other shape (ACRONYMS, iPhone, macOS,
// WhatsApp, McDonald, camelCase starting a word at index 1...) is not a slip.
func accidentalCase(core string) (fixed string, at int, ok bool) {
	rs := []rune(core)
	var caps []int
	lower := 0
	for i, r := range rs {
		switch {
		case unicode.IsUpper(r):
			caps = append(caps, i)
		case unicode.IsLower(r):
			lower++
		}
	}
	switch {
	case len(caps) == 1 && caps[0] >= 2: // serIa; not iPhone or eBay
		at = caps[0]
	case len(caps) == 2 && caps[0] == 0 && caps[1] == 1 && lower >= 2: // TEngo; not PCs or IDs
		at = 1
	default:
		return "", 0, false
	}
	rs[at] = unicode.ToLower(rs[at])
	return string(rs), at, true
}

// shortTypoOK decides whether a one-edit fix of a 3-letter word can be
// trusted. A typo in a short word keeps its length and its first letter
// ("qre" -> "que"), has a vowel, and only very common words are safe targets.
// Without those limits most 3-letter tokens that are not words (cdn, ptr,
// cmd, src, exe: acronyms and commands) would be "fixed" into con, por...
func shortTypoOK(typed string, c dict.Candidate) bool {
	t, w := []rune(dictfmt.Fold(typed)), []rune(dictfmt.Fold(c.Word))
	return len(t) == 3 && len(w) == 3 && t[0] == w[0] && c.Freq >= minFreqShortTypo &&
		strings.ContainsAny(string(t), "aeiou")
}

// endsSentence reports whether tok closes a sentence: it ends in ".", "?" or
// "!", possibly followed by closing quotes or brackets. An ellipsis ("...")
// and an abbreviation ("etc.", "Sr.") do not: what follows may continue.
func endsSentence(tok string) bool {
	s := strings.TrimRight(tok, `)"”'»]`)
	switch lastRune(s) {
	case '?', '!':
		return true
	case '.':
		return !strings.HasSuffix(s, "..") && !isAbbreviation(s)
	}
	return false
}

var abbreviations = map[string]bool{
	"etc": true, "sr": true, "sra": true, "srta": true, "dr": true, "dra": true,
	"ud": true, "uds": true, "vd": true, "vds": true, "pág": true, "págs": true,
	"pag": true, "ej": true, "vs": true, "aprox": true, "tel": true, "núm": true,
	"num": true, "art": true, "cap": true, "fig": true, "vol": true, "av": true,
	"avda": true, "gral": true, "dpto": true, "lic": true, "ing": true,
	"arq": true, "prof": true, "pp": true, "ss": true, "cía": true, "ltda": true,
}

// isAbbreviation reports whether s, which ends in ".", ends in an
// abbreviation or an initial ("J.", "p.ej.", "a.m.").
func isAbbreviation(s string) bool {
	rs := []rune(strings.TrimSuffix(s, "."))
	i := len(rs)
	for i > 0 && unicode.IsLetter(rs[i-1]) {
		i--
	}
	w := strings.ToLower(string(rs[i:]))
	return utf8.RuneCountInString(w) == 1 || abbreviations[w]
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
