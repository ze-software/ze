// Design: docs/guide/graceful-restart.md -- Ze waits for its neighbors after a restart
// Related: plugin_fixture_gr_restart_defers.go -- grDeferHeldRefusal
package fixture

import (
	"errors"
	"strings"
	"testing"
)

// TestGRDeferHeldRefusal covers which answer of `request quiesce` proves that every
// plugin is done while the startup delay runs.
//
// VALIDATES: only a refusal that names bgp-peer-sync alone, and gives both neighbors the
// startup delay as the reason, is a proof.
// PREVENTS: a functional test that reads "nothing is selected" from a bgp-rib that still
// works, or from a daemon that holds nothing.
func TestGRDeferHeldRefusal(t *testing.T) {
	t.Parallel()
	const (
		failed = "request quiesce: quiesce failed for: "
		why    = "\na subsystem still had work pending: bgp-peer-sync: "
		first  = "peer " + roleIncomingSource + ": " + grDeferHeld + " (ze show bgp update-delay shows it)"
		second = "peer " + roleIncomingDest + ": " + grDeferHeld
		end    = ": context deadline exceeded\nfix: ze request quiesce"
	)
	for _, test := range []struct {
		name    string
		answer  error
		refusal string // empty when the answer is a proof
	}{
		{name: "both neighbors are held", answer: errors.New(failed + "bgp-peer-sync" + why + first + "; " + second + end)},
		{name: "the quiesce ended", refusal: "ended during the startup delay"},
		{name: "the command failed", answer: errors.New("connection refused"), refusal: "connection refused"},
		{name: "a plugin is not done", answer: errors.New(failed + "bgp-peer-sync, plugin-event-delivery" + why + first + "; " + second + end), refusal: "want bgp-peer-sync alone"},
		{name: "one neighbor is not named", answer: errors.New(failed + "bgp-peer-sync" + why + first + end), refusal: roleIncomingDest},
		{name: "a neighbor owes something else", answer: errors.New(failed + "bgp-peer-sync" + why + first + "; peer " + roleIncomingDest + ": " + eorTableOwnRoutesOwed + end), refusal: roleIncomingDest},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := grDeferHeldRefusal(test.answer)
			if test.refusal == "" {
				if err != nil {
					t.Fatalf("the answer was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("the answer was accepted, want a refusal with %q", test.refusal)
			}
			if !strings.Contains(err.Error(), test.refusal) {
				t.Errorf("the answer was refused with %q, want %q", err, test.refusal)
			}
		})
	}
}
