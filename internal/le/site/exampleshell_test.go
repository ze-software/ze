// Design: docs/contributing/gh-pages.md -- read MCP settings without executing the quickstart.
package site

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PREVENTS: running the shell or changing any setting beyond the one
// generated bearer token before Ze validates the MCP configuration.
func TestSiteMCPShellExample(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "executed")
	t.Cleanup(func() {
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("shell execution marker should be absent, stat returned %v", err)
		}
	})
	const config = `environment {
    mcp {
        enabled true
        auth-mode secret-list
        identity mcp-reader {
            secret "$token"
            scope [ mcp.read ]
        }
    }
}
`
	script := ": > \"" + marker + "\"\n  cat > mcp.conf <<EOF\n" + config + "EOF\nexit 1\n"
	input, err := siteExampleInput("ze-mcp-shell", script)
	if err != nil {
		t.Fatal(err)
	}
	before, after, _ := strings.Cut(config, "$token")
	token, ok := strings.CutPrefix(input, before)
	if !ok {
		t.Fatal("configuration before the token changed")
	}
	token, ok = strings.CutSuffix(token, after)
	if !ok {
		t.Fatal("configuration after the token changed")
	}
	if decoded, err := hex.DecodeString(token); err != nil || len(decoded) != 32 {
		t.Fatal("the example needs a 32-byte token in hexadecimal")
	}
	for _, tc := range []struct{ name, from, to string }{
		{"unquoted", `"$token"`, "$token"},
		{"unknown", "$token", "$other"},
		{"duplicate", `"$token"`, `"$token" "$token"`},
		{"extra variable", "enabled true", "enabled $value"},
		{"command substitution", "enabled true", `enabled $( : > "` + marker + `" )`},
		{"wrong destination", "mcp.conf", "other.conf"},
		{"unterminated", "\nEOF\n", "\n"},
		{"multiple", "exit 1", "cat > mcp.conf <<EOF\n" + config + "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(script, tc.from, tc.to, 1)
			if _, err := siteExampleInput("ze-mcp-shell", body); err == nil {
				t.Fatal("accepted malformed MCP here-document")
			}
		})
	}
}
