// Design: docs/architecture/config/yang-config-design.md -- BGP settings read from the model.
// Related: peer_settings.go, peer_forward_facts.go, config_capabilities.go -- the settings applied to a peer.

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/yang" // Register the configuration these parsers read.
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// VALIDATES: every reconnect word offered by the model selects its intended
// mode and is printed in the log. The unset sentinel is printable and the
// parser rejects its name.
func TestPrefixReconnectModeRoundTripAndRejectsUnset(t *testing.T) {
	want := map[string]PrefixReconnectMode{
		"never":   PrefixReconnectNever,
		"backoff": PrefixReconnectBackoff,
		"timer":   PrefixReconnectTimer,
	}
	words, err := configyang.EnumValues("bgp/group/peer/session/family/prefix/reconnect")
	require.NoError(t, err)
	require.Len(t, prefixReconnectNames[PrefixReconnectNever:], len(words), "one configured mode per YANG word")
	for _, word := range words {
		expected, covered := want[word]
		require.True(t, covered, "declare the expected reconnect mode for %q", word)
		mode, ok := parsePrefixReconnectMode(word)
		require.True(t, ok, "the model offers reconnect %q", word)
		require.Equal(t, expected, mode, "reconnect %q", word)
		require.Equal(t, word, mode.String())
	}

	require.Equal(t, "unset", PrefixReconnectUnset.String())
	for _, word := range []string{"unset", "", "sideways"} {
		mode, ok := parsePrefixReconnectMode(word)
		require.False(t, ok, "reconnect %q", word)
		require.Equal(t, PrefixReconnectUnset, mode)
	}
}

// VALIDATES: each declared community selector suppresses exactly the unwanted
// attribute types. An unknown selector alone suppresses every type.
func TestSendCommunitySuppressionBehavior(t *testing.T) {
	allTypes := scSuppressStandard | scSuppressExtended | scSuppressLarge
	want := map[string]sendCommunityMask{
		"all":      0,
		"none":     allTypes,
		"standard": scSuppressExtended | scSuppressLarge,
		"large":    scSuppressStandard | scSuppressExtended,
		"extended": scSuppressStandard | scSuppressLarge,
	}
	words, err := configyang.EnumValues("bgp/group/peer/session/community/send")
	require.NoError(t, err)
	for _, word := range words {
		mask, covered := want[word]
		require.True(t, covered, "declare the expected suppression mask for %q", word)
		require.Equal(t, mask, sendCommunitySuppression([]string{word}), "send %q", word)
	}
	require.Equal(t, allTypes, sendCommunitySuppression([]string{"sideways"}))
}

// VALIDATES: each ADD-PATH direction selects its own negotiated mode.
// PREVENTS: silently enabling both directions for an undeclared spelling.
func TestAddPathDirectionRejectsReceiveSend(t *testing.T) {
	want := map[string]capability.AddPathMode{
		"send":         capability.AddPathSend,
		"receive":      capability.AddPathReceive,
		"send/receive": capability.AddPathBoth,
	}
	words, err := configyang.EnumValues("bgp/group/peer/session/capability/add-path/direction")
	require.NoError(t, err)
	for _, word := range words {
		mode, covered := want[word]
		require.True(t, covered, "declare the expected ADD-PATH mode for %q", word)
		require.Equal(t, mode, parseAddPathDirection(word), "direction %q", word)
	}
	for _, word := range []string{"receive/send", "sideways"} {
		require.Equal(t, capability.AddPathNone, parseAddPathDirection(word), "direction %q", word)
	}
}
