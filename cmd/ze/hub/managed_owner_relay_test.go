// Design: docs/architecture/fleet-config.md -- monotonic reload grant publication on managedClientOwner
// Related: managed_owner.go -- publishGrant, onReload, stopWith, CancelWithdrawn
// Related: managed_relay.go -- liveRelayGrant, resolvedRelayGrant

package hub

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/managed"
)

// TestRelayGrantPublication verifies that grant publication never blocks on
// o.op (even during stopWith or inside a relayed reload) and rejects stale
// read orders without replacing a newer grant, canceling commands, or waking
// ping.
//
// VALIDATES: spec-fleet-9 AC-16 -- ordered grant publication from acceptPublished.
func TestRelayGrantPublication(t *testing.T) {
	parseGrantTree := func(t *testing.T, grant string) *zeconfig.Tree {
		t.Helper()
		tree, err := zeconfig.ParseTreeForValidation(`bus { hub {
	client edge-01 { address 192.0.2.1; port 1791; secret "edge-device-secret-of-at-least-32-characters"; ` + grant + ` }
} }
`)
		require.NoError(t, err)
		return tree
	}

	t.Run("publication completes while stop holds op and joins client whose goroutine publishes", func(t *testing.T) {
		prevTree := acceptedConfigTree.Swap(nil)
		prevGrant := lastRelayGrant.Swap(nil)
		t.Cleanup(func() {
			acceptedConfigTree.Store(prevTree)
			lastRelayGrant.Store(prevGrant)
		})

		noneTree := parseGrantTree(t, "")
		adminTree := parseGrantTree(t, "relay-profile admin;")
		storeAcceptedConfigTree(noneTree)

		var owner *managedClientOwner
		inClient := make(chan struct{})
		releaseClient := make(chan struct{})
		publishDone := make(chan bool, 1)

		owner = newStandInOwner(t, func() (*managed.ClientConfig, error) {
			return &managed.ClientConfig{Server: ownerHubAddress, RelayGrant: liveRelayGrant}, nil
		}, func(ctx context.Context, _ *managed.ClientConfig) {
			close(inClient)
			<-ctx.Done()
			// While stopWith holds o.op waiting on <-run.done, this client
			// goroutine calls publishGrant cleanly before exiting.
			<-releaseClient
			storeAcceptedConfigTree(adminTree)
			publishDone <- owner.publishGrant(adminTree, 1)
		})
		owner.initGrant(noneTree)

		_, err := owner.startWith(noFlagWrite)
		require.NoError(t, err)
		<-inClient

		stopDone := make(chan error, 1)
		go func() {
			_, err := owner.stopWith(noFlagWrite)
			stopDone <- err
		}()
		// Ensure stopWith has entered join() and holds o.op while waiting.
		require.Eventually(t, func() bool {
			return owner.state().Stopping
		}, 2*time.Second, 5*time.Millisecond)

		close(releaseClient)
		require.True(t, <-publishDone)
		require.NoError(t, <-stopDone)

		name, granted := liveRelayGrant().Profile()
		assert.True(t, granted)
		assert.Equal(t, "admin", name)
	})

	t.Run("older read order does not replace a newer grant", func(t *testing.T) {
		prevTree := acceptedConfigTree.Swap(nil)
		prevGrant := lastRelayGrant.Swap(nil)
		t.Cleanup(func() {
			acceptedConfigTree.Store(prevTree)
			lastRelayGrant.Store(prevGrant)
		})

		noneTree := parseGrantTree(t, "")
		readOnlyTree := parseGrantTree(t, "relay-profile read-only;")
		adminTree := parseGrantTree(t, "relay-profile admin;")

		started := make(chan managed.ClientConfig, 1)
		owner := newStandInOwner(t, func() (*managed.ClientConfig, error) {
			return &managed.ClientConfig{Server: ownerHubAddress, RelayGrant: liveRelayGrant}, nil
		}, runUntilCanceled(started))
		storeAcceptedConfigTree(readOnlyTree)
		owner.initGrant(readOnlyTree)

		_, err := owner.startWith(noFlagWrite)
		require.NoError(t, err)
		client := awaitOwnerRun(t, started)

		// Newer order=2 sets admin and wakes ping once.
		storeAcceptedConfigTree(adminTree)
		require.True(t, owner.publishGrant(adminTree, 2))
		select {
		case <-client.WakePing:
		default:
			t.Fatal("expected wakePing for order 2")
		}

		// Stale order=1 carrying empty grant MUST be ignored: no grant change, no wakePing.
		assert.False(t, owner.publishGrant(noneTree, 1))
		select {
		case <-client.WakePing:
			t.Fatal("unexpected wakePing for stale order 1")
		default:
		}
		name, granted := liveRelayGrant().Profile()
		assert.True(t, granted)
		assert.Equal(t, "admin", name)
		assert.Equal(t, uint64(2), lastRelayGrant.Load().order)
	})

	t.Run("publication inside pool command completes and cancels withdrawn grant", func(t *testing.T) {
		prevTree := acceptedConfigTree.Swap(nil)
		prevGrant := lastRelayGrant.Swap(nil)
		t.Cleanup(func() {
			acceptedConfigTree.Store(prevTree)
			lastRelayGrant.Store(prevGrant)
		})

		adminTree := parseGrantTree(t, "relay-profile admin;")
		noneTree := parseGrantTree(t, "")
		storeAcceptedConfigTree(adminTree)

		owner := newStandInOwner(t, func() (*managed.ClientConfig, error) {
			return &managed.ClientConfig{Server: ownerHubAddress, RelayGrant: liveRelayGrant}, nil
		}, runUntilCanceled(make(chan managed.ClientConfig, 1)))
		owner.initGrant(adminTree)
		_, err := owner.startWith(noFlagWrite)
		require.NoError(t, err)

		// Simulate a command executing on the owner's pool calling publishGrant
		// (as a relayed reload tail does). It must return immediately and must
		// not deadlock against o.op or pool.mu.
		done := make(chan bool, 1)
		go func() {
			storeAcceptedConfigTree(noneTree)
			done <- owner.publishGrant(noneTree, 3)
		}()
		select {
		case published := <-done:
			require.True(t, published)
		case <-time.After(2 * time.Second):
			t.Fatal("publishGrant deadlocked")
		}
		_, granted := liveRelayGrant().Profile()
		assert.False(t, granted)
	})
}
