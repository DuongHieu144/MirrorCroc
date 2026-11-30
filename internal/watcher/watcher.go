package watcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	defaultDebounce          = 3 * time.Second
	defaultRescanInterval    = 60 * time.Second
	defaultStabilityInterval = 500 * time.Millisecond
)

type Config struct {
	Debounce          time.Duration
	RescanInterval    time.Duration
	StabilityInterval time.Duration
	OnWarning         func(error)
}

func DefaultConfig() Config {
	return Config{
		Debounce:          defaultDebounce,
		RescanInterval:    defaultRescanInterval,
		StabilityInterval: defaultStabilityInterval,
	}
}

// IsIgnoredPath nhận diện file tạm cần bỏ qua trong watcher và manifest auto.
func IsIgnoredPath(name string) bool {
	name = strings.ReplaceAll(name, "\\", "/")
	base := name
	if index := strings.LastIndexByte(base, '/'); index >= 0 {
		base = base[index+1:]
	}
	lower := strings.ToLower(base)
	return strings.HasPrefix(base, "~$") ||
		strings.HasSuffix(lower, ".tmp") ||
		strings.HasSuffix(lower, ".part") ||
		strings.HasSuffix(lower, ".crdownload")
}

func Run(ctx context.Context, root string, onChange func() error) error {
	return RunWithConfig(ctx, root, DefaultConfig(), onChange)
}

// RunWithConfig chạy watcher; cấu hình riêng giúp kiểm thử các khoảng thời gian.
func RunWithConfig(ctx context.Context, root string, config Config, onChange func() error) error {
	if onChange == nil {
		return fmt.Errorf("callback không được để trống")
	}
	if config.Debounce <= 0 || config.RescanInterval <= 0 || config.StabilityInterval <= 0 {
		return fmt.Errorf("các khoảng thời gian watcher phải lớn hơn 0")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve watched directory: %w", err)
	}
	info, err := os.Lstat(absRoot)
	if err != nil {
		return fmt.Errorf("stat watched directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("watched path is not a real directory: %s", root)
	}

	fsWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create filesystem watcher: %w", err)
	}
	defer fsWatcher.Close()

	watchedDirs := make(map[string]struct{})
	if err := refreshWatches(fsWatcher, absRoot, watchedDirs, config.OnWarning); err != nil {
		return err
	}
	pending, err := collectFiles(absRoot)
	if err != nil {
		return err
	}

	var debounceTimer *time.Timer
	var debounceChannel <-chan time.Time
	resetDebounce := func() {
		if debounceTimer == nil {
			debounceTimer = time.NewTimer(config.Debounce)
		} else {
			if !debounceTimer.Stop() {
				select {
				case <-debounceTimer.C:
				default:
				}
			}
			debounceTimer.Reset(config.Debounce)
		}
		debounceChannel = debounceTimer.C
	}
	defer func() {
		if debounceTimer != nil {
			debounceTimer.Stop()
		}
	}()
	if len(pending) > 0 {
		resetDebounce()
	}

	rescanTicker := time.NewTicker(config.RescanInterval)
	defer rescanTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-fsWatcher.Events:
			if !ok {
				return fmt.Errorf("filesystem watcher event channel closed")
			}
			eventPath, err := filepath.Abs(event.Name)
			if err != nil {
				return fmt.Errorf("resolve filesystem event path: %w", err)
			}
			if !withinRoot(absRoot, eventPath) {
				continue
			}
			if info, err := os.Lstat(eventPath); err == nil && info.IsDir() {
				if err := refreshWatches(fsWatcher, absRoot, watchedDirs, config.OnWarning); err != nil {
					return err
				}
				pending, err = collectFiles(absRoot)
				if err != nil {
					return err
				}
				resetDebounce()
				continue
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("inspect filesystem event %s: %w", eventPath, err)
			}
			if IsIgnoredPath(eventPath) {
				continue
			}
			pending[eventPath] = struct{}{}
			resetDebounce()
		case err, ok := <-fsWatcher.Errors:
			if !ok {
				return fmt.Errorf("filesystem watcher error channel closed")
			}
			if config.OnWarning == nil {
				return fmt.Errorf("filesystem watcher error: %w", err)
			}
			config.OnWarning(fmt.Errorf("watcher cần quét lại: %w", err))
			if err := refreshWatches(fsWatcher, absRoot, watchedDirs, config.OnWarning); err != nil {
				return err
			}
			pending, err = collectFiles(absRoot)
			if err != nil {
				return err
			}
			resetDebounce()
		case <-rescanTicker.C:
			if err := refreshWatches(fsWatcher, absRoot, watchedDirs, config.OnWarning); err != nil {
				return err
			}
			pending, err = collectFiles(absRoot)
			if err != nil {
				return err
			}
			resetDebounce()
		case <-debounceChannel:
			debounceChannel = nil
			if err := waitUntilStable(ctx, pending, config.StabilityInterval); err != nil {
				if errors.Is(err, context.Canceled) {
					return nil
				}
				return err
			}
			pending = make(map[string]struct{})
			if err := onChange(); err != nil {
				if config.OnWarning == nil {
					return err
				}
				config.OnWarning(err)
			}
		}
	}
}

func refreshWatches(
	fsWatcher *fsnotify.Watcher,
	root string,
	watched map[string]struct{},
	onWarning func(error),
) error {
	present := make(map[string]struct{})
	err := filepath.WalkDir(root, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk watched directory %s: %w", current, walkErr)
		}
		if !entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("read watched directory info %s: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return filepath.SkipDir
		}
		present[current] = struct{}{}
		if _, exists := watched[current]; !exists {
			if err := fsWatcher.Add(current); err != nil {
				return fmt.Errorf("watch directory %s: %w", current, err)
			}
			watched[current] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for dir := range watched {
		if _, exists := present[dir]; exists {
			continue
		}
		if err := fsWatcher.Remove(dir); err != nil {
			if onWarning == nil {
				return fmt.Errorf("remove watch for %s: %w", dir, err)
			}
			onWarning(fmt.Errorf("gỡ watcher %s: %w", dir, err))
		}
		delete(watched, dir)
	}
	return nil
}

func collectFiles(root string) (map[string]struct{}, error) {
	files := make(map[string]struct{})
	err := filepath.WalkDir(root, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("scan watched path %s: %w", current, walkErr)
		}
		if entry.IsDir() {
			return nil
		}
		if IsIgnoredPath(current) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("read watched file info %s: %w", current, err)
		}
		if info.Mode().IsRegular() {
			files[current] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

type fileState struct {
	size  int64
	mtime int64
}

func waitUntilStable(ctx context.Context, files map[string]struct{}, interval time.Duration) error {
	previous := make(map[string]fileState, len(files))
	for {
		stable := true
		for filePath := range files {
			info, err := os.Lstat(filePath)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return fmt.Errorf("inspect changed file %s: %w", filePath, err)
			}
			if !info.Mode().IsRegular() {
				continue
			}
			current := fileState{size: info.Size(), mtime: info.ModTime().UnixNano()}
			if old, exists := previous[filePath]; !exists || old != current {
				previous[filePath] = current
				stable = false
			}
		}
		if stable {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func withinRoot(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && relative != ".." &&
		!filepath.IsAbs(relative) &&
		!strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}
