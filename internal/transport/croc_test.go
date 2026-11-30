package transport

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveCrocExecutablePrefersBundledBinary(t *testing.T) {
	dir := t.TempDir()
	appPath := filepath.Join(dir, "MirrorCroc.exe")
	bundledPath := filepath.Join(dir, "croc.exe")
	if err := os.WriteFile(bundledPath, []byte("croc"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := resolveCrocExecutableFor(appPath, "windows", func(string) (string, error) {
		t.Fatal("PATH lookup should not be used when a bundled croc exists")
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != bundledPath {
		t.Fatalf("got %q, want bundled path %q", got, bundledPath)
	}
}

func TestResolveCrocExecutableFallsBackToPath(t *testing.T) {
	systemPath := filepath.Join(t.TempDir(), "croc.exe")
	got, err := resolveCrocExecutableFor(
		filepath.Join(t.TempDir(), "MirrorCroc.exe"),
		"windows",
		func(name string) (string, error) {
			if name != "croc" {
				t.Fatalf("unexpected PATH lookup name %q", name)
			}
			return systemPath, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got != systemPath {
		t.Fatalf("got %q, want PATH result %q", got, systemPath)
	}
}

func TestResolveCrocExecutableReportsMissingBinary(t *testing.T) {
	_, err := resolveCrocExecutableFor(
		filepath.Join(t.TempDir(), "MirrorCroc.exe"),
		"windows",
		func(string) (string, error) { return "", errors.New("not found") },
	)
	if err == nil {
		t.Fatal("expected missing croc error")
	}
}
