// Design: docs/architecture/iface/logical-name-resolution.md -- backend-typed Binding index accessors
// Related: iface.go -- Binding.VPPIndex, Binding.KernelIndex, LinkIdentity, SameLink

package iface

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-2 -- Binding.VPPIndex and Binding.KernelIndex enforce backend
// provenance and numeric bounds (rejecting 0/local0, negative values, VPP
// unset sentinel ^uint32(0), overflow, and mismatched or empty backends), and
// LinkIdentity / SameLink compare links strictly within their backend
// namespace.
// PREVENTS: a caller extracting a kernel ifindex as a VPP sw_if_index (or
// vice versa), programming local0 (index 0) or VPP's unset sentinel (~0), or
// conflating identical integers from two different backends.
func TestBindingTypedAccessors(t *testing.T) {
	const (
		logicalName = "uplink"
		osName      = "eth0"
	)

	t.Run("VPPIndex", func(t *testing.T) {
		b := NewTestBinding(logicalName, osName, vppBackendName, 1)
		idx, err := b.VPPIndex()
		require.NoError(t, err)
		assert.Equal(t, uint32(1), idx)

		maxValid := int64(^uint32(0) - 1)
		if int64(math.MaxInt) >= maxValid {
			bMax := NewTestBinding(logicalName, osName, vppBackendName, int(maxValid))
			gotMax, err := bMax.VPPIndex()
			require.NoError(t, err)
			assert.Equal(t, ^uint32(0)-1, gotMax)
		}

		for _, tc := range []struct {
			name        string
			backend     string
			index       int
			wantSubstrs []string
		}{
			{
				name:        "zero local0 rejected",
				backend:     vppBackendName,
				index:       0,
				wantSubstrs: []string{logicalName, vppBackendName, "0"},
			},
			{
				name:        "negative index rejected",
				backend:     vppBackendName,
				index:       -1,
				wantSubstrs: []string{logicalName, vppBackendName, "-1"},
			},
			{
				name:        "kernel backend rejected",
				backend:     kernelBackendName,
				index:       7,
				wantSubstrs: []string{logicalName, vppBackendName, kernelBackendName},
			},
			{
				name:        "empty backend rejected",
				backend:     "",
				index:       7,
				wantSubstrs: []string{logicalName, vppBackendName, `""`},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := NewTestBinding(logicalName, osName, tc.backend, tc.index).VPPIndex()
				require.Error(t, err)
				assert.Zero(t, got)
				for _, sub := range tc.wantSubstrs {
					assert.Contains(t, err.Error(), sub)
				}
			})
		}

		if int64(math.MaxInt) >= int64(^uint32(0)) {
			t.Run("unset sentinel rejected", func(t *testing.T) {
				got, err := NewTestBinding(logicalName, osName, vppBackendName, int(^uint32(0))).VPPIndex()
				require.Error(t, err)
				assert.Zero(t, got)
				assert.Contains(t, err.Error(), logicalName)
				assert.Contains(t, err.Error(), vppBackendName)
			})
		}
		if int64(math.MaxInt) >= int64(^uint32(0))+1 {
			t.Run("overflow past uint32 rejected", func(t *testing.T) {
				overflow := int(int64(^uint32(0)) + 1)
				got, err := NewTestBinding(logicalName, osName, vppBackendName, overflow).VPPIndex()
				require.Error(t, err)
				assert.Zero(t, got)
				assert.Contains(t, err.Error(), logicalName)
			})
		}
	})

	t.Run("KernelIndex", func(t *testing.T) {
		b := NewTestBinding(logicalName, osName, kernelBackendName, 1)
		idx, err := b.KernelIndex()
		require.NoError(t, err)
		assert.Equal(t, 1, idx)

		for _, tc := range []struct {
			name        string
			backend     string
			index       int
			wantSubstrs []string
		}{
			{
				name:        "zero index rejected",
				backend:     kernelBackendName,
				index:       0,
				wantSubstrs: []string{logicalName, kernelBackendName, "0"},
			},
			{
				name:        "negative index rejected",
				backend:     kernelBackendName,
				index:       -1,
				wantSubstrs: []string{logicalName, kernelBackendName, "-1"},
			},
			{
				name:        "vpp backend rejected",
				backend:     vppBackendName,
				index:       7,
				wantSubstrs: []string{logicalName, kernelBackendName, vppBackendName},
			},
			{
				name:        "empty backend rejected",
				backend:     "",
				index:       7,
				wantSubstrs: []string{logicalName, kernelBackendName, `""`},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := NewTestBinding(logicalName, osName, tc.backend, tc.index).KernelIndex()
				require.Error(t, err)
				assert.Zero(t, got)
				for _, sub := range tc.wantSubstrs {
					assert.Contains(t, err.Error(), sub)
				}
			})
		}
	})

	t.Run("LinkIdentity and SameLink", func(t *testing.T) {
		kBinding := NewTestBinding(logicalName, osName, kernelBackendName, 5)
		kEventSame := NewTestLinkEvent(logicalName, LinkUp, kernelBackendName, 5)
		kEventDiffIdx := NewTestLinkEvent(logicalName, LinkUp, kernelBackendName, 6)
		vppEventSameIdx := NewTestLinkEvent(logicalName, LinkUp, vppBackendName, 5)
		zeroBinding := NewTestBinding(logicalName, osName, kernelBackendName, 0)
		zeroEvent := NewTestLinkEvent(logicalName, LinkUp, kernelBackendName, 0)

		assert.Equal(t, kBinding.LinkIdentity(), kEventSame.LinkIdentity())
		assert.True(t, kBinding.SameLink(kEventSame))

		assert.NotEqual(t, kBinding.LinkIdentity(), kEventDiffIdx.LinkIdentity())
		assert.False(t, kBinding.SameLink(kEventDiffIdx))

		assert.NotEqual(t, kBinding.LinkIdentity(), vppEventSameIdx.LinkIdentity())
		assert.False(t, kBinding.SameLink(vppEventSameIdx))

		assert.False(t, zeroBinding.SameLink(zeroEvent))
		assert.False(t, kBinding.SameLink(zeroEvent))
	})
}
