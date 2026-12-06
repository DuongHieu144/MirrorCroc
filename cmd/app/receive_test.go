package main

import (
	"context"
	"testing"

	"mirrorcroc/internal/transport"
)

func TestReceiveTabDefaultsToDryRun(t *testing.T) {
	tab := newReceiveTab(context.Background(), nil, "", nil, nil, &transport.CrocTransport{})
	tab.content()
	if !tab.dryRun {
		t.Fatal("receiver dry-run should be enabled by default")
	}
	if !tab.dryRunCheck.Checked {
		t.Fatal("dry-run checkbox should start checked")
	}
}
