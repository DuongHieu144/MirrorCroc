package transport

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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

func TestValidateRelayRequiresHostAndValidPort(t *testing.T) {
	for _, relay := range []string{
		"relay.example.com:9009",
		"127.0.0.1:9009",
		"[::1]:9009",
	} {
		if err := ValidateRelay(relay); err != nil {
			t.Errorf("ValidateRelay(%q): %v", relay, err)
		}
	}
	for _, relay := range []string{
		"",
		"relay.example.com",
		":9009",
		"relay.example.com:0",
		"relay.example.com:65536",
		"relay.example.com:not-a-port",
	} {
		if err := ValidateRelay(relay); err == nil {
			t.Errorf("ValidateRelay(%q) unexpectedly succeeded", relay)
		}
	}
}

func TestCrocArgsAddOptionalRelayPassword(t *testing.T) {
	got := crocArgs("relay.example.com:9009", "relay-secret", "send", "archive.zip")
	want := []string{
		"--relay", "relay.example.com:9009",
		"--pass", "relay-secret",
		"send", "archive.zip",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}

	withoutPassword := crocArgs(DefaultRelay, "", "send", "archive.zip")
	wantWithoutPassword := []string{"--relay", DefaultRelay, "send", "archive.zip"}
	if !reflect.DeepEqual(withoutPassword, wantWithoutPassword) {
		t.Fatalf("got %#v, want %#v", withoutPassword, wantWithoutPassword)
	}
}

func TestCrocTransportUsesConfiguredRelayAndPassword(t *testing.T) {
	instance, err := NewCrocTransport(" relay.example.com:9010 ", "secret")
	if err != nil {
		t.Fatal(err)
	}
	relay, password := instance.relaySettings()
	if relay != "relay.example.com:9010" || password != "secret" {
		t.Fatalf("unexpected relay settings: %q, %q", relay, password)
	}
	if err := instance.ConfigureRelay(DefaultRelay, ""); err != nil {
		t.Fatal(err)
	}
	relay, password = instance.relaySettings()
	if relay != DefaultRelay || password != "" {
		t.Fatalf("unexpected updated relay settings: %q, %q", relay, password)
	}
}

func TestCommandErrorIncludesCommandOutput(t *testing.T) {
	err := commandError("croc send", errors.New("exit status 1"), commandOutput("stdout error", "stderr detail"))
	if got, want := err.Error(), "croc send: exit status 1: stdout error\nstderr detail"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
