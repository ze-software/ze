// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- runtime doctor tests for orphaned Ze traffic objects

//go:build linux

package trafficvpp

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

type orphanClassifyFakeOps struct {
	*fakeOps
	tables    []uint32
	delErr    error
	deleted   []uint32
	failDelOn map[uint32]error
}

func (o *orphanClassifyFakeOps) steerTables() ([]uint32, error) {
	var alive []uint32
	for _, tbl := range o.tables {
		if !slices.Contains(o.deleted, tbl) {
			alive = append(alive, tbl)
		}
	}
	return alive, nil
}

func (o *orphanClassifyFakeOps) classifyAddDelTable(tableIdx uint32, mask []byte, skipNVectors, nextTableIdx uint32, isAdd bool) (uint32, error) {
	if !isAdd {
		if err := o.failDelOn[tableIdx]; err != nil {
			return tableIdx, err
		}
		if o.delErr != nil {
			return tableIdx, o.delErr
		}
		o.deleted = append(o.deleted, tableIdx)
		return tableIdx, nil
	}
	return o.fakeOps.classifyAddDelTable(tableIdx, mask, skipNVectors, nextTableIdx, isAdd)
}

// TestDoctorTrafficVPPOrphan verifies AC-12: leftover Ze-owned policers,
// Ze-tagged (0x5a655443) classify tables, and retained leftClassifySlots emit
// doctor-traffic-vpp-orphan while untagged VPP objects and disconnected VPP
// produce zero findings.
func TestDoctorTrafficVPPOrphan(t *testing.T) {
	meta := diagnostic.Lookup(codeDoctorTrafficVPPOrphan)
	require.NotNil(t, meta, "code %s must be registered", codeDoctorTrafficVPPOrphan)

	registered := false
	for _, chk := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
		if chk.Name == trafficVPPOrphanCheckName {
			registered = true
			assert.Contains(t, chk.Codes, codeDoctorTrafficVPPOrphan)
		}
	}
	require.True(t, registered, "doctor check %s must be registered", trafficVPPOrphanCheckName)

	b := newOpsBackend()
	connected := true
	b.connectedFn = func() bool { return connected }
	prev := activeTrafficVPP.Swap(b)
	t.Cleanup(func() { activeTrafficVPP.CompareAndSwap(b, prev) })

	// 1. Untagged foreign policer only: zero findings.
	ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	ops.policerNames = []string{"operator/eth0"}
	b.mu.Lock()
	err := b.applyWithOps(ops, map[string]traffic.InterfaceQoS{})
	b.mu.Unlock()
	require.NoError(t, err)
	assert.Empty(t, checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{}))

	// 2. Failed Ze startup policer cleanup (with untagged foreign policer alongside).
	ops2 := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	ops2.policerNames = []string{"operator/eth0", "ze/eth0/c1"}
	ops2.deleteByNameFailOn["ze/eth0/c1"] = errors.New("busy")
	b2 := newOpsBackend()
	b2.connectedFn = func() bool { return connected }
	activeTrafficVPP.Store(b2)
	b2.mu.Lock()
	err = b2.applyWithOps(ops2, map[string]traffic.InterfaceQoS{})
	b2.mu.Unlock()
	require.Error(t, err)

	diags := checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorTrafficVPPOrphan, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.NotEmpty(t, diags[0].Fix)
	assert.Contains(t, diags[0].Message, "1 Ze policer")
	assert.Contains(t, diags[0].Message, "ze/eth0/c1")
	assert.NotContains(t, diags[0].Message, "operator/eth0")

	// Disconnected VPP must stay quiet.
	connected = false
	assert.Empty(t, checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{}))
	connected = true

	// Clean cleanup clears the orphan finding.
	delete(ops2.deleteByNameFailOn, "ze/eth0/c1")
	b2.mu.Lock()
	err = b2.applyWithOps(ops2, map[string]traffic.InterfaceQoS{})
	b2.mu.Unlock()
	require.NoError(t, err)
	assert.Empty(t, checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{}))

	// 3. Failed 0x5a655443 classify table cleanup.
	clOps := &orphanClassifyFakeOps{
		fakeOps:   newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5}),
		tables:    []uint32{17},
		failDelOn: map[uint32]error{17: errors.New("in use")},
	}
	b3 := newOpsBackend()
	b3.connectedFn = func() bool { return connected }
	activeTrafficVPP.Store(b3)
	b3.mu.Lock()
	err = b3.applyWithOps(clOps, map[string]traffic.InterfaceQoS{})
	b3.mu.Unlock()
	require.Error(t, err)

	diags = checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorTrafficVPPOrphan, diags[0].Code)
	assert.Contains(t, diags[0].Message, "1 Ze classify table")
	assert.Contains(t, diags[0].Message, "17")

	// 4. Retained leftClassifySlots after an interface disappears from VPP.
	b4 := newOpsBackend()
	b4.connectedFn = func() bool { return connected }
	activeTrafficVPP.Store(b4)
	slotOps := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	filteredQoS := map[string]traffic.InterfaceQoS{
		"eth0": {
			Interface: "eth0",
			Qdisc: traffic.Qdisc{
				Type: traffic.QdiscHTB,
				Classes: []traffic.TrafficClass{{
					Name:    "c1",
					Rate:    1_000_000,
					Filters: []traffic.TrafficFilter{{Type: traffic.FilterProtocol, Value: protocolTCP}},
				}},
			},
		},
	}
	b4.mu.Lock()
	require.NoError(t, b4.applyWithOps(slotOps, filteredQoS))
	// Interface disappears before next reconcile -> releaseClassifyTables keeps left[5].
	delete(slotOps.ifaces, "eth0")
	require.NoError(t, b4.applyWithOps(slotOps, map[string]traffic.InterfaceQoS{}))
	b4.mu.Unlock()

	diags = checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorTrafficVPPOrphan, diags[0].Code)
	assert.Contains(t, diags[0].Message, "classify table")
}

// TestDoctorTrafficVPPOrphanPreservesLeftSlotsOnEarlyReconcileFailure verifies
// that an early failure in releaseOutputs / releaseClassifyTables preserves
// existing leftClassifySlots orphan findings rather than clearing them.
func TestDoctorTrafficVPPOrphanPreservesLeftSlotsOnEarlyReconcileFailure(t *testing.T) {
	b := newOpsBackend()
	b.connectedFn = func() bool { return true }
	prev := activeTrafficVPP.Swap(b)
	t.Cleanup(func() { activeTrafficVPP.CompareAndSwap(b, prev) })

	ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5, "eth1": 6})
	eth1Class := traffic.InterfaceQoS{
		Interface: "eth1",
		Qdisc: traffic.Qdisc{
			Type:    traffic.QdiscHTB,
			Classes: []traffic.TrafficClass{{Name: "c1", Rate: 1_000_000}},
		},
	}
	both := map[string]traffic.InterfaceQoS{
		"eth0": {
			Interface: "eth0",
			Qdisc: traffic.Qdisc{
				Type: traffic.QdiscHTB,
				Classes: []traffic.TrafficClass{{
					Name:    "c1",
					Rate:    1_000_000,
					Filters: []traffic.TrafficFilter{{Type: traffic.FilterProtocol, Value: protocolTCP}},
				}},
			},
		},
		"eth1": eth1Class,
	}

	b.mu.Lock()
	require.NoError(t, b.applyWithOps(ops, both))
	// eth0 disappears -> leftClassifySlots keeps eth0's classify tables.
	delete(ops.ifaces, "eth0")
	require.NoError(t, b.applyWithOps(ops, map[string]traffic.InterfaceQoS{"eth1": eth1Class}))
	b.mu.Unlock()

	diags := checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorTrafficVPPOrphan, diags[0].Code)
	assert.Contains(t, diags[0].Message, "classify table")

	// Next reconcile fails early inside releaseOutputs on eth1: leftClassifySlots
	// orphan state must stay preserved rather than cleared.
	ops.outputFailOn["ze/eth1/c1"] = errors.New("unbind refused")
	b.mu.Lock()
	err := b.applyWithOps(ops, map[string]traffic.InterfaceQoS{})
	b.mu.Unlock()
	require.Error(t, err)

	diags = checkTrafficVPPOrphan(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorTrafficVPPOrphan, diags[0].Code)
	assert.Contains(t, diags[0].Message, "classify table")
}
