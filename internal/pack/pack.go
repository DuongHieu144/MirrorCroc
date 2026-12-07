package pack

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"mirrorcroc/internal/manifest"
)

// Pack tạo ZIP gồm các file được chọn và manifest đầy đủ.
func Pack(root string, files []string, full manifest.Manifest, outZip string) error {
	if root == "" || outZip == "" {
		return fmt.Errorf("thư mục nguồn và file ZIP không được để trống")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve source directory: %w", err)
	}
	absRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return fmt.Errorf("resolve source directory symlinks: %w", err)
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return fmt.Errorf("stat source directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("source path is not a directory: %s", root)
	}

	selected := make(map[string]string, len(files))
	for _, name := range files {
		rel, err := cleanArchivePath(name)
		if err != nil {
			return fmt.Errorf("invalid file path %q: %w", name, err)
		}
		if strings.EqualFold(rel, manifest.FileName) {
			return fmt.Errorf("%q is reserved for the full manifest", manifest.FileName)
		}
		if _, exists := selected[rel]; exists {
			return fmt.Errorf("duplicate file path: %s", rel)
		}
		if _, exists := full[rel]; !exists {
			return fmt.Errorf("file is not present in the full manifest: %s", rel)
		}

		source, err := sourceFile(absRoot, rel)
		if err != nil {
			return err
		}
		selected[rel] = source
	}
	for name := range full {
		rel, err := cleanArchivePath(name)
		if err != nil || rel != name || strings.EqualFold(rel, manifest.FileName) {
			return fmt.Errorf("invalid path in full manifest: %q", name)
		}
	}

	manifestJSON, err := json.Marshal(full)
	if err != nil {
		return fmt.Errorf("encode full manifest: %w", err)
	}
	absZip, err := filepath.Abs(outZip)
	if err != nil {
		return fmt.Errorf("resolve output ZIP path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absZip), 0755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(absZip), ".pack-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary ZIP: %w", err)
	}
	tempPath := temp.Name()
	keepTemp := true
	defer func() {
		if keepTemp {
			os.Remove(tempPath)
		}
	}()

	writer := zip.NewWriter(temp)
	names := make([]string, 0, len(selected))
	for name := range selected {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			writer.Close()
			temp.Close()
			return fmt.Errorf("create ZIP entry %s: %w", name, err)
		}
		file, err := os.Open(selected[name])
		if err != nil {
			writer.Close()
			temp.Close()
			return fmt.Errorf("open source file %s: %w", name, err)
		}
		_, copyErr := io.Copy(entry, file)
		closeErr := file.Close()
		if copyErr != nil {
			writer.Close()
			temp.Close()
			return fmt.Errorf("write ZIP entry %s: %w", name, copyErr)
		}
		if closeErr != nil {
			writer.Close()
			temp.Close()
			return fmt.Errorf("close source file %s: %w", name, closeErr)
		}
	}
	entry, err := writer.Create(manifest.FileName)
	if err != nil {
		writer.Close()
		temp.Close()
		return fmt.Errorf("create manifest ZIP entry: %w", err)
	}
	if _, err := entry.Write(manifestJSON); err != nil {
		writer.Close()
		temp.Close()
		return fmt.Errorf("write manifest ZIP entry: %w", err)
	}
	if err := writer.Close(); err != nil {
		temp.Close()
		return fmt.Errorf("finish ZIP: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync ZIP: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close ZIP: %w", err)
	}
	if err := os.Remove(absZip); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("replace output ZIP: %w", err)
	}
	if err := os.Rename(tempPath, absZip); err != nil {
		return fmt.Errorf("save output ZIP: %w", err)
	}
	keepTemp = false
	return nil
}

// Unpack xác thực toàn bộ archive, giải nén tạm rồi chuyển nội dung vào đích.
func Unpack(zipPath, destDir string) error {
	return UnpackFiltered(zipPath, destDir, nil)
}

// UnpackFiltered xác thực toàn archive nhưng bỏ qua các mục bị bộ lọc chọn.
func UnpackFiltered(zipPath, destDir string, skip func(string) bool) error {
	if zipPath == "" || destDir == "" {
		return fmt.Errorf("file ZIP và thư mục đích không được để trống")
	}
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open ZIP: %w", err)
	}
	defer reader.Close()

	entries := make([]zipEntry, 0, len(reader.File))
	seen := make(map[string]bool, len(reader.File))
	for _, file := range reader.File {
		name, isDir, err := validateZipEntry(file)
		if err != nil {
			return err
		}
		if seen[name] {
			return fmt.Errorf("duplicate ZIP entry: %s", name)
		}
		seen[name] = true
		entries = append(entries, zipEntry{file: file, name: name, isDir: isDir})
	}

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("resolve destination directory: %w", err)
	}
	if err := os.MkdirAll(absDest, 0755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}
	destInfo, err := os.Lstat(absDest)
	if err != nil {
		return fmt.Errorf("stat destination directory: %w", err)
	}
	if !destInfo.IsDir() || destInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("destination is not a real directory: %s", absDest)
	}
	tempDir, err := os.MkdirTemp(filepath.Dir(absDest), ".unpack-*")
	if err != nil {
		return fmt.Errorf("create temporary extraction directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	for _, entry := range entries {
		if err := extractEntry(tempDir, entry); err != nil {
			return err
		}
	}
	for _, entry := range entries {
		if skip != nil && skip(entry.name) {
			continue
		}
		if err := checkDestinationEntry(absDest, entry.name, entry.isDir); err != nil {
			return err
		}
	}
	if err := moveExtracted(tempDir, absDest, skip); err != nil {
		return err
	}
	return nil
}

type zipEntry struct {
	file  *zip.File
	name  string
	isDir bool
}

func validateZipEntry(file *zip.File) (string, bool, error) {
	name := file.Name
	isDir := strings.HasSuffix(name, "/") || file.FileInfo().IsDir()
	cleaned, err := cleanArchivePath(name)
	if err != nil {
		return "", false, fmt.Errorf("unsafe ZIP entry %q: %w", name, err)
	}
	if file.Mode()&os.ModeSymlink != 0 {
		return "", false, fmt.Errorf("symlink ZIP entry is not allowed: %s", name)
	}
	if isDir {
		if !file.FileInfo().IsDir() && !strings.HasSuffix(name, "/") {
			return "", false, fmt.Errorf("invalid directory ZIP entry: %s", name)
		}
	} else if !file.Mode().IsRegular() {
		return "", false, fmt.Errorf("non-regular ZIP entry is not allowed: %s", name)
	}
	return cleaned, isDir, nil
}

func cleanArchivePath(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\\x00") ||
		path.IsAbs(name) || (len(name) >= 2 && isASCIIAlpha(name[0]) && name[1] == ':') {
		return "", fmt.Errorf("path must be a non-empty relative slash path")
	}
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return "", fmt.Errorf("root entry is not allowed")
	}
	for _, component := range strings.Split(trimmed, "/") {
		if component == "" || component == "." || component == ".." {
			return "", fmt.Errorf("path contains an unsafe component")
		}
	}
	if path.Clean(trimmed) != trimmed {
		return "", fmt.Errorf("path is not canonical")
	}
	return trimmed, nil
}

func isASCIIAlpha(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func sourceFile(root, rel string) (string, error) {
	current := root
	for _, component := range strings.Split(rel, "/") {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return "", fmt.Errorf("stat source file %s: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("source path contains symlink: %s", rel)
		}
		if current != filepath.Join(root, filepath.FromSlash(rel)) && !info.IsDir() {
			return "", fmt.Errorf("source path component is not a directory: %s", rel)
		}
		if current == filepath.Join(root, filepath.FromSlash(rel)) && !info.Mode().IsRegular() {
			return "", fmt.Errorf("source is not a regular file: %s", rel)
		}
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

func extractEntry(root string, entry zipEntry) error {
	target := filepath.Join(root, filepath.FromSlash(entry.name))
	if entry.isDir {
		if err := os.MkdirAll(target, 0755); err != nil {
			return fmt.Errorf("create staged directory %s: %w", entry.name, err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return fmt.Errorf("create staged parent for %s: %w", entry.name, err)
	}
	output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("create staged file %s: %w", entry.name, err)
	}
	input, err := entry.file.Open()
	if err != nil {
		output.Close()
		return fmt.Errorf("open ZIP entry %s: %w", entry.name, err)
	}
	_, copyErr := io.Copy(output, input)
	inputErr := input.Close()
	outputErr := output.Close()
	if copyErr != nil {
		return fmt.Errorf("extract ZIP entry %s: %w", entry.name, copyErr)
	}
	if inputErr != nil {
		return fmt.Errorf("close ZIP entry %s: %w", entry.name, inputErr)
	}
	if outputErr != nil {
		return fmt.Errorf("close staged file %s: %w", entry.name, outputErr)
	}
	return nil
}

func checkDestinationEntry(root, rel string, isDir bool) error {
	current := root
	components := strings.Split(rel, "/")
	for i, component := range components {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect destination path %s: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("destination path contains symlink: %s", rel)
		}
		last := i == len(components)-1
		if !last || isDir {
			if !info.IsDir() {
				return fmt.Errorf("destination path conflicts with a file: %s", rel)
			}
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("destination is not a regular file: %s", rel)
		}
	}
	return nil
}

func moveExtracted(source, dest string, skip func(string) bool) error {
	return filepath.WalkDir(source, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk staged files: %w", walkErr)
		}
		if current == source {
			return nil
		}
		rel, err := filepath.Rel(source, current)
		if err != nil {
			return fmt.Errorf("make staged path relative: %w", err)
		}
		relative := filepath.ToSlash(rel)
		if skip != nil && skip(relative) {
			return nil
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return fmt.Errorf("create destination directory %s: %w", rel, err)
			}
			return nil
		}
		// A filter may omit directory entries while retaining files below them.
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return fmt.Errorf("create destination parent for %s: %w", rel, err)
		}
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("replace destination file %s: %w", rel, err)
		}
		if err := os.Rename(current, target); err != nil {
			return fmt.Errorf("move file into destination %s: %w", rel, err)
		}
		return nil
	})
}
