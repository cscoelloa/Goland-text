package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A config.json written by an older version must keep working, with the new
// settings falling back to their defaults.
func TestLoadOldConfigGetsNewDefaults(t *testing.T) {
	dir := t.TempDir()
	old := `{"exclude_processes": ["KeePass.exe"], "correct_in_terminals": false}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !c.IsExcluded("keepass.exe") || c.CorrectInTerminals {
		t.Errorf("old values not kept: %+v", c)
	}
	if !slices.Contains(c.SensitiveTitleWords, "iniciar sesión") {
		t.Errorf("new setting missing its default: %v", c.SensitiveTitleWords)
	}
	if !c.CapitalizeSentences {
		t.Error("capitalize_sentences should default to on")
	}
}

func TestCapitalizeSentencesCanBeTurnedOff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"capitalize_sentences": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.CapitalizeSentences {
		t.Error("capitalize_sentences=false was not honored")
	}
}

func TestIgnoredPersists(t *testing.T) {
	dir := t.TempDir()
	ig, err := LoadIgnored(dir)
	if err != nil {
		t.Fatal(err)
	}
	ig.Add("holaa")
	again, err := LoadIgnored(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Has("holaa") || again.Has("hola") {
		t.Error("ignored words were not persisted correctly")
	}
}
