package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const DefaultRelay = "croc.schollz.com:9009"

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
type CrocTransport struct {
	mu       sync.RWMutex
	relay    string
	password string
}

// NewCrocTransport tạo transport dùng relay và mật khẩu tùy chọn.
func NewCrocTransport(relay, password string) (*CrocTransport, error) {
	instance := &CrocTransport{}
	if err := instance.ConfigureRelay(relay, password); err != nil {
		return nil, err
	}
	return instance, nil
}

// ConfigureRelay cập nhật relay dùng cho các lệnh croc tiếp theo.
func (c *CrocTransport) ConfigureRelay(relay, password string) error {
	relay = strings.TrimSpace(relay)
	if relay == "" {
		relay = DefaultRelay
	}
	if err := ValidateRelay(relay); err != nil {
		return err
	}
	c.mu.Lock()
	c.relay = relay
	c.password = password
	c.mu.Unlock()
	return nil
}

func (c *CrocTransport) relaySettings() (string, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	relay := c.relay
	if relay == "" {
		relay = DefaultRelay
	}
	return relay, c.password
}

// ValidateRelay chỉ chấp nhận địa chỉ host:port.
func ValidateRelay(relay string) error {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(relay))
	if err != nil || host == "" {
		return fmt.Errorf("relay phải có dạng host:port, ví dụ relay.example.com:9009")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("cổng relay không hợp lệ: %q", portText)
	}
	return nil
}

func (c *CrocTransport) Send(path, code string) error {
	return c.SendContext(context.Background(), path, code)
}

func (c *CrocTransport) SendContext(ctx context.Context, path, code string) error {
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

	relay, password := c.relaySettings()
	args := crocArgs(relay, password, "--disable-clipboard", "--quiet", "--ignore-stdin", "send", absPath)
	cmd := exec.CommandContext(ctx, crocPath, args...)
	hideConsoleWindow(cmd)
	cmd.Env = withTransferEnv(code)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return commandError("croc send", err, commandOutput(stdout.String(), stderr.String()))
	}
	return nil
}

func (c *CrocTransport) Receive(code, destDir string) error {
	return c.ReceiveContext(context.Background(), code, destDir)
}

func (c *CrocTransport) ReceiveContext(ctx context.Context, code, destDir string) error {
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

	relay, password := c.relaySettings()
	args := crocArgs(relay, password, "--disable-clipboard", "--quiet",
		"--yes", "--overwrite", "--out", absDir)
	cmd := exec.CommandContext(ctx, crocPath, args...)
	hideConsoleWindow(cmd)
	cmd.Env = withTransferEnv(code)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return commandError("croc receive", err, commandOutput(stdout.String(), stderr.String()))
	}
	return nil
}

func crocArgs(relay, password string, args ...string) []string {
	result := []string{"--relay", relay}
	if password != "" {
		result = append(result, "--pass", password)
	}
	return append(result, args...)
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

func commandOutput(stdout, stderr string) string {
	return strings.TrimSpace(strings.TrimSpace(stdout) + "\n" + strings.TrimSpace(stderr))
}

func commandError(operation string, err error, output string) error {
	if output = strings.TrimSpace(output); output != "" {
		return fmt.Errorf("%s: %w: %s", operation, err, output)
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
