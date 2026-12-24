// Design: docs/architecture/config/transaction-protocol.md -- running peer config protection
// Related: reactor_api.go -- recordCreatedPeerLocked, createdPeerNameCollisionLocked
// Related: reactor_peers.go -- AddDynamicPeer

package reactor

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestRecordCreatedPeerRefusesOperatorNameCollision proves AC-22: when
// `create bgp peer <addr>` derives a name (peer-<addr>) that already belongs to
// an operator-configured peer at a different address, AddDynamicPeer and
// recordCreatedPeerLocked refuse with an operator error naming what collided,
// why it matters, and the exact fix, leaving both the operator's running peer
// and the running config tree completely untouched.
func TestRecordCreatedPeerRefusesOperatorNameCollision(t *testing.T) {
	const collidingName = "peer-192.0.2.7"
	operatorAddr := netip.MustParseAddr("198.51.100.1")
	createdAddr := netip.MustParseAddr("192.0.2.7")

	operatorEntry := func() map[string]any {
		return map[string]any{
			"connection": map[string]any{
				"remote": map[string]any{"ip": operatorAddr.String()},
				"local":  map[string]any{"ip": "auto"},
			},
			"session": map[string]any{
				"asn": map[string]any{"remote": "65002"},
			},
		}
	}

	t.Run("AddDynamicPeer refuses collision before publishing and preserves operator peer", func(t *testing.T) {
		r := newDynamicPeerReactor(t, 65001, 0x0A000001)
		api := &reactorAPIAdapter{r: r}

		opSettings := NewPeerSettings(operatorAddr, 65001, 65002, 0x0A000001)
		opSettings.Name = collidingName
		require.NoError(t, r.AddPeer(opSettings))

		api.SetConfigTree(map[string]any{
			"bgp": map[string]any{
				"router-id": "10.0.0.1",
				"session":   map[string]any{"asn": map[string]any{"local": "65001"}},
				"peer": map[string]any{
					collidingName: operatorEntry(),
				},
			},
		})

		err := api.AddDynamicPeer(createdAddr, map[string]any{
			"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
			"session":    map[string]any{"asn": map[string]any{"remote": "65003"}},
		})
		require.Error(t, err, "colliding derived name must be refused")

		var opErr *opererr.Error
		require.True(t, errors.As(err, &opErr), "refusal must be an operator error, got %T: %v", err, err)
		assert.Contains(t, opErr.Problem(), createdAddr.String())
		assert.Contains(t, opErr.Problem(), collidingName)
		assert.Contains(t, opErr.Problem(), operatorAddr.String())
		assert.Contains(t, opErr.Why(), collidingName)
		assert.Contains(t, opErr.Fix(), "set bgp peer")
		assert.Contains(t, opErr.Fix(), createdAddr.String())

		// No peer may have been published at 192.0.2.7, and the operator peer at
		// 198.51.100.1 must remain intact in both r.peers and r.configTree.
		r.mu.RLock()
		_, createdExists := r.findPeerByAddr(createdAddr)
		opPeer, opExists := r.findPeerByAddr(operatorAddr)
		r.mu.RUnlock()
		assert.False(t, createdExists, "colliding peer must not be published into r.peers")
		require.True(t, opExists, "operator peer must remain in r.peers")
		assert.Equal(t, collidingName, opPeer.Settings().Name)
		assert.Empty(t, api.CreatedPeers(), "refused create must not mark createdPeers")

		peers := runningPeerList(t, api)
		require.Contains(t, peers, collidingName)
		entry, ok := peers[collidingName].(map[string]any)
		require.True(t, ok)
		conn, _ := entry["connection"].(map[string]any)
		remote, _ := conn["remote"].(map[string]any)
		assert.Equal(t, operatorAddr.String(), remote["ip"],
			"operator peer entry in running config tree must remain untouched")
	})

	t.Run("recordCreatedPeerLocked refuses direct overwrite of operator config entry", func(t *testing.T) {
		r := newDynamicPeerReactor(t, 65001, 0x0A000001)
		api := &reactorAPIAdapter{r: r}

		api.SetConfigTree(map[string]any{
			"bgp": map[string]any{
				"router-id": "10.0.0.1",
				"session":   map[string]any{"asn": map[string]any{"local": "65001"}},
				"peer": map[string]any{
					collidingName: operatorEntry(),
				},
			},
		})

		r.mu.Lock()
		err := r.recordCreatedPeerLocked(createdAddr, collidingName, map[string]any{
			"connection": map[string]any{
				"remote": map[string]any{"ip": createdAddr.String()},
			},
		})
		r.mu.Unlock()
		require.Error(t, err)

		var opErr *opererr.Error
		require.True(t, errors.As(err, &opErr))
		assert.Contains(t, opErr.Problem(), collidingName)
		assert.Contains(t, opErr.Problem(), operatorAddr.String())
		assert.Empty(t, api.CreatedPeers())

		peers := runningPeerList(t, api)
		entry, ok := peers[collidingName].(map[string]any)
		require.True(t, ok)
		conn, _ := entry["connection"].(map[string]any)
		remote, _ := conn["remote"].(map[string]any)
		assert.Equal(t, operatorAddr.String(), remote["ip"],
			"recordCreatedPeerLocked must leave operator entry untouched on collision")
	})

	t.Run("non-colliding create still succeeds and keeps operator peer intact", func(t *testing.T) {
		r := newDynamicPeerReactor(t, 65001, 0x0A000001)
		api := &reactorAPIAdapter{r: r}

		opSettings := NewPeerSettings(operatorAddr, 65001, 65002, 0x0A000001)
		opSettings.Name = collidingName
		require.NoError(t, r.AddPeer(opSettings))

		api.SetConfigTree(map[string]any{
			"bgp": map[string]any{
				"router-id": "10.0.0.1",
				"session":   map[string]any{"asn": map[string]any{"local": "65001"}},
				"peer": map[string]any{
					collidingName: operatorEntry(),
				},
			},
		})

		otherAddr := netip.MustParseAddr("192.0.2.8")
		require.NoError(t, api.AddDynamicPeer(otherAddr, map[string]any{
			"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
			"session":    map[string]any{"asn": map[string]any{"remote": "65004"}},
		}))

		peers := runningPeerList(t, api)
		require.Contains(t, peers, collidingName)
		require.Contains(t, peers, "peer-192.0.2.8")

		opEntry, _ := peers[collidingName].(map[string]any)
		opConn, _ := opEntry["connection"].(map[string]any)
		opRemote, _ := opConn["remote"].(map[string]any)
		assert.Equal(t, operatorAddr.String(), opRemote["ip"])
	})
}
