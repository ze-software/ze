// Design: docs/architecture/bgp/on-demand-origination.md -- on-demand route origination CLI verbs
// Related: withdraw_forms_test.go -- the usage line of each withdraw form

package announce

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// namedPeer is the peer every line below addresses.
const namedPeer = "192.0.2.1"

// useRegistry makes reg the registry the handlers read until the test ends.
func useRegistry(t *testing.T, reg *Registry) {
	t.Helper()
	registryMu.Lock()
	previous := globalRegistry
	globalRegistry = reg
	registryMu.Unlock()
	t.Cleanup(func() { registryMu.Lock(); globalRegistry = previous; registryMu.Unlock() })
}

// namedLine writes the line MCP, REST, gRPC and the web form send for path with
// values, from the leaves the dispatcher of ctx validates it by.
func namedLine(t *testing.T, ctx *plugindispatch.CommandContext, path string, values map[string]string) string {
	t.Helper()
	registered := ctx.Server.Dispatcher().Lookup(path)
	require.NotNil(t, registered, "%s is not registered", path)
	var line textbuf.Buffer
	command.WriteInvocation(&line, strings.Fields(path), command.InvocationArgs(registered.ArgDefs), values)
	return line.String()
}

// tagsLeft answers the tags reg still holds, as key=value.
func tagsLeft(reg *Registry) []string {
	var left []string
	for _, entry := range reg.List(listFilter{}) {
		left = append(left, entry.TagKey+"="+entry.TagValue)
	}
	return left
}

// TestWithdrawTagReadsANamedKey asks whether `withdraw tag` acts on the tag a
// client names, whichever way the key and the value are typed.
//
// Method: the dispatcher of the server the daemon builds runs each line over a
// registry holding four tags, one of them under the key "key". The named lines
// are written by command.WriteInvocation, as every client interface writes them.
//
// VALIDATES: the announcements of that tag are withdrawn, and no other.
// PREVENTS: `withdraw tag key maint` withdrawing the tag key "key" and answering
// done, with the announcements of maint still on the peer.
// MUTATION: answer validated.Tokens() from withdrawTagWords; the named rows
// withdraw nothing or key=maint.
func TestWithdrawTagReadsANamedKey(t *testing.T) {
	const path = "send bgp withdraw tag"
	ctx, _ := agreementCtx(t)
	ctx.Sender = plugin.OperatorSender()
	for _, test := range []struct {
		name string
		line string
		left []string
	}{
		{"key by name", namedLine(t, ctx, path, map[string]string{"selector": namedPeer, "key": "maint"}), []string{"key=maint", "other=a"}},
		{"key and value by name", namedLine(t, ctx, path, map[string]string{"selector": namedPeer, "key": "maint", "value": "a"}), []string{"maint=b", "key=maint", "other=a"}},
		{"value before key", "send bgp " + namedPeer + " withdraw tag value a key maint", []string{"maint=b", "key=maint", "other=a"}},
		{"key bare", "send bgp " + namedPeer + " withdraw tag maint", []string{"key=maint", "other=a"}},
		{"both bare", "send bgp " + namedPeer + " withdraw tag maint a", []string{"maint=b", "key=maint", "other=a"}},
		{"key bare, value by name", "send bgp " + namedPeer + " withdraw tag maint value a", []string{"maint=b", "key=maint", "other=a"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			reg, _ := newTestRegistry()
			useRegistry(t, reg)
			for _, tag := range [][2]string{{"maint", "a"}, {"maint", "b"}, {"key", "maint"}, {"other", "a"}} {
				mustAnnounce(t, reg, tag[0], tag[1], namedPeer, family.IPv4Unicast, "cli", 0)
			}
			_, err := ctx.Server.Dispatcher().Dispatch(ctx, test.line)
			ctx.Peer = ""
			require.NoError(t, err, test.line)
			assert.ElementsMatch(t, test.left, tagsLeft(reg), test.line)
		})
	}
}

// TestAnnounceReadsANamedPrefix asks whether the unicast and blackhole forms
// announce a prefix given by name.
//
// VALIDATES: the dispatched line announces that prefix.
// PREVENTS: the word prefix read as the prefix, so that no client interface can
// originate a route.
// MUTATION: hand validated.Tokens() to either handler; its row is refused as an
// invalid prefix.
func TestAnnounceReadsANamedPrefix(t *testing.T) {
	for _, path := range []string{"send bgp unicast", "send bgp blackhole"} {
		t.Run(path, func(t *testing.T) {
			ctx, reactor := agreementCtx(t, "blackhole")
			ctx.Sender = plugin.OperatorSender()
			useRegistry(t, newReg())
			line := namedLine(t, ctx, path, map[string]string{"selector": namedPeer, "prefix": "198.51.100.1/32"})
			_, err := ctx.Server.Dispatcher().Dispatch(ctx, line)
			require.NoError(t, err, line)
			require.Len(t, reactor.batches, 1)
			require.Len(t, reactor.batches[0].NLRIs, 1)
			assert.Contains(t, reactor.batches[0].NLRIs[0].String(), "198.51.100.1/32")
		})
	}
}

// TestSendLinesThatNameNoOnePeerAreRefused asks whether the real send commands
// refuse a line whose words leave the peer or the tag to a guess.
//
// VALIDATES: nothing is announced or withdrawn.
// PREVENTS: `withdraw junk tag *` withdrawing every tag under a text that a deny
// entry on `withdraw tag` does not match; and `tag selector X for 300s` announced
// to a peer named X with the tag for=300s and no lifetime.
// MUTATION: drop the SelectorLeaf check of command.ImplicitInvocationArg for the
// first row, or the modifier group case of command.TakeLeafValue for the second.
func TestSendLinesThatNameNoOnePeerAreRefused(t *testing.T) {
	for _, test := range []struct{ line, want string }{
		{"send bgp " + namedPeer + " withdraw junk tag *", `unknown command "send bgp ` + namedPeer + ` withdraw junk tag *"`},
		{"send bgp unicast 198.51.100.0/24 tag selector agreed for 300s", "send bgp unicast requires a selector"},
	} {
		t.Run(test.line, func(t *testing.T) {
			ctx, reactor := agreementCtx(t)
			ctx.Sender = plugin.OperatorSender()
			reg, _ := newTestRegistry()
			useRegistry(t, reg)
			mustAnnounce(t, reg, "maint", "a", namedPeer, family.IPv4Unicast, "cli", 0)
			_, err := ctx.Server.Dispatcher().Dispatch(ctx, test.line)
			require.ErrorContains(t, err, test.want)
			assert.Empty(t, reactor.batches)
			assert.Equal(t, []string{"maint=a"}, tagsLeft(reg))
		})
	}
}
