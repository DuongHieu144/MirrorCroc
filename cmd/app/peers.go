package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mirrorcroc/internal/manifest"
	"mirrorcroc/internal/transport"
)

type peer struct {
	Name          string `json:"name"`
	NodeKey       string `json:"node_key"`
	Destination   string `json:"destination"`
	Relay         string `json:"relay,omitempty"`
	RelayPassword string `json:"relay_password,omitempty"`
}

type peersFile struct {
	Peers []peer `json:"peers"`
}

func loadPeers(filePath string) ([]peer, error) {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return []peer{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("đọc peers.json: %w", err)
	}
	var stored peersFile
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("đọc peers.json: %w", err)
	}
	if stored.Peers == nil {
		stored.Peers = []peer{}
	}
	if err := validatePeers(stored.Peers); err != nil {
		return nil, fmt.Errorf("peers.json không hợp lệ: %w", err)
	}
	return stored.Peers, nil
}

func savePeers(filePath string, peers []peer) error {
	if err := validatePeers(peers); err != nil {
		return err
	}
	data, err := json.MarshalIndent(peersFile{Peers: peers}, "", "  ")
	if err != nil {
		return fmt.Errorf("mã hóa peers.json: %w", err)
	}
	return writeConfigFile(filePath, data)
}

func validatePeers(peers []peer) error {
	keys := make(map[string]struct{}, len(peers))
	destinations := make([]string, 0, len(peers))
	for i, item := range peers {
		if strings.TrimSpace(item.Name) == "" ||
			strings.TrimSpace(item.NodeKey) == "" ||
			strings.TrimSpace(item.Destination) == "" {
			return fmt.Errorf("peer %d phải có tên, NodeKey và thư mục đích", i+1)
		}
		if _, exists := keys[item.NodeKey]; exists {
			return fmt.Errorf("NodeKey bị trùng: %s", item.NodeKey)
		}
		keys[item.NodeKey] = struct{}{}
		if item.Relay != "" {
			if err := transport.ValidateRelay(item.Relay); err != nil {
				return fmt.Errorf("relay của peer %s không hợp lệ: %w", item.Name, err)
			}
		}
		destination, err := filepath.Abs(item.Destination)
		if err != nil {
			return fmt.Errorf("peer %d: resolve thư mục đích: %w", i+1, err)
		}
		for _, existing := range destinations {
			if manifest.IsWithin(existing, destination) || manifest.IsWithin(destination, existing) {
				return fmt.Errorf("thư mục đích của peer %s trùng hoặc nằm trong thư mục của peer khác", item.Name)
			}
		}
		destinations = append(destinations, destination)
	}
	return nil
}

func peerRelaySettings(defaultRelay, defaultPassword string, item peer) (string, string) {
	if item.Relay == "" {
		return defaultRelay, defaultPassword
	}
	return item.Relay, item.RelayPassword
}
