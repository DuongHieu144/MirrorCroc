//go:build darwin && !ios && cgo && !ci

package main

import (
	"errors"
	"runtime/cgo"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
)

func TestNativeFolderSelectionCompletion(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	permissionErr := errors.New("folder access denied")
	for _, scenario := range []struct {
		name string
		path string
		err  error
	}{
		{name: "selected", path: "/tmp/thư mục nhận"},
		{name: "cancelled"},
		{name: "failed", err: permissionErr},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			type result struct {
				path string
				err  error
			}
			done := make(chan result, 1)
			handle := cgo.NewHandle(func(path string, err error) {
				done <- result{path, err}
			})
			finishFolderSelection(uintptr(handle), scenario.path, scenario.err)
			select {
			case got := <-done:
				if got.path != scenario.path || !errors.Is(got.err, scenario.err) {
					t.Fatalf("completion = (%q, %v), want (%q, %v)", got.path, got.err, scenario.path, scenario.err)
				}
			case <-time.After(time.Second):
				t.Fatal("folder completion was not delivered to the UI")
			}
			defer func() {
				if recover() == nil {
					t.Error("native callback handle was not released")
				}
			}()
			handle.Value()
		})
	}
}
