package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScanHashesWithSlashPaths(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sub", "file.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := got["sub/file.txt"]
	if !ok {
		t.Fatalf("scan did not use slash-separated relative path: %#v", got)
	}
	if entry.Size != 5 || entry.Hash != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatalf("unexpected file metadata: %#v", entry)
	}
}

func TestScanReusesHashWhenSizeAndMTimeMatch(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file.txt")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	old := Manifest{
		"file.txt": {
			Size:  info.Size(),
			MTime: info.ModTime().UnixNano(),
			Hash:  "cached-hash",
		},
	}

	got, err := Scan(root, old)
	if err != nil {
		t.Fatal(err)
	}
	if got["file.txt"].Hash != "cached-hash" {
		t.Fatalf("expected old hash to be reused, got %q", got["file.txt"].Hash)
	}
}

func TestDiffReturnsSortedNewChangedAndDeleted(t *testing.T) {
	old := Manifest{
		"same.txt":   {Size: 1, MTime: 1, Hash: "same"},
		"change.txt": {Size: 1, MTime: 1, Hash: "old"},
		"gone-b.txt": {Size: 1, MTime: 1, Hash: "gone"},
		"gone-a.txt": {Size: 1, MTime: 1, Hash: "gone"},
	}
	current := Manifest{
		"same.txt":   {Size: 1, MTime: 1, Hash: "same"},
		"change.txt": {Size: 1, MTime: 1, Hash: "new"},
		"new-b.txt":  {Size: 1, MTime: 1, Hash: "new"},
		"new-a.txt":  {Size: 1, MTime: 1, Hash: "new"},
	}

	newFiles, changedFiles, deletedFiles := Diff(old, current)
	if !reflect.DeepEqual(newFiles, []string{"new-a.txt", "new-b.txt"}) {
		t.Fatalf("unexpected new files: %#v", newFiles)
	}
	if !reflect.DeepEqual(changedFiles, []string{"change.txt"}) {
		t.Fatalf("unexpected changed files: %#v", changedFiles)
	}
	if !reflect.DeepEqual(deletedFiles, []string{"gone-a.txt", "gone-b.txt"}) {
		t.Fatalf("unexpected deleted files: %#v", deletedFiles)
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	want := Manifest{
		"dir/file.txt": {Size: 5, MTime: 123, Hash: "abc"},
	}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("loaded manifest mismatch: got %#v, want %#v", got, want)
	}
}
