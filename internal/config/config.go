// Package config reads the user's settings and the list of words they have
// rejected. Both are plain files under %APPDATA%\autocorrector-es; the
// program never writes anything the user typed except a word they undid.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Config is config.json.
type Config struct {
	// ExcludeProcesses are executable names where nothing is ever corrected.
	ExcludeProcesses []string `json:"exclude_processes"`
	// CorrectInTerminals enables correction in console windows (stricter rules apply).
	CorrectInTerminals bool `json:"correct_in_terminals"`
	// CapitalizeSentences puts a capital letter on the first word of a sentence
	// (after ". ", "? ", "! " or Enter) when the word is a known one.
	CapitalizeSentences bool `json:"capitalize_sentences"`
	// SensitiveTitleWords: nothing is corrected while the window title contains
	// one of these (case-insensitive). Backup for apps that do not report
	// their password fields; browsers show the page title, e.g. "Iniciar sesión".
	SensitiveTitleWords []string `json:"sensitive_title_words"`
}

func defaults() *Config {
	return &Config{
		SensitiveTitleWords: []string{
			"contraseña", "password", "passcode", "iniciar sesión", "inicio de sesión",
			"sign in", "log in", "login", "credenciales", "autenticación", "verificación",
		},
		ExcludeProcesses: []string{
			"keepass.exe", "keepassxc.exe", "1password.exe", "bitwarden.exe",
			"lastpass.exe", "dashlane.exe", "mstsc.exe", "vmconnect.exe",
		},
		CorrectInTerminals:  true,
		CapitalizeSentences: true,
	}
}

// Dir returns (and creates) the settings directory: %APPDATA%\autocorrector-es,
// or $AUTOCORRECTOR_DIR when set (used by the end-to-end tests).
func Dir() (string, error) {
	dir := os.Getenv("AUTOCORRECTOR_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "autocorrector-es")
	}
	return dir, os.MkdirAll(dir, 0o700)
}

// Load reads config.json, writing the defaults the first time.
func Load(dir string) (*Config, error) {
	path := filepath.Join(dir, "config.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		c := defaults()
		out, _ := json.MarshalIndent(c, "", "  ")
		return c, os.WriteFile(path, append(out, '\n'), 0o600)
	}
	if err != nil {
		return nil, err
	}
	c := defaults()
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, err
	}
	for i, p := range c.ExcludeProcesses {
		c.ExcludeProcesses[i] = strings.ToLower(p)
	}
	for i, w := range c.SensitiveTitleWords {
		c.SensitiveTitleWords[i] = strings.ToLower(w)
	}
	return c, nil
}

// IsExcluded reports whether the executable name is in the exclusion list.
func (c *Config) IsExcluded(exe string) bool {
	return slices.Contains(c.ExcludeProcesses, strings.ToLower(exe))
}

// Ignored is the persistent set of words that must not be corrected.
type Ignored struct {
	path  string
	words map[string]struct{}
}

// LoadIgnored reads ignore.txt (one lowercase word per line).
func LoadIgnored(dir string) (*Ignored, error) {
	ig := &Ignored{path: filepath.Join(dir, "ignore.txt"), words: map[string]struct{}{}}
	f, err := os.Open(ig.path)
	if errors.Is(err, os.ErrNotExist) {
		return ig, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if w := strings.ToLower(strings.TrimSpace(sc.Text())); w != "" && w[0] != '#' {
			ig.words[w] = struct{}{}
		}
	}
	return ig, sc.Err()
}

// Has reports whether the lowercase word is ignored.
func (ig *Ignored) Has(w string) bool {
	_, ok := ig.words[w]
	return ok
}

// Add remembers a word, appending it to ignore.txt.
func (ig *Ignored) Add(w string) {
	if _, ok := ig.words[w]; ok {
		return
	}
	ig.words[w] = struct{}{}
	f, err := os.OpenFile(ig.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(w + "\n")
}
