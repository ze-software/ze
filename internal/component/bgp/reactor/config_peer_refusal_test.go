// Design: docs/architecture/core-design.md — config tree parsing (PeersFromTree)
// Related: config.go -- peerRefusal, groupTemplateError

package reactor

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/network"
)

// TestMD5PasswordLongerThanTheKernelTakesIsRefused parses a peer and a dynamic
// group with a password at the limit, one octet above it, and above it in
// octets but not in characters.
//
// VALIDATES: a password of 80 octets is kept whole, a longer one is refused,
// and the refusal names the peer or the group, the length and the limit, and
// never the password.
// PREVENTS: a commit that accepts a password no socket takes, so that the dial
// fails and the listen socket of every neighbor on the port fails with it.
func TestMD5PasswordLongerThanTheKernelTakesIsRefused(t *testing.T) {
	require.Equal(t, 80, network.TCPMD5KeyMaxOctets, "Linux gives the key 80 octets (TCP_MD5SIG_MAXKEYLEN)")
	treeWith := func(password string) map[string]any {
		return map[string]any{
			"connection": map[string]any{
				"remote": map[string]any{"ip": "10.0.0.1"},
				"local":  map[string]any{"ip": "auto"},
				"md5":    map[string]any{"password": password},
			},
			"session": map[string]any{"asn": map[string]any{"remote": "65001"}},
		}
	}
	parsers := map[string]func(map[string]any) (*PeerSettings, error){
		"peer": func(tree map[string]any) (*PeerSettings, error) {
			return parsePeerFromTree("edge", tree, 65000, 0)
		},
		"dynamic group": func(tree map[string]any) (*PeerSettings, error) {
			return ParseDynamicGroupTemplate("edge", tree, 65000, 0)
		},
	}
	for owner, parse := range parsers {
		t.Run(owner, func(t *testing.T) {
			longest := strings.Repeat("k", 80)
			settings, err := parse(treeWith(longest))
			require.NoError(t, err)
			assert.Equal(t, longest, settings.MD5Key)

			for length, password := range map[string]string{
				"81 octets": strings.Repeat("k", 81),
				"82 octets": strings.Repeat("\u00e9", 41), // 41 characters of two octets each
			} {
				_, err := parse(treeWith(password))
				require.Error(t, err, length)
				assert.True(t, strings.HasPrefix(err.Error(), owner+" edge: "), "the refusal must start with %q, got %q", owner+" edge: ", err)
				assert.Contains(t, err.Error(), length)
				assert.Contains(t, err.Error(), "at most 80")
				assert.Contains(t, err.Error(), "on the peer, or on the group it comes from, and the same one on the neighbor", "the refusal must say where to set the password")
				assert.NotContains(t, err.Error(), password, "the refusal prints the password")
			}
		})
	}
}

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
// VALIDATES: the template's refusal says it is of the dynamic group, gives the
// reason and is no infra.BGPPeerRefusal, since the name the shared parser was
// handed is the group's.
// PREVENTS: the config editor looking for a peer named as the group, and an
// operator told to correct a peer that does not exist.
func TestDynamicGroupTemplateRefusalNamesNoPeer(t *testing.T) {
	_, err := ParseDynamicGroupTemplate("edge", peerWithNoLocalIP(), 65000, 0)
	require.Error(t, err)

	_, ofPeer := errors.AsType[*infra.BGPPeerRefusal](err)
	assert.False(t, ofPeer, "a group template's refusal must not name a peer")
	assert.Equal(t, `dynamic group edge: local ip is required (use IP address or "auto")`, err.Error())
}

// TestIncompleteDynamicGroupTemplateNamesNoPeer proves the same of the other
// refusal type the shared parser answers, for a setting that is absent. Method:
// ParseDynamicGroupTemplate over a template with no local AS, and no global one.
//
// VALIDATES: the text says dynamic group and gives the command that fixes it,
// the error is no IncompletePeerError, and it still matches ErrIncompleteConfig.
// PREVENTS: a group with no local AS reported as an incomplete peer of the
// group's name.
func TestIncompleteDynamicGroupTemplateNamesNoPeer(t *testing.T) {
	_, err := ParseDynamicGroupTemplate("edge", map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
	}, 0, 0)
	require.ErrorIs(t, err, ErrIncompleteConfig)

	_, ofPeer := errors.AsType[*IncompletePeerError](err)
	assert.False(t, ofPeer, "an incomplete group template must not name a peer")
	assert.Equal(t, "dynamic group edge: missing required local as (neither global nor group-level): incomplete config; fix: set bgp session asn local <asn>", err.Error())
}
