package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mirrorcroc/internal/manifest"
	"mirrorcroc/internal/pack"
	"mirrorcroc/internal/receiver"
	"mirrorcroc/internal/transport"
	"mirrorcroc/internal/watcher"
)

const retryInterval = 3 * time.Second

var errNeedFull = errors.New("cần send --full")

type Level string

const (
	LevelInfo     Level = "info"
	LevelProgress Level = "progress"
	LevelWarning  Level = "warning"
	LevelError    Level = "error"
)

// Event là log hoặc cập nhật tiến độ được phát qua Events.
type Event struct {
	Time    time.Time
	Level   Level
	Message string
	Current int64
	Total   int64
}

// Status mô tả các tác vụ sender và receiver đang chạy.
type Status struct {
	SenderRunning     bool
	ReceiverRunning   bool
	SenderDirectory   string
	ReceiverDirectory string
}

type state struct {
	Round    uint64            `json:"round"`
	Manifest manifest.Manifest `json:"manifest"`
}

type worker struct {
	cancel context.CancelFunc
	done   chan struct{}
	parent context.Context
	dir    string
	key    string
	dryRun bool
}

type receiveFailure struct {
	kind string
	err  error
}

func (e *receiveFailure) Error() string { return e.err.Error() }
func (e *receiveFailure) Unwrap() error { return e.err }

// Engine điều phối đồng bộ, watcher, receiver và các sự kiện.
type Engine struct {
	transport transport.Transport
	events    chan Event

	mu         sync.RWMutex
	syncMu     sync.Mutex
	syncCancel context.CancelFunc
	sender     *worker
	receiver   *worker
}

// New tạo engine dùng transport được cung cấp.
func New(tr transport.Transport) *Engine {
	return &Engine{
		transport: tr,
		events:    make(chan Event, 256),
	}
}

// Events trả về kênh log và tiến độ của engine.
func (e *Engine) Events() <-chan Event {
	return e.events
}

// Status trả về trạng thái hiện tại của các tác vụ.
func (e *Engine) Status() Status {
	e.mu.RLock()
	defer e.mu.RUnlock()
	status := Status{}
	if e.sender != nil {
		status.SenderRunning = true
		status.SenderDirectory = e.sender.dir
	}
	if e.receiver != nil {
		status.ReceiverRunning = true
		status.ReceiverDirectory = e.receiver.dir
	}
	return status
}

// StartSender chạy watcher và tự đồng bộ khi thư mục ổn định có thay đổi.
func (e *Engine) StartSender(ctx context.Context, dir, key string) error {
	if err := e.validateWorker(ctx, dir, key, "send"); err != nil {
		return err
	}
	watchConfig := watcher.DefaultConfig()
	watchConfig.OnWarning = func(err error) {
		e.emit(LevelWarning, err.Error())
	}
	child, cancel := context.WithCancel(ctx)
	task := &worker{
		cancel: cancel,
		done:   make(chan struct{}),
		parent: ctx,
		dir:    dir,
		key:    key,
	}

	e.mu.Lock()
	if e.sender != nil {
		e.mu.Unlock()
		cancel()
		return fmt.Errorf("sender đã chạy")
	}
	e.sender = task
	e.mu.Unlock()

	e.emit(LevelInfo, fmt.Sprintf("Đang theo dõi: %s", dir))
	go func() {
		err := watcher.RunWithConfig(child, dir, watchConfig, func() error {
			_ = e.syncOnce(child, dir, key, false, watcher.IsIgnoredPath)
			return nil
		})
		if err != nil && child.Err() == nil {
			e.emit(LevelError, err.Error())
		}
		e.mu.Lock()
		if e.sender == task {
			e.sender = nil
		}
		e.mu.Unlock()
		e.emit(LevelInfo, "Đã dừng sender")
		close(task.done)
	}()
	return nil
}

// StopSender dừng watcher và chờ lần đồng bộ hiện tại kết thúc.
func (e *Engine) StopSender() error {
	e.mu.RLock()
	task := e.sender
	e.mu.RUnlock()
	if task == nil {
		return nil
	}
	task.cancel()
	<-task.done
	return nil
}

// SyncOnce gửi một lần trạng thái thư mục hiện tại.
func (e *Engine) SyncOnce(ctx context.Context, dir, key string, full bool) (resultErr error) {
	return e.syncOnce(ctx, dir, key, full, nil)
}

// CancelSync hủy lần gửi đang chạy mà không dừng watcher.
func (e *Engine) CancelSync() bool {
	e.mu.RLock()
	cancel := e.syncCancel
	e.mu.RUnlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (e *Engine) syncOnce(
	ctx context.Context,
	dir, key string,
	full bool,
	shouldSkip func(string) bool,
) (resultErr error) {
	defer func() {
		if resultErr != nil {
			if errors.Is(resultErr, context.Canceled) {
				e.emit(LevelInfo, "Đã hủy lần gửi")
			} else {
				e.emit(LevelError, resultErr.Error())
			}
		}
	}()
	if err := e.validateContext(ctx); err != nil {
		return err
	}
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	syncCtx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.syncCancel = cancel
	e.mu.Unlock()
	defer func() {
		cancel()
		e.mu.Lock()
		e.syncCancel = nil
		e.mu.Unlock()
	}()
	ctx = syncCtx
	if err := ctx.Err(); err != nil {
		return err
	}

	if key == "" {
		return fmt.Errorf("NodeKey không được để trống")
	}
	statePath, err := stateFilePath(key, "send")
	if err != nil {
		return err
	}
	if err := ensureStateOutside(dir, statePath); err != nil {
		return err
	}
	currentState, err := loadState(statePath)
	if err != nil {
		return err
	}
	current, err := manifest.ScanFiltered(dir, currentState.Manifest, func(name string) bool {
		if strings.EqualFold(name, manifest.FileName) {
			return true
		}
		return shouldSkip != nil && shouldSkip(name)
	})
	if err != nil {
		return err
	}

	newFiles, changedFiles, deletedFiles := manifest.Diff(currentState.Manifest, current)
	files := append(append([]string(nil), newFiles...), changedFiles...)
	if full {
		files = files[:0]
		for name := range current {
			files = append(files, name)
		}
		sort.Strings(files)
	} else if len(newFiles)+len(changedFiles)+len(deletedFiles) == 0 {
		e.emit(LevelInfo, "không có gì để gửi")
		return nil
	}
	if len(current) == 0 {
		return fmt.Errorf("manifest hiện tại rỗng; từ chối gửi gói không thể áp dụng")
	}

	tempDir, err := os.MkdirTemp("", "mirrorcroc-send-*")
	if err != nil {
		return fmt.Errorf("tạo thư mục ZIP tạm: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("xóa ZIP tạm: %w", err))
		}
	}()
	zipPath := filepath.Join(tempDir, "transfer.zip")
	e.emit(LevelProgress, "Đang đóng gói các file đã thay đổi")
	if err := pack.Pack(dir, files, current, zipPath); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	code := fmt.Sprintf("%s-%d", key, currentState.Round)
	e.emit(LevelProgress, fmt.Sprintf("Đang gửi lượt %d", currentState.Round))
	if err := sendWithContext(ctx, e.transport, zipPath, code); err != nil {
		return fmt.Errorf("gửi lượt %d thất bại: %w", currentState.Round, err)
	}
	next, err := advanceState(currentState, current)
	if err != nil {
		return err
	}
	if err := saveState(statePath, next); err != nil {
		return fmt.Errorf("gửi thành công nhưng không lưu được state: %w", err)
	}
	e.emit(LevelInfo, fmt.Sprintf("Đã gửi lượt %d", currentState.Round))
	return nil
}

// StartReceiver chạy vòng lặp nhận và áp dụng các gói.
func (e *Engine) StartReceiver(ctx context.Context, destDir, key string, dryRun bool) error {
	if err := e.validateWorker(ctx, destDir, key, "receive"); err != nil {
		return err
	}
	statePath, err := stateFilePath(key, "receive")
	if err != nil {
		return err
	}
	if err := ensureStateOutside(destDir, statePath); err != nil {
		return err
	}
	child, cancel := context.WithCancel(ctx)
	task := &worker{
		cancel: cancel,
		done:   make(chan struct{}),
		parent: ctx,
		dir:    destDir,
		key:    key,
		dryRun: dryRun,
	}

	e.mu.Lock()
	if e.receiver != nil {
		e.mu.Unlock()
		cancel()
		return fmt.Errorf("receiver đã chạy")
	}
	e.receiver = task
	e.mu.Unlock()

	e.emit(LevelInfo, fmt.Sprintf("Đang chờ nhận vào: %s", destDir))
	go func() {
		err := e.receiveLoop(child, destDir, key, dryRun, statePath)
		if err != nil && child.Err() == nil {
			e.emit(LevelError, err.Error())
		}
		e.mu.Lock()
		if e.receiver == task {
			e.receiver = nil
		}
		e.mu.Unlock()
		e.emit(LevelInfo, "Đã dừng receiver")
		close(task.done)
	}()
	return nil
}

// StopReceiver hủy tiến trình nhận và chờ nó dừng.
func (e *Engine) StopReceiver() error {
	e.mu.RLock()
	task := e.receiver
	e.mu.RUnlock()
	if task == nil {
		return nil
	}
	task.cancel()
	<-task.done
	return nil
}

// RotateKey khởi động lại các tác vụ đang chạy bằng NodeKey mới.
func (e *Engine) RotateKey(newKey string) error {
	if newKey == "" {
		return fmt.Errorf("NodeKey mới không được để trống")
	}
	if _, err := stateFilePath(newKey, "send"); err != nil {
		return err
	}
	e.mu.RLock()
	sender := e.sender
	receiver := e.receiver
	e.mu.RUnlock()
	if sender == nil && receiver == nil {
		return fmt.Errorf("không có sender hoặc receiver đang chạy để xoay key")
	}

	if sender != nil {
		if err := e.StopSender(); err != nil {
			return err
		}
	}
	if receiver != nil {
		if err := e.StopReceiver(); err != nil {
			return err
		}
	}
	if sender != nil {
		if err := e.StartSender(sender.parent, sender.dir, newKey); err != nil {
			return err
		}
	}
	if receiver != nil {
		if err := e.StartReceiver(receiver.parent, receiver.dir, newKey, receiver.dryRun); err != nil {
			return err
		}
	}
	e.emit(LevelInfo, "Đã xoay NodeKey")
	return nil
}

func (e *Engine) receiveLoop(
	ctx context.Context,
	destDir, key string,
	dryRun bool,
	statePath string,
) error {
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		current, err := loadState(statePath)
		if err != nil {
			return err
		}
		err = e.receiveOnce(ctx, destDir, key, dryRun, current, statePath)
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return nil
		}

		var failure *receiveFailure
		if !errors.As(err, &failure) {
			return err
		}
		switch failure.kind {
		case "transport":
			e.emit(LevelWarning, fmt.Sprintf("Chưa nhận được gói, sẽ thử lại: %v", failure.err))
		case "full":
			e.emit(LevelWarning, fmt.Sprintf("cần send --full: %v", failure.err))
		default:
			e.emit(LevelWarning, fmt.Sprintf("Cảnh báo: gói lỗi, bỏ qua: %v", failure.err))
		}
		timer := time.NewTimer(retryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func (e *Engine) receiveOnce(
	ctx context.Context,
	destDir, key string,
	dryRun bool,
	current state,
	statePath string,
) (resultErr error) {
	if err := ensureStateOutside(destDir, statePath); err != nil {
		return err
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("resolve destination directory: %w", err)
	}
	tempRoot, err := filepath.Abs(os.TempDir())
	if err != nil {
		return fmt.Errorf("resolve temporary directory: %w", err)
	}
	if manifest.IsWithin(absDest, tempRoot) {
		return fmt.Errorf("thư mục tạm nằm trong thư mục đích; hãy chọn thư mục đích hẹp hơn")
	}
	tempDir, err := os.MkdirTemp("", "mirrorcroc-receive-*")
	if err != nil {
		return fmt.Errorf("tạo thư mục nhận tạm: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("xóa thư mục nhận tạm: %w", err))
		}
	}()

	receivedDir := filepath.Join(tempDir, "received")
	if err := os.Mkdir(receivedDir, 0700); err != nil {
		return fmt.Errorf("tạo thư mục nhận: %w", err)
	}
	code := fmt.Sprintf("%s-%d", key, current.Round)
	if err := receiveWithContext(ctx, e.transport, code, receivedDir); err != nil {
		return &receiveFailure{kind: "transport", err: err}
	}
	zipPath, err := findReceivedArchive(receivedDir)
	if err != nil {
		return invalidPackage(err)
	}

	extractedDir := filepath.Join(tempDir, "extracted")
	if err := pack.Unpack(zipPath, extractedDir); err != nil {
		return invalidPackage(err)
	}
	newManifest, err := manifest.Load(filepath.Join(extractedDir, manifest.FileName))
	if err != nil {
		return invalidPackage(fmt.Errorf("đọc manifest trong ZIP: %w", err))
	}
	if len(newManifest) == 0 {
		return invalidPackage(fmt.Errorf("manifest trong ZIP rỗng"))
	}
	if err := verifySnapshot(newManifest, extractedDir, destDir); err != nil {
		if errors.Is(err, errNeedFull) {
			return &receiveFailure{kind: "full", err: err}
		}
		return invalidPackage(err)
	}

	if err := pack.UnpackFiltered(zipPath, destDir, func(name string) bool {
		if strings.EqualFold(name, manifest.FileName) {
			return true
		}
		_, listed := newManifest[name]
		return !listed
	}); err != nil {
		return fmt.Errorf("giải nén gói đã xác thực: %w", err)
	}
	if err := receiver.ApplyWithReporter(destDir, newManifest, dryRun, func(relative string) {
		e.emit(LevelInfo, "Sẽ xóa: "+relative)
	}); err != nil {
		return fmt.Errorf("áp dụng manifest: %w", err)
	}
	next, err := advanceState(current, newManifest)
	if err != nil {
		return err
	}
	if err := saveState(statePath, next); err != nil {
		return fmt.Errorf("đã áp dụng gói nhưng không lưu được state: %w", err)
	}
	e.emit(LevelInfo, fmt.Sprintf("Đã nhận lượt %d", current.Round))
	return nil
}

func (e *Engine) validateWorker(ctx context.Context, dir, key, role string) error {
	if err := e.validateContext(ctx); err != nil {
		return err
	}
	if key == "" {
		return fmt.Errorf("NodeKey không được để trống")
	}
	if role == "send" {
		info, err := os.Lstat(dir)
		if err != nil {
			return fmt.Errorf("stat watched directory: %w", err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("watched path is not a real directory: %s", dir)
		}
	}
	statePath, err := stateFilePath(key, role)
	if err != nil {
		return err
	}
	return ensureStateOutside(dir, statePath)
}

func (e *Engine) validateContext(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("context không được để nil")
	}
	if e.transport == nil {
		return fmt.Errorf("transport chưa được cấu hình")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func (e *Engine) emit(level Level, message string) {
	event := Event{Time: time.Now(), Level: level, Message: message}
	e.events <- event
}

func sendWithContext(ctx context.Context, tr transport.Transport, filePath, code string) error {
	if contextual, ok := tr.(transport.ContextTransport); ok {
		return contextual.SendContext(ctx, filePath, code)
	}
	return tr.Send(filePath, code)
}

func receiveWithContext(ctx context.Context, tr transport.Transport, code, destDir string) error {
	if contextual, ok := tr.(transport.ContextTransport); ok {
		return contextual.ReceiveContext(ctx, code, destDir)
	}
	return tr.Receive(code, destDir)
}

func invalidPackage(err error) error {
	return &receiveFailure{kind: "package", err: err}
}

func findReceivedArchive(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("đọc thư mục nhận tạm: %w", err)
	}
	if len(entries) != 1 {
		return "", fmt.Errorf("gói phải chứa đúng một file ZIP, nhận được %d mục", len(entries))
	}
	info, err := entries[0].Info()
	if err != nil {
		return "", fmt.Errorf("đọc thông tin file nhận: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("gói nhận không phải file thường: %s", entries[0].Name())
	}
	return filepath.Join(dir, entries[0].Name()), nil
}

func verifySnapshot(current manifest.Manifest, extractedDir, destDir string) error {
	for name, expected := range current {
		if err := validateSnapshotPath(name); err != nil {
			return fmt.Errorf("đường dẫn manifest không an toàn %q: %w", name, err)
		}
		if expected.Size < 0 || !validSHA256(expected.Hash) {
			return fmt.Errorf("metadata manifest không hợp lệ cho %s", name)
		}
		file, exists, err := regularFile(extractedDir, name)
		if err != nil {
			return fmt.Errorf("file trong gói %s: %w", name, err)
		}
		isPackageFile := exists
		if !exists {
			file, exists, err = regularFile(destDir, name)
			if err != nil {
				return fmt.Errorf("file đích %s: %w", name, err)
			}
		}
		if !exists {
			return fmt.Errorf("%w: thiếu %s", errNeedFull, name)
		}
		size, hash, err := hashFile(file)
		if err != nil {
			return fmt.Errorf("kiểm tra hash %s: %w", name, err)
		}
		if size != expected.Size || hash != expected.Hash {
			if isPackageFile {
				return fmt.Errorf("hash trong gói không khớp manifest: %s", name)
			}
			return fmt.Errorf("%w: file sai nội dung %s", errNeedFull, name)
		}
	}
	return nil
}

func regularFile(root, relative string) (string, bool, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", false, err
	}
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", false, fmt.Errorf("đường dẫn gốc không phải thư mục thật")
	}

	current := root
	components := strings.Split(relative, "/")
	for i, component := range components {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", false, fmt.Errorf("không chấp nhận symlink")
		}
		last := i == len(components)-1
		if last {
			if !info.Mode().IsRegular() {
				return "", false, fmt.Errorf("không phải file thường")
			}
		} else if !info.IsDir() {
			return "", false, nil
		}
	}
	return current, true, nil
}

func validateSnapshotPath(name string) error {
	if name == "" || strings.ContainsAny(name, "\\\x00") ||
		path.IsAbs(name) || filepath.IsAbs(name) ||
		(len(name) >= 2 && isASCIIAlpha(name[0]) && name[1] == ':') {
		return fmt.Errorf("cần đường dẫn tương đối dùng dấu /")
	}
	if path.Clean(name) != name {
		return fmt.Errorf("đường dẫn không chuẩn")
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || component == "." || component == ".." {
			return fmt.Errorf("đường dẫn chứa thành phần không an toàn")
		}
	}
	return nil
}

func isASCIIAlpha(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func validSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func hashFile(filePath string) (int64, string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	size, copyErr := io.Copy(hasher, file)
	closeErr := file.Close()
	if copyErr != nil {
		return 0, "", copyErr
	}
	if closeErr != nil {
		return 0, "", closeErr
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}

func stateFilePath(key, role string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("NodeKey không được để trống")
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("lấy thư mục dữ liệu riêng: %w", err)
	}
	keyHash := sha256.Sum256([]byte(key))
	return filepath.Join(configDir, "mirrorcroc", hex.EncodeToString(keyHash[:]), role, "state.json"), nil
}

func ensureStateOutside(dataDir, statePath string) error {
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return fmt.Errorf("resolve data directory: %w", err)
	}
	absState, err := filepath.Abs(statePath)
	if err != nil {
		return fmt.Errorf("resolve state path: %w", err)
	}
	if manifest.IsWithin(absDir, absState) {
		return fmt.Errorf("state phải nằm ngoài thư mục được đồng bộ")
	}
	return nil
}

func loadState(filePath string) (state, error) {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return state{Round: 1, Manifest: make(manifest.Manifest)}, nil
	}
	if err != nil {
		return state{}, fmt.Errorf("đọc state: %w", err)
	}
	var current state
	if err := json.Unmarshal(data, &current); err != nil {
		return state{}, fmt.Errorf("đọc state JSON: %w", err)
	}
	if current.Round == 0 {
		return state{}, fmt.Errorf("state có lượt không hợp lệ")
	}
	if current.Manifest == nil {
		current.Manifest = make(manifest.Manifest)
	}
	return current, nil
}

func saveState(filePath string, current state) error {
	if current.Round == 0 {
		return fmt.Errorf("không thể lưu lượt 0")
	}
	if current.Manifest == nil {
		current.Manifest = make(manifest.Manifest)
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0700); err != nil {
		return fmt.Errorf("tạo thư mục state: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(filePath), ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("tạo state tạm: %w", err)
	}
	tempPath := temp.Name()
	keepTemp := true
	defer func() {
		if keepTemp {
			os.Remove(tempPath)
		}
	}()
	if err := json.NewEncoder(temp).Encode(current); err != nil {
		temp.Close()
		return fmt.Errorf("ghi state tạm: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync state tạm: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("đóng state tạm: %w", err)
	}
	if err := os.Rename(tempPath, filePath); err != nil {
		return fmt.Errorf("thay state: %w", err)
	}
	keepTemp = false
	return nil
}

func advanceState(current state, next manifest.Manifest) (state, error) {
	if current.Round == ^uint64(0) {
		return state{}, fmt.Errorf("số lượt đã đạt giới hạn")
	}
	return state{Round: current.Round + 1, Manifest: next}, nil
}
