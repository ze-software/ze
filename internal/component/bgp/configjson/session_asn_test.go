// Design: docs/architecture/config/syntax.md -- BGP config JSON traversal helpers
// Related: session_asn.go -- SessionASN, the reader under test

package configjson

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSessionASNReadsPeerGroupAndGlobal checks the reader both bgp-role and
// bgp-gr judge a session with, on the visits ForEachPeer makes over one config.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18 (d) to
// (f): the remote, local and migration AS come from the peer, then its group,
// then the bgp block, and a dynamic group has no remote AS.
// PREVENTS: a group's AS winning over the peer's own, and a dynamic group read
// as a session of AS 0.
func TestSessionASNReadsPeerGroupAndGlobal(t *testing.T) {
	type asns struct {
		remote, local, migration             uint32
		hasRemote, hasLocal, hasMigrationASN bool
	}
	bgp, ok := ParseBGPSubtree(`{"bgp":{
		"session":{"asn":{"local":"65000"}},
		"peer":{
			"alone":{"session":{"asn":{"remote":"65001"}}},
			"number":{"session":{"asn":{"remote":65001,"local":65010}}}
		},
		"group":{
			"transit":{
				"session":{"asn":{"remote":"65002","local":"65020","migration":"65021"}},
				"peer":{
					"inherits":{},
					"overrides":{"session":{"asn":{"remote":"1.0","migration":"65031"}}}
				}
			},
			"range":{"connection":{"remote":{"ip":"dynamic"}}}
		}
	}}`)
	require.True(t, ok)

	got := make(map[string]asns)
	ForEachPeer(bgp, func(name string, peerMap, groupMap map[string]any, _ PeerOrigin) {
		layers := []map[string]any{peerMap, groupMap, bgp}
		var read asns
		var err error
		read.remote, read.hasRemote, err = SessionASN("remote", layers)
		require.NoError(t, err, name)
		read.local, read.hasLocal, err = SessionASN("local", layers)
		require.NoError(t, err, name)
		read.migration, read.hasMigrationASN, err = SessionASN("migration", layers)
		require.NoError(t, err, name)
		got[name] = read
	})

	assert.Equal(t, map[string]asns{
		"alone":     {remote: 65001, hasRemote: true, local: 65000, hasLocal: true},
		"number":    {remote: 65001, hasRemote: true, local: 65010, hasLocal: true},
		"inherits":  {remote: 65002, hasRemote: true, local: 65020, hasLocal: true, migration: 65021, hasMigrationASN: true},
		"overrides": {remote: 65536, hasRemote: true, local: 65020, hasLocal: true, migration: 65031, hasMigrationASN: true},
		"range":     {local: 65000, hasLocal: true},
	}, got)

	for _, value := range []any{"not-an-as", "0", true} {
		_, configured, err := SessionASN("remote", []map[string]any{
			{"session": map[string]any{"asn": map[string]any{"remote": value}}},
			{"session": map[string]any{"asn": map[string]any{"remote": "65001"}}},
		})
		require.ErrorContains(t, err, "session asn remote", "%v", value)
		assert.False(t, configured, "%v is refused, and the next layer does not answer for it", value)
	}
}
