package orchestrator

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: the MCP token of a run is the flag, then ze.chaos.mcp.token, then a
// random one that differs on each run and is printed. A supplied token is not
// printed.
// PREVENTS: an MCP server with an empty or a fixed token, and a random token the
// operator cannot learn.
func TestResolveMCPToken(t *testing.T) {
	orig := env.Get("ze.chaos.mcp.token")
	t.Cleanup(func() {
		if err := env.Set("ze.chaos.mcp.token", orig); err != nil {
			t.Error(err)
		}
	})
	setEnv := func(value string) {
		t.Helper()
		if err := env.Set("ze.chaos.mcp.token", value); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	setEnv("from-env")
	if got := resolveMCPToken("from-flag", &out); got != "from-flag" {
		t.Errorf("token = %q, want the flag", got)
	}
	if got := resolveMCPToken("", &out); got != "from-env" {
		t.Errorf("token = %q, want the environment variable", got)
	}
	if out.Len() != 0 {
		t.Errorf("a supplied token was printed: %q", out.String())
	}

	setEnv("")
	first := resolveMCPToken("", &out)
	if first == "" {
		t.Fatal("no token was generated")
	}
	if !strings.Contains(out.String(), first) {
		t.Errorf("output %q does not name the generated token", out.String())
	}
	if second := resolveMCPToken("", &out); second == first {
		t.Error("two runs generated the same token")
	}
}
