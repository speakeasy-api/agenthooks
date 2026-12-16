package agenthooks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// maxConcurrentMCPProbes caps `mcp list` probes per machine across every
// launch context. Each probe connects to every configured MCP server (and
// renews expired OAuth tokens), so contexts that differ only by project
// directory must still take turns.
const maxConcurrentMCPProbes = 2

// limitMCPProbe runs probe once one of the machine-wide slots is free. When
// no slot frees up before ctx ends, the probe is skipped and reported as
// failed, so the caller serves its cached snapshot instead.
func (r *Runner) limitMCPProbe(probe func(context.Context) ([]mcpConfigEntry, bool)) func(context.Context) ([]mcpConfigEntry, bool) {
	return func(ctx context.Context) ([]mcpConfigEntry, bool) {
		dir := r.mcpListCacheDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return probe(ctx)
		}
		backoff := 25 * time.Millisecond
		for {
			for i := range maxConcurrentMCPProbes {
				release, ok, err := tryMCPListLock(filepath.Join(dir, fmt.Sprintf("probe-slot-%d.lock", i)))
				if err != nil {
					return probe(ctx)
				}
				if ok {
					defer release()
					return probe(ctx)
				}
			}
			select {
			case <-ctx.Done():
				return nil, false
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, 250*time.Millisecond)
		}
	}
}
