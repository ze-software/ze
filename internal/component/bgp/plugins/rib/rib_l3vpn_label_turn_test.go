package rib

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// TestConcurrentCallersShareOneLabelOfAVRF asks for the labels of one VRF from several
// goroutines, and the data plane takes a second for each request.
//
// VALIDATES: every caller gets the same two labels, and the data plane holds two.
// PREVENTS: a second label of one VRF in the kernel that nothing withdraws, as
// after a start, where the retry worker and the route export asked at once.
func TestConcurrentCallersShareOneLabelOfAVRF(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &fakeL3VPNMPLSClient{onRPC: func() { time.Sleep(time.Second) }}
		alloc := newL3VPNLabelAllocator(client)
		got := make([]l3vpnVRFLabels, 4)
		var callers sync.WaitGroup
		for i := range got {
			callers.Go(func() {
				labels, err := alloc.EnsureVRFLabels(context.Background(), 1003)
				if err != nil {
					t.Errorf("caller %d: %v", i, err)
				}
				got[i] = labels
			})
		}
		callers.Wait()
		for i := range got {
			require.Equal(t, got[0], got[i], "caller %d got other labels", i)
		}
		require.NotEqual(t, got[0].IPv4, got[0].IPv6)
		require.Len(t, client.applied, 2, "the data plane holds one label for each address family")
	})
}

// TestReleaseDuringInstallLeavesNoLabel withdraws the labels of a VRF that another
// goroutine still installs.
//
// VALIDATES: the withdrawal follows the installation, and takes both labels.
// PREVENTS: a label of a removed VRF that stays in the kernel.
func TestReleaseDuringInstallLeavesNoLabel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &fakeL3VPNMPLSClient{onRPC: func() { time.Sleep(time.Second) }}
		alloc := newL3VPNLabelAllocator(client)
		var installer sync.WaitGroup
		installer.Go(func() {
			if _, err := alloc.EnsureVRFLabels(context.Background(), 1003); err != nil {
				t.Errorf("install: %v", err)
			}
		})
		time.Sleep(time.Second / 2) // the first request is on its way
		require.NoError(t, alloc.ReleaseVRFLabels(context.Background(), 1003))
		installer.Wait()
		require.Len(t, client.applied, 2)
		require.Len(t, client.removed, 2, "a label of the removed VRF stayed in the data plane")
		_, have := alloc.LabelsForTable(1003)
		require.False(t, have)
	})
}
