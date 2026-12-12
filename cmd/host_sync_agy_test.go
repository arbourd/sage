package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncHostConfigsSyncsGeminiAgentsAndSanitizesMCP(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("SAGE_HOSTNAME", "testhost")
	t.Setenv("SAGE_GEMINI_PLUGIN", "sage-agents")

	agentsDir := filepath.Join(fakeHome, ".agents")
	if err := os.MkdirAll(filepath.Join(agentsDir, "gemini", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(agentsDir, "mcp"), 0o755); err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(fakeHome, ".gemini", "config", "plugins", "sage-agents")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}

	reviewerBody := "---\nname: reviewer\nsubagent: true\n---\nReview body\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "gemini", "agents", "reviewer.md"), []byte(reviewerBody), 0o644); err != nil {
		t.Fatal(err)
	}
	mcpSrc := `{"mcpServers":{"example":{"type":"http","timeout":180000,"url":"http://127.0.0.1:8099/mcp"}}}`
	if err := os.WriteFile(filepath.Join(agentsDir, "mcp", "testhost.json"), []byte(mcpSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := syncHostHarnesses(agentsDir, nil); err != nil {
		t.Fatalf("syncHostConfigs: %v", err)
	}

	gotAgent, err := os.ReadFile(filepath.Join(pluginDir, "agents", "reviewer.md"))
	if err != nil {
		t.Fatalf("expected synced AGY reviewer.md: %v", err)
	}
	if string(gotAgent) != reviewerBody {
		t.Fatalf("reviewer.md mismatch: %q", string(gotAgent))
	}

	gotMCPBytes, err := os.ReadFile(filepath.Join(fakeHome, ".gemini", "config", "mcp_config.json"))
	if err != nil {
		t.Fatalf("expected AGY mcp_config.json: %v", err)
	}
	var parsed map[string]map[string]map[string]any
	if err := json.Unmarshal(gotMCPBytes, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	example := parsed["mcpServers"]["example"]
	if example["url"] != "http://127.0.0.1:8099/mcp" {
		t.Fatalf("expected url preserved, got %#v", example)
	}
	if _, hasType := example["type"]; hasType {
		t.Fatalf("expected non-AGY 'type' key stripped, got %#v", example)
	}
	if _, hasTimeout := example["timeout"]; hasTimeout {
		t.Fatalf("expected non-AGY 'timeout' key stripped, got %#v", example)
	}
}
