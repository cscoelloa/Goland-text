package engine

import (
	"strings"
	"testing"

	"autocorrector-es/internal/dict"
)

type memIgnored map[string]bool

func (m memIgnored) Has(w string) bool { return m[w] }
func (m memIgnored) Add(w string)      { m[w] = true }

// typist feeds text to an Engine and keeps the on-screen result, applying
// the same edits the Windows layer would.
type typist struct {
	e        *Engine
	screen   []rune
	terminal bool
}

func newTypist(t *testing.T) (*typist, memIgnored) {
	t.Helper()
	d, err := dict.Load()
	if err != nil {
		t.Fatal(err)
	}
	ign := memIgnored{}
	return &typist{e: New(d, ign)}, ign
}

func (ty *typist) apply(ed Edit) {
	ty.screen = ty.screen[:len(ty.screen)-ed.Backspaces]
	ty.screen = append(ty.screen, []rune(ed.Insert)...)
}

func (ty *typist) type_(s string) {
	for _, r := range s {
		switch r {
		case ' ', '\n':
			if ed, ok := ty.e.Delimiter(r, ty.terminal); ok {
				ty.apply(ed)
			}
			ty.screen = append(ty.screen, r)
		default:
			ty.e.Char(r)
			ty.screen = append(ty.screen, r)
		}
	}
}

func (ty *typist) backspace() {
	if ed, ok := ty.e.Backspace(); ok {
		ty.apply(ed)
		return
	}
	ty.screen = ty.screen[:len(ty.screen)-1]
}

func (ty *typist) text() string { return string(ty.screen) }

func TestCorrections(t *testing.T) {
	cases := []struct{ in, want string }{
		{"tambien ", "también "},
		{"Hola, tambien vamos ", "Hola, también vamos "},
		{"Holaa amigos ", "Hola amigos "},
		{"informacion, ", "información, "},
		{"¿Como estas? ", "¿Como estas? "}, // both valid words: needs context, left alone
		{"La inteligensia artificial ", "La inteligencia artificial "},
		{"ESPANOL ", "ESPANOL "},                 // all caps: acronym-like, untouched
		{"iPhone ", "iPhone "},                   // mixed case untouched
		{"ver archivo.txt ", "ver archivo.txt "}, // not a plain word
		{"ruta/tambien ", "ruta/tambien "},
		{"var123 ", "var123 "},
		{"kubectl ", "kubectl "},
		{"commit ", "commit "}, // protected English
		{"Hoy vi a Carlos ", "Hoy vi a Carlos "},
		{"El pais es grande ", "El país es grande "},
		{"mexico ", "México "},
		{"hablr conmigo ", "hablar conmigo "}, // one skipped letter
		{"tambn vamos ", "también vamos "},    // two skipped letters
		{"mi infrmcion ", "mi información "},  // two skipped letters
		{"el prgrma ", "el programa "},        // two skipped letters
		{"stats ", "stats "},                  // protected, never "fixed"
		{"cmd ", "cmd "},                      // 3 letters: too short to guess
	}
	for _, c := range cases {
		ty, _ := newTypist(t)
		ty.type_(c.in)
		if got := ty.text(); got != c.want {
			t.Errorf("typing %q:\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestEnterAlsoCorrects(t *testing.T) {
	ty, _ := newTypist(t)
	ty.type_("tambien\n")
	if got, want := ty.text(), "también\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestMidSentenceCapitalizedNameIsKept(t *testing.T) {
	ty, _ := newTypist(t)
	ty.type_("hablé con Kevin ") // unknown capitalized word mid-sentence
	if got, want := ty.text(), "hablé con Kevin "; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestBackspaceUndoesAndLearns(t *testing.T) {
	ty, ign := newTypist(t)
	ty.type_("holaa ")
	if got := ty.text(); got != "hola " {
		t.Fatalf("got %q", got)
	}
	ty.backspace()
	if got := ty.text(); got != "holaa " {
		t.Fatalf("after undo got %q, want %q", got, "holaa ")
	}
	if !ign["holaa"] {
		t.Error("undone word should be remembered")
	}
	ty.type_("holaa ")
	if got := ty.text(); got != "holaa holaa " {
		t.Errorf("learned word was corrected again: %q", got)
	}
}

func TestBackspaceResumesPreviousWord(t *testing.T) {
	ty, _ := newTypist(t)
	ty.type_("hola mundo ")
	ty.backspace() // delete the space after "mundo"
	ty.backspace() // delete "o"
	ty.type_("do ")
	if got := ty.text(); got != "hola mundo " {
		t.Errorf("got %q", got)
	}
	// edit a word after a space: "tamb" -> "tambien" -> "también"
	ty2, _ := newTypist(t)
	ty2.type_("tamb ") // 4 letters: left alone
	ty2.backspace()    // delete the space: back in the word
	ty2.backspace()    // delete "b"
	ty2.type_("bien ")
	if got := ty2.text(); got != "también " {
		t.Errorf("got %q", got)
	}
}

func TestTerminalIsMoreConservative(t *testing.T) {
	ty, _ := newTypist(t)
	ty.terminal = true
	ty.type_("tambien ")
	if got := ty.text(); got != "tambien " {
		t.Errorf("first token on a line must be left alone in terminals, got %q", got)
	}
	ty.type_("tambien ")
	if got := ty.text(); got != "tambien también " {
		t.Errorf("got %q", got)
	}
	ty.type_("\n")
	ty.type_("sty ") // short typo (3 letters) is never fixed in terminals
	if got := strings.TrimPrefix(ty.text(), "tambien también \n"); got != "sty " {
		t.Errorf("got %q", got)
	}
}

func TestResetDropsContext(t *testing.T) {
	ty, _ := newTypist(t)
	ty.type_("tamb")
	ty.e.Reset() // mouse click: the rest of the word is unknown
	ty.type_("ien ")
	if got := ty.text(); got != "tambien " {
		t.Errorf("got %q", got)
	}
}
