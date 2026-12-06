package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"mirrorcroc/internal/manifest"
	"mirrorcroc/internal/pack"
	"mirrorcroc/internal/receiver"
	"mirrorcroc/internal/transport"
)

func runLegacy(args []string) error {
	switch args[0] {
	case "test-send":
		if len(args) != 3 {
			return usage()
		}
		return (&transport.CrocTransport{}).Send(args[1], args[2])
	case "test-recv":
		if len(args) != 3 {
			return usage()
		}
		return (&transport.CrocTransport{}).Receive(args[1], args[2])
	case "diff":
		if len(args) != 2 {
			return usage()
		}
		return runDiff(args[1])
	case "test-pack":
		if len(args) < 4 {
			return usage()
		}
		return runPack(args[1], args[2], args[3:])
	case "test-apply":
		if len(args) != 3 && len(args) != 4 {
			return usage()
		}
		dryRun := len(args) == 4 && args[3] == "--dry-run"
		if len(args) == 4 && !dryRun {
			return usage()
		}
		return runApply(args[1], args[2], dryRun)
	default:
		return usage()
	}
}

func runApply(destDir, manifestPath string, dryRun bool) error {
	current, err := manifest.Load(manifestPath)
	if err != nil {
		return err
	}
	return receiver.Apply(destDir, current, dryRun)
}

func runPack(root, outZip string, files []string) error {
	current, err := manifest.Scan(root, nil)
	if err != nil {
		return err
	}
	if err := pack.Pack(root, files, current, outZip); err != nil {
		return err
	}
	fmt.Printf("Đã tạo ZIP: %s\n", outZip)
	return nil
}

func runDiff(root string) error {
	manifestPath, err := filepath.Abs(manifest.FileName)
	if err != nil {
		return fmt.Errorf("resolve manifest path: %w", err)
	}
	previous, err := manifest.Load(manifestPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		previous = make(manifest.Manifest)
	}

	current, err := manifest.Scan(root, previous)
	if err != nil {
		return err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve scan directory: %w", err)
	}
	if manifest.IsWithin(absRoot, manifestPath) {
		relativeState, err := filepath.Rel(absRoot, manifestPath)
		if err != nil {
			return fmt.Errorf("make manifest path relative: %w", err)
		}
		delete(current, filepath.ToSlash(relativeState))
	}

	newFiles, changedFiles, deletedFiles := manifest.Diff(previous, current)
	if err := manifest.Save(manifestPath, current); err != nil {
		return err
	}
	printFiles("Mới", newFiles)
	printFiles("Đổi", changedFiles)
	printFiles("Xóa", deletedFiles)
	return nil
}

func printFiles(label string, files []string) {
	fmt.Printf("%s:\n", label)
	if len(files) == 0 {
		fmt.Println("  (không có)")
		return
	}
	for _, path := range files {
		fmt.Printf("  %s\n", path)
	}
}
