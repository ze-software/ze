// Design: docs/architecture/core-design.md -- per-instance BGP redistribution producer
// Related: producer.go -- EmitBestChange, tableForBestChangeInstance

package redistribute

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// TestBGPProducerEmitsInstanceTables proves EmitBestChange stamps the default
// table (254) for default-instance batches, the VRF table ID for named-instance
// batches, and drops unknown instances rather than leaking into table 254.
func TestBGPProducerEmitsInstanceTables(t *testing.T) {
	prev := networkinstance.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(prev) })
	reg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)
	networkinstance.SetRegistry(reg)

	bus := newTestBus()
	var gotTables []uint32
	RouteChange.Subscribe(bus, func(batch *redistevents.RouteChangeBatch) {
		for _, e := range batch.Entries {
			gotTables = append(gotTables, e.Table)
		}
	})

	change := ribevents.BestChangeEntry{
		Action:       routeaction.Add,
		Prefix:       netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:      netip.MustParseAddr("192.0.2.2"),
		ProtocolType: routeaction.ProtocolEBGP,
	}
	EmitBestChange(bus, &ribevents.BestChangeBatch{
		Family:  family.IPv4Unicast,
		Changes: []ribevents.BestChangeEntry{change},
	})
	EmitBestChange(bus, &ribevents.BestChangeBatch{
		NetworkInstance: "red",
		Family:          family.IPv4Unicast,
		Changes:         []ribevents.BestChangeEntry{change},
	})
	EmitBestChange(bus, &ribevents.BestChangeBatch{
		NetworkInstance: "blue",
		Family:          family.IPv4Unicast,
		Changes:         []ribevents.BestChangeEntry{change},
	})
	EmitBestChange(bus, &ribevents.BestChangeBatch{
		NetworkInstance: "ghost",
		Family:          family.IPv4Unicast,
		Changes:         []ribevents.BestChangeEntry{change},
	})

	assert.Equal(t, []uint32{networkinstance.DefaultTableID, 1001, 1002}, gotTables)
}

// TestBGPProducerUsesBatchTableWithoutRegistry proves EmitBestChange resolves a
// VRF batch's table from BestChangeBatch.Table even if the global
// networkinstance registry has not yet been updated during a live hot-add.
func TestBGPProducerUsesBatchTableWithoutRegistry(t *testing.T) {
	prev := networkinstance.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(prev) })
	emptyReg, err := networkinstance.NewRegistry(nil)
	require.NoError(t, err)
	networkinstance.SetRegistry(emptyReg)

	bus := newTestBus()
	var gotTables []uint32
	RouteChange.Subscribe(bus, func(batch *redistevents.RouteChangeBatch) {
		for _, e := range batch.Entries {
			gotTables = append(gotTables, e.Table)
		}
	})

	change := ribevents.BestChangeEntry{
		Action:       routeaction.Add,
		Prefix:       netip.MustParsePrefix("10.20.0.0/16"),
		NextHop:      netip.MustParseAddr("198.51.100.2"),
		ProtocolType: routeaction.ProtocolEBGP,
	}
	EmitBestChange(bus, &ribevents.BestChangeBatch{
		NetworkInstance: "red",
		Table:           1001,
		Family:          family.IPv4Unicast,
		Changes:         []ribevents.BestChangeEntry{change},
	})
	EmitBestChange(bus, &ribevents.BestChangeBatch{
		NetworkInstance: "ghost",
		Family:          family.IPv4Unicast,
		Changes:         []ribevents.BestChangeEntry{change},
	})

	assert.Equal(t, []uint32{1001}, gotTables)
}
