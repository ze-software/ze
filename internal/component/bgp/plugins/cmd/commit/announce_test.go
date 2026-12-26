// Design: docs/architecture/api/commands.md -- announcements a named commit holds until it ends
// Related: announce.go -- the action under test

package commit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

// recordingReactor writes down, in order, everything a commit sends.
type recordingReactor struct {
	*mockReactor
	sent []string
	gone string // The selector that matches no configured peer.
}

func newRecordingReactor() *recordingReactor {
	return &recordingReactor{mockReactor: &mockReactor{}}
}

func (r *recordingReactor) SelectedPeersCarry(sel *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	if r.gone != "" && sel.String() == r.gone {
		return route.ErrNoPeersMatch
	}
	return nil
}

func (r *recordingReactor) AnnounceNLRIBatch(_ context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	for _, n := range batch.NLRIs {
		r.sent = append(r.sent, "announce "+sel.String()+" "+n.String())
	}
	return nil
}

func (r *recordingReactor) AnnounceEOR(sel *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	r.sent = append(r.sent, "eor "+sel.String())
	return nil
}

func (r *recordingReactor) WithdrawNLRIBatch(_ context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	for _, n := range batch.NLRIs {
		r.sent = append(r.sent, "withdraw "+sel.String()+" "+n.String())
	}
	return nil
}

// commandAuthorizer denies every command that starts with denied.
type commandAuthorizer struct {
	denied string
	asked  []string
}

func (a *commandAuthorizer) Authorize(_, _, command string, _ bool) bool {
	a.asked = append(a.asked, command)
	return a.denied == "" || !strings.HasPrefix(command, a.denied)
}

// commitDone runs one commit line and answers its data.
func commitDone(t *testing.T, ctx *plugindispatch.CommandContext, words ...string) plugin.Map {
	t.Helper()
	resp, err := handleCommit(ctx, commitArgs(t, words...))
	require.NoError(t, err, "%q", words)
	require.Equal(t, plugin.StatusDone, resp.Status, "%q: %s", words, resp.Error)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "%q answered %T", words, resp.Data)
	return data
}

// commitRefused runs one commit line that must be refused with an operator error.
func commitRefused(t *testing.T, ctx *plugindispatch.CommandContext, words ...string) *opererr.Error {
	t.Helper()
	resp, err := handleCommit(ctx, commitArgs(t, words...))
	require.Error(t, err, "%q", words)
	assert.Equal(t, plugin.StatusError, resp.Status, "%q", words)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "%q refused with %T: %v", words, err, err)
	assert.NotEmpty(t, refusal.Why(), "%q", words)
	assert.NotEmpty(t, refusal.Fix(), "%q", words)
	return refusal
}

// announceWords is a request commit announce line for one route.
func announceWords(name, peer, prefix string) []string {
	return []string{"announce", name, "peer", peer, "text", "nhop", "192.0.2.1", "nlri", "add", prefix}
}

// TestCommitAnnounceIsHeldUntilEnd proves nothing is sent before the commit
// ends, and what is sent then.
//
// VALIDATES: announce sends nothing, show names the held routes, end sends each
// line to its own selector in queue order, after the withdrawals.
// PREVENTS: an announced route reaching a peer while the commit is open.
func TestCommitAnnounceIsHeldUntilEnd(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)

	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.1.0.0/24")...)
	answer := commitDone(t, ctx, announceWords("held", "*", "10.2.0.0/24")...)
	assert.Equal(t, 2, answer["queued"])
	commitDone(t, ctx, "withdraw", "held", "route", "10.3.0.0/24")
	require.Empty(t, reactor.sent, "a route left while the commit was open")

	show := commitDone(t, ctx, "show", "held")
	assert.Equal(t, 2, show["queued"])
	assert.Equal(t, 1, show["withdrawals"])
	rows, ok := show[jsonKeyAnnouncements].([]map[string]any)
	require.True(t, ok, "announcements is %T", show[jsonKeyAnnouncements])
	require.Len(t, rows, 2)
	assert.Equal(t, "10.0.0.9", rows[0][jsonKeyPeer])
	assert.Equal(t, "nhop 192.0.2.1 nlri add 10.1.0.0/24", rows[0][jsonKeyUpdate])
	routes, ok := rows[0][jsonKeyRoutes].([]string)
	require.True(t, ok)
	require.Len(t, routes, 1)
	assert.Contains(t, routes[0], "10.1.0.0/24")

	end := commitDone(t, ctx, "end", "held")
	assert.Equal(t, 2, end[jsonKeyRoutesQueued])
	assert.Equal(t, 2, end[jsonKeyRoutesAnn])
	assert.Equal(t, 1, end[jsonKeyRoutesWdr])
	require.Len(t, reactor.sent, 3)
	assert.Contains(t, reactor.sent[0], "withdraw * ")
	assert.Contains(t, reactor.sent[1], "announce 10.0.0.9 ")
	assert.Contains(t, reactor.sent[1], "10.1.0.0/24")
	assert.Contains(t, reactor.sent[2], "announce * ")
	assert.Contains(t, reactor.sent[2], "10.2.0.0/24")
	assert.Equal(t, 0, commitDone(t, ctx, "list")["count"])
}

// TestCommitRollbackSendsNoAnnouncement proves a rolled-back route never leaves.
//
// VALIDATES: rollback counts the held route as discarded, sends nothing, and
// closes the commit.
// PREVENTS: a rolled-back route staying advertised.
func TestCommitRollbackSendsNoAnnouncement(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)

	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, announceWords("held", "*", "10.1.0.0/24")...)
	commitDone(t, ctx, "rollback", "held")
	assert.Empty(t, reactor.sent)
	assert.Equal(t, 0, commitDone(t, ctx, "list")["count"])
}

// TestCommitEORFollowsTheAnnouncements proves the marker closes the commit.
//
// VALIDATES: eor sends the withdrawals, then the routes, then one End-of-RIB
// for the family to every peer, and none twice to a peer a narrower selector
// also names.
// PREVENTS: a marker sent before a route the commit held.
func TestCommitEORFollowsTheAnnouncements(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)

	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.1.0.0/24")...)
	commitDone(t, ctx, "withdraw", "held", "route", "10.3.0.0/24")
	end := commitDone(t, ctx, "eor", "held")
	assert.Equal(t, true, end[jsonKeyEORRequested])
	require.Len(t, reactor.sent, 3)
	assert.Contains(t, reactor.sent[0], "withdraw ")
	assert.Contains(t, reactor.sent[1], "announce ")
	assert.Equal(t, "eor *", reactor.sent[2])
}

// TestCommitAnnounceNeedsTheSendAuthorization proves a commit is no way round a
// denied send.
//
// VALIDATES: a caller whose profile denies `send bgp` can neither hold an
// announcement nor end a commit holding one, the commit stays open, and the
// authorizer is asked about the send line itself.
// PREVENTS: a caller allowed `request commit` alone announcing routes.
func TestCommitAnnounceNeedsTheSendAuthorization(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)
	authorizer := &commandAuthorizer{denied: "send bgp"}
	ctx.Dispatcher().SetAuthorizer(authorizer)
	ctx.Username = "operator"

	commitDone(t, ctx, "start", "held")
	refusal := commitRefused(t, ctx, announceWords("held", "10.0.0.9", "10.1.0.0/24")...)
	require.ErrorIs(t, refusal, plugindispatch.ErrUnauthorized)
	assert.Contains(t, authorizer.asked, "send bgp 10.0.0.9 update text nhop 192.0.2.1 nlri add 10.1.0.0/24")
	assert.Equal(t, 0, commitDone(t, ctx, "show", "held")["queued"])

	authorizer.denied = ""
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.1.0.0/24")...)
	authorizer.denied = "send bgp"
	require.ErrorIs(t, commitRefused(t, ctx, "end", "held"), plugindispatch.ErrUnauthorized)
	assert.Empty(t, reactor.sent)
	assert.Equal(t, 1, commitDone(t, ctx, "show", "held")["queued"])
}

// TestCommitAnnounceRefusesWhatItCannotHold proves a bad line is refused when it
// is typed, and nothing is held.
//
// VALIDATES: a missing peer or text, an unknown commit, unreadable text, a
// withdrawal, an End-of-RIB, text with no route, and a selector no configured
// peer matches are each refused with a problem, a why and a fix.
// PREVENTS: the fault being met at end, when the mitigation is due.
func TestCommitAnnounceRefusesWhatItCannotHold(t *testing.T) {
	reactor := newRecordingReactor()
	reactor.gone = "10.0.0.77"
	ctx := newTestContext(reactor)
	commitDone(t, ctx, "start", "held")

	for name, words := range map[string][]string{
		"no peer":        {"announce", "held", "text", "nhop", "192.0.2.1", "nlri", "add", "10.1.0.0/24"},
		"no text":        {"announce", "held", "peer", "*"},
		"unknown commit": announceWords("other", "*", "10.1.0.0/24"),
		"bad prefix":     announceWords("held", "*", "10.1.0.0/99"),
		"withdrawal":     {"announce", "held", "peer", "*", "text", "nlri", "del", "10.1.0.0/24"},
		"end-of-rib":     {"announce", "held", "peer", "*", "text", "nlri", "eor"},
		"no route":       {"announce", "held", "peer", "*", "text", "nhop", "192.0.2.1"},
		"no such peer":   announceWords("held", "10.0.0.77", "10.1.0.0/24"),
	} {
		t.Run(name, func(t *testing.T) {
			require.NotNil(t, commitRefused(t, ctx, words...))
			assert.Equal(t, 0, commitDone(t, ctx, "show", "held")["queued"])
		})
	}
	assert.Empty(t, reactor.sent)
}

// TestCommitEndKeepsTheCommitWhenAPeerIsGone proves end is refused whole when a
// held line names a peer removed from the configuration since.
//
// VALIDATES: nothing is sent, the other lines included, and the commit is still
// open with everything it held.
// PREVENTS: half a commit being sent and the rest lost.
func TestCommitEndKeepsTheCommitWhenAPeerIsGone(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, announceWords("held", "10.0.0.8", "10.1.0.0/24")...)
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.2.0.0/24")...)

	reactor.gone = "10.0.0.9"
	refusal := commitRefused(t, ctx, "end", "held")
	require.ErrorIs(t, refusal, route.ErrNoPeersMatch)
	assert.Contains(t, refusal.Problem(), "10.0.0.9")
	assert.Empty(t, reactor.sent)
	assert.Equal(t, 2, commitDone(t, ctx, "show", "held")["queued"])

	reactor.gone = ""
	commitDone(t, ctx, "end", "held")
	assert.Len(t, reactor.sent, 2)
}

// TestDispatchCommitAnnounce drives the typed line through the dispatcher.
//
// VALIDATES: the grammar reaches the action with its peer and its whole text.
// PREVENTS: the update text being cut at a word that names a leaf, or the peer
// keyword being read as the dispatcher's own peer selector.
func TestDispatchCommitAnnounce(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newDispatchContext(reactor)
	for _, line := range []string{
		"request commit start held",
		"request commit announce held peer 10.0.0.9 text nhop 192.0.2.1 nlri add 10.1.0.0/24",
	} {
		resp, err := ctx.Server.Dispatcher().Dispatch(ctx, line)
		require.NoError(t, err, line)
		require.Equal(t, plugin.StatusDone, resp.Status, "%s: %s", line, resp.Error)
	}
	require.Empty(t, reactor.sent)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "request commit end held")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	require.Len(t, reactor.sent, 1)
	assert.Contains(t, reactor.sent[0], "announce 10.0.0.9 ")
}
