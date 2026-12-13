// Design: docs/architecture/api/commands.md -- hidden RIB replay commands
// Related: positional_commands_test.go -- judgePositional validates and forwards the command

package rib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: Each hidden replay command passes the peer and its exact zone to the plugin.
// PREVENTS: A prefix change failing to refresh a link-local peer or reaching another link.
func TestReplayPreservesScopedPeers(t *testing.T) {
	const peer = "fe80::2%sp"
	for _, tc := range []struct {
		path   string
		tokens []string
	}{
		{pathRefeedLocal, []string{peer, "owner", "1", "session", "2", "family", "ipv6/unicast"}},
		{pathRefreshSelected, []string{peer, "owner", "1", "session", "2", "family", "ipv6/unicast", "prefix", "2001:db8:5741::/48"}},
		{pathRecovery, []string{peer, "3", "ipv6/unicast", "true", "false", "0a0000=1,2"}},
		{pathReconcileExportLocal, []string{peer, "1", "1"}},
		{pathAdjReplayRoutes, []string{peer, "0", "family", "ipv6/unicast"}},
		{pathAdjReplayPath, []string{peer, "fe80::2%03", "ipv6/unicast", "2001:db8::/32", "0", "4", "9"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			args, err := judgePositional(t, tc.path, tc.tokens)
			require.NoError(t, err)
			assert.Equal(t, tc.tokens, args)
		})
	}
}

// VALIDATES: Replay accepts full and compressed link-local addresses across fe80::/10.
// PREVENTS: A pattern that accepts only the common fe80:: followed by one group.
func TestReplayPeerAddressForms(t *testing.T) {
	for _, peer := range []string{
		"2001:db8::1", "fe80::%sp", "fe80:1:2:3:4:5:6::%eth0.2",
		"FEBF:1:2:3:4:5:6:7%03", "fe90:1::3:4:5:6:7%sp-1",
	} {
		args, err := judgePositional(t, pathAdjReplayRoutes, []string{"destination", peer, "0"})
		require.NoError(t, err, "refused %q", peer)
		assert.Equal(t, []string{peer, "0"}, args)
	}
}

// VALIDATES: Only IPv6 link-local unicast peers may carry an interface zone in replay.
// PREVENTS: A loose string alternative admitting invalid addresses or changing public selectors.
func TestReplayRejectsInvalidScopedPeers(t *testing.T) {
	for _, peer := range []string{
		"192.0.2.1%sp", "2001:db8::1%sp", "fec0::1%sp", "ff02::1%sp",
		"fe80::2%", "fe80::2%sp%3", "fe80::2%a b", "fe80::2%sp/64",
		"fe80:2%sp", "fe80:::2%sp", "fe80::1::2%sp", "fe80::12345%sp",
		"fe80::1:2:3:4:5:6:7%sp", "fe80:1:2:3:4:5:6:7::%sp",
	} {
		_, err := judgePositional(t, pathRefeedLocal, []string{peer, "owner", "1", "session", "2", "family", "ipv6/unicast"})
		assert.Error(t, err, "accepted %q", peer)
	}
	_, err := judgePositional(t, pathAdjReplay, []string{"fe80::2%sp", "0"})
	assert.Error(t, err, "public replay peer accepted a zone")
}
