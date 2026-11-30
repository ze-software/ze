// Design: docs/architecture/testing/runner-architecture.md -- the native le helper returns through the stderr flush.
package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestMockHelpAtProcessExit observes the registered helper through main's real
// stderr relay, including the last option printed before process exit.
func TestMockHelpAtProcessExit(t *testing.T) {
	root := personalityRepoRoot(t)
	binary := filepath.Join(t.TempDir(), "le")
	buildPersonality(t, root, binary, append([]string{"ze_le"}, personalityFeatureTags(t, root)...))
	help := invokePersonality(t, binary, nil, "mock", "peeringdb", "--help")
	if help.code != 0 || help.stdout != "" ||
		!strings.HasPrefix(help.stderr, "Usage: le mock peeringdb [flags]\n") ||
		strings.Count(help.stderr, "Usage: le mock peeringdb [flags]\n") != 1 ||
		!strings.Contains(help.stderr, "info_prefixes6 = ASN / 5") ||
		!strings.HasSuffix(help.stderr, "answer irr_as_set as AS-SERVED-<n>, n counting the requests served for that ASN\n") {
		t.Fatalf("incomplete mock help: exit %d, stdout %q, stderr %q", help.code, help.stdout, help.stderr)
	}

	bad := invokePersonality(t, binary, nil, "mock", "peeringdb", "--definitely-unknown")
	want := "flag provided but not defined: -definitely-unknown\n" + help.stderr
	if bad.code != 2 || bad.stdout != "" || bad.stderr != want {
		t.Fatalf("invalid flag: exit %d, stdout %q, stderr %q; want exit 2, empty stdout and %q", bad.code, bad.stdout, bad.stderr, want)
	}
}
