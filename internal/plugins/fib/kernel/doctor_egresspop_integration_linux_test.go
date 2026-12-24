//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- strict reverse path filtering drops an egress pop
// Detail: doctor_egresspop_linux.go -- checkEgressPopFilter, the check judged here against a live kernel
// Related: mplsframe_integration_linux_test.go -- the veth harness and the labeled frame

package fibkernel

import (
	"net/netip"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/diagnostic"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestMPLSIntegration_EgressPopFilterCheckAgreesWithTheKernel sets strict
// filtering for every interface, then applies the check's own fix.
//
// VALIDATES: under conf.all 1 and conf.lo 0 the kernel delivers no popped
// packet and the check reports it; after conf.lo is 2, with conf.all still 1,
// the kernel delivers the same packet and the check is silent.
// PREVENTS: a check that reads the wrong key, and a fix that clears the finding
// while the kernel still drops the packets.
func TestMPLSIntegration_EgressPopFilterCheckAgreesWithTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		bed := newMPLSTestbed(t, h)
		bed.enableInput()

		f := newFIBKernel(newTestBackend(h))
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionAdd,
			Op:      mplsfibevents.OpPop,
			InLabel: 102,
		}}})
		require.Contains(t, mplsRoutes(t, h), 102, "egress pop route in the kernel")

		conn, port := listenUDP(t)
		inner := ipv4UDP(mplsNextHop, netip.MustParseAddr("10.0.0.1"), port, []byte("egress"))
		ctx := diagnostic.DoctorCheckContext{Tree: labelWorkOnKernelFIB()}

		writeReversePathFilter(t, "all", "1")
		bed.inject([]uint32{102}, inner)
		requireNoDatagram(t, conn, "strict filtering is on for every interface")
		diags := checkEgressPopFilter(ctx)
		require.Len(t, diags, 1, "the kernel drops the packet, so the check must report it")
		assert.Equal(t, codeDoctorMPLSEgressPopFiltered, diags[0].Code)
		require.Equal(t, "sysctl -w net.ipv4.conf.lo.rp_filter=2", diags[0].Fix)

		// The write the fix names.
		writeReversePathFilter(t, "lo", "2")
		bed.inject([]uint32{102}, inner)
		assert.Equal(t, []byte("egress"), awaitDatagram(t, conn), "the fix must let the popped packet through")
		assert.Empty(t, checkEgressPopFilter(ctx), "the kernel delivers the packet, so the check must be silent")
	})
}

// writeReversePathFilter sets the rp_filter key of one scope in the namespace
// of the calling thread. The caller MUST be inside withNetNS.
func writeReversePathFilter(t *testing.T, scope, value string) {
	t.Helper()
	knob := "/proc/sys/net/ipv4/conf/" + scope + "/rp_filter"
	require.NoError(t, os.WriteFile(knob, []byte(value), 0o644), "write %s", knob)
}
