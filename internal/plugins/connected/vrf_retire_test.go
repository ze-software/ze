package connected

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// TestConnectedSectionRetireEvictsAndRollsBack verifies that pre-teardown
// retirement of a non-default network instance table withdraws its connected
// prefixes from Loc-RIB and redistribution, evicts o.members and o.opened for
// that table while preserving DefaultTableID, restores the state cleanly on
// rollback, and clears snapshots on commit.
//
// VALIDATES: spec-vrf-5-dynamic AC-2, AC-4, Phase 4 (connected section retire
// & rollback).
// PREVENTS: stale opened stores or connected routes lingering after VRF
// deletion, or rollback failing to re-publish retired connected prefixes.
func TestConnectedSectionRetireEvictsAndRollsBack(t *testing.T) {
	tables := locrib.NewTableSet()
	mainRIB, err := tables.Table(networkinstance.DefaultTableID)
	require.NoError(t, err)
	bus := &recordingBus{}

	obs := newRouteObserver(bus)
	obs.setLocRIB(mainRIB, nil)
	obs.setInstanceStores(localInstanceStores(tables))

	const vrfTable uint32 = 1001
	require.NoError(t, obs.applyInstanceAddr([]byte(`{"name":"eth1","address":"10.0.0.1","prefix-length":24,"family":"ipv4","table-id":1001}`), true))
	obs.handleAddrAdded([]byte(`{"name":"eth0","address":"192.0.2.1","prefix-length":24,"family":"ipv4"}`))

	require.True(t, holds(tables, vrfTable))
	assert.Contains(t, obs.opened, vrfTable)
	assert.Contains(t, obs.members, vrfTable)

	obs.retireTablesForTx("tx-1", []uint32{vrfTable, networkinstance.DefaultTableID})

	assert.False(t, holds(tables, vrfTable), "retired VRF prefix must be withdrawn from Loc-RIB")
	assert.NotContains(t, obs.members, vrfTable)
	assert.NotContains(t, obs.opened, vrfTable)
	assert.NotEmpty(t, obs.prefixes, "default instance prefixes must stay intact")

	actions := redistributed(t, bus)
	require.Len(t, actions, 3)
	assert.Equal(t, redistevents.ActionRemove, actions[2])

	// Rollback restores both o.opened, o.members, Loc-RIB, and redistribution.
	require.NoError(t, obs.rollbackRetired("tx-1"))
	assert.True(t, holds(tables, vrfTable), "rollback must restore retired VRF prefix to Loc-RIB")
	assert.Contains(t, obs.opened, vrfTable)
	assert.Contains(t, obs.members, vrfTable)
	assert.NotContains(t, obs.retiredByTx, "tx-1")
	actions = redistributed(t, bus)
	require.Len(t, actions, 4)
	assert.Equal(t, redistevents.ActionAdd, actions[3])

	// Subsequent retire + commit drops state and discards rollback snapshot.
	obs.retireTablesForTx("tx-2", []uint32{vrfTable})
	assert.Contains(t, obs.retiredByTx, "tx-2")
	obs.clearRetired("tx-2")
	assert.NotContains(t, obs.retiredByTx, "tx-2")
	assert.False(t, holds(tables, vrfTable))
}

func TestConnectedRetiredTableIDsParsing(t *testing.T) {
	raw := []byte(`[
		{"root":"connected","network-instance":"default","table":254},
		{"root":"connected","network-instance":"vrf-red","table":1001},
		{"root":"connected","network-instance":"vrf-red","table":1001},
		{"root":"connected","network-instance":"vrf-blue","table":1002}
	]`)
	tables, err := retiredConnectedTableIDs(raw)
	require.NoError(t, err)
	assert.Equal(t, []uint32{1001, 1002}, tables)
}
