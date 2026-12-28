package sysrib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	_ "github.com/ze-software/ze/internal/plugins/static/events"
)

// VALIDATES: Phase 2 sysrib wiring: a unicast BestChangeEntry carrying
// NextHopTableID = 254 without NextHop or Interface passes
// routeViewUnicastMissingTarget and routeViewValidateOutputEntry, while
// NextHopTableID = 0 without a target remains refused.
// PREVENTS: regressions rejecting valid next-table targets or accepting
// targetless entries with NextHopTableID == 0.
func TestSysribNextHopTablePhase1Wiring(t *testing.T) {
	entry := sysribevents.BestChangeEntry{
		Prefix:         netip.MustParsePrefix("10.1.0.0/24"),
		TableID:        1001,
		NextHopTableID: 254,
		Protocol:       "static",
		Action:         routeaction.Add,
		RouteType:      routetype.Unicast,
	}

	assert.False(t, routeViewUnicastMissingTarget(&entry))
	require.NoError(t, routeViewValidateOutputEntry(family.IPv4Unicast, &entry))

	entry.NextHopTableID = 0
	assert.True(t, routeViewUnicastMissingTarget(&entry))
	err := routeViewValidateOutputEntry(family.IPv4Unicast, &entry)
	require.Error(t, err)
	var missingTarget *routeViewMissingTargetError
	require.ErrorAs(t, err, &missingTarget)
}
