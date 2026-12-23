// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- a removal that VPP refuses.
// Related: backend_linux.go -- reconcileRemovals and undoApply, which these tests drive
// Related: scenarios_linux_test.go -- the helpers, and the removals that VPP accepts
// Related: restart_vpp_linux_test.go -- what VPP v26.06 answers and does with a packet

//go:build linux

package trafficvpp

import (
	"errors"
	"slices"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	eth0Output = "ze/eth0/c1"
	eth1Output = "ze/eth1/c1"
)

var errRefusedByVPP = errors.New("the test VPP refuses the request")

// outputClass is one class with no match, which the output of eth0 or eth1 polices.
func outputClass(rate uint64) traffic.InterfaceQoS {
	return qosOf(traffic.QdiscHTB, traffic.TrafficClass{Name: "c1", Rate: rate})
}

// eth0AndEth1 polices eth0 as given and the output of eth1 at 1 Mbit/s.
func eth0AndEth1(eth0 traffic.InterfaceQoS) map[string]traffic.InterfaceQoS {
	return map[string]traffic.InterfaceQoS{"eth0": eth0, "eth1": outputClass(1_000_000)}
}

// onlyFasterEth1 removes the class of eth0 and changes the rate of eth1 in one commit.
func onlyFasterEth1() map[string]traffic.InterfaceQoS {
	return map[string]traffic.InterfaceQoS{"eth1": outputClass(2_000_000)}
}

func isOutputUnbind(request api.Message) bool {
	req, isOutput := request.(*policer.PolicerOutput)
	return isOutput && !req.Apply
}

func isPolicerDelete(request api.Message) bool {
	_, isDelete := request.(*policer.PolicerDel)
	return isDelete
}

func isTableDelete(request api.Message) bool {
	req, isTable := request.(*classify.ClassifyAddDelTable)
	return isTable && !req.IsAdd
}

func refuseEvery(matches func(api.Message) bool) func(api.Message) error {
	return func(request api.Message) error {
		if matches(request) {
			return errRefusedByVPP
		}
		return nil
	}
}

// mustPoliceOutput checks that a packet leaving the interface of name meets that
// policer once, at the rate in kbps.
func mustPoliceOutput(t *testing.T, ch *restartChannel, name string, rate uint32) {
	t.Helper()
	swIfIndex := ch.interfaces[slices.IndexFunc(ch.interfaces, func(held *interfaces.SwInterfaceDetails) bool {
		owner, _ := ifaceNameFromPolicerName(name)
		return held.InterfaceName == owner
	})].SwIfIndex
	if got := ch.outputs[swIfIndex]; got != name {
		t.Errorf("output of interface %d has policer %q, want %q", swIfIndex, got, name)
	}
	for _, arc := range policerOutputArcs {
		if got := ch.arcs[outputArc{arc, swIfIndex}]; got != 1 {
			t.Errorf("a packet meets the policer of interface %d %d times on %s, want 1", swIfIndex, got, arc)
		}
	}
	live, held := ch.policers[name]
	if !held {
		t.Fatalf("VPP does not hold policer %q", name)
	}
	if live.config.Cir != rate {
		t.Errorf("committed rate of %q = %d kbps, want %d", name, live.config.Cir, rate)
	}
}

// VALIDATES: one commit removes the class of eth0 and changes the rate of eth1,
// and VPP refuses a step of the removal before anything is deleted. VPP then
// holds the previous config, and the next apply finishes the commit.
// PREVENTS: a policer deleted while the output still reads its index, and a rate
// that stays in force from a commit Ze refused.
func TestRefusedRemovalPutsThePreviousConfigBack(t *testing.T) {
	for name, refused := range map[string]func(api.Message) bool{
		"output unbind":  isOutputUnbind,
		"policer delete": isPolicerDelete,
	} {
		t.Run(name, func(t *testing.T) {
			ch, b := newRestartChannel(), newOpsBackend()
			mustApply(t, b, ch, eth0AndEth1(outputClass(1_000_000)))
			ch.refuse = refuseEvery(refused)
			err := applyWithOpsLocked(b, newGovppOps(ch), onlyFasterEth1())
			if !errors.Is(err, errRefusedByVPP) {
				t.Fatalf("apply error = %v, want %v", err, errRefusedByVPP)
			}
			if errors.Is(err, sdk.ErrRunningConfigLost) {
				t.Errorf("the previous config is reported as lost: %v", err)
			}
			mustFreeNothingInUse(t, ch)
			mustPoliceOutput(t, ch, eth0Output, 1000)
			mustPoliceOutput(t, ch, eth1Output, 1000)

			ch.refuse = nil
			mustApply(t, b, ch, onlyFasterEth1())
			if got := eth0Policers(ch); len(got) != 0 {
				t.Errorf("policers of eth0 = %v, want none", got)
			}
			if bound, held := ch.outputs[5]; held {
				t.Errorf("output of eth0 still has policer %q", bound)
			}
			mustPoliceOutput(t, ch, eth1Output, 2000)
		})
	}
}

// VALIDATES: a classify table that VPP does not delete leaves the previous config
// in force, the slot of its interface and the rate of the other one included.
// PREVENTS: a refused commit that stops policing eth0 and keeps the new rate of eth1.
func TestRefusedTableDeletePutsThePreviousConfigBack(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	web := qosOf(traffic.QdiscHTB, matchClass("web", traffic.FilterProtocol, protocolTCP))
	mustApply(t, b, ch, eth0AndEth1(web))
	ch.refuse = refuseEvery(isTableDelete)
	err := applyWithOpsLocked(b, newGovppOps(ch), onlyFasterEth1())
	if !errors.Is(err, errRefusedByVPP) {
		t.Fatalf("apply error = %v, want %v", err, errRefusedByVPP)
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Errorf("the previous config is reported as lost: %v", err)
	}
	mustFreeNothingInUse(t, ch)
	mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
	mustPoliceOutput(t, ch, eth1Output, 1000)
}

// VALIDATES: when the previous config cannot be confirmed back, the error wraps
// sdk.ErrRunningConfigLost, and the apply of the previous config that the
// transaction rollback then makes succeeds from what VPP holds.
// PREVENTS: a refused commit whose half-applied state nothing repairs.
func TestRemovalThatLosesThePreviousConfigSaysSo(t *testing.T) {
	output := outputClass(1_000_000)
	web := qosOf(traffic.QdiscHTB, matchClass("web", traffic.FilterProtocol, protocolTCP))
	for name, tt := range map[string]struct {
		eth0   traffic.InterfaceQoS
		want   error
		breaks func(*restartChannel) func(api.Message) error
	}{
		"the undo is refused too": {eth0: output, want: errRefusedByVPP, breaks: func(*restartChannel) func(api.Message) error {
			unbindRefused := false
			return func(request api.Message) error {
				if isOutputUnbind(request) {
					unbindRefused = true
					return errRefusedByVPP
				}
				if _, isUpdate := request.(*policer.PolicerUpdate); isUpdate && unbindRefused {
					return errRefusedByVPP
				}
				return nil
			}
		}},
		"the unbind is carried out and its answer is lost": {eth0: output, want: core.ErrReplyTimeout, breaks: func(ch *restartChannel) func(api.Message) error {
			return func(request api.Message) error {
				if !isOutputUnbind(request) {
					return nil
				}
				if req, isOutput := request.(*policer.PolicerOutput); isOutput {
					ch.setOutput(req)
				}
				return core.ErrReplyTimeout
			}
		}},
		"the tables are deleted and the policer is not": {eth0: web, want: errRefusedByVPP, breaks: func(*restartChannel) func(api.Message) error {
			return refuseEvery(isPolicerDelete)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ch, b := newRestartChannel(), newOpsBackend()
			mustApply(t, b, ch, eth0AndEth1(tt.eth0))
			ch.refuse = tt.breaks(ch)
			err := applyWithOpsLocked(b, newGovppOps(ch), onlyFasterEth1())
			if !errors.Is(err, tt.want) {
				t.Fatalf("apply error = %v, want %v", err, tt.want)
			}
			if !errors.Is(err, sdk.ErrRunningConfigLost) {
				t.Errorf("apply error = %v, want one that wraps sdk.ErrRunningConfigLost", err)
			}
			mustFreeNothingInUse(t, ch)

			ch.refuse = nil
			mustApply(t, b, ch, eth0AndEth1(tt.eth0))
			mustPoliceOutput(t, ch, eth1Output, 1000)
			if len(tt.eth0.Qdisc.Classes[0].Filters) != 0 {
				mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
				mustHoldTables(t, ch, 2)
				return
			}
			mustPoliceOutput(t, ch, eth0Output, 1000)
		})
	}
}

// VALIDATES: an apply that fails after the startup cleanup took out what an
// earlier Ze programmed reports the previous config as lost.
// PREVENTS: an error that says VPP was left as it was while it polices nothing.
func TestFailedApplyAfterTheStartupCleanupSaysTheConfigIsLost(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	ch.refuse = refuseEvery(func(request api.Message) bool {
		req, isPolicer := request.(*policer.PolicerAddDel)
		return isPolicer && req.IsAdd
	})
	err := applyWithOpsLocked(b, newGovppOps(ch), eth0OneClassHTB())
	if !errors.Is(err, errRefusedByVPP) {
		t.Fatalf("apply error = %v, want %v", err, errRefusedByVPP)
	}
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Errorf("apply error = %v, want one that wraps sdk.ErrRunningConfigLost", err)
	}
	mustFreeNothingInUse(t, ch)
}

// VALIDATES: someone deleted Ze's policer by hand and VPP gave its index to
// another owner's. The removal succeeds, deletes nothing of that owner, and no
// packet leaving eth0 meets the policer that has the index now.
// PREVENTS: a delete by an index that no longer names Ze's policer.
func TestRemovalSparesAForeignPolicerAtAReusedIndex(t *testing.T) {
	const foreign = "operator/new"
	for name, interfaceStays := range map[string]bool{
		"the unbind says the policer is gone": true,
		"the interface is gone too":           false,
	} {
		t.Run(name, func(t *testing.T) {
			ch, b := newRestartChannel(), newOpsBackend()
			mustApply(t, b, ch, eth0OneClassHTB())
			ch.policers[foreign] = ch.policers[eth0Output]
			delete(ch.policers, eth0Output)
			if !interfaceStays {
				ch.deleteInterface(5)
			}
			mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
			if _, held := ch.policers[foreign]; !held {
				t.Error("the removal deleted the policer of another owner")
			}
			for _, arc := range policerOutputArcs {
				if got := ch.arcs[outputArc{arc, 5}]; got != 0 {
					t.Errorf("a packet still meets the output policer %d times on %s, want 0", got, arc)
				}
			}
			if len(b.interfaceOutputPolicers) != 0 {
				t.Errorf("Ze still tracks %v", b.interfaceOutputPolicers)
			}
		})
	}
}

// VALIDATES: a policer that goes between the name check and the delete, which VPP
// answers with NO_SUCH_ENTRY, does not fail the removal.
func TestRemovalPassesOverAPolicerDeletedMeanwhile(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0OneClassHTB())
	asked := false
	ch.refuse = func(request api.Message) error {
		if isPolicerDelete(request) {
			asked = true
			delete(ch.policers, eth0Output)
		}
		return nil
	}
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	if !asked {
		t.Error("the removal never asked VPP to delete the policer")
	}
	if len(b.interfaceOutputPolicers) != 0 {
		t.Errorf("Ze still tracks %v", b.interfaceOutputPolicers)
	}
}
