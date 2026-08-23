package quic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNodeIDPersistsInConfiguredDataDirectory(t *testing.T) {
	t.Setenv("TURBO_NODE_ID", "")
	dataDir := t.TempDir()
	t.Setenv(nodeDataDirEnv, dataDir)

	first, err := getNodeID()
	if err != nil {
		t.Fatalf("first getNodeID: %v", err)
	}
	second, err := getNodeID()
	if err != nil {
		t.Fatalf("second getNodeID: %v", err)
	}

	if first != second {
		t.Fatalf("node identity changed: first %q, second %q", first, second)
	}
	if !strings.HasPrefix(first, "node-") || len(first) != len("node-")+32 {
		t.Fatalf("unexpected generated node identity %q", first)
	}

	stored, err := os.ReadFile(filepath.Join(dataDir, nodeIDFileName))
	if err != nil {
		t.Fatalf("read persisted identity: %v", err)
	}
	if strings.TrimSpace(string(stored)) != first {
		t.Fatalf("stored identity = %q, want %q", strings.TrimSpace(string(stored)), first)
	}
}

func TestNodeIDIsUniqueAcrossDataDirectories(t *testing.T) {
	t.Setenv("TURBO_NODE_ID", "")
	t.Setenv(nodeDataDirEnv, t.TempDir())
	first, err := getNodeID()
	if err != nil {
		t.Fatalf("first getNodeID: %v", err)
	}

	t.Setenv(nodeDataDirEnv, t.TempDir())
	second, err := getNodeID()
	if err != nil {
		t.Fatalf("second getNodeID: %v", err)
	}

	if first == second {
		t.Fatalf("independent data directories generated the same identity %q", first)
	}
}

func TestExplicitNodeIDOverridesDataDirectory(t *testing.T) {
	t.Setenv("TURBO_NODE_ID", "manual-identity")
	t.Setenv(nodeDataDirEnv, t.TempDir())

	got, err := getNodeID()
	if err != nil {
		t.Fatalf("getNodeID: %v", err)
	}
	if got != "node-manual-identity" {
		t.Fatalf("getNodeID = %q, want %q", got, "node-manual-identity")
	}
}

func TestEmptyPersistedNodeIDFails(t *testing.T) {
	t.Setenv("TURBO_NODE_ID", "")
	dataDir := t.TempDir()
	t.Setenv(nodeDataDirEnv, dataDir)

	if err := os.WriteFile(filepath.Join(dataDir, nodeIDFileName), []byte(" \n"), 0600); err != nil {
		t.Fatalf("write empty identity: %v", err)
	}

	if _, err := getNodeID(); err == nil {
		t.Fatal("getNodeID succeeded with an empty persisted identity")
	}
}
