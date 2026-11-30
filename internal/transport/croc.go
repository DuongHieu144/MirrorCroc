package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const relayAddress = "croc.schollz.com:9009"

// Transport mô tả thao tác gửi và nhận dữ liệu.
type Transport interface {
	Send(path, code string) error
	Receive(code, destDir string) error
}

// ContextTransport hỗ trợ dừng tiến trình croc qua context.
type ContextTransport interface {
	SendContext(ctx context.Context, path, code string) error
	ReceiveContext(ctx context.Context, code, destDir string) error
}

// CrocTransport ưu tiên croc cạnh ứng dụng, sau đó tìm croc trên PATH.
type CrocTransport struct{}

func (CrocTransport) Send(path, code string) error {
	return (CrocTransport{}).SendContext(context.Background(), path, code)
}

func (CrocTransport) SendContext(ctx context.Context, path, code string) error {
	if path == "" {
		return fmt.Errorf("send path must not be empty")
	}
	if code == "" {
		return fmt.Errorf("transfer code must not be empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve send path: %w", err)
	}
	crocPath, err := resolveCrocExecutable()
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, crocPath,
		"--relay", relayAddress,
		"--disable-clipboard", "--quiet", "--ignore-stdin",
		"send", absPath,
	)
	cmd.Env = withTransferEnv(code)
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("croc send", err, stderr.String())
	}
	return nil
}

func (CrocTransport) Receive(code, destDir string) error {
	return (CrocTransport{}).ReceiveContext(context.Background(), code, destDir)
}

func (CrocTransport) ReceiveContext(ctx context.Context, code, destDir string) error {
	if code == "" {
		return fmt.Errorf("transfer code must not be empty")
	}
	if destDir == "" {
		return fmt.Errorf("receive directory must not be empty")
	}
	absDir, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("resolve receive directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0755); err != nil {
		return fmt.Errorf("create receive directory: %w", err)
	}
	crocPath, err := resolveCrocExecutable()
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, crocPath,
		"--relay", relayAddress,
		"--disable-clipboard", "--quiet",
		"--yes", "--overwrite", "--out", absDir,
	)
	cmd.Env = withTransferEnv(code)
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("croc receive", err, stderr.String())
	}
	return nil
}

func resolveCrocExecutable() (string, error) {
	executablePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve application executable: %w", err)
	}
	return resolveCrocExecutableFor(executablePath, runtime.GOOS, exec.LookPath)
}

func resolveCrocExecutableFor(
	executablePath, goos string,
	lookPath func(string) (string, error),
) (string, error) {
	if executablePath != "" {
		name := "croc"
		if goos == "windows" {
			name += ".exe"
		}
		bundledPath := filepath.Join(filepath.Dir(executablePath), name)
		info, err := os.Stat(bundledPath)
		if err == nil {
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("bundled croc is not a regular file: %s", bundledPath)
			}
			if goos != "windows" && info.Mode().Perm()&0111 == 0 {
				return "", fmt.Errorf("bundled croc is not executable: %s", bundledPath)
			}
			return bundledPath, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect bundled croc: %w", err)
		}
	}

	path, err := lookPath("croc")
	if err != nil {
		return "", fmt.Errorf("croc not found beside the app or on PATH: %w", err)
	}
	return path, nil
}

func commandError(operation string, err error, stderr string) error {
	if stderr = strings.TrimSpace(stderr); stderr != "" {
		return fmt.Errorf("%s: %w: %s", operation, err, stderr)
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func withTransferEnv(code string) []string {
	env := os.Environ()
	filtered := env[:0]
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, "CROC_SECRET") &&
			!strings.EqualFold(key, "CROC_NO_UPDATE_CHECK") {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, "CROC_SECRET="+code, "CROC_NO_UPDATE_CHECK=1")
}
