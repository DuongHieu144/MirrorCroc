package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const FileName = "manifest.json"

// Entry lưu metadata và hash của một file.
type Entry struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
	Hash  string `json:"hash"`
}

type Manifest map[string]Entry

// Scan quét file thường bên dưới root và tái sử dụng hash cũ khi metadata khớp.
func Scan(root string, previous Manifest) (Manifest, error) {
	return ScanFiltered(root, previous, nil)
}

// ScanFiltered quét file, bỏ qua đường dẫn mà shouldSkip nhận diện.
func ScanFiltered(root string, previous Manifest, shouldSkip func(string) bool) (Manifest, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve scan directory: %w", err)
	}
	rootInfo, err := os.Lstat(absRoot)
	if err != nil {
		return nil, fmt.Errorf("stat scan directory: %w", err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("scan path is not a directory: %s", root)
	}

	current := make(Manifest)
	err = filepath.WalkDir(absRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk %s: %w", path, walkErr)
		}
		if entry.IsDir() {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("read file info %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		relativePath, err := filepath.Rel(absRoot, path)
		if err != nil {
			return fmt.Errorf("make relative path for %s: %w", path, err)
		}
		relativePath = filepath.ToSlash(relativePath)
		if shouldSkip != nil && shouldSkip(relativePath) {
			return nil
		}
		mtime := info.ModTime().UnixNano()

		if old, ok := previous[relativePath]; ok &&
			old.Size == info.Size() && old.MTime == mtime && old.Hash != "" {
			current[relativePath] = old
			return nil
		}

		hash, err := hashFile(path)
		if err != nil {
			return err
		}
		current[relativePath] = Entry{
			Size:  info.Size(),
			MTime: mtime,
			Hash:  hash,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return current, nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open file for hashing %s: %w", path, err)
	}

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		file.Close()
		return "", fmt.Errorf("hash file %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close hashed file %s: %w", path, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Diff trả về lần lượt các file mới, thay đổi và đã bị xóa.
func Diff(previous, current Manifest) (newFiles, changedFiles, deletedFiles []string) {
	for path, entry := range current {
		old, exists := previous[path]
		if !exists {
			newFiles = append(newFiles, path)
		} else if old != entry {
			changedFiles = append(changedFiles, path)
		}
	}
	for path := range previous {
		if _, exists := current[path]; !exists {
			deletedFiles = append(deletedFiles, path)
		}
	}
	sort.Strings(newFiles)
	sort.Strings(changedFiles)
	sort.Strings(deletedFiles)
	return newFiles, changedFiles, deletedFiles
}

func Load(path string) (Manifest, error) {
	if path == "" {
		return nil, fmt.Errorf("manifest path must not be empty")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}

	var result Manifest
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	if result == nil {
		result = make(Manifest)
	}
	return result, nil
}

// Save ghi manifest vào file tạm cùng thư mục rồi đổi tên để tránh file dở dang.
func Save(path string, value Manifest) error {
	if path == "" {
		return fmt.Errorf("manifest path must not be empty")
	}
	if value == nil {
		value = make(Manifest)
	}

	temp, err := os.CreateTemp(filepath.Dir(path), ".manifest-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary manifest: %w", err)
	}
	tempPath := temp.Name()
	renamed := false
	defer func() {
		if !renamed {
			os.Remove(tempPath)
		}
	}()

	if err := json.NewEncoder(temp).Encode(value); err != nil {
		temp.Close()
		return fmt.Errorf("encode manifest: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary manifest: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary manifest: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace manifest: %w", err)
	}
	renamed = true
	return nil
}

// IsWithin kiểm tra path có nằm trong hoặc trùng với root hay không.
func IsWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(relative) || relative == ".." {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}
