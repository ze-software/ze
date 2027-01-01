//go:build integration && linux

// Design: docs/architecture/mpls/mpls-kernel.md -- the AF_MPLS drift check against a live kernel
// Related: mplsdrift.go -- checkLabelDrift
// Related: mplsentry_linux.go -- addMPLSSwap, listZeMPLSSwaps, listMPLSDevices

package fibkernel

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/drift"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: AC-4 on Linux -- each form of label entry Ze installs (swap, pop to a
// next hop, pop into the main table, pop into a VRF) reads back from the kernel as
// what Ze asked, so the drift check is clean, and a label changed, removed or added
// behind Ze is reported.
// PREVENTS: a netlink field that reads back in another form and makes every label
// of that form drift on a healthy router.
func TestMPLSIntegration_DriftCheck(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		newMPLSTestbed(t, h)

		const driftVRFTable = uint32(1000)
		attrs := netlink.NewLinkAttrs()
		attrs.Name = "vrf1000"
		if addErr := h.LinkAdd(&netlink.Vrf{LinkAttrs: attrs, Table: driftVRFTable}); addErr != nil {
			if errors.Is(addErr, unix.EOPNOTSUPP) {
				t.Skip("this kernel has no VRF driver (CONFIG_NET_VRF)")
			}
			require.NoError(t, addErr)
		}
		vrf, err := h.LinkByName("vrf1000")
		require.NoError(t, err)
		require.NoError(t, h.LinkSetUp(vrf))

		f := newFIBKernel(newTestBackend(h))
		pop := mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpPop, Source: 2}
		popNextHop, popMain, popVRF := pop, pop, pop
		popNextHop.InLabel, popNextHop.NextHop = 101, mplsNextHop
		popMain.InLabel = 102
		popVRF.InLabel, popVRF.TableID = 103, driftVRFTable
		var refused error
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpSwap, InLabel: 100,
				OutLabels: []uint32{200, 300}, NextHop: mplsNextHop, Source: 2,
			}, popNextHop, popMain, popVRF},
			Acknowledge: func(err error) { refused = err },
		})
		require.NoError(t, refused)

		clean := f.checkDrift()
		assert.Equal(t, string(drift.StatusClean), clean.Status, "findings %+v, error %q", clean.Findings, clean.Error)
		assert.Equal(t, 4, clean.Checked)

		installed := mplsRoutes(t, h)
		changed := installed[100]
		changed.NewDst = &netlink.MPLSDestination{Labels: []int{201, 300}}
		require.NoError(t, h.RouteReplace(&changed))
		removed := installed[101]
		require.NoError(t, h.RouteDel(&removed))
		added := installed[102]
		label := 104
		added.MPLSDst = &label
		require.NoError(t, h.RouteAdd(&added))

		out := f.checkDrift()
		assert.Equal(t, string(drift.StatusDrifted), out.Status)
		require.Len(t, out.Findings, 3, "%+v", out.Findings)
		assert.Equal(t, "mpls label 100", out.Findings[0].Subject)
		assert.Equal(t, string(drift.KindMismatch), out.Findings[0].Kind)
		assert.Equal(t, "out-labels", out.Findings[0].Detail)
		assert.Equal(t, "mpls label 101", out.Findings[1].Subject)
		assert.Equal(t, string(drift.KindMissing), out.Findings[1].Kind)
		assert.Equal(t, "mpls label 104", out.Findings[2].Subject)
		assert.Equal(t, string(drift.KindExtra), out.Findings[2].Kind)
	})
}
