package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"mirrorcroc/internal/manifest"
)

func TestRunPackCreatesFullManifestArchive(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"include.txt": "send me",
		"other.txt":   "listed only in full manifest",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(t.TempDir(), "out.zip")

	if err := run([]string{"test-pack", root, archive, "include.txt"}); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if len(reader.File) != 2 {
		t.Fatalf("expected selected file and manifest, got %d entries", len(reader.File))
	}

	var gotNames []string
	var gotManifest manifest.Manifest
	for _, file := range reader.File {
		gotNames = append(gotNames, file.Name)
		if file.Name == manifest.FileName {
			content, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			if err := json.NewDecoder(content).Decode(&gotManifest); err != nil {
				content.Close()
				t.Fatal(err)
			}
			if err := content.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	sort.Strings(gotNames)
	if !reflect.DeepEqual(gotNames, []string{"include.txt", manifest.FileName}) {
		t.Fatalf("unexpected ZIP entries: %#v", gotNames)
	}
	if len(gotManifest) != 2 {
		t.Fatalf("expected full manifest with both source files, got %#v", gotManifest)
	}
}

func TestRunApplyLoadsManifestAndRemovesExtraFiles(t *testing.T) {
	dest := t.TempDir()
	keep := filepath.Join(dest, "keep.txt")
	remove := filepath.Join(dest, "remove.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(remove, []byte("remove"), 0600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(t.TempDir(), "manifest.json")
	if err := manifest.Save(manifestPath, manifest.Manifest{
		"keep.txt": {Size: 4, Hash: "hash"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"test-apply", dest, manifestPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("manifest file was removed: %v", err)
	}
	if _, err := os.Stat(remove); !os.IsNotExist(err) {
		t.Fatalf("extra file was not removed: %v", err)
	}
}
