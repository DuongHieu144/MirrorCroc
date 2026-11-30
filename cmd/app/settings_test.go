package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSettingsCreatesAndPersistsNodeKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "gui.json")

	first, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if first.NodeKey == "" {
		t.Fatal("expected a generated NodeKey")
	}

	first.Directory = t.TempDir()
	if err := saveSettings(path, first); err != nil {
		t.Fatal(err)
	}
	second, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("settings did not persist: got %#v, want %#v", second, first)
	}
}

func TestLoadSettingsRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gui.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettings(path); err == nil {
		t.Fatal("expected invalid JSON to be reported")
	}
}
