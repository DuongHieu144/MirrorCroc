package main

import (
	"context"
	"testing"

	"fyne.io/fyne/v2/test"

	"mirrorcroc/internal/transport"
)

func TestReceiveTabDefaultsToDryRun(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	tab := newReceiveTab(context.Background(), nil, "", nil, nil, &transport.CrocTransport{})
	tab.content()
	if !tab.dryRun {
		t.Fatal("receiver dry-run should be enabled by default")
	}
	if !tab.dryRunCheck.Checked {
		t.Fatal("dry-run checkbox should start checked")
	}
}
