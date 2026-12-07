package pack

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"mirrorcroc/internal/manifest"
)

func TestPackAndUnpack(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "hello.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	full := manifest.Manifest{
		"hello.txt": {Size: 5, MTime: 123, Hash: "hash"},
		"gone.txt":  {Size: 4, MTime: 456, Hash: "old"},
	}
	archive := filepath.Join(t.TempDir(), "files.zip")
	if err := Pack(source, []string{"hello.txt"}, full, archive); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 2 {
		reader.Close()
		t.Fatalf("expected file and full manifest, got %d entries", len(reader.File))
	}
	reader.Close()

	dest := t.TempDir()
	if err := Unpack(archive, dest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("unexpected extracted content: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dest, "gone.txt")); !os.IsNotExist(err) {
		t.Fatalf("file not included in delta should not be extracted, stat error: %v", err)
	}
}

func TestUnpackFilteredValidatesButDoesNotCopySkippedEntries(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "payload.txt"), []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	full := manifest.Manifest{
		"payload.txt": {Size: 7, MTime: 123, Hash: "hash"},
	}
	archive := filepath.Join(t.TempDir(), "files.zip")
	if err := Pack(source, []string{"payload.txt"}, full, archive); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	if err := UnpackFiltered(archive, dest, func(name string) bool {
		return name == manifest.FileName
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "payload.txt")); err != nil {
		t.Fatalf("payload was not extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, manifest.FileName)); !os.IsNotExist(err) {
		t.Fatalf("filtered manifest was copied into destination: %v", err)
	}
}

func TestUnpackFilteredCreatesParentsForIncludedFiles(t *testing.T) {
	for _, name := range []string{"nested/deeper/payload.txt", "thư mục/tiếng Việt.txt"} {
		t.Run(name, func(t *testing.T) {
			source := t.TempDir()
			file := filepath.Join(source, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("payload"), 0600); err != nil {
				t.Fatal(err)
			}
			full := manifest.Manifest{name: {Size: 7, MTime: 123, Hash: "hash"}}
			archive := filepath.Join(t.TempDir(), "files.zip")
			if err := Pack(source, []string{name}, full, archive); err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			if err := UnpackFiltered(archive, dest, func(path string) bool {
				_, included := full[path]
				return !included
			}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(name)))
			if err != nil || string(data) != "payload" {
				t.Fatalf("nested file content = %q, error = %v", data, err)
			}
			if _, err := os.Stat(filepath.Join(dest, manifest.FileName)); !os.IsNotExist(err) {
				t.Fatalf("filtered manifest was copied into destination: %v", err)
			}
		})
	}
}

func TestUnpackRejectsPathTraversal(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "malicious.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create("../evil.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("evil")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	if err := Unpack(archive, dest); err == nil {
		t.Fatal("expected path traversal entry to be rejected")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("traversal wrote outside destination: %v", err)
	}
}

func TestUnpackRejectsSymlink(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "symlink.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	header := &zip.FileHeader{Name: "link"}
	header.SetMode(os.ModeSymlink | 0777)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("../outside.txt")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	if err := Unpack(archive, t.TempDir()); err == nil {
		t.Fatal("expected symlink ZIP entry to be rejected")
	}
}
