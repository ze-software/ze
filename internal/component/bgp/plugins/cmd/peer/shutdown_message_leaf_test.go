// Design: docs/architecture/api/commands.md -- the message leaf of teardown and disable takes the rest of the line.
// Related: admin.go -- shutdownMessage and handlePeerDisable read the message leaf.
// Related: peer.go -- handleTeardown reads the cease-subcode and message leaves.

package peer

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// TestTeardownMessageTakesRestOfLine pins what request peer <sel> teardown
// hands the reactor when the message holds a word that names a leaf.
//
// VALIDATES: the message leaf of teardown carries ze:rest-of-line, so every
// word after the subcode is the Shutdown Communication, a word naming
// cease-subcode included, and the keyword form command.WriteInvocation writes
// for MCP and the web form binds both leaves.
// PREVENTS: a word of the message read as a keyword of teardown, so the
// subcode is bound twice and the line refused, or the message left as words
// past the declared grammar for the leftover-word refusal.
// MUTATION: removing ze:rest-of-line from leaf message of teardown in
// ze-peer-cmd.yang turns the "word naming a leaf" case red.
func TestTeardownMessageTakesRestOfLine(t *testing.T) {
	cases := []struct {
		name    string
		tokens  []string
		subcode uint8
		message string
	}{
		{"word naming a leaf", []string{"2", "cease-subcode", "was", "wrong"}, 2, "cease-subcode was wrong"},
		{"keyword form", []string{"cease-subcode", "4", "message", "back", "soon"}, 4, "back soon"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reactor := &mockReactor{}
			ctx := newTestContext(reactor)
			ctx.Peer = "192.0.2.1"

			resp, err := handleTeardown(ctx, peerVerbArgs(t, "teardown", tc.tokens...))
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusDone, resp.Status)
			require.Len(t, reactor.teardownCalls, 1)
			assert.Equal(t, tc.subcode, reactor.teardownCalls[0].subcode)
			// RFC 9003 Section 2: one length octet, then the UTF-8 communication.
			wire := string([]byte{byte(len(tc.message))}) + tc.message
			assert.Equal(t, wire, string(reactor.teardownCalls[0].data))
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok)
			assert.Equal(t, tc.message, data["shutdown-message"])
		})
	}
}

// TestDisableMessageTakesRestOfLine pins what request peer <sel> disable hands
// the reactor when the message holds the word message.
//
// VALIDATES: the message leaf of disable carries ze:rest-of-line, so every
// word after disable is the message, the word message inside it included, and
// the keyword form binds the words after the keyword.
// PREVENTS: the word message inside the prose read as the leaf's keyword, so
// the words in front of it are left over and refused, or a keyword form whose
// keyword reaches the peer as part of the communication.
// MUTATION: removing ze:rest-of-line from leaf message of disable in
// ze-peer-cmd.yang turns the "word naming the leaf" case red.
func TestDisableMessageTakesRestOfLine(t *testing.T) {
	cases := []struct {
		name    string
		tokens  []string
		message string
	}{
		{"word naming the leaf", []string{"maintenance", "message", "window"}, "maintenance message window"},
		{"keyword form", []string{"message", "back", "soon"}, "back soon"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reactor := &mockReactor{}
			ctx := newTestContext(reactor)
			ctx.Peer = "192.0.2.1"

			resp, err := handlePeerDisable(ctx, peerVerbArgs(t, "disable", tc.tokens...))
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusDone, resp.Status)
			require.Len(t, reactor.adminCalls, 1)
			assert.Equal(t, adminCall{addr: netip.MustParseAddr("192.0.2.1"), disable: true, message: tc.message}, reactor.adminCalls[0])
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok)
			assert.Equal(t, tc.message, data["shutdown-message"])
		})
	}
}
