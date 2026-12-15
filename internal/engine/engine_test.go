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

		// Shift slips: a capital where it does not belong
		{"serIa ", "sería "}, // the capital sat where the accent goes
		{"serÍa ", "sería "},
		{"TEngo ", "Tengo "},
		{"TAmbien ", "También "},
		{"tamBien ", "también "},
		{"holA ", "hola "},
		{"WhatsApp ", "WhatsApp "}, // not slips: brands, camelCase, acronyms with an s
		{"GitHub ", "GitHub "},
		{"macOS ", "macOS "},
		{"McDonald ", "McDonald "},
		{"getValue ", "getValue "},
		{"userName ", "userName "},
		{"PCs ", "PCs "},
		{"IDs ", "IDs "},
		{"XLsx ", "XLsx "}, // looks like TEngo, but the result is no word

		// typos in 3-letter words: only very common targets, same first letter
		{"qre ", "que "},
		{"qeu ", "que "},
		{"hla ", "hla "}, // would need to drop a letter
		{"cdn ", "cdn "}, // no vowel: an acronym, not a typo
		{"ptr ", "ptr "},
		{"src ", "src "},
		{"exe ", "exe "},
		{"pdf ", "pdf "},

		// 3-letter words that only lack an accent: the common ones, not abbreviations
		{"dia ", "día "},
		{"asi ", "así "},
		{"ahi ", "ahí "},
		{"mia ", "mía "},
		{"max ", "max "},
		{"min ", "min "},
		{"pag ", "pag "},
		{"num ", "num "},
		{"uni ", "uni "},
		{"oil ", "oil "},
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

func TestSentenceCapitalization(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hola. como estas ", "Hola. Como estas "},
		{"Hola. como estas. bien ", "Hola. Como estas. Bien "},
		{"¿Qué pasó? bien ", "¿Qué pasó? Bien "},
		{"¡Listo! entonces ", "¡Listo! Entonces "},
		{"Uno\ndos ", "Uno\nDos "},
		{"Uno\ntambien ", "Uno\nTambién "},
		{"Fin. holaa ", "Fin. Hola "}, // fixed and capitalized
		{"Fin. y luego ", "Fin. Y luego "},
		{"Fin. no ", "Fin. No "},
		{"Fin.  luego ", "Fin.  Luego "}, // two spaces
		{"(Fin.) luego ", "(Fin.) Luego "},
		{"Dijo \"no.\" luego ", "Dijo \"no.\" Luego "},
		{"1. hola ", "1. Hola "},
		{"Fin. kevin ", "Fin. Kevin "}, // a name

		// where the sentence goes on, or the word is not a known one
		{"hola. como ", "hola. Como "}, // first word: no context, left as typed
		{"Listo... entonces ", "Listo... entonces "},
		{"Listo… entonces ", "Listo… entonces "},
		{"Compré pan, etc. y leche ", "Compré pan, etc. y leche "},
		{"Usa frutas p.ej. manzana ", "Usa frutas p.ej. manzana "},
		{"Habló con J. luego ", "Habló con J. luego "}, // an initial is not a sentence end
		{"Fin. kubectl get ", "Fin. kubectl get "},
		{"Fin. xyzzy ", "Fin. xyzzy "},
		{"Fin. archivo.txt ", "Fin. archivo.txt "},
		{"Fin. iPhone ", "Fin. iPhone "},
		{"Fin. a ", "Fin. A "},
		{"Fin. q ", "Fin. q "},
	}
	for _, c := range cases {
		ty, _ := newTypist(t)
		ty.type_(c.in)
		if got := ty.text(); got != c.want {
			t.Errorf("typing %q:\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestCapitalizationSwitchesAndLimits(t *testing.T) {
	ty, _ := newTypist(t)
	ty.e.Capitalize = false
	ty.type_("Fin. luego ")
	if got := ty.text(); got != "Fin. luego " {
		t.Errorf("Capitalize=false: got %q", got)
	}

	ty, _ = newTypist(t)
	ty.terminal = true
	ty.type_("Fin. luego ")
	if got := ty.text(); got != "Fin. luego " {
		t.Errorf("terminal: got %q", got)
	}

	// after a click, a paste or an arrow key we do not know where we are
	ty, _ = newTypist(t)
	ty.type_("Fin. ")
	ty.e.Reset()
	ty.type_("luego ")
	if got := ty.text(); got != "Fin. luego " {
		t.Errorf("after Reset: got %q", got)
	}
}

func TestCapitalizationIsNotUndoneByBackspace(t *testing.T) {
	ty, ign := newTypist(t)
	ty.type_("Fin. luego ")
	if got := ty.text(); got != "Fin. Luego " {
		t.Fatalf("got %q", got)
	}
	ty.backspace() // only deletes the space: nothing to undo
	if got := ty.text(); got != "Fin. Luego" {
		t.Errorf("got %q", got)
	}
	if ign["luego"] {
		t.Error("a capital letter must not teach the ignore list")
	}
}

func TestBackspaceUndoesSpellingAndCapital(t *testing.T) {
	ty, ign := newTypist(t)
	ty.type_("Fin. tambien ")
	if got := ty.text(); got != "Fin. También " {
		t.Fatalf("got %q", got)
	}
	ty.backspace()
	if got := ty.text(); got != "Fin. tambien " {
		t.Errorf("after undo got %q", got)
	}
	if !ign["tambien"] {
		t.Error("undone word should be remembered")
	}
}

func TestResumedWordKeepsSentenceStart(t *testing.T) {
	ty, _ := newTypist(t)
	ty.type_("Fin. hol ") // 3 letters, no safe fix
	ty.backspace()        // delete the space: back in the word
	ty.type_("a ")
	if got := ty.text(); got != "Fin. Hola " {
		t.Errorf("got %q", got)
	}
}
