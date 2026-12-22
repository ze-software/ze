// Design: docs/contributing/running-commands.md -- "When another session cleans the cache under you"
// Related: buildcache.go -- bashCacheEmpty

package hookruntime

import (
	"strings"
	"testing"
)

// TestGoCleanCacheIsRefused drives the Bash hook with lines that empty the
// shared build cache and lines that only resemble one.
//
// VALIDATES: `go clean -cache` is refused in every spelling a session types,
// and the refusal names the command that frees space safely.
// PREVENTS: one session emptying the cache under every other session's build,
// and the opposite, a guard that refuses a search for the words.
func TestGoCleanCacheIsRefused(t *testing.T) {
	for _, test := range []struct {
		command string
		refused bool
	}{
		{"go clean -cache", true},
		{"go env GOCACHE && go clean -cache; df -h .", true},
		{"env GOCACHE=/x go clean -cache", true},
		{"/usr/local/go/bin/go clean --cache -testcache", true},
		{"go -C /x clean -cache=true", true},
		{"for i in 1 2; do go clean -cache; done", true},
		{"./le job run label x quiet command go clean -cache", true},
		{"./le job run label x command env A=b go clean -cache", true},
		{"./le exec go clean -cache", true},
		{"bash -c 'cd /x && go clean -cache'", true},
		{"./le job run label x command go vet ./x", false},
		{"bash -c 'go clean -testcache'", false},
		{"go clean -testcache", false},
		{"go clean -cache=false", false},
		{"grep -rn 'go clean -cache' docs", false},
		{"pgrep -af 'go clean -cache'", false},
		{"./le scratch clean", false},
	} {
		t.Run(test.command, func(t *testing.T) {
			payload := Payload{ToolName: toolBash, ToolInput: map[string]any{"command": test.command}}
			code, message, found := Probe("bashCacheEmpty", payload, t.TempDir())
			if !found {
				t.Fatal("bashCacheEmpty is not registered in nativeHookActions")
			}
			if refused := code == 2; refused != test.refused {
				t.Fatalf("refused = %v, want %v: %s", refused, test.refused, message)
			}
			if test.refused && !strings.Contains(message, "./le scratch clean") {
				t.Errorf("the refusal names no safe command: %s", message)
			}
		})
	}
}
