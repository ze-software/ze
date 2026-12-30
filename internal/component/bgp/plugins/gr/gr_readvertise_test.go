// Design: docs/guide/graceful-restart.md -- the resend at the start of a long-lived period
// Related: gr_consecutive.go -- readvertiseLLGR

package gr

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
)

// TestReadvertiseNamesTheConnection starts the resend of two families for two marked
// connections of one peer.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-28: each command names the
// owner, the connection and the family, and bgp-gr declares that it sends this
// command and not the resend of the whole family.
// PREVENTS: every neighbor sent the unchanged routes of every other source.
func TestReadvertiseNamesTheConnection(t *testing.T) {
	first, err := newGRSource("192.0.2.1", 7, 41)
	require.NoError(t, err)
	second, err := newGRSource("192.0.2.1", 7, 42)
	require.NoError(t, err)
	var sent [][]string
	gp := &grPlugin{dispatchHook: func(command string, args ...string) {
		sent = append(sent, append([]string{command}, args...))
	}}
	gp.readvertiseLLGR([]grSource{first, second}, []family.Family{family.IPv4Unicast, family.IPv6Unicast})

	const command = "request bgp rib source readvertise"
	require.Equal(t, [][]string{
		{command, "owner", "7", "connection", "41", "family", "ipv4/unicast"},
		{command, "owner", "7", "connection", "42", "family", "ipv4/unicast"},
		{command, "owner", "7", "connection", "41", "family", "ipv6/unicast"},
		{command, "owner", "7", "connection", "42", "family", "ipv6/unicast"},
	}, sent)

	declared := make([]string, 0, len(grBusSends()))
	for _, send := range grBusSends() {
		declared = append(declared, send.Message)
	}
	require.Contains(t, declared, events.NamespaceCLI+":"+command)
	require.NotContains(t, declared, events.NamespaceCLI+":clear bgp rib out-excluding-owner")
}
