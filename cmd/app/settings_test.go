package main

import (
	"encoding/json"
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
	if first.Relay != "croc.schollz.com:9009" {
		t.Fatalf("expected public relay default, got %q", first.Relay)
	}

	first.Directory = t.TempDir()
	first.Relay = "relay.example.com:9009"
	first.RelayPassword = "relay-secret"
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

func TestLoadSettingsMigratesOldConfigToDefaultRelay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gui.json")
	old := map[string]string{
		"directory": t.TempDir(),
		"node_key":  "existing-node-key",
	}
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	got, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Relay != "croc.schollz.com:9009" {
		t.Fatalf("old config did not receive default relay: %q", got.Relay)
	}
	reloaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded != got {
		t.Fatalf("default relay migration was not persisted: got %#v, want %#v", reloaded, got)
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
