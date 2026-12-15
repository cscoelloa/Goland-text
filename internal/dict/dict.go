// Package dict is a read-only Spanish word list embedded in the binary.
//
// The data is kept as a single string so that it lives in the executable's
// read-only image: pages are only paged in when a lookup touches them, and
// nothing is copied to the heap.
//
// Layout (all integers little endian), produced by tools/mkdict:
//
//	magic "ACES" | version u32 | N u32 | blobLen u32 | M u32 | eblobLen u32
//	offsets   (N+1) u32   byte offsets into blob; words sorted bytewise
//	blob      blobLen     lowercase UTF-8 words, back to back
//	freq      N u8        log-scaled corpus frequency (0 = unknown)
//	mode      N u8        0 lower, 1 Title, 2 UPPER, 3 mixed
//	fold      N u32       word indexes sorted by Fold(word)
//	eoffsets  (M+1) u32   same idea for the English protection list
//	eblob     eblobLen
package dict

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"unicode/utf8"

	"autocorrector-es/internal/dictfmt"
)

//go:embed data/es.dict
var embedded string

// Dict is an immutable word list.
type Dict struct {
	raw                                        string
	n, m                                       int
	offOff, blobOff, freqOff, modeOff, foldOff int
	eoffOff, eblobOff                          int
}

// Load returns the dictionary embedded in the binary.
func Load() (*Dict, error) { return Parse(embedded) }

// Parse validates and indexes a serialized dictionary.
func Parse(raw string) (*Dict, error) {
	if len(raw) < dictfmt.HdrLen || raw[:4] != dictfmt.Magic {
		return nil, errors.New("dict: bad magic")
	}
	u32 := func(o int) int { return int(binary.LittleEndian.Uint32([]byte(raw[o : o+4]))) }
	if u32(4) != dictfmt.Version {
		return nil, errors.New("dict: unsupported version")
	}
	d := &Dict{raw: raw, n: u32(8), m: u32(16)}
	blobLen, eblobLen := u32(12), u32(20)
	d.offOff = dictfmt.HdrLen
	d.blobOff = d.offOff + 4*(d.n+1)
	d.freqOff = d.blobOff + blobLen
	d.modeOff = d.freqOff + d.n
	d.foldOff = d.modeOff + d.n
	d.eoffOff = d.foldOff + 4*d.n
	d.eblobOff = d.eoffOff + 4*(d.m+1)
	if d.eblobOff+eblobLen != len(raw) {
		return nil, errors.New("dict: truncated data")
	}
	return d, nil
}

// Len is the number of Spanish words.
func (d *Dict) Len() int { return d.n }

func (d *Dict) u32(off int) int {
	r := d.raw
	return int(uint32(r[off]) | uint32(r[off+1])<<8 | uint32(r[off+2])<<16 | uint32(r[off+3])<<24)
}

func (d *Dict) word(i int) string {
	a := d.u32(d.offOff + 4*i)
	b := d.u32(d.offOff + 4*i + 4)
	return d.raw[d.blobOff+a : d.blobOff+b]
}

func (d *Dict) freq(i int) int { return int(d.raw[d.freqOff+i]) }
func (d *Dict) mode(i int) int { return int(d.raw[d.modeOff+i]) }

func (d *Dict) eword(i int) string {
	a := d.u32(d.eoffOff + 4*i)
	b := d.u32(d.eoffOff + 4*i + 4)
	return d.raw[d.eblobOff+a : d.eblobOff+b]
}

// index returns the position of the lowercase word, or -1.
func (d *Dict) index(lower string) int {
	lo, hi := 0, d.n
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if d.word(mid) < lower {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < d.n && d.word(lo) == lower {
		return lo
	}
	return -1
}

// Has reports whether the lowercase word is a valid Spanish word.
func (d *Dict) Has(lower string) bool { return d.index(lower) >= 0 }

// Lookup returns the entry of a valid lowercase word: how common it is and
// the casing it is normally written in.
func (d *Dict) Lookup(lower string) (Candidate, bool) {
	i := d.index(lower)
	if i < 0 {
		return Candidate{}, false
	}
	return Candidate{Word: lower, Mode: d.mode(i), Freq: d.freq(i)}, true
}

// IsEnglish reports whether the lowercase word is on the English
// protection list, i.e. words that must never be "corrected".
func (d *Dict) IsEnglish(lower string) bool {
	lo, hi := 0, d.m
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if d.eword(mid) < lower {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo < d.m && d.eword(lo) == lower
}

// cmpFold compares dictfmt.Fold(w) with key without allocating.
func cmpFold(w, key string) int {
	for len(w) > 0 {
		r, sz := utf8.DecodeRuneInString(w)
		w = w[sz:]
		r = dictfmt.FoldRune(r)
		if len(key) == 0 {
			return 1
		}
		k, ksz := utf8.DecodeRuneInString(key)
		key = key[ksz:]
		if r != k {
			if r < k {
				return -1
			}
			return 1
		}
	}
	if len(key) > 0 {
		return -1
	}
	return 0
}

// foldRange returns the half-open range of fold-index positions whose
// words fold to key.
func (d *Dict) foldRange(key string) (int, int) {
	at := func(p int) string { return d.word(d.u32(d.foldOff + 4*p)) }
	lo, hi := 0, d.n
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if cmpFold(at(mid), key) < 0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	start := lo
	hi = d.n
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if cmpFold(at(mid), key) <= 0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return start, lo
}

// Candidate is a possible correction.
type Candidate struct {
	Word string // lowercase form
	Mode int    // casing the word is normally written in
	Freq int
	Dist int // 0 = same letters ignoring accents, 1 = one extra edit
}

// Frequencies are log2(count)*10. A distance-1 fix must be a reasonably
// common word (80 ≈ 256 occurrences; "tambn" -> "tambo" is a bad bet) and
// lead the runner-up by minFreqGap (5 ≈ 1.4x). Accent-only fixes have no floor.
const (
	minFreqTypo = 80
	minFreqGap  = 5
)

// Correct looks for a safe correction of an unknown lowercase word. It
// returns ok=false when nothing is clearly better than leaving it alone.
func (d *Dict) Correct(typed string) (c Candidate, ok bool) {
	key := dictfmt.Fold(typed)

	// Distance 0: same letters, only the accents/ñ differ ("tambien").
	if best, found := d.bestIn(key); found {
		return best, true
	}

	// Distance 1 on the folded text (insert/delete/replace/transpose).
	var best, second Candidate
	haveBest, haveSecond := false, false
	consider := func(cand string) {
		lo, hi := d.foldRange(cand)
		for p := lo; p < hi; p++ {
			i := d.u32(d.foldOff + 4*p)
			m := d.mode(i)
			if m == dictfmt.ModeUpper || m == dictfmt.ModeMixed {
				continue
			}
			c := Candidate{Word: d.word(i), Mode: m, Freq: d.freq(i), Dist: 1}
			// different edits can reach the same word ("holaa" -> hola twice)
			if (haveBest && c.Word == best.Word) || (haveSecond && c.Word == second.Word) {
				continue
			}
			switch {
			case !haveBest || c.Freq > best.Freq:
				if haveBest {
					second, haveSecond = best, true
				}
				best, haveBest = c, true
			case !haveSecond || c.Freq > second.Freq:
				second, haveSecond = c, true
			}
		}
	}
	editsOne(key, consider)

	if !haveBest || best.Freq < minFreqTypo {
		return d.missingLetters(key) // maybe several letters were skipped
	}
	if haveSecond && best.Freq-second.Freq < minFreqGap {
		return Candidate{}, false
	}
	return best, true
}

// Skipped-letter fixes ("tambn" -> "también", "prgrma" -> "programa"): the
// typed text must be the candidate with one or two letters removed, so it
// shows up inside the candidate in order, starting with the same letter.
// It is only trusted for 5+ letter words and clearly common candidates.
const (
	minLenMissing  = 5
	minFreqMissing = 100
	minGapMissing  = 8 // ≈ 1.7x more frequent than the runner-up
)

func (d *Dict) missingLetters(key string) (Candidate, bool) {
	kr := []rune(key)
	n := len(kr)
	if n < minLenMissing {
		return Candidate{}, false
	}
	var best, second Candidate
	haveBest, haveSecond := false, false
	var buf [40]rune
	for i := range d.n {
		if d.freq(i) < minFreqMissing {
			continue
		}
		w := d.word(i)
		if len(w) < n+1 {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(w); dictfmt.FoldRune(r) != kr[0] {
			continue
		}
		m := 0
		for _, r := range w {
			if m == len(buf) {
				m = -1
				break
			}
			buf[m] = dictfmt.FoldRune(r)
			m++
		}
		if m < n+1 || m > n+2 {
			continue
		}
		j := 0
		for k := 0; k < m && j < n; k++ {
			if buf[k] == kr[j] {
				j++
			}
		}
		if j != n {
			continue
		}
		if md := d.mode(i); md == dictfmt.ModeUpper || md == dictfmt.ModeMixed {
			continue
		}
		c := Candidate{Word: w, Mode: d.mode(i), Freq: d.freq(i), Dist: 2}
		switch {
		case !haveBest || c.Freq > best.Freq:
			if haveBest {
				second, haveSecond = best, true
			}
			best, haveBest = c, true
		case !haveSecond || c.Freq > second.Freq:
			second, haveSecond = c, true
		}
	}
	if !haveBest || (haveSecond && best.Freq-second.Freq < minGapMissing) {
		return Candidate{}, false
	}
	return best, true
}

// bestIn returns the most frequent candidate whose fold equals key.
// It refuses to pick when two different words tie for the top frequency.
func (d *Dict) bestIn(key string) (Candidate, bool) {
	lo, hi := d.foldRange(key)
	var best Candidate
	found, tie := false, false
	for p := lo; p < hi; p++ {
		i := d.u32(d.foldOff + 4*p)
		m := d.mode(i)
		if m == dictfmt.ModeUpper || m == dictfmt.ModeMixed {
			continue
		}
		c := Candidate{Word: d.word(i), Mode: m, Freq: d.freq(i), Dist: 0}
		switch {
		case !found || c.Freq > best.Freq:
			best, found, tie = c, true, false
		case c.Freq == best.Freq:
			tie = true
		}
	}
	if !found || tie {
		return Candidate{}, false
	}
	return best, true
}

const alphabet = "abcdefghijklmnopqrstuvwxyz"

// editsOne calls fn for every string one edit away from s (never s itself).
func editsOne(s string, fn func(string)) {
	rs := []rune(s)
	n := len(rs)
	buf := make([]rune, 0, n+1)

	for i := range n { // deletions
		buf = append(buf[:0], rs[:i]...)
		buf = append(buf, rs[i+1:]...)
		fn(string(buf))
	}
	for i := 0; i+1 < n; i++ { // transpositions
		if rs[i] == rs[i+1] {
			continue
		}
		buf = append(buf[:0], rs...)
		buf[i], buf[i+1] = buf[i+1], buf[i]
		fn(string(buf))
	}
	for i := range n { // replacements
		for _, a := range alphabet {
			if a == rs[i] {
				continue
			}
			buf = append(buf[:0], rs...)
			buf[i] = a
			fn(string(buf))
		}
	}
	for i := 0; i <= n; i++ { // insertions
		for _, a := range alphabet {
			buf = append(buf[:0], rs[:i]...)
			buf = append(buf, a)
			buf = append(buf, rs[i:]...)
			fn(string(buf))
		}
	}
}
