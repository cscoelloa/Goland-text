// mkdict builds internal/dict/data/es.dict from Hunspell dictionaries and
// word-frequency lists. It runs offline at development time only.
//
//	go run ./tools/mkdict -dicts dictsrc -freq-es freqsrc/es/es_full.txt \
//	    -freq-en freqsrc/en/en_50k.txt -out internal/dict/data/es.dict
package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"autocorrector-es/internal/dictfmt"
	"autocorrector-es/internal/hunspell"
)

// Words people type in Spanish text that are not Spanish and not in any
// frequency list. They are protected from "correction".
var extraProtected = strings.Fields(`
whatsapp youtube github gitlab bitbucket localhost javascript typescript golang
docker kubernetes linux ubuntu debian frontend backend fullstack email online
login logout app apps wifi bluetooth emoji emojis tiktok instagram facebook
twitter chatgpt claude openai anthropic api apis json yaml html css sql npm
nodejs vue react angular svelte python java rust windows microsoft google gmail
outlook excel powerpoint zoom teams slack discord telegram linkedin amazon
netflix spotify iphone android ios macos unemi postgres postgresql mysql mongodb
redis nginx apache git commit commits push pull merge rebase branch stash clone
fork readme config configs env dotenv middleware endpoint endpoints webhook
webhooks token tokens hash hashes bootstrap tailwind laravel django flask fastapi
sqlite regex stdin stdout stderr timestamp username password hostname filename
dataset datasets deploy deploys devops cloud server servers
`)

func main() {
	dicts := flag.String("dicts", "dictsrc", "directory with one subdirectory per Hunspell dictionary")
	freqES := flag.String("freq-es", "", "Spanish frequency list (\"word count\" per line)")
	freqEN := flag.String("freq-en", "", "English frequency list used as protection list")
	out := flag.String("out", "internal/dict/data/es.dict", "output file")
	flag.Parse()

	words, err := collect(*dicts)
	check(err)
	fmt.Printf("palabras únicas (minúsculas): %d\n", len(words))

	freqs, err := readFreq(*freqES, func(w string) bool { _, ok := words[w]; return ok })
	check(err)
	fmt.Printf("palabras con frecuencia: %d\n", len(freqs))

	// Accent-less spellings of Spanish words ("mexico", "cafe") show up in
	// English text too, but must stay correctable, so they are not protected.
	folded := make(map[string]struct{}, len(words))
	for w := range words {
		folded[dictfmt.Fold(w)] = struct{}{}
	}

	english := map[string]struct{}{}
	if *freqEN != "" {
		en, err := readFreq(*freqEN, func(w string) bool {
			if _, ok := words[w]; ok || utf8.RuneCountInString(w) < 3 {
				return false
			}
			if _, ok := folded[w]; ok {
				return false
			}
			for _, r := range w {
				if r < 'a' || r > 'z' {
					return false
				}
			}
			return true
		})
		check(err)
		for w := range en {
			english[w] = struct{}{}
		}
	}
	for _, w := range extraProtected {
		if _, ok := folded[w]; !ok {
			english[w] = struct{}{}
		}
	}
	fmt.Printf("lista de protección (inglés/técnico): %d\n", len(english))

	check(write(*out, words, freqs, english))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// casing classifies how a word was written in the source dictionary.
func casing(w string) int {
	rs := []rune(w)
	upper, lower := 0, 0
	for _, r := range rs {
		switch {
		case unicode.IsUpper(r):
			upper++
		case unicode.IsLower(r):
			lower++
		}
	}
	switch {
	case upper == 0:
		return dictfmt.ModeLower
	case upper == 1 && unicode.IsUpper(rs[0]):
		return dictfmt.ModeTitle
	case lower == 0:
		return dictfmt.ModeUpper
	}
	return dictfmt.ModeMixed
}

func validWord(w string) bool {
	if w == "" {
		return false
	}
	for _, r := range w {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// collect expands every dictionary and returns lowercase word → mode.
// If a word shows up in several casings, the most "common" one wins
// (lower beats Title beats UPPER beats mixed).
func collect(root string) (map[string]int, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	words := map[string]int{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		aff, err := hunspell.ParseAff(filepath.Join(dir, "index.aff"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		before := len(words)
		err = hunspell.ExpandDic(filepath.Join(dir, "index.dic"), aff, func(w string) {
			if !validWord(w) {
				return
			}
			lw := strings.ToLower(w)
			m := casing(w)
			if old, ok := words[lw]; !ok || m < old {
				words[lw] = m
			}
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		fmt.Printf("  %-6s +%d\n", e.Name(), len(words)-before)
	}
	return words, nil
}

// readFreq returns word → log-scaled frequency (0..255) for the words keep
// accepts. Counts of identical lowercase forms are summed.
func readFreq(path string, keep func(string) bool) (map[string]int, error) {
	if path == "" {
		return map[string]int{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	counts := map[string]float64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) != 2 {
			continue
		}
		w := strings.ToLower(fl[0])
		if !keep(w) {
			continue
		}
		n, err := strconv.ParseFloat(fl[1], 64)
		if err != nil {
			continue
		}
		counts[w] += n
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make(map[string]int, len(counts))
	for w, n := range counts {
		q := int(math.Round(math.Log2(n+1) * 10))
		out[w] = min(max(q, 1), 255)
	}
	return out, nil
}

func write(path string, words map[string]int, freqs map[string]int, english map[string]struct{}) error {
	list := make([]string, 0, len(words))
	for w := range words {
		list = append(list, w)
	}
	sort.Strings(list)
	n := len(list)

	elist := make([]string, 0, len(english))
	for w := range english {
		elist = append(elist, w)
	}
	sort.Strings(elist)

	var blob, eblob []byte
	offs := make([]uint32, n+1)
	for i, w := range list {
		offs[i] = uint32(len(blob))
		blob = append(blob, w...)
	}
	offs[n] = uint32(len(blob))
	eoffs := make([]uint32, len(elist)+1)
	for i, w := range elist {
		eoffs[i] = uint32(len(eblob))
		eblob = append(eblob, w...)
	}
	eoffs[len(elist)] = uint32(len(eblob))

	// fold index: word indexes ordered by (Fold(word), index)
	folds := make([]string, n)
	order := make([]uint32, n)
	for i, w := range list {
		folds[i] = dictfmt.Fold(w)
		order[i] = uint32(i)
	}
	sort.Slice(order, func(a, b int) bool {
		ia, ib := order[a], order[b]
		if folds[ia] != folds[ib] {
			return folds[ia] < folds[ib]
		}
		return ia < ib
	})

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	u32 := func(v uint32) { _ = binary.Write(w, binary.LittleEndian, v) }

	w.WriteString(dictfmt.Magic)
	u32(dictfmt.Version)
	u32(uint32(n))
	u32(uint32(len(blob)))
	u32(uint32(len(elist)))
	u32(uint32(len(eblob)))
	for _, o := range offs {
		u32(o)
	}
	w.Write(blob)
	for _, word := range list {
		w.WriteByte(byte(freqs[word]))
	}
	for _, word := range list {
		w.WriteByte(byte(words[word]))
	}
	for _, i := range order {
		u32(i)
	}
	for _, o := range eoffs {
		u32(o)
	}
	w.Write(eblob)
	if err := w.Flush(); err != nil {
		return err
	}
	st, _ := f.Stat()
	fmt.Printf("escrito %s (%.1f MB)\n", path, float64(st.Size())/1e6)
	return nil
}
