// Design: docs/architecture/doctor-and-health-checks.md -- one cause, one finding
// Detail: checks_runtime.go -- checkPluginStopped, which speaks for the checks of the same snapshot

package doctor

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestUnreadPluginStateIsOneFinding runs every registered runtime check that
// depends on the plugin state, with no server to read it from.
//
// VALIDATES: together they answer one finding, which says that the state of the
// plugins was not judged.
// PREVENTS: one cause printed once for each check (ten warnings on a router that
// runs no plugin), and no finding at all, which reads as every plugin being fine.
func TestUnreadPluginStateIsOneFinding(t *testing.T) {
	var found []diagnostic.Diagnostic
	asked := 0
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
		if check.Component != componentPlugin {
			continue
		}
		if len(check.Dependencies) != 1 || check.Dependencies[0] != pluginStateDependency {
			continue
		}
		asked++
		found = append(found, check.Check(diagnostic.DoctorCheckContext{})...)
	}
	if asked < 2 {
		t.Fatalf("%d checks read the plugin state, want several", asked)
	}
	if len(found) != 1 {
		t.Fatalf("findings of %d checks = %+v, want one", asked, found)
	}
	if found[0].Code != diagnostic.CodeDoctorPluginStopped {
		t.Fatalf("code = %s, want %s", found[0].Code, diagnostic.CodeDoctorPluginStopped)
	}
	if !strings.Contains(found[0].Message, "cannot tell whether every configured plugin is running") {
		t.Fatalf("message = %q does not say what was not judged", found[0].Message)
	}
}

// TestDormantReceptionsAreNotADoctorFinding holds the decision that `ze doctor`
// leaves dormant bus receptions to `show event delivery` and `| implied`.
//
// VALIDATES: no check of the registry is about them.
// PREVENTS: ten lines about the normal state of a healthy router.
func TestDormantReceptionsAreNotADoctorFinding(t *testing.T) {
	for _, phase := range diagnostic.DoctorChecks() {
		if strings.Contains(phase.Name, "dormant-reception") {
			t.Fatalf("doctor check %q is registered", phase.Name)
		}
	}
}
