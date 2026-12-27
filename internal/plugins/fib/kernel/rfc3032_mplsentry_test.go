// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- MPLS forwarding-entry dispatch tests
package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
)

type mplsSwapRec struct {
	in         uint32
	out        []uint32
	nh         netip.Addr
	popTableID uint32
}

// mplsMockBackend implements routeBackend, richRouteBackend (promoted) and
// mplsBackend so tests can verify labeled IP routes and AF_MPLS swap/pop.
type mplsMockBackend struct {
	*richMockBackend
	swapsAdded   []mplsSwapRec
	swapsDeleted []uint32
}

func (m *mplsMockBackend) addMPLSSwap(in uint32, out []uint32, nh netip.Addr, popTableID, _ uint32, _ bool) error { //nolint:unparam // mock satisfies the mplsBackend error contract
	m.swapsAdded = append(m.swapsAdded, mplsSwapRec{in: in, out: out, nh: nh, popTableID: popTableID})
	return nil
}

func (m *mplsMockBackend) delMPLSSwap(in uint32) error { //nolint:unparam // mock satisfies the mplsBackend error contract
	m.swapsDeleted = append(m.swapsDeleted, in)
	return nil
}

func newMPLSMockBackend() *mplsMockBackend {
	return &mplsMockBackend{richMockBackend: newRichMockBackend()}
}

// mplsContextMockBackend extends mplsMockBackend with mplsContextBackend so
// private-table OpPush handling can be verified without Linux netlink sockets.
type mplsContextMockBackend struct {
	*mplsMockBackend
	contextsAdded []RichRoute
}

func (m *mplsContextMockBackend) addMPLSContext(r RichRoute) error { //nolint:unparam // mock satisfies the mplsContextBackend error contract
	m.contextsAdded = append(m.contextsAdded, r)
	return nil
}

func (m *mplsContextMockBackend) delMPLSContext(_ netip.Prefix, _ uint32) error { //nolint:unparam // mock satisfies the mplsContextBackend error contract
	return nil
}

func (m *mplsContextMockBackend) mplsContextCount() int {
	return len(m.contextsAdded)
}

// VALIDATES: AC-4 -- a labeled table-0 push arriving from sysrib programs an
// IP route with the imposed label stack via the rich-route backend and is
// tracked for the gauge.
func TestHandleMPLSEntryPush(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)

	f.processEvent(makeSysribPayload([]incomingChange{{
		Action:  routeaction.Add,
		TableID: mainTableID,
		Prefix:  netip.MustParsePrefix("10.0.0.9/32"),
		Labels:  []uint32{16000},
		NextHop: netip.MustParseAddr("10.0.0.5"),
	}}))

	// First install uses Add (RouteAdd) so it fails safe on a foreign route rather
	// than clobbering it; it does not Replace.
	require.Len(t, mb.richAdded, 1)
	assert.Empty(t, mb.richReplaced, "first install must not Replace (would clobber a foreign route)")
	assert.Equal(t, netip.MustParsePrefix("10.0.0.9/32"), mb.richAdded[0].Prefix)
	assert.Equal(t, []uint32{16000}, mb.richAdded[0].Labels)
	assert.True(t, f.mplsInstalled[mainRoute("10.0.0.9/32")])
	assert.Equal(t, 1, f.mplsCountLocked())
}

// TestHandleMPLSEntryPushImplicitNull: a push whose stack is empty, because the
// producer's downstream label was Implicit NULL, installs the FEC as a plain
// IP route via the next hop instead of being refused — both in the main table via
// sysrib and on a private push context via (mpls-fib, entry).
//
// RFC requirement: RFC3032-2.1-1 positive -- a push entry whose label stack is empty (the Implicit NULL label was dropped) installs the FEC as a route via the next hop with no label: 3 never appears in the encapsulation.
func TestHandleMPLSEntryPushImplicitNull(t *testing.T) {
	fec := netip.MustParsePrefix("10.0.0.9/32")
	nh := netip.MustParseAddr("10.0.0.5")

	// (a) Table-0 Implicit NULL route arrives via sysrib with empty Labels and
	// installs as a plain IP route via the next hop with no MPLS encap.
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)

	f.processEvent(makeSysribPayload([]incomingChange{{
		Action:  routeaction.Add,
		TableID: mainTableID,
		Prefix:  fec,
		NextHop: nh,
	}}))

	assert.Equal(t, nh.String(), mb.added[fec.String()], "table-0 Implicit NULL route is installed via the next hop")
	assert.Empty(t, mb.richAdded, "no MPLS encap or label 3 is imposed on table-0 Implicit NULL route")
	assert.Equal(t, nh.String(), f.installed[mainRoute(fec.String())], "tracked so the withdraw removes it")
	assert.Empty(t, f.mplsInstalled, "unlabeled Implicit NULL route carries no MPLS encap")

	// (b) Private-table OpPush with empty OutLabels via (mpls-fib, entry)
	// installs the private context with empty Labels and the next hop.
	ctxMB := &mplsContextMockBackend{mplsMockBackend: newMPLSMockBackend()}
	ctxF := newFIBKernel(ctxMB)
	var ackErr error
	ctxF.handleMPLSEntry(&mplsfibevents.EntryBatch{
		Entries: []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionAdd,
			Op:      mplsfibevents.OpPush,
			TableID: 0x5a000001,
			FEC:     fec,
			NextHop: nh,
		}},
		Acknowledge: func(err error) { ackErr = err },
	})

	require.NoError(t, ackErr, "private-table empty push stack is installed, not refused")
	require.Len(t, ctxMB.contextsAdded, 1, "private context installed")
	assert.Equal(t, uint32(0x5a000001), ctxMB.contextsAdded[0].TableID)
	assert.Equal(t, fec, ctxMB.contextsAdded[0].Prefix)
	assert.Equal(t, nh, ctxMB.contextsAdded[0].NextHop, "forwarded via the next hop")
	assert.Empty(t, ctxMB.contextsAdded[0].Labels, "no label is imposed")
}

// VALIDATES: mpls-2 -- re-advertising a FEC with a new label Replaces ze's own
// route (so the new label is imposed), while the first install used Add.
func TestHandleMPLSEntryPushRelabel(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)
	fec := netip.MustParsePrefix("10.0.0.9/32")
	nh := netip.MustParseAddr("10.0.0.5")

	f.processEvent(makeSysribPayload([]incomingChange{{
		Action:  routeaction.Add,
		TableID: mainTableID,
		Prefix:  fec,
		Labels:  []uint32{16000},
		NextHop: nh,
	}}))
	f.processEvent(makeSysribPayload([]incomingChange{{
		Action:  routeaction.Update,
		TableID: mainTableID,
		Prefix:  fec,
		Labels:  []uint32{17000},
		NextHop: nh,
	}}))

	require.Len(t, mb.richAdded, 1, "first install uses Add")
	assert.Equal(t, []uint32{16000}, mb.richAdded[0].Labels)
	require.Len(t, mb.richReplaced, 1, "relabel of ze's own push uses Replace")
	assert.Equal(t, []uint32{17000}, mb.richReplaced[0].Labels, "latest label wins")
	assert.Equal(t, 1, f.mplsCountLocked(), "still a single FEC route")
}

// VALIDATES: AC-3 -- a swap entry programs an AF_MPLS route keyed by in-label,
// and remove withdraws it.
func TestHandleMPLSEntrySwapAndRemove(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)

	f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
		Action:    mplsfibevents.ActionAdd,
		Op:        mplsfibevents.OpSwap,
		InLabel:   1000,
		OutLabels: []uint32{2000},
		NextHop:   netip.MustParseAddr("10.0.0.5"),
	}}})
	require.Len(t, mb.swapsAdded, 1)
	assert.Equal(t, uint32(1000), mb.swapsAdded[0].in)
	assert.Equal(t, []uint32{2000}, mb.swapsAdded[0].out)
	_, installed := f.mplsSwaps[1000]
	assert.True(t, installed)

	f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
		Action:  mplsfibevents.ActionRemove,
		Op:      mplsfibevents.OpSwap,
		InLabel: 1000,
	}}})
	require.Len(t, mb.swapsDeleted, 1)
	assert.Equal(t, uint32(1000), mb.swapsDeleted[0])
	assert.Empty(t, f.mplsSwaps)
}

// VALIDATES: a pop entry programs an AF_MPLS route with no outgoing labels.
func TestHandleMPLSEntryPop(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)

	f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
		Action:  mplsfibevents.ActionAdd,
		Op:      mplsfibevents.OpPop,
		InLabel: 1001,
		NextHop: netip.MustParseAddr("10.0.0.9"),
	}}})
	require.Len(t, mb.swapsAdded, 1)
	assert.Equal(t, uint32(1001), mb.swapsAdded[0].in)
	assert.Empty(t, mb.swapsAdded[0].out, "pop has no outgoing label stack")
}

// VALIDATES: an out-of-range label is rejected and not programmed.
func TestHandleMPLSEntryRejectsBadLabel(t *testing.T) {
	mb := newMPLSMockBackend()
	f := newFIBKernel(mb)

	f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
		Action:  mplsfibevents.ActionAdd,
		Op:      mplsfibevents.OpSwap,
		InLabel: mplsfibevents.MaxLabel + 1,
		NextHop: netip.MustParseAddr("10.0.0.5"),
	}}})
	assert.Empty(t, mb.swapsAdded, "out-of-range in-label rejected")
	assert.Empty(t, f.mplsSwaps)
}
