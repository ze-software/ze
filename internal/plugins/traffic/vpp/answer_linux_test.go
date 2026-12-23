// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- what a lost or missing answer of VPP means
// Related: answer_linux.go -- the questions these tests ask
// Related: removal_linux_test.go -- the removal helpers

//go:build linux

package trafficvpp

import (
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"
	"testing/synctest"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// errRunningConfigLost is the error the apply tests of this package look for.
var errRunningConfigLost = sdk.ErrRunningConfigLost

// deletedByHand applies one output class of eth0, and then takes its policer out
// of VPP as an operator with vppctl does. The output slot keeps its index.
func deletedByHand(t *testing.T) (*restartChannel, *backend) {
	t.Helper()
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0OneClassHTB())
	delete(ch.policers, eth0Output)
	return ch, b
}

// VALIDATES: the removal of a class whose policer someone deleted empties the
// output slot, and leaves no policer of Ze behind.
// PREVENTS: a slot that keeps the index of a deleted policer. VPP reads it
// unchecked for each packet that leaves a bridged interface.
func TestRemovalEmptiesTheSlotOfADeletedPolicer(t *testing.T) {
	ch, b := deletedByHand(t)
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	if stale, held := ch.outputs[5]; held {
		t.Errorf("the output slot of eth0 still holds the index of %q", stale)
	}
	for _, arc := range policerOutputArcs {
		if got := ch.arcs[outputArc{arc, 5}]; got != 0 {
			t.Errorf("the policer node is %d times on %s, want 0", got, arc)
		}
	}
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
	mustFreeNothingInUse(t, ch)
}

// VALIDATES: a slot that cannot be emptied fails the removal.
// PREVENTS: NO_SUCH_ENTRY read as "nothing is left" while the slot is stale.
func TestRemovalThatCannotEmptyTheSlotFails(t *testing.T) {
	ch, b := deletedByHand(t)
	ch.refuse = refuseEvery(func(request api.Message) bool {
		req, isPolicer := request.(*policer.PolicerAddDel)
		return isPolicer && req.IsAdd
	})
	err := applyWithOpsLocked(b, newGovppOps(ch), map[string]traffic.InterfaceQoS{})
	if !errors.Is(err, errOutputSlotStale) {
		t.Fatalf("apply error = %v, want %v", err, errOutputSlotStale)
	}
	if !errors.Is(err, errRunningConfigLost) {
		t.Errorf("apply error = %v, want one that wraps sdk.ErrRunningConfigLost", err)
	}
}

// VALIDATES: an unbind that VPP carried out, and whose connection then broke, is
// reported as a lost config, and the next apply puts the config back.
// PREVENTS: an error that says the previous config is in force while the output
// of eth0 is not policed.
func TestRemovalOverABrokenConnectionSaysTheConfigIsLost(t *testing.T) {
	for name, broken := range map[string]error{
		"the write fails":      &net.OpError{Op: "write", Net: "unix", Err: syscall.EPIPE},
		"the socket is closed": fmt.Errorf("send: %w", net.ErrClosed),
	} {
		t.Run(name, func(t *testing.T) {
			ch, b := newRestartChannel(), newOpsBackend()
			before := eth0AndEth1(outputClass(1_000_000))
			mustApply(t, b, ch, before)
			failed := false
			ch.refuse = func(request api.Message) error {
				req, isOutput := request.(*policer.PolicerOutput)
				if failed || !isOutput || req.Apply {
					return nil
				}
				failed = true
				ch.setOutput(req)
				return broken
			}
			err := applyWithOpsLocked(b, newGovppOps(ch), onlyFasterEth1())
			if !errors.Is(err, errRunningConfigLost) {
				t.Fatalf("apply error = %v, want one that wraps sdk.ErrRunningConfigLost", err)
			}
			ch.refuse = nil
			mustApply(t, b, ch, before)
			mustPoliceOutput(t, ch, eth0Output, 1000)
			mustPoliceOutput(t, ch, eth1Output, 1000)
			mustFreeNothingInUse(t, ch)
		})
	}
}

// VALIDATES: a request GoVPP never sent had no effect, a refusal of VPP is an
// answer, and a socket error is neither.
func TestWhatAFailedRequestSaysAboutVPP(t *testing.T) {
	for name, tt := range map[string]struct {
		err      error
		effect   bool
		noAnswer bool
	}{
		"no error":         {},
		"VPP refuses":      {err: api.INVALID_VALUE},
		"not connected":    {err: core.ErrNotConnected, noAnswer: true},
		"no reply in time": {err: core.ErrReplyTimeout, effect: true, noAnswer: true},
		"broken pipe":      {err: &net.OpError{Op: "write", Err: syscall.EPIPE}, effect: true, noAnswer: true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := mayHaveTakenEffect(tt.err); got != tt.effect {
				t.Errorf("mayHaveTakenEffect(%v) = %v, want %v", tt.err, got, tt.effect)
			}
			if got := noAnswer(tt.err); got != tt.noAnswer {
				t.Errorf("noAnswer(%v) = %v, want %v", tt.err, got, tt.noAnswer)
			}
		})
	}
}

// VALIDATES: the Apply of a VPP that is not there says so to the component.
// PREVENTS: a dead VPP that fails the commit that leaves it.
func TestApplyWithNoVPPIsMarkedUnreachable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		err := newTestBackend().Apply(t.Context(), map[string]traffic.InterfaceQoS{})
		if !errors.Is(err, traffic.ErrDataplaneUnreachable) {
			t.Errorf("Apply = %v, want one that wraps traffic.ErrDataplaneUnreachable", err)
		}
	})
}

// VALIDATES: an ingress rate is refused before VPP is asked or told anything.
// PREVENTS: a refused apply that already removed what an earlier Ze left.
func TestIngressRateRefusedBeforeVPPMutation(t *testing.T) {
	desired := eth0OneClassHTB()
	qos := desired["eth0"]
	qos.Ingress = traffic.Policer{RateBps: 1_000_000, BurstBytes: 10_000}
	desired["eth0"] = qos
	ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	ops.policerNames = []string{eth0Output}
	err := applyWithOpsLocked(newOpsBackend(), ops, desired)
	if !errors.Is(err, errIngressPolicerNotSupportedByBackend) {
		t.Fatalf("apply error = %v, want %v", err, errIngressPolicerNotSupportedByBackend)
	}
	if len(ops.calls) != 0 {
		t.Errorf("an ingress rate that is refused reached VPP: %v", ops.calls)
	}
}
