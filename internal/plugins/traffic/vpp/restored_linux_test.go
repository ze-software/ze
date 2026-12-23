// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- traffic control after a VPP restart
// Related: restored_linux.go -- forgetRestartedProcess

//go:build linux

package trafficvpp

import (
	"errors"
	"testing"

	"go.fd.io/govpp/binapi/interface_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

var errTestNoProcess = errors.New("the connected process has no identity")

// unidentifiedVPP is a connection whose process cannot be told from the last.
// A process lease needs a live VPP peer, so a unit test has no other one.
type unidentifiedVPP struct{}

func (unidentifiedVPP) ConnectionGeneration() (uint64, error) { return 1, nil }

func (unidentifiedVPP) RetainProcessForGeneration(uint64) (*vppcomp.ProcessLease, error) {
	return nil, errTestNoProcess
}

// VALIDATES: R-5 "Ze puts back everything it had configured": the apply that
// follows a VPP restart binds the classify tables again and deletes no table.
// PREVENTS: a delete sent for a table index of the old process, which in the new
// one names nothing or a table of another owner.
func TestApplyAfterAVPPRestartStartsFromNothing(t *testing.T) {
	b := newOpsBackend()
	before := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	before.nextTableIdx = 40
	if err := applyWithOpsLocked(b, before, eth0OneClassProtoHTB()); err != nil {
		t.Fatalf("apply before the restart: %v", err)
	}
	if before.countPrefix("polClassify:") == 0 {
		t.Fatalf("the first apply bound no classify table, calls: %v", before.calls)
	}

	b.mu.Lock()
	err := b.forgetRestartedProcess(unidentifiedVPP{})
	b.mu.Unlock()
	if !errors.Is(err, errTestNoProcess) {
		t.Fatalf("forgetRestartedProcess = %v, want %v", err, errTestNoProcess)
	}
	if len(b.interfaceClassifyBindings) != 0 {
		t.Errorf("classify bindings of the old process are kept: %v", b.interfaceClassifyBindings)
	}
	if len(b.interfaceOutputPolicers) != 0 {
		t.Errorf("policer indexes of the old process are kept: %v", b.interfaceOutputPolicers)
	}
	if len(b.interfaceQdiscTypes) != 0 {
		t.Errorf("qdisc types of the old process are kept: %v", b.interfaceQdiscTypes)
	}

	after := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 9})
	if err := applyWithOpsLocked(b, after, eth0OneClassProtoHTB()); err != nil {
		t.Fatalf("apply after the restart: %v", err)
	}
	if after.countPrefix("polClassify:") == 0 {
		t.Errorf("the restarted VPP got no classify binding, calls: %v", after.calls)
	}
	if got := after.countPrefix("clTable:del"); got != 0 {
		t.Errorf("%d classify table delete(s) sent to the restarted VPP, want 0, calls: %v", got, after.calls)
	}
}
