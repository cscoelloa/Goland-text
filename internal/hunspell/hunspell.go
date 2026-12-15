// Package hunspell expands Hunspell .dic/.aff pairs into full word forms.
//
// Only the subset used by the Spanish (rla-es) dictionaries is supported:
// FLAG UTF-8, PFX/SFX rules with cross-product and continuation flags.
// It is used offline by tools/mkdict and is not linked into the final binary.
package hunspell

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

type rule struct {
	strip []rune
	add   []rune
	cont  []rune
	cond  []runeSet
}

type runeSet struct {
	any    bool
	negate bool
	runes  []rune
}

func (s runeSet) match(r rune) bool {
	if s.any {
		return true
	}
	return slices.Contains(s.runes, r) != s.negate
}

type group struct {
	cross bool
	rules []rule
}

// Aff holds the affix rules of one dictionary.
type Aff struct {
	pfx map[rune]*group
	sfx map[rune]*group
}

func parseCond(c string) []runeSet {
	if c == "." {
		return nil
	}
	var out []runeSet
	rs := []rune(c)
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '.':
			out = append(out, runeSet{any: true})
		case '[':
			j := i + 1
			set := runeSet{}
			if j < len(rs) && rs[j] == '^' {
				set.negate = true
				j++
			}
			for ; j < len(rs) && rs[j] != ']'; j++ {
				set.runes = append(set.runes, rs[j])
			}
			out = append(out, set)
			i = j
		default:
			out = append(out, runeSet{runes: []rune{rs[i]}})
		}
	}
	return out
}

func zeroToEmpty(s string) string {
	if s == "0" {
		return ""
	}
	return s
}

// ParseAff reads the PFX/SFX rules of an .aff file.
func ParseAff(path string) (*Aff, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	a := &Aff{pfx: map[rune]*group{}, sfx: map[rune]*group{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		fl := strings.Fields(line)
		if fl[0] != "PFX" && fl[0] != "SFX" {
			continue
		}
		table := a.sfx
		if fl[0] == "PFX" {
			table = a.pfx
		}
		if len(fl) < 4 {
			continue
		}
		flag := []rune(fl[1])[0]
		g := table[flag]
		if g == nil {
			// header line: PFX flag Y|N count
			if _, err := strconv.Atoi(fl[3]); err != nil || len(fl) != 4 {
				return nil, fmt.Errorf("bad affix header %q", line)
			}
			table[flag] = &group{cross: fl[2] == "Y"}
			continue
		}
		if len(fl) < 5 {
			continue
		}
		r := rule{strip: []rune(zeroToEmpty(fl[2]))}
		add := fl[3]
		if i := strings.IndexByte(add, '/'); i >= 0 {
			r.cont = []rune(add[i+1:])
			add = add[:i]
		}
		r.add = []rune(zeroToEmpty(add))
		r.cond = parseCond(fl[4])
		g.rules = append(g.rules, r)
	}
	return a, sc.Err()
}

func hasPrefix(w, p []rune) bool {
	if len(w) < len(p) {
		return false
	}
	for i := range p {
		if w[i] != p[i] {
			return false
		}
	}
	return true
}

func hasSuffix(w, s []rune) bool {
	if len(w) < len(s) {
		return false
	}
	off := len(w) - len(s)
	for i := range s {
		if w[off+i] != s[i] {
			return false
		}
	}
	return true
}

func (r *rule) matchSuffix(w []rune) bool {
	if len(w) < len(r.cond) || !hasSuffix(w, r.strip) {
		return false
	}
	off := len(w) - len(r.cond)
	for i, c := range r.cond {
		if !c.match(w[off+i]) {
			return false
		}
	}
	return true
}

func (r *rule) matchPrefix(w []rune) bool {
	if len(w) < len(r.cond) || !hasPrefix(w, r.strip) {
		return false
	}
	for i, c := range r.cond {
		if !c.match(w[i]) {
			return false
		}
	}
	return true
}

func (r *rule) applySuffix(w []rune) []rune {
	out := make([]rune, 0, len(w)+len(r.add))
	out = append(out, w[:len(w)-len(r.strip)]...)
	return append(out, r.add...)
}

func (r *rule) applyPrefix(w []rune) []rune {
	out := make([]rune, 0, len(w)+len(r.add))
	out = append(out, r.add...)
	return append(out, w[len(r.strip):]...)
}

// suffixes applies every suffix group in flags to w, following continuation
// flags up to maxDepth levels. cb receives each derived form and whether the
// group allows prefix cross-product.
func (a *Aff) suffixes(w []rune, flags []rune, depth int, cb func(form []rune, cross bool)) {
	if depth > 2 {
		return
	}
	for _, f := range flags {
		g := a.sfx[f]
		if g == nil {
			continue
		}
		for i := range g.rules {
			r := &g.rules[i]
			if !r.matchSuffix(w) {
				continue
			}
			form := r.applySuffix(w)
			cb(form, g.cross)
			if len(r.cont) > 0 {
				a.suffixes(form, r.cont, depth+1, cb)
			}
		}
	}
}

// Expand emits stem and every form derivable from it with the given flags.
func (a *Aff) Expand(stem string, flags string, emit func(string)) {
	w := []rune(stem)
	fl := []rune(flags)
	emit(stem)

	bases := [][]rune{w}
	a.suffixes(w, fl, 0, func(form []rune, cross bool) {
		emit(string(form))
		if cross {
			bases = append(bases, form)
		}
	})

	for _, f := range fl {
		g := a.pfx[f]
		if g == nil {
			continue
		}
		for bi, base := range bases {
			if bi > 0 && !g.cross {
				continue
			}
			for i := range g.rules {
				r := &g.rules[i]
				if !r.matchPrefix(base) {
					continue
				}
				form := r.applyPrefix(base)
				emit(string(form))
				if len(r.cont) > 0 {
					a.suffixes(form, r.cont, 1, func(f2 []rune, _ bool) { emit(string(f2)) })
				}
			}
		}
	}
}

// ExpandDic reads a .dic file and emits every expanded form.
func ExpandDic(path string, a *Aff, emit func(string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	first := true
	for sc.Scan() {
		line := sc.Text()
		if first {
			first = false
			if _, err := strconv.Atoi(strings.TrimSpace(line)); err == nil {
				continue // word count header
			}
		}
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		// drop morphological fields after whitespace
		if i := strings.IndexAny(line, " \t"); i >= 0 {
			line = line[:i]
		}
		stem, flags := line, ""
		if i := strings.IndexByte(line, '/'); i > 0 {
			stem, flags = line[:i], line[i+1:]
		}
		a.Expand(stem, flags, emit)
	}
	return sc.Err()
}
