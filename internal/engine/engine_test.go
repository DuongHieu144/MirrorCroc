package engine

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mirrorcroc/internal/manifest"
	"mirrorcroc/internal/pack"
	"mirrorcroc/internal/transport"
)

type testTransport struct {
	sendFunc    func(context.Context, string, string) error
	receiveFunc func(context.Context, string, string) error
}

func (t testTransport) Send(filePath, code string) error {
	return t.SendContext(context.Background(), filePath, code)
}

func (t testTransport) Receive(code, destDir string) error {
	return t.ReceiveContext(context.Background(), code, destDir)
}

func (t testTransport) SendContext(ctx context.Context, filePath, code string) error {
	if t.sendFunc == nil {
		return errors.New("unexpected Send")
	}
	return t.sendFunc(ctx, filePath, code)
}

func (t testTransport) ReceiveContext(ctx context.Context, code, destDir string) error {
	if t.receiveFunc == nil {
		return errors.New("unexpected Receive")
	}
	return t.receiveFunc(ctx, code, destDir)
}

func useTempConfigDir(t *testing.T) {
	t.Helper()
	config := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", config)
	case "darwin":
		t.Setenv("HOME", config)
	default:
		t.Setenv("XDG_CONFIG_HOME", config)
	}
}

func TestSyncOnceSavesStateOnlyAfterSuccessfulTransfer(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "file.txt"), []byte("current"), 0600); err != nil {
		t.Fatal(err)
	}
	key := "sync-failure-" + filepath.Base(t.TempDir())
	statePath, err := stateFilePath(key, "send")
	if err != nil {
		t.Fatal(err)
	}
	old := state{
		Round: 1,
		Manifest: manifest.Manifest{
			"file.txt": {Size: 3, MTime: 1, Hash: "old"},
		},
	}
	if err := saveState(statePath, old); err != nil {
		t.Fatal(err)
	}

	transferErr := errors.New("network failed")
	tr := testTransport{sendFunc: func(_ context.Context, zipPath, code string) error {
		if code != key+"-1" {
			t.Fatalf("unexpected transfer code: %s", code)
		}
		reader, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if len(reader.File) != 2 {
			t.Fatalf("expected changed file and manifest, got %d entries", len(reader.File))
		}
		return transferErr
	}}

	e := New(tr)
	err = e.SyncOnce(context.Background(), source, key, false)
	if !errors.Is(err, transferErr) {
		t.Fatalf("expected send error, got %v", err)
	}
	got, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Round != old.Round || got.Manifest["file.txt"] != old.Manifest["file.txt"] {
		t.Fatalf("failed transfer changed state: %#v", got)
	}
	var errorEvent Event
	for range 3 {
		event := <-e.Events()
		if event.Level == LevelError {
			errorEvent = event
		}
	}
	if errorEvent.Level != LevelError {
		t.Fatalf("expected error event, got %#v", errorEvent)
	}
}

func TestSyncOnceIncrementsRoundAfterSuccess(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "file.txt"), []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	key := "sync-success"
	called := false
	tr := testTransport{sendFunc: func(_ context.Context, zipPath, code string) error {
		called = true
		if code != key+"-1" {
			t.Fatalf("unexpected transfer code: %s", code)
		}
		if _, err := os.Stat(zipPath); err != nil {
			t.Fatalf("ZIP is missing during send: %v", err)
		}
		return nil
	}}
	e := New(tr)
	if err := e.SyncOnce(context.Background(), source, key, false); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("transport was not called")
	}
	statePath, err := stateFilePath(key, "send")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Round != 2 || len(saved.Manifest) != 1 {
		t.Fatalf("unexpected saved state: %#v", saved)
	}
}

func TestSyncOnceSkipsUnchangedSource(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "same.txt"), []byte("same"), 0600); err != nil {
		t.Fatal(err)
	}
	sendCalls := 0
	e := New(testTransport{sendFunc: func(context.Context, string, string) error {
		sendCalls++
		return nil
	}})
	if err := e.SyncOnce(context.Background(), source, "sync-no-change", false); err != nil {
		t.Fatal(err)
	}
	for len(e.Events()) > 0 {
		<-e.Events()
	}
	if err := e.SyncOnce(context.Background(), source, "sync-no-change", false); err != nil {
		t.Fatal(err)
	}
	if sendCalls != 1 {
		t.Fatalf("unchanged source was sent again: %d send calls", sendCalls)
	}
	select {
	case event := <-e.Events():
		if event.Message != "không có gì để gửi" {
			t.Fatalf("unexpected no-change event: %#v", event)
		}
	default:
		t.Fatal("no-change event was not emitted")
	}
}

func TestCancelSyncCancelsOnlyCurrentTransfer(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "file.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	e := New(testTransport{sendFunc: func(ctx context.Context, _, _ string) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}})
	watchDir := t.TempDir()
	watchCtx, stopWatch := context.WithCancel(context.Background())
	defer stopWatch()
	if err := e.StartSender(watchCtx, watchDir, "cancel-current"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		result <- e.SyncOnce(context.Background(), source, "cancel-current", false)
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("transfer did not start")
	}
	if !e.CancelSync() {
		t.Fatal("expected active transfer to be cancellable")
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected canceled transfer, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled transfer did not return")
	}
	if e.CancelSync() {
		t.Fatal("expected no active transfer after cancellation")
	}
	if !e.Status().SenderRunning {
		t.Fatal("canceling a transfer should leave the watcher running")
	}
	if err := e.StopSender(); err != nil {
		t.Fatal(err)
	}
}

func TestSyncOnceKeepsRootManifestOnlyAsTransferMetadata(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, manifest.FileName), []byte("local metadata"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "data.txt"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}

	e := New(testTransport{sendFunc: func(_ context.Context, archive, _ string) error {
		reader, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer reader.Close()
		names := make(map[string]int)
		for _, file := range reader.File {
			names[file.Name]++
		}
		if names[manifest.FileName] != 1 {
			t.Fatalf("expected one transfer manifest, archive contains %d", names[manifest.FileName])
		}
		if names["data.txt"] != 1 {
			t.Fatalf("expected data file in archive, entries: %#v", names)
		}
		return nil
	}})
	if err := e.SyncOnce(context.Background(), source, "root-manifest", false); err != nil {
		t.Fatal(err)
	}
	saved, err := loadState(mustStatePath(t, "root-manifest", "send"))
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := saved.Manifest[manifest.FileName]; exists {
		t.Fatal("root manifest should not be treated as a mirrored source file")
	}
}

func TestReceiveDryRunKeepsExtrasAndDoesNotExposeTransferManifest(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "keep.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	full, err := manifest.Scan(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "bundle.zip")
	if err := pack.Pack(source, []string{"keep.txt"}, full, archive); err != nil {
		t.Fatal(err)
	}
	archiveFile, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zipWriter := zip.NewWriter(archiveFile)
	manifestData, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"keep.txt":        []byte("new"),
		"unexpected.txt":  []byte("not in manifest"),
		manifest.FileName: manifestData,
	} {
		entry, err := zipWriter.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archiveFile.Close(); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	extraPath := filepath.Join(dest, "extra.txt")
	if err := os.WriteFile(extraPath, []byte("keep during dry-run"), 0600); err != nil {
		t.Fatal(err)
	}
	key := "receive-dry-run"
	statePath, err := stateFilePath(key, "receive")
	if err != nil {
		t.Fatal(err)
	}
	tr := testTransport{receiveFunc: func(_ context.Context, _, receiveDir string) error {
		data, err := os.ReadFile(archive)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(receiveDir, "bundle.zip"), data, 0600)
	}}
	e := New(tr)
	if err := e.receiveOnce(context.Background(), dest, key, true, state{
		Round: 1, Manifest: make(manifest.Manifest),
	}, statePath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(extraPath); err != nil {
		t.Fatalf("dry-run removed an extra destination file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, manifest.FileName)); !os.IsNotExist(err) {
		t.Fatalf("transfer manifest remained visible in destination: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "unexpected.txt")); !os.IsNotExist(err) {
		t.Fatalf("unmanifested archive entry was extracted: %v", err)
	}
}

func TestSyncOnceFullIncludesUnchangedFiles(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	for _, name := range []string{"one.txt", "two.txt"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	key := "sync-full"
	full, err := manifest.Scan(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	statePath, err := stateFilePath(key, "send")
	if err != nil {
		t.Fatal(err)
	}
	if err := saveState(statePath, state{Round: 3, Manifest: full}); err != nil {
		t.Fatal(err)
	}
	tr := testTransport{sendFunc: func(_ context.Context, zipPath, code string) error {
		if code != key+"-3" {
			t.Fatalf("unexpected transfer code: %s", code)
		}
		reader, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if len(reader.File) != 3 {
			t.Fatalf("full send should include both files and manifest, got %d entries", len(reader.File))
		}
		return nil
	}}
	e := New(tr)
	if err := e.SyncOnce(context.Background(), source, key, true); err != nil {
		t.Fatal(err)
	}
	saved, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Round != 4 {
		t.Fatalf("full send did not advance round: %d", saved.Round)
	}
}

func TestSyncOnceDoesNotPackTemporaryFiles(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	for name, content := range map[string]string{
		"keep.txt":           "send",
		"upload.part":        "partial",
		"~$draft.docx":       "temporary",
		"download.tmp":       "temporary",
		"browser.crdownload": "temporary",
	} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	key := "sync-filter"
	tr := testTransport{sendFunc: func(_ context.Context, zipPath, code string) error {
		reader, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		names := make(map[string]bool)
		for _, entry := range reader.File {
			names[entry.Name] = true
		}
		if len(names) != 2 || !names["keep.txt"] || !names[manifest.FileName] {
			t.Fatalf("unexpected ZIP entries: %#v", names)
		}
		return nil
	}}
	e := New(tr)
	if err := e.syncOnce(context.Background(), source, key, false, func(name string) bool {
		return strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".part") ||
			strings.HasPrefix(filepath.Base(name), "~$") || strings.HasSuffix(name, ".crdownload")
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := loadState(mustStatePath(t, key, "send"))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Manifest) != 1 || saved.Manifest["keep.txt"].Hash == "" {
		t.Fatalf("temporary files were included in state: %#v", saved.Manifest)
	}
}

func TestReceiveOnceAppliesVerifiedArchiveAndAdvancesRound(t *testing.T) {
	useTempConfigDir(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "keep.txt"), []byte("new content"), 0600); err != nil {
		t.Fatal(err)
	}
	full, err := manifest.Scan(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "bundle.zip")
	if err := pack.Pack(source, []string{"keep.txt"}, full, archive); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(dest, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "extra.txt"), []byte("remove me"), 0600); err != nil {
		t.Fatal(err)
	}
	key := "receive-success"
	statePath, err := stateFilePath(key, "receive")
	if err != nil {
		t.Fatal(err)
	}
	tr := testTransport{receiveFunc: func(_ context.Context, code, receiveDir string) error {
		if code != key+"-1" {
			t.Fatalf("unexpected transfer code: %s", code)
		}
		data, err := os.ReadFile(archive)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(receiveDir, "bundle.zip"), data, 0600)
	}}
	e := New(tr)
	if err := e.receiveOnce(context.Background(), dest, key, false, state{
		Round: 1, Manifest: make(manifest.Manifest),
	}, statePath); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "keep.txt"))
	if err != nil || string(data) != "new content" {
		t.Fatalf("received file missing or wrong: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("extra file was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, manifest.FileName)); !os.IsNotExist(err) {
		t.Fatalf("transfer manifest remained in destination: %v", err)
	}
	saved, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Round != 2 || len(saved.Manifest) != 1 {
		t.Fatalf("unexpected receiver state: %#v", saved)
	}
}

func TestReceiveOnceRequestsFullWithoutChangingDestination(t *testing.T) {
	useTempConfigDir(t)
	emptySource := t.TempDir()
	full := manifest.Manifest{
		"missing.txt": {Size: 3, MTime: 1, Hash: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
	}
	archive := filepath.Join(t.TempDir(), "bundle.zip")
	if err := pack.Pack(emptySource, nil, full, archive); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(dest, 0755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dest, "existing.txt")
	if err := os.WriteFile(existing, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	key := "receive-full-required"
	statePath, err := stateFilePath(key, "receive")
	if err != nil {
		t.Fatal(err)
	}
	tr := testTransport{receiveFunc: func(_ context.Context, _, receiveDir string) error {
		data, err := os.ReadFile(archive)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(receiveDir, "bundle.zip"), data, 0600)
	}}

	e := New(tr)
	err = e.receiveOnce(context.Background(), dest, key, false, state{Round: 1}, statePath)
	if !errors.Is(err, errNeedFull) {
		t.Fatalf("expected full-resend error, got %v", err)
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("destination changed after mismatch: %q, %v", data, err)
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("state was saved after mismatch: %v", err)
	}
}

func TestStartAndStopReceiverUseEventsAndStatus(t *testing.T) {
	useTempConfigDir(t)
	dest := t.TempDir()
	started := make(chan string, 2)
	tr := testTransport{receiveFunc: func(ctx context.Context, code, _ string) error {
		started <- code
		<-ctx.Done()
		return ctx.Err()
	}}
	e := New(tr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.StartReceiver(ctx, dest, "receiver-stop", false); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-started:
		if code != "receiver-stop-1" {
			t.Fatalf("unexpected initial receive code: %s", code)
		}
	case <-time.After(time.Second):
		t.Fatal("receiver did not start")
	}
	if !e.Status().ReceiverRunning {
		t.Fatal("receiver status should be running")
	}
	if err := e.StopReceiver(); err != nil {
		t.Fatal(err)
	}
	if e.Status().ReceiverRunning {
		t.Fatal("receiver status should be stopped")
	}
}

func TestStartAndStopSenderUseStatusAndEvents(t *testing.T) {
	useTempConfigDir(t)
	dir := t.TempDir()
	tr := testTransport{sendFunc: func(context.Context, string, string) error {
		t.Fatal("empty watched directory must not send")
		return nil
	}}
	e := New(tr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.StartSender(ctx, dir, "sender-stop"); err != nil {
		t.Fatal(err)
	}
	status := e.Status()
	if !status.SenderRunning || status.SenderDirectory != dir {
		t.Fatalf("unexpected sender status: %#v", status)
	}
	select {
	case event := <-e.Events():
		if event.Message != "Đang theo dõi: "+dir {
			t.Fatalf("unexpected sender event: %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("sender start event was not emitted")
	}
	if err := e.StopSender(); err != nil {
		t.Fatal(err)
	}
	if e.Status().SenderRunning {
		t.Fatal("sender status should be stopped")
	}
}

func TestRotateKeyRestartsActiveReceiverAtRoundOne(t *testing.T) {
	useTempConfigDir(t)
	dest := t.TempDir()
	started := make(chan string, 4)
	tr := testTransport{receiveFunc: func(ctx context.Context, code, _ string) error {
		started <- code
		<-ctx.Done()
		return ctx.Err()
	}}
	e := New(tr)
	ctx := context.Background()
	if err := e.StartReceiver(ctx, dest, "old-key", false); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-started:
		if code != "old-key-1" {
			t.Fatalf("unexpected initial code: %s", code)
		}
	case <-time.After(time.Second):
		t.Fatal("receiver did not start")
	}
	if err := e.RotateKey("new-key"); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-started:
		if code != "new-key-1" {
			t.Fatalf("unexpected rotated code: %s", code)
		}
	case <-time.After(time.Second):
		t.Fatal("receiver was not restarted with rotated key")
	}
	if err := e.StopReceiver(); err != nil {
		t.Fatal(err)
	}
}

func mustStatePath(t *testing.T, key, role string) string {
	t.Helper()
	path, err := stateFilePath(key, role)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

var _ transport.ContextTransport = testTransport{}
