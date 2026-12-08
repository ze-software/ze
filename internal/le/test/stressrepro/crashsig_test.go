// VALIDATES: stressrepro delegates stderr crash-signature matching to the
// shared internal/le/test/crashsig package rather than maintaining a local list.
// PREVENTS: stressrepro and smoke from drifting on which runtime crash strings
// fail a run.
package teststressrepro

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/test/crashsig"
)

func TestStressReproReadsSharedCrashSignatures(t *testing.T) {
	all := crashsig.All()
	if len(all) == 0 {
		t.Fatal("crashsig.All() returned no signatures")
	}

	for _, sig := range all {
		output := "boot line\n" + sig + " synthetic failure\ntrailing line\n"
		got, ok := crashSignature(output)
		if !ok {
			t.Errorf("crashSignature(%q) matched = false, want true", sig)
			continue
		}
		if got != sig {
			t.Errorf("crashSignature(%q) = %q, want %q", sig, got, sig)
		}
		excerpt := crashExcerpt(output)
		if !strings.Contains(excerpt, sig) {
			t.Errorf("crashExcerpt(%q) = %q, want it to contain %q", sig, excerpt, sig)
		}
	}

	if got, ok := crashSignature("normal daemon output\nexit 0\n"); ok || got != "" {
		t.Fatalf("crashSignature(clean) = (%q, %v), want (\"\", false)", got, ok)
	}
}
