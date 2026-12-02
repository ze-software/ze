// VALIDATES: spec-daemon-drain-before-stop AC-5 -- OSPF commit verify refuses
// `ospf drain-on-shutdown` values above the plugin's declared drain budget
// (rpc.DrainCeilingSeconds) with an operator error naming the leaf path, value,
// limit, and fix, while accepting 0 and the exact budget ceiling.
// PREVENTS: an operator committing a drain-on-shutdown wait that the daemon
// stop deadline would silently cut short.
package ospf

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestOSPFDrainOnShutdownOverBudgetRefused(t *testing.T) {
	sections := func(wait uint32) []rpc.ConfigSection {
		return []rpc.ConfigSection{{
			Root: Namespace,
			Data: fmt.Sprintf(`{"ospf":{"router-id":"1.1.1.1","drain-on-shutdown":%d}}`, wait),
		}}
	}

	// Boundary accepts: 0 (disabled) and the exact declared drain budget.
	for _, okWait := range []uint32{0, ospfDrainBudgetSeconds} {
		if err := verifyOSPFConfigSections(sections(okWait)); err != nil {
			t.Fatalf("verifyOSPFConfigSections(drain-on-shutdown=%d) unexpected error: %v", okWait, err)
		}
	}

	// One second over budget must be refused with an operator error naming the leaf, value,
	// limit, and fix.
	over := uint32(ospfDrainBudgetSeconds) + 1
	err := verifyOSPFConfigSections(sections(over))
	if err == nil {
		t.Fatalf("verifyOSPFConfigSections(drain-on-shutdown=%d) succeeded, want refusal above %d", over, ospfDrainBudgetSeconds)
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
	}
	msg := err.Error()
	for _, want := range []string{
		"ospf drain-on-shutdown",
		fmt.Sprintf("%d", over),
		fmt.Sprintf("%d", ospfDrainBudgetSeconds),
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q missing %q", msg, want)
		}
	}
	if opErr.Fix() == "" || !strings.Contains(opErr.Fix(), "ospf drain-on-shutdown") {
		t.Errorf("opererr Fix() = %q, want concrete fix naming ospf drain-on-shutdown", opErr.Fix())
	}
}
