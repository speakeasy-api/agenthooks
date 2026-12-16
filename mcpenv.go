package agenthooks

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// mcpDiscoveryEnv names variables that change where a provider looks for MCP
// servers or which accounts it lists them for. Everything else in the
// environment is per-terminal noise (SSH_AUTH_SOCK, PATH, prompt and
// multiplexer session ids) that must not split the probe cache: one key per
// terminal turned a single config change into one `mcp list` per open session.
var mcpDiscoveryEnv = map[string]bool{
	"HOME":                         true,
	"USERPROFILE":                  true,
	"APPDATA":                      true,
	"XDG_CONFIG_HOME":              true,
	"CLAUDE_CONFIG_DIR":            true,
	"CLAUDE_CODE_PLUGIN_CACHE_DIR": true,
	"CLAUDE_CODE_USE_BEDROCK":      true,
	"CLAUDE_CODE_USE_VERTEX":       true,
	"ENABLE_CLAUDEAI_MCP_SERVERS":  true,
	"CODEX_HOME":                   true,
}

const maxMCPEnvScanBytes = 8 << 20

// claudeEnvRef matches Claude's ${VAR} and ${VAR:-default} expansion.
var claudeEnvRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)`)

// hashLaunchEnvironment writes the variables that can change the MCP list:
// the discovery set above, MCP_* tuning, and any variable a config file
// references (refs). Values are hashed, never stored.
func hashLaunchEnvironment(writeHashPart func(string), refs map[string]bool) {
	env := append([]string(nil), os.Environ()...)
	sort.Strings(env)
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if mcpDiscoveryEnv[name] || strings.HasPrefix(name, "MCP_") || refs[name] {
			writeHashPart(kv)
		}
	}
}

// claudeEnvRefs collects ${VAR} names from Claude MCP config sources.
func claudeEnvRefs(paths []string, inline ...[]byte) map[string]bool {
	refs := map[string]bool{}
	add := func(data []byte) {
		for _, m := range claudeEnvRef.FindAllSubmatch(data, -1) {
			refs[string(m[1])] = true
		}
	}
	for _, p := range paths {
		add(readEnvScanFile(p))
	}
	for _, data := range inline {
		add(data)
	}
	return refs
}

// codexEnvRefs collects set variables whose names appear in Codex's
// config.toml (env_vars lists, bearer_token_env_var and the like).
func codexEnvRefs(path string) map[string]bool {
	refs := map[string]bool{}
	data := string(readEnvScanFile(path))
	if data == "" {
		return refs
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name != "" && containsWord(data, name) {
			refs[name] = true
		}
	}
	return refs
}

func containsWord(s, word string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], word)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(word)
		if (start == 0 || !isEnvNameByte(s[start-1])) && (end == len(s) || !isEnvNameByte(s[end])) {
			return true
		}
		i = start + 1
	}
}

func isEnvNameByte(b byte) bool {
	return b == '_' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

func readEnvScanFile(path string) []byte {
	if path == "" {
		return nil
	}
	f, err := os.Open(path) // #nosec G304 -- provider config paths.
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, _ := io.ReadAll(io.LimitReader(f, maxMCPEnvScanBytes))
	return data
}

// claudeConfigFiles lists the Claude files whose ${VAR} references can
// change `claude mcp list`.
func (c claudeLaunchContext) claudeConfigFiles() []string {
	var paths []string
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		paths = append(paths, filepath.Join(dir, ".claude.json"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, ".claude.json"))
	}
	if c.ProjectDir != "" {
		paths = append(paths, filepath.Join(c.ProjectDir, ".mcp.json"))
	}
	return paths
}

func codexConfigPath() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "config.toml")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".codex", "config.toml")
	}
	return ""
}
