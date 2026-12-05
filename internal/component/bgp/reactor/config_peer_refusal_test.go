// Design: docs/architecture/core-design.md — config tree parsing (PeersFromTree)
// Related: config.go -- peerRefusal, groupTemplateError

package reactor

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/infra"
)

// peerWithNoLocalIP answers a resolved peer tree that states everything the
// parser requires before the local address, and no local address.
func peerWithNoLocalIP() map[string]any {
	return map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.1"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65001", "local": "65000"}},
	}
}

// TestPeerRefusalKeepsThePeerApart proves the parser's refusal of a peer
// carries the peer's list key as a field. Method: parsePeerFromTree over a
// peer with no local address.
//
// VALIDATES: the refusal is an infra.BGPPeerRefusal holding the list key, the
// reason without the peer's name and the setting that ends the refusal, and
// its text is the one the fmt.Errorf form printed.
// PREVENTS: a caller that reaches the peer by another key (the config editor)
// having to cut the peer's name out of the text to name it by its own.
func TestPeerRefusalKeepsThePeerApart(t *testing.T) {
	_, err := parsePeerFromTree("edge", peerWithNoLocalIP(), 65000, 0)
	require.Error(t, err)

	refusal, ofPeer := errors.AsType[*infra.BGPPeerRefusal](err)
	require.True(t, ofPeer, "the refusal of a peer must say which peer in a field, got %T", err)
	assert.Equal(t, "edge", refusal.Peer)
	assert.Equal(t, `local ip is required (use IP address or "auto")`, refusal.Reason.Error())
	assert.Equal(t, []string{"connection", "local", "ip"}, refusal.Setting)
	assert.Equal(t, `peer edge: local ip is required (use IP address or "auto")`, err.Error())
}

// TestDynamicGroupTemplateRefusalNamesNoPeer proves a refusal of a dynamic
// group's template is not read as the refusal of a peer. Method:
// ParseDynamicGroupTemplate over a template with no local address, under a
// group name a peer could carry too.
//
// VALIDATES: the template's refusal keeps its text and is no
// infra.BGPPeerRefusal, since the name the shared parser was handed is the
// group's.
// PREVENTS: the config editor looking for a peer named as the group, and
// naming that peer in a refusal that is the group's.
func TestDynamicGroupTemplateRefusalNamesNoPeer(t *testing.T) {
	_, err := ParseDynamicGroupTemplate("edge", peerWithNoLocalIP(), 65000, 0)
	require.Error(t, err)

	_, ofPeer := errors.AsType[*infra.BGPPeerRefusal](err)
	assert.False(t, ofPeer, "a group template's refusal must not name a peer")
	assert.Equal(t, `peer edge: local ip is required (use IP address or "auto")`, err.Error())
}
