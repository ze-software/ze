package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

// VALIDATES: after the process manager took the objects of the interfaces away and
// put them back, the listing counts into the objects that are shown, for an
// interface of the configuration and for a device of the system.
// PREVENTS: an interface that is present and whose bytes stand still, because the
// listing writes into the numbers of an object that is gone.
//
// MUTATION: drop dropHandles from interfaceListing.publish.
func TestListingCountsIntoObjectsThatWerePutBack(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	list(card("eth0", 2, 100), card("test0", 9, 100))
	list(card("eth0", 2, 130), card("test0", 9, 130))
	before := scrapeTraffic(t)
	require.InDelta(t, 30, before.bytesIn(t, "wan0", ""), 0)
	require.InDelta(t, 30, before.bytesIn(t, "test0", ""), 0)

	held := metrics.HoldSubjectObjects(componentNameInterface)
	metrics.RemoveSubjectObjects(componentNameInterface)
	held.PutBack()
	list(card("eth0", 2, 200), card("test0", 9, 200)) // Ze counts from here.
	list(card("eth0", 2, 205), card("test0", 9, 207))

	after := scrapeTraffic(t)
	assert.InDelta(t, 35, after.bytesIn(t, "wan0", ""), 0)
	assert.InDelta(t, 37, after.bytesIn(t, "test0", ""), 0)
}
