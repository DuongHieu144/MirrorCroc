package receiver

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"mirrorcroc/internal/manifest"
)

type removal struct {
	path     string
	relative string
	isDir    bool
	depth    int
}

// Apply xóa file ngoài manifest và dọn các thư mục rỗng trong thư mục đích.
func Apply(destDir string, manifestMoi manifest.Manifest, dryRun bool) error {
	return ApplyWithReporter(destDir, manifestMoi, dryRun, func(relative string) {
		fmt.Printf("Sẽ xóa: %s\n", relative)
	})
}

// ApplyWithReporter cho phép caller nhận danh sách xóa dự kiến mà không in màn hình.
func ApplyWithReporter(
	destDir string,
	manifestMoi manifest.Manifest,
	dryRun bool,
	report func(string),
) error {
	if len(manifestMoi) == 0 {
		return fmt.Errorf("từ chối áp dụng manifest rỗng")
	}
	if destDir == "" {
		return fmt.Errorf("thư mục đích không được để trống")
	}

	kept := make(map[string]struct{}, len(manifestMoi))
	for name := range manifestMoi {
		cleaned, err := validateManifestPath(name)
		if err != nil {
			return fmt.Errorf("đường dẫn manifest không an toàn %q: %w", name, err)
		}
		kept[cleaned] = struct{}{}
	}

	root, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("resolve destination directory: %w", err)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return fmt.Errorf("stat destination directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("thư mục đích không phải thư mục thật: %s", destDir)
	}

	var entries []removal
	err = filepath.WalkDir(root, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("quét thư mục đích %s: %w", current, walkErr)
		}
		if current == root {
			return nil
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return fmt.Errorf("lấy đường dẫn tương đối %s: %w", current, err)
		}
		relative = filepath.ToSlash(relative)
		entries = append(entries, removal{
			path:     current,
			relative: relative,
			isDir:    entry.IsDir(),
			depth:    strings.Count(relative, "/"),
		})
		return nil
	})
	if err != nil {
		return err
	}

	directoriesWithKeptFiles := make(map[string]struct{})
	var removals []removal
	for _, entry := range entries {
		if entry.isDir {
			continue
		}
		if _, exists := kept[entry.relative]; exists {
			parent := path.Dir(entry.relative)
			for parent != "." {
				directoriesWithKeptFiles[parent] = struct{}{}
				parent = path.Dir(parent)
			}
			continue
		}
		removals = append(removals, entry)
	}
	for _, entry := range entries {
		if !entry.isDir {
			continue
		}
		if _, hasKeptFile := directoriesWithKeptFiles[entry.relative]; !hasKeptFile {
			removals = append(removals, entry)
		}
	}

	sort.Slice(removals, func(i, j int) bool {
		if removals[i].depth != removals[j].depth {
			return removals[i].depth > removals[j].depth
		}
		return removals[i].relative < removals[j].relative
	})
	for _, entry := range removals {
		if dryRun {
			if report != nil {
				report(entry.relative)
			}
			continue
		}
		if err := os.Remove(entry.path); err != nil {
			return fmt.Errorf("xóa %s: %w", entry.relative, err)
		}
	}
	return nil
}

func validateManifestPath(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\\x00") ||
		path.IsAbs(name) || filepath.IsAbs(name) ||
		(len(name) >= 2 && isASCIIAlpha(name[0]) && name[1] == ':') {
		return "", fmt.Errorf("cần đường dẫn tương đối dùng dấu /")
	}
	if path.Clean(name) != name {
		return "", fmt.Errorf("đường dẫn không chuẩn")
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || component == "." || component == ".." {
			return "", fmt.Errorf("đường dẫn chứa thành phần không an toàn")
		}
	}
	return name, nil
}

func isASCIIAlpha(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}
