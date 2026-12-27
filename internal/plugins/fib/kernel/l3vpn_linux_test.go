//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- VRF master device resolution for L3VPN OpPop
package fibkernel

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

type vrfResolveNetlinkHandle struct {
	netlinkHandle
	links   []netlink.Link
	listErr error
	loIndex int
	loErr   error
}

func (h *vrfResolveNetlinkHandle) LinkList() ([]netlink.Link, error) {
	if h.listErr != nil {
		return nil, h.listErr
	}
	return h.links, nil
}

func (h *vrfResolveNetlinkHandle) LinkByName(name string) (netlink.Link, error) {
	if name == "lo" {
		if h.loErr != nil {
			return nil, h.loErr
		}
		d := &netlink.Device{}
		d.Index, d.Name = h.loIndex, "lo"
		return d, nil
	}
	return nil, errors.New("link not found")
}

// VALIDATES: spec-vrf-8a AC-1, AC-4 -- resolveVRFDevice selects the single
// *netlink.Vrf whose Table equals popTableID and fails closed on zero or
// multiple matches or LinkList failure without ever falling back to lo;
// resolvePopDevice routes table 0 and 254 to lo and VRF tables to resolveVRFDevice.
// PREVENTS: a missing or ambiguous VRF device silently falling back to lo and
// leaking VRF MPLS traffic into the main routing table.
func TestResolveVRFDevice(t *testing.T) {
	vrfLink := func(idx int, name string, table uint32) *netlink.Vrf {
		vrf := &netlink.Vrf{Table: table}
		vrf.Index = idx
		vrf.Name = name
		return vrf
	}
	loLink := &netlink.Device{}
	loLink.Index, loLink.Name = 1, "lo"
	dummyLink := &netlink.Dummy{}
	dummyLink.Index, dummyLink.Name = 2, "eth0"
	vrf1000 := vrfLink(42, "vrf-red", 1000)
	vrf1001 := vrfLink(43, "vrf-blue", 1001)
	vrf1000Dup := vrfLink(44, "vrf-red2", 1000)

	t.Run("exact match selects VRF link index", func(t *testing.T) {
		nb := &netlinkBackend{
			handle: &vrfResolveNetlinkHandle{
				links:   []netlink.Link{loLink, dummyLink, vrf1001, vrf1000},
				loIndex: 1,
			},
		}
		idx, err := nb.resolveVRFDevice(1000)
		require.NoError(t, err)
		assert.Equal(t, 42, idx)

		popIdx, err := nb.resolvePopDevice(80000, 1000)
		require.NoError(t, err)
		assert.Equal(t, 42, popIdx)
	})

	t.Run("table 0 and DefaultTableID resolve lo", func(t *testing.T) {
		nb := &netlinkBackend{
			handle: &vrfResolveNetlinkHandle{
				loIndex: 1,
				listErr: errors.New("must not list links for lo pop"),
			},
		}
		idx0, err := nb.resolvePopDevice(100, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, idx0)

		idxMain, err := nb.resolvePopDevice(101, networkinstance.DefaultTableID)
		require.NoError(t, err)
		assert.Equal(t, 1, idxMain)
	})

	t.Run("zero matching VRF fails closed without lo fallback", func(t *testing.T) {
		nb := &netlinkBackend{
			handle: &vrfResolveNetlinkHandle{
				links:   []netlink.Link{loLink, dummyLink, vrf1001},
				loIndex: 1,
			},
		}
		idx, err := nb.resolveVRFDevice(1000)
		require.Error(t, err)
		assert.Zero(t, idx)
		assert.Equal(t, "fib-kernel: no VRF device found for table 1000", err.Error())

		popIdx, popErr := nb.resolvePopDevice(80000, 1000)
		require.Error(t, popErr)
		assert.Zero(t, popIdx)
		assert.Equal(t, "fib-kernel: no VRF device found for table 1000", popErr.Error())
	})

	t.Run("multiple matching VRFs fail closed", func(t *testing.T) {
		nb := &netlinkBackend{
			handle: &vrfResolveNetlinkHandle{
				links:   []netlink.Link{loLink, vrf1000, vrf1000Dup},
				loIndex: 1,
			},
		}
		idx, err := nb.resolveVRFDevice(1000)
		require.Error(t, err)
		assert.Zero(t, idx)
		assert.Equal(t, "fib-kernel: multiple VRF devices found for table 1000", err.Error())
	})

	t.Run("LinkList failure propagates", func(t *testing.T) {
		nb := &netlinkBackend{
			handle: &vrfResolveNetlinkHandle{
				listErr: errors.New("netlink list failed"),
			},
		}
		idx, err := nb.resolveVRFDevice(1000)
		require.Error(t, err)
		assert.Zero(t, idx)
		assert.Contains(t, err.Error(), "list links for VRF table 1000")
	})
}
