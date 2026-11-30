package receiver

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mirrorcroc/internal/manifest"
)

func TestApplyRejectsEmptyManifest(t *testing.T) {
	dest := t.TempDir()
	file := filepath.Join(dest, "keep.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dest, manifest.Manifest{}, false); err == nil {
		t.Fatal("expected empty manifest to be rejected")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("empty manifest changed destination: %v", err)
	}
}

func TestApplyDryRunOnlyPrintsPlannedRemovals(t *testing.T) {
	dest := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dest, "extra", "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "extra", "nested", "remove.txt"), []byte("remove"), 0600); err != nil {
		t.Fatal(err)
	}
	keptFile := filepath.Join(dest, "keep.txt")
	if err := os.WriteFile(keptFile, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	oldStdout := os.Stdout
	readPipe, writePipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writePipe
	applyErr := Apply(dest, manifest.Manifest{
		"keep.txt": {Size: 4, Hash: "hash"},
	}, true)
	os.Stdout = oldStdout
	if closeErr := writePipe.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	output, readErr := io.ReadAll(readPipe)
	if closeErr := readPipe.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	if applyErr != nil {
		t.Fatal(applyErr)
	}
	if !strings.Contains(string(output), "extra/nested/remove.txt") ||
		!strings.Contains(string(output), "extra/nested") ||
		!strings.Contains(string(output), "extra\n") {
		t.Fatalf("dry-run did not list all planned removals: %q", output)
	}
	if _, err := os.Stat(filepath.Join(dest, "extra", "nested", "remove.txt")); err != nil {
		t.Fatalf("dry-run removed a file: %v", err)
	}
	if _, err := os.Stat(keptFile); err != nil {
		t.Fatalf("dry-run changed a retained file: %v", err)
	}
}

func TestApplyRemovesUnlistedFilesAndEmptyDirectoriesOnlyInsideDestination(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	if err := os.MkdirAll(filepath.Join(dest, "keep-dir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dest, "remove-dir", "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	keptFile := filepath.Join(dest, "keep-dir", "keep.txt")
	if err := os.WriteFile(keptFile, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "remove-dir", "nested", "remove.txt"), []byte("remove"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dest, manifest.Manifest{
		"keep-dir/keep.txt": {Size: 4, Hash: "hash"},
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keptFile); err != nil {
		t.Fatalf("manifest file was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "remove-dir")); !os.IsNotExist(err) {
		t.Fatalf("unlisted file's empty directories remain: %v", err)
	}
	content, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("file outside destination was touched: %v", err)
	}
	if string(content) != "outside" {
		t.Fatalf("outside file changed: %q", content)
	}
}

func TestApplyRejectsTraversalManifest(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	if err := os.Mkdir(dest, 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dest, manifest.Manifest{
		"../outside.txt": {Size: 7, Hash: "hash"},
	}, false); err == nil {
		t.Fatal("expected traversal manifest path to be rejected")
	}
	content, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("outside file was changed: %v", err)
	}
	if string(content) != "outside" {
		t.Fatalf("outside file changed: %q", content)
	}
}
