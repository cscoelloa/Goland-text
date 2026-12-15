// Package dictfmt holds what the dictionary generator (tools/mkdict) and the
// runtime reader (internal/dict) must agree on: format constants and the
// accent-folding rule that defines the typo index order.
package dictfmt

import (
	"strings"
	"unicode"
)

const (
	Magic   = "ACES"
	Version = 1
	HdrLen  = 4 + 4*5
)

// Casing a word is normally written in.
const (
	ModeLower = 0
	ModeTitle = 1
	ModeUpper = 2
	ModeMixed = 3
)

// FoldRune strips Spanish diacritics (including ñ→n) and lowercases.
func FoldRune(r rune) rune {
	switch r {
	case 'á', 'Á':
		return 'a'
	case 'é', 'É':
		return 'e'
	case 'í', 'Í':
		return 'i'
	case 'ó', 'Ó':
		return 'o'
	case 'ú', 'Ú', 'ü', 'Ü':
		return 'u'
	case 'ñ', 'Ñ':
		return 'n'
	}
	return unicode.ToLower(r)
}

// Fold returns the diacritic-free lowercase form used to index typos.
func Fold(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range s {
		sb.WriteRune(FoldRune(r))
	}
	return sb.String()
}
