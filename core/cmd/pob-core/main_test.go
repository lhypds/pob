package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"pob/core/internal/config"
)

// freePair finds a base port p where p..p+5 are all free, so three slots of
// (MCP p+2n, server p+1+2n) can be laid out without colliding with anything.
func freePair(t *testing.T) int {
	t.Helper()
	for i := 0; i < 50; i++ {
		l, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatal(err)
		}
		base := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		if base+5 > 65535 {
			continue
		}
		ok := true
		for p := base; p <= base+5; p++ {
			l, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
			if err != nil {
				ok = false
				break
			}
			_ = l.Close()
		}
		if ok {
			return base
		}
	}
	t.Fatal("no free port range")
	return 0
}

func testConfig(t *testing.T, mcpPort, serverPort int) *config.Config {
	t.Helper()
	root := t.TempDir()
	settings := fmt.Sprintf(`{"mcp_port": %d, "server_port": %d, "mcp_host": "0.0.0.0"}`, mcpPort, serverPort)
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	return config.New(root, "pb-test")
}

func hold(t *testing.T, port int) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// Each instance takes the pair two above the one before: 8032/8033, then
// 8034/8035, and so on.
func TestPortSlotsGoUpInPairs(t *testing.T) {
	t.Setenv("POB_MCP_PORT", "")
	t.Setenv("POB_SERVER_PORT", "")
	t.Setenv("POB_MCP_HOST", "")
	base := freePair(t)
	cfg := testConfig(t, base, base+1)

	if slot := pickPortSlot(cfg); slot != 0 {
		t.Fatalf("nothing running: slot %d, want 0", slot)
	}

	// The first instance holds its pair.
	hold(t, base)
	hold(t, base+1)
	cfg.PortSlot = pickPortSlot(cfg)
	if cfg.PortSlot != 1 || cfg.MCPPort() != base+2 || cfg.ServerPort() != base+3 {
		t.Fatalf("second instance: slot %d mcp %d server %d, want 1, %d, %d",
			cfg.PortSlot, cfg.MCPPort(), cfg.ServerPort(), base+2, base+3)
	}

	// Only half of the next pair taken still skips the whole pair.
	hold(t, base+3)
	if slot := pickPortSlot(cfg); slot != 2 {
		t.Fatalf("slot 1 half taken: slot %d, want 2", slot)
	}
}
