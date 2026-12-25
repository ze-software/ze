// Design: docs/architecture/module-tiers.md -- test-only helper declarations.

package testonly

import "testing"

// TestTheProcessAndEngineHelpersAreDeclaredTestOnly checks the helper packages
// Go tests use to judge a process, to play the engine, to write a disk image,
// to serve a certificate chain and to overlap logins.
// VALIDATES: each path, and a file under it, names the helper as its owner,
// while a neighbor whose name only starts the same way names none.
// PREVENTS: the added-symbol wiring check asking for a production caller of
// Bye, ExecutableForAnyUser, ProcessExited or RequireConfigEnforces, which
// only a test may call.
func TestTheProcessAndEngineHelpersAreDeclaredTestOnly(t *testing.T) {
	for _, helper := range []string{
		"internal/core/authlimit/authlimittest",
		"internal/core/certpath/certpathtest",
		"internal/core/instancekey/keytest",
		"internal/test/gptfixture",
		"internal/test/pluginengine",
		"internal/test/testcond",
		"internal/test/vrftest",
	} {
		for _, held := range []string{helper, helper + "/file.go"} {
			if owner, _ := Owner(held); owner != helper {
				t.Errorf("Owner(%q) = %q, want %q", held, owner, helper)
			}
		}
		if owner, held := Owner(helper + "extra/file.go"); held {
			t.Errorf("Owner(%q) = %q, want no owner", helper+"extra/file.go", owner)
		}
	}
}
