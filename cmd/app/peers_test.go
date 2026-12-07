package main

import (
	"path/filepath"
	"testing"
)

func TestPeersRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mirrorcroc", "peers.json")
	want := []peer{
		{Name: "Laptop", NodeKey: "node-a", Destination: filepath.Join(t.TempDir(), "received")},
	}
	if err := savePeers(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadPeers(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("unexpected peers: got %#v, want %#v", got, want)
	}
}

func TestValidatePeersRejectsDuplicateNodeKeys(t *testing.T) {
	peers := []peer{
		{Name: "First", NodeKey: "same-key", Destination: "first"},
		{Name: "Second", NodeKey: "same-key", Destination: "second"},
	}
	if err := validatePeers(peers); err == nil {
		t.Fatal("expected duplicate NodeKey to be rejected")
	}
}

func TestValidatePeersRejectsOverlappingDestinations(t *testing.T) {
	root := t.TempDir()
	peers := []peer{
		{Name: "Parent", NodeKey: "parent", Destination: root},
		{Name: "Child", NodeKey: "child", Destination: filepath.Join(root, "nested")},
	}
	if err := validatePeers(peers); err == nil {
		t.Fatal("expected overlapping mirror destinations to be rejected")
	}
}

func TestValidatePeersRejectsInvalidRelay(t *testing.T) {
	if err := validatePeers([]peer{{
		Name:        "Peer",
		NodeKey:     "node-key",
		Destination: t.TempDir(),
		Relay:       "relay-without-port",
	}}); err == nil {
		t.Fatal("expected invalid peer relay to be rejected")
	}
}
