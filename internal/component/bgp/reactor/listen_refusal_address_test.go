// Design: docs/architecture/behavior/peer-lifecycle.md -- what a refused BGP listener tells the operator
// Related: listen_refusal_test.go -- refusedBind

package reactor

import (
	"net/netip"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addressRefusalPeer is a passive peer that listens on 192.0.2.10, an address of
// the documentation range no interface of a test host has.
func addressRefusalPeer(name, remote string) *PeerSettings {
	settings := NewPeerSettings(netip.MustParseAddr(remote), 65000, 65001, 0x01020304)
	settings.Name = name
	settings.Connection = ConnectionPassive
	settings.LocalAddress = netip.MustParseAddr("192.0.2.10")
	settings.LocalPort = DefaultBGPPort
	return settings
}

// TestListenRefusalNamesTheSettingOfThePeer checks which setting the refusal of a
// missing address corrects.
//
// Method: the peers and groups that ask for 192.0.2.10:179 vary. The fix MUST name
// the `connection local ip` of the one that asks for it alone, at the level it is
// configured at, and MUST name no setting when two peers ask, because no one
// command then corrects the listener.
//
// VALIDATES: the operator is sent to the configuration that is wrong.
// PREVENTS: a fix that corrects one peer of several, or one that names a bare peer
// that is configured in a group.
func TestListenRefusalNamesTheSettingOfThePeer(t *testing.T) {
	inGroup := addressRefusalPeer("paris", "192.0.2.3")
	inGroup.GroupName = "transit"
	cases := []struct {
		name  string
		peers []*PeerSettings
		fix   string
	}{
		{"one peer", []*PeerSettings{addressRefusalPeer("paris", "192.0.2.3")}, "set bgp peer paris connection local ip <address>"},
		{"one peer of a group", []*PeerSettings{inGroup}, "set bgp group transit peer paris connection local ip <address>"},
		{
			"two peers", []*PeerSettings{addressRefusalPeer("paris", "192.0.2.3"), addressRefusalPeer("rome", "192.0.2.4")},
			"add 192.0.2.10 to an interface, or configure an address that an interface has",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{Standalone: true})
			for _, peer := range tc.peers {
				require.NoError(t, r.AddPeer(peer))
			}
			r.mu.RLock()
			refusal := r.listenRefusalInInstance("", netip.MustParseAddr("192.0.2.10"), int(DefaultBGPPort), refusedBind(syscall.EADDRNOTAVAIL))
			waits := r.listenWaitRefusalInInstance("", netip.MustParseAddr("192.0.2.10"), int(DefaultBGPPort), refusedBind(syscall.EADDRNOTAVAIL))
			r.mu.RUnlock()

			assert.Equal(t, tc.fix, refusal.Fix())
			assert.Equal(t, tc.fix, listenerDoctorFailure(refusal).fix, "doctor MUST carry the fix the refusal carries")
			assert.NotContains(t, waits.Fix(), "set ", "an address that is on its way is right, so nothing replaces it")
		})
	}
}

// TestListenClaimsCarryTheRemoteOfOnePeer checks the far end the refusal compares
// the router's addresses with.
//
// VALIDATES: one configured peer gives its remote address, and two give none.
// PREVENTS: a refusal that can never name an address, or one that names the
// address that faces one peer of two.
func TestListenClaimsCarryTheRemoteOfOnePeer(t *testing.T) {
	local := netip.MustParseAddr("192.0.2.10")
	r := New(&Config{Standalone: true})
	require.NoError(t, r.AddPeer(addressRefusalPeer("paris", "192.0.2.3")))
	r.mu.RLock()
	owners, remote := r.listenClaimsInInstance("", local, int(DefaultBGPPort))
	r.mu.RUnlock()
	assert.Equal(t, []string{"bgp peer paris"}, owners)
	assert.Equal(t, netip.MustParseAddr("192.0.2.3"), remote)

	require.NoError(t, r.AddPeer(addressRefusalPeer("rome", "192.0.2.4")))
	r.mu.RLock()
	owners, remote = r.listenClaimsInInstance("", local, int(DefaultBGPPort))
	r.mu.RUnlock()
	assert.Len(t, owners, 2)
	assert.False(t, remote.IsValid())
}
