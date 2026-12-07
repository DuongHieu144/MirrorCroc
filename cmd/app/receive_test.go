package main

import (
	"context"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"

	"mirrorcroc/internal/transport"
)

func TestReceiveTabDefaultsToDryRun(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	tab := newReceiveTab(context.Background(), nil, "", nil, transport.DefaultRelay, nil, &transport.CrocTransport{})
	tab.content()
	if !tab.dryRun {
		t.Fatal("receiver dry-run should be enabled by default")
	}
	if !tab.dryRunCheck.Checked {
		t.Fatal("dry-run checkbox should start checked")
	}
	if got, want := tab.relayLabel.Text, relayDisplay(transport.DefaultRelay); got != want {
		t.Fatalf("relay label = %q, want %q", got, want)
	}
}

func TestReplacePeerPersistsUpdatedPeer(t *testing.T) {
	peersPath := filepath.Join(t.TempDir(), "peers.json")
	initial := []peer{{Name: "old", NodeKey: "key", Destination: filepath.Join(t.TempDir(), "old")}}
	if err := savePeers(peersPath, initial); err != nil {
		t.Fatal(err)
	}
	tab := &receiveTab{
		peersPath: peersPath,
		peers:     initial,
		active:    make(map[string]*receiverRuntime),
		busyPeers: make(map[string]bool),
	}
	updated := peer{Name: "new", NodeKey: "new-key", Destination: filepath.Join(t.TempDir(), "new")}
	if err := tab.replacePeer(0, updated); err != nil {
		t.Fatal(err)
	}
	stored, err := loadPeers(peersPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0] != updated {
		t.Fatalf("stored peers = %#v, want %#v", stored, []peer{updated})
	}
}
