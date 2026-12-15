package dict

import "testing"

func load(t testing.TB) *Dict {
	t.Helper()
	d, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHas(t *testing.T) {
	d := load(t)
	for _, w := range []string{"hola", "también", "información", "español", "canciones", "hablábamos", "ñandú", "computadora", "celular", "ecuador", "whatsapp"} {
		if !d.Has(w) {
			t.Errorf("Has(%q) = false, want true", w)
		}
	}
	for _, w := range []string{"tambien", "informacion", "holaa", "xqz", "kasa"} {
		if d.Has(w) {
			t.Errorf("Has(%q) = true, want false", w)
		}
	}
}

func TestCorrect(t *testing.T) {
	d := load(t)
	cases := map[string]string{
		"tambien":      "también",
		"informacion":  "información",
		"espanol":      "español",
		"dia":          "día",
		"holaa":        "hola",
		"hoal":         "hola",
		"komo":         "como",
		"porqe":        "porque",
		"inteligensia": "inteligencia",
		"computadroa":  "computadora",
		// skipped letters
		"hablr":       "hablar",
		"reunin":      "reunión",
		"tambn":       "también",
		"infrmcion":   "información",
		"prgrma":      "programa",
		"dstribucion": "distribución",
	}
	for typed, want := range cases {
		got, ok := d.Correct(typed)
		if !ok || got.Word != want {
			t.Errorf("Correct(%q) = %q (ok=%v), want %q", typed, got.Word, ok, want)
		}
	}
}

// Gibberish and far-off words must be left alone.
func TestCorrectLeavesUnknownAlone(t *testing.T) {
	d := load(t)
	for _, typed := range []string{"xqzvbn", "asdfgh", "kubectl", "zzzzzz"} {
		if got, ok := d.Correct(typed); ok {
			t.Errorf("Correct(%q) = %q, want no correction", typed, got.Word)
		}
	}
}

func TestEnglishProtected(t *testing.T) {
	d := load(t)
	for _, w := range []string{"status", "commit", "github", "database"} {
		if d.Has(w) {
			continue // already valid Spanish: never corrected anyway
		}
		if !d.IsEnglish(w) {
			t.Errorf("IsEnglish(%q) = false, want true", w)
		}
	}
	if d.IsEnglish("hola") {
		t.Error("hola must not be on the English list")
	}
}

func BenchmarkCorrect(b *testing.B) {
	d := load(b)
	b.ReportAllocs()
	for b.Loop() {
		d.Correct("computadroa")
	}
}
