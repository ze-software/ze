// Design: docs/architecture/core-design.md — semantic UPDATE receive validation
// RFC: standards/rfc/short/rfc7947.md — the per-peer switch for the leftmost-AS check
// Related: session_validation.go — firstASPeer
// Related: config.go — session enforce-first-as parsing
// Related: rfc7947_session_first_as_test.go — the session harness these tests reuse

package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// enforceFirstASPeerAS is the AS both test peers declare and send in OPEN.
const enforceFirstASPeerAS = 65002

// enforceFirstASTree builds a bgp config tree, local AS 65000, holding peers
// (name to entry, each built by enforceFirstASPeer).
func enforceFirstASTree(peers map[string]any) map[string]any {
	return map[string]any{
		"router-id": "1.2.3.1",
		"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
		"peer":      peers,
	}
}

// enforceFirstASPeer is one EBGP peer entry of enforceFirstASTree, remote AS
// 65002 at address. A nil leaf leaves session enforce-first-as unwritten.
func enforceFirstASPeer(address string, leaf *string) map[string]any {
	session := map[string]any{
		"asn": map[string]any{"remote": "65002"},
	}
	if leaf != nil {
		session["enforce-first-as"] = *leaf
	}
	return map[string]any{
		"connection": map[string]any{
			"remote": map[string]any{"ip": address},
			"local":  map[string]any{"ip": "auto"},
		},
		"session": session,
	}
}

// enforceFirstASSettings answers the parsed settings of the peer at address.
func enforceFirstASSettings(t *testing.T, peers []*PeerSettings, address string) *PeerSettings {
	t.Helper()
	want := netip.MustParseAddr(address)
	for _, ps := range peers {
		if ps.Address == want {
			return ps
		}
	}
	t.Fatalf("no parsed peer at %s", address)
	return nil
}

// TestEnforceFirstASConfigDisablesCheckPerPeer drives the leftmost-AS check
// from config text to the receive path, for two EBGP peers of one config that
// differ only in session enforce-first-as.
//
// RFC 7947 Section 2.2.2.2: "If the route server client BGP system has
// implemented a check for this, the BGP implementation MUST allow this check to
// be disabled and SHOULD allow the check to be disabled on a per-peer basis."
//
// VALIDATES: enforce-first-as false, parsed by PeersFromTree, turns the check off
// on that peer's session, while a peer of the same config without the leaf keeps
// it and withdraws the same UPDATE.
// PREVENTS: an operator peering with a route server that does not prepend its AS
// losing every route it sends, with no way to turn the check off.
//
// RFC requirement: RFC7947-2.2.2.2-1 positive -- PeersFromTree parses session/enforce-first-as "false" on EBGP peer AS 65002 to EnforceFirstAS false, and on that peer's Established session an UPDATE whose AS_PATH is AS_SEQUENCE [65003] announcing 203.0.113.0/24 reaches the message callback with its payload unchanged: the leftmost-AS check is disabled by configuration.
// RFC requirement: RFC7947-2.2.2.2-1 negative -- a second EBGP peer AS 65002 of the same config, without the leaf, parses to EnforceFirstAS true, and the same UPDATE on its session reaches the message callback as a withdrawal of 203.0.113.0/24: disabling the check on one peer leaves it on for the others, so the switch is per peer.
func TestEnforceFirstASConfigDisablesCheckPerPeer(t *testing.T) {
	disabled := "false"
	peers, err := PeersFromTree(enforceFirstASTree(map[string]any{
		"checked":   enforceFirstASPeer("192.0.2.10", nil),
		"unchecked": enforceFirstASPeer("192.0.2.11", &disabled),
	}))
	require.NoError(t, err)
	require.Len(t, peers, 2)

	checked := enforceFirstASSettings(t, peers, "192.0.2.10")
	unchecked := enforceFirstASSettings(t, peers, "192.0.2.11")
	require.True(t, checked.EnforceFirstAS, "a peer without the leaf keeps the check (YANG default true)")
	require.False(t, unchecked.EnforceFirstAS, "enforce-first-as false must reach PeerSettings")

	prefix := []byte{24, 203, 0, 113}
	body := makeUpdateBody(nil, firstASAttrs(4, 65003), prefix)
	withdrawal := makeUpdateBody(prefix, nil, nil)

	cases := []struct {
		name     string
		settings *PeerSettings
		want     []byte
	}{
		{"leaf-false-accepts", unchecked, body},
		{"leaf-absent-withdraws", checked, withdrawal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := []capability.Capability{&capability.ASN4{ASN: enforceFirstASPeerAS}}
			s, client := firstASSession(t, tc.settings, caps, nil)
			wu := firstASReceive(t, s, client, body)
			if !bytes.Equal(wu.Payload(), tc.want) {
				t.Fatalf("received %x, want %x", wu.Payload(), tc.want)
			}
		})
	}
}

// TestEnforceFirstASDefaultsTrue proves the default on both routes that build
// PeerSettings, and that a value which is not a boolean is refused.
//
// VALIDATES: NewPeerSettings and PeersFromTree without the leaf answer
// EnforceFirstAS true, explicit true and false parse as written, and a peer
// whose leaf holds "maybe" is refused with a message naming the leaf.
// PREVENTS: a settings value built outside the YANG defaults (a test, a
// dynamic-group template) silently running with the check off, and a garbled
// value being read as either answer.
func TestEnforceFirstASDefaultsTrue(t *testing.T) {
	raw := NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, enforceFirstASPeerAS, 0x01020301)
	assert.True(t, raw.EnforceFirstAS, "NewPeerSettings must default EnforceFirstAS to true")

	enabled, disabled, garbled := "true", "false", "maybe"
	for _, tc := range []struct {
		name string
		leaf *string
		want bool
	}{
		{"absent", nil, true},
		{"true", &enabled, true},
		{"false", &disabled, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peers, err := PeersFromTree(enforceFirstASTree(map[string]any{
				"p1": enforceFirstASPeer("192.0.2.10", tc.leaf),
			}))
			require.NoError(t, err)
			require.Len(t, peers, 1)
			assert.Equal(t, tc.want, peers[0].EnforceFirstAS)
		})
	}

	_, err := PeersFromTree(enforceFirstASTree(map[string]any{
		"p1": enforceFirstASPeer("192.0.2.10", &garbled),
	}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "enforce-first-as must be true or false")
}

// TestEnforceFirstASChangeRestartsTheSession pins the reload classification of
// the leaf.
//
// VALIDATES: a reload that changes only EnforceFirstAS is seen as a change
// (peerSettingsEqual) and restarts the session, naming the field.
// PREVENTS: an edit that is silently dropped until the daemon restarts, and a
// live swap that leaves the routes judged under the old setting in place: the
// engine holds no Adj-RIB-In to judge again, so only a new session makes the
// peer send every route under the new setting.
func TestEnforceFirstASChangeRestartsTheSession(t *testing.T) {
	current := NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, enforceFirstASPeerAS, 0x01020301)
	next := NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, enforceFirstASPeerAS, 0x01020301)
	next.EnforceFirstAS = false

	assert.False(t, peerSettingsEqual(current, next), "an enforce-first-as edit must mark the peer changed")
	assert.Equal(t, "EnforceFirstAS", peerSettingsRestartReason(current, next, nil))
}
