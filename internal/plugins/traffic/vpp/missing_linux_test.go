// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- undoing a failed commit
// Related: backend_linux.go -- applyAll, which names the missing interface
// Related: scenarios_linux_test.go -- mustApply

//go:build linux

package trafficvpp

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/traffic"
)

// VALIDATES: an interface VPP does not have fails the Apply with the typed error
// that lets an undo go on without it. That holds for the first Apply too, whose
// startup cleanup makes the error one of a lost config, and the Apply of what is
// left then succeeds.
// PREVENTS: one missing VPP interface that keeps every other one without limits
// after a rollback.
func TestApplyNamesAMissingInterface(t *testing.T) {
	for name, applied := range map[string]bool{"the first apply": false, "a later apply": true} {
		t.Run(name, func(t *testing.T) {
			ch, b := newRestartChannel(), newOpsBackend()
			if applied {
				mustApply(t, b, ch, eth0OneClassHTB())
			}
			desired := eth0OneClassHTB()
			desired["eth9"] = desired["eth0"]

			err := applyWithOpsLocked(b, newGovppOps(ch), desired)
			missing, ok := errors.AsType[*traffic.MissingInterfaceError](err)
			if !ok {
				t.Fatalf("apply = %v, want a traffic.MissingInterfaceError", err)
			}
			if missing.Interface != "eth9" {
				t.Errorf("the missing interface is %q, want eth9", missing.Interface)
			}
			mustApply(t, b, ch, eth0OneClassHTB())
			if got := ch.outputs[5]; got != eth0Output {
				t.Errorf("the output of eth0 has policer %q, want %q", got, eth0Output)
			}
		})
	}
}
