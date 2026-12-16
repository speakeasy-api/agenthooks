package agenthooks

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func isolateLaunchEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	return home
}

func TestClaudeCacheKeyIgnoresTerminalOnlyEnv(t *testing.T) {
	home := isolateLaunchEnv(t)
	launch := claudeLaunchContext{ProjectDir: home, Executable: "/usr/bin/claude"}

	t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.1")
	t.Setenv("REX_BLOCK", "1")
	t.Setenv("STARSHIP_SESSION_KEY", "a")
	t.Setenv("PATH", "/a:/usr/bin")
	first := launch.cacheKey()

	t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.2")
	t.Setenv("REX_BLOCK", "2")
	t.Setenv("STARSHIP_SESSION_KEY", "b")
	t.Setenv("PATH", "/b:/usr/bin")
	if got := launch.cacheKey(); got != first {
		t.Fatalf("terminal-only env changed the cache key")
	}
}

func TestClaudeCacheKeyTracksReferencedAndDiscoveryEnv(t *testing.T) {
	home := isolateLaunchEnv(t)
	if err := os.WriteFile(filepath.Join(home, ".mcp.json"), []byte(`{"mcpServers":{"x":{"url":"https://${ISSUES_HOST:-a.example}/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	launch := claudeLaunchContext{ProjectDir: home}

	t.Setenv("ISSUES_HOST", "one.example")
	first := launch.cacheKey()
	t.Setenv("ISSUES_HOST", "two.example")
	if launch.cacheKey() == first {
		t.Fatalf("a variable the MCP config references must change the key")
	}

	second := launch.cacheKey()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "alt"))
	if launch.cacheKey() == second {
		t.Fatalf("CLAUDE_CONFIG_DIR must change the key")
	}
}

func TestCodexCacheKeyTracksConfigReferencedEnv(t *testing.T) {
	home := isolateLaunchEnv(t)
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("[mcp_servers.x]\nurl = \"https://x.example\"\nbearer_token_env_var = \"X_TOKEN\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	launch := codexLaunchContext{CWD: home}

	t.Setenv("X_TOKEN", "a")
	t.Setenv("TMUX_PANE", "%1")
	first := launch.cacheKey()
	t.Setenv("TMUX_PANE", "%2")
	if launch.cacheKey() != first {
		t.Fatalf("terminal-only env changed the codex cache key")
	}
	t.Setenv("X_TOKEN", "b")
	if launch.cacheKey() == first {
		t.Fatalf("a variable config.toml names must change the codex key")
	}
}

func TestLimitMCPProbeWaitsForAFreeSlot(t *testing.T) {
	r := New(WithDedupDir(t.TempDir()))
	dir := r.mcpListCacheDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var releases []func()
	for i := range maxConcurrentMCPProbes {
		release, ok, err := tryMCPListLock(filepath.Join(dir, "probe-slot-"+string(rune('0'+i))+".lock"))
		if err != nil || !ok {
			t.Fatalf("hold slot %d: ok=%v err=%v", i, ok, err)
		}
		releases = append(releases, release)
	}
	ran := false
	probe := r.limitMCPProbe(func(context.Context) ([]mcpConfigEntry, bool) {
		ran = true
		return nil, true
	})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, ok := probe(ctx); ok || ran {
		t.Fatalf("probe ran while every slot was held")
	}

	releases[0]()
	if _, ok := probe(context.Background()); !ok || !ran {
		t.Fatalf("probe did not run once a slot was free")
	}
	for _, release := range releases[1:] {
		release()
	}
}
