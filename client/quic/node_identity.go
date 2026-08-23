package quic

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	nodeIDFileName = "node_id"
	nodeDataDirEnv = "TURBO_NODE_DATA_DIR"
)

func announceNode() error {
	nodeID, err := getNodeID()
	if err != nil {
		return err
	}
	return SendMessage(&Message{Type: "hello", ID: nodeID})
}

func NodeID() (string, error) {
	return getNodeID()
}

func getNodeID() (string, error) {
	if id := strings.TrimSpace(os.Getenv("TURBO_NODE_ID")); id != "" {
		return normalizeNodeID(id), nil
	}

	if dataDir := strings.TrimSpace(os.Getenv(nodeDataDirEnv)); dataDir != "" {
		return loadOrCreateNodeID(filepath.Join(dataDir, nodeIDFileName))
	}

	if machineID, err := machineID(); err == nil && strings.TrimSpace(machineID) != "" {
		return nodeIDFromMachineID(machineID), nil
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	turboDir := filepath.Join(configDir, "Turbo")
	return loadOrCreateNodeID(filepath.Join(turboDir, nodeIDFileName))
}

func loadOrCreateNodeID(path string) (string, error) {
	id, err := readNodeID(path)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	id, err = newNodeID()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", fmt.Errorf("create node identity directory: %w", err)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, fs.ErrExist) {
		return readNodeID(path)
	}
	if err != nil {
		return "", fmt.Errorf("create node identity: %w", err)
	}

	if _, err := file.WriteString(id + "\n"); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write node identity: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("sync node identity: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close node identity: %w", err)
	}
	return id, nil
}

func readNodeID(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	id := normalizeNodeID(string(data))
	if id == "" {
		return "", fmt.Errorf("node identity file %s is empty", path)
	}
	return id, nil
}

func nodeIDFromMachineID(machineID string) string {
	sum := sha256.Sum256([]byte("turbo-node-id:v1:" + strings.TrimSpace(machineID)))
	return "node-" + hex.EncodeToString(sum[:16])
}

func newNodeID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "node-" + hex.EncodeToString(raw[:]), nil
}

func normalizeNodeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "node-") {
		return id
	}
	return fmt.Sprintf("node-%s", id)
}
