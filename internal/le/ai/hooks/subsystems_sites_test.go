package aihooks

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// legacyProbeFiles is the change section probeCompleteSpec carries, which the
// Subsystems changed sites replace.
const legacyProbeFiles = "## Files to Modify\n\n- `internal/probe/probe.go`\n\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->

// TestSubsystemsValidateSpecSitesMatchTheHook runs each Subsystems changed
// site of the validate-spec category through the hook, over probeCompleteSpec
// with its change section replaced, and holds the site's exit code and
// message needles to what the hook answered.
//
// VALIDATES: a spec declaring only `## Subsystems changed` is accepted, and
// one declaring neither it nor `## Files to Modify` is refused with the
// message the catalog names.
// PREVENTS: catalog rows that describe a verdict no hook gives, which is how
// fixtures stay green after the producer changes.
//
// MUTATION: (hookruntime/lifecycle.go, "if !specHeadingPresent(text, speccitation.SubsystemsHeading) && !specHeadingPresent(text, legacyFilesHeading) {", "if false {")
// turns the no-change-section site red.
func TestSubsystemsValidateSpecSitesMatchTheHook(t *testing.T) {
	if !strings.Contains(probeCompleteSpec, legacyProbeFiles) {
		t.Fatalf("probeCompleteSpec no longer carries the section these sites replace: %q", legacyProbeFiles)
	}
	bodies := map[string]string{
		"validate-spec-subsystems-only-accepted": strings.Replace(probeCompleteSpec, legacyProbeFiles,
			"## Subsystems changed\n\n- `internal/probe` -- the probe body changes\n\n", 1), // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"validate-spec-no-change-section-blocks": strings.Replace(probeCompleteSpec, legacyProbeFiles, "", 1),
	}
	probe := categoryProbes[categoryValidateSpec]
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			index := slices.IndexFunc(fixtureSites[:], func(site fixtureSite) bool { return site.name == name })
			if index < 0 {
				t.Fatalf("the catalog holds no site named %q", name)
			}
			site := fixtureSites[index]
			root, err := probe.tree(body)
			if root != "" {
				t.Cleanup(func() { _ = os.RemoveAll(root) })
			}
			if err != nil {
				t.Fatal(err)
			}
			code, output, err := askProducer(probe, body, root)
			if err != nil {
				t.Fatal(err)
			}
			if code != site.expectedExit {
				t.Fatalf("site %q: hook exit %d, catalog says %d: %s", name, code, site.expectedExit, output)
			}
			if len(site.messages) == 0 {
				t.Fatalf("site %q names no message to compare", name)
			}
			for _, needle := range site.messages {
				switch needle.match {
				case matchContains:
					if !strings.Contains(output, needle.text) {
						t.Errorf("site %q expects %q, which the hook does not print: %s", name, needle.text, output)
					}
				case matchNotContains:
					if strings.Contains(output, needle.text) {
						t.Errorf("site %q expects no %q, which the hook printed: %s", name, needle.text, output)
					}
				default:
					t.Fatalf("site %q message %q is %s, which this test does not compare", name, needle.text, needle.match)
				}
			}
		})
	}
}
