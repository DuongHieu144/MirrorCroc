package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"mirrorcroc/internal/transport"
)

type settings struct {
	Directory     string `json:"directory"`
	NodeKey       string `json:"node_key"`
	Relay         string `json:"relay"`
	RelayPassword string `json:"relay_password,omitempty"`
}

func settingsFilePath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("lấy thư mục cấu hình người dùng: %w", err)
	}
	return filepath.Join(configDir, "mirrorcroc", "gui.json"), nil
}

func loadSettings(filePath string) (settings, error) {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		key, err := newNodeKey()
		if err != nil {
			return settings{}, err
		}
		initial := settings{NodeKey: key, Relay: transport.DefaultRelay}
		if err := saveSettings(filePath, initial); err != nil {
			return settings{}, err
		}
		return initial, nil
	}
	if err != nil {
		return settings{}, fmt.Errorf("đọc cấu hình: %w", err)
	}

	var current settings
	if err := json.Unmarshal(data, &current); err != nil {
		return settings{}, fmt.Errorf("đọc cấu hình JSON: %w", err)
	}
	changed := false
	if current.Relay == "" {
		current.Relay = transport.DefaultRelay
		changed = true
	}
	if err := transport.ValidateRelay(current.Relay); err != nil {
		return settings{}, fmt.Errorf("relay trong cấu hình không hợp lệ: %w", err)
	}
	if current.NodeKey == "" {
		key, err := newNodeKey()
		if err != nil {
			return settings{}, err
		}
		current.NodeKey = key
		changed = true
	}
	if changed {
		if err := saveSettings(filePath, current); err != nil {
			return settings{}, err
		}
	}
	return current, nil
}

func saveSettings(filePath string, value settings) (resultErr error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("mã hóa cấu hình: %w", err)
	}
	return writeConfigFile(filePath, data)
}

func writeConfigFile(filePath string, data []byte) (resultErr error) {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("tạo thư mục cấu hình: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("tạo file cấu hình tạm: %w", err)
	}
	tempPath := temp.Name()
	defer func() {
		if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, fmt.Errorf("xóa file cấu hình tạm: %w", err))
		}
	}()
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("đặt quyền file cấu hình: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("ghi cấu hình tạm: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("đồng bộ cấu hình tạm: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("đóng cấu hình tạm: %w", err)
	}
	if err := os.Rename(tempPath, filePath); err != nil {
		return fmt.Errorf("lưu cấu hình: %w", err)
	}
	return nil
}
