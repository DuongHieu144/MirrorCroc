package watcher

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsIgnoredPath(t *testing.T) {
	for _, name := range []string{
		"document.tmp",
		"archive.PART",
		"~$draft.docx",
		"download.crdownload",
		"nested/cache.tmp",
	} {
		if !IsIgnoredPath(name) {
			t.Errorf("expected %q to be ignored", name)
		}
	}
	for _, name := range []string{"document.txt", "folder.tmp/file.txt"} {
		if IsIgnoredPath(name) {
			t.Errorf("did not expect %q to be ignored", name)
		}
	}
}

func TestRunDebouncesAndWaitsForStableFile(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "watched.txt")
	if err := os.WriteFile(file, []byte("initial"), 0600); err != nil {
		t.Fatal(err)
	}

	config := Config{
		Debounce:          120 * time.Millisecond,
		RescanInterval:    5 * time.Second,
		StabilityInterval: 20 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := make(chan time.Time, 4)
	done := make(chan error, 1)
	go func() {
		done <- RunWithConfig(ctx, root, config, func() error {
			calls <- time.Now()
			return nil
		})
	}()

	select {
	case <-calls:
	case err := <-done:
		t.Fatalf("watcher exited early: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("initial stable files were not sent")
	}

	if err := os.WriteFile(file, []byte("first update"), 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(file, []byte("second update"), 0600); err != nil {
		t.Fatal(err)
	}
	lastWrite := time.Now()

	select {
	case called := <-calls:
		if called.Sub(lastWrite) < config.Debounce {
			t.Fatalf("callback ran before debounce elapsed: %v", called.Sub(lastWrite))
		}
	case err := <-done:
		t.Fatalf("watcher exited early: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("stable file update was not sent")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watcher returned error after cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not stop after cancellation")
	}
}

func TestRunIgnoresTemporaryFilesAndWatchesNewDirectories(t *testing.T) {
	root := t.TempDir()
	config := Config{
		Debounce:          60 * time.Millisecond,
		RescanInterval:    5 * time.Second,
		StabilityInterval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := make(chan struct{}, 4)
	done := make(chan error, 1)
	go func() {
		done <- RunWithConfig(ctx, root, config, func() error {
			calls <- struct{}{}
			return nil
		})
	}()

	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(root, "writing.tmp"), []byte("temporary"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-calls:
		t.Fatal("temporary file triggered a send")
	case err := <-done:
		t.Fatalf("watcher exited early: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	newDir := filepath.Join(root, "created")
	if err := os.Mkdir(newDir, 0755); err != nil {
		t.Fatal(err)
	}
	newFile := filepath.Join(newDir, "final.txt")
	if err := os.WriteFile(newFile, []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-calls:
	case err := <-done:
		t.Fatalf("watcher exited early: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("file in newly created directory was not detected")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watcher returned error after cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not stop after cancellation")
	}
}

func TestRunPerformsPeriodicRescan(t *testing.T) {
	root := t.TempDir()
	config := Config{
		Debounce:          20 * time.Millisecond,
		RescanInterval:    100 * time.Millisecond,
		StabilityInterval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := make(chan struct{}, 2)
	done := make(chan error, 1)
	go func() {
		done <- RunWithConfig(ctx, root, config, func() error {
			calls <- struct{}{}
			return nil
		})
	}()

	select {
	case <-calls:
	case err := <-done:
		t.Fatalf("watcher exited early: %v", err)
	case <-time.After(time.Second):
		t.Fatal("periodic rescan did not trigger callback")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watcher returned error after cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not stop after cancellation")
	}
}
