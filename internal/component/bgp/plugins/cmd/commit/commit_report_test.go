package commit

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/selector"
)

// These tests cover what `request commit end` and `request commit eor` ANSWER.
// The reactor decides the outcome, so each test states the outcome on the mock
// and asserts how the handler renders it: the status, the sentence, and the
// rows.

// startAndWithdraw opens a named commit and queues one withdrawal, which is the
// work the peer rows are about. Every end test of this file starts here.
func startAndWithdraw(t *testing.T, reactor *mockReactor, name string) *plugindispatch.CommandContext {
	t.Helper()
	ctx := newTestContext(reactor)
	_, err := handleCommit(ctx, commandtest.Args("start", name))
	require.NoError(t, err)
	_, err = handleCommit(ctx, commitArgs(t, "withdraw", name, "route", "10.0.0.0/24"))
	require.NoError(t, err)
	return ctx
}

// twoPeerShortfall is a reactor answer where one matched peer took the queued
// withdrawal and the other was never established.
func twoPeerShortfall() *bgptypes.TransactionResult {
	return &bgptypes.TransactionResult{
		WithdrawalsQueued: 1,
		RoutesWithdrawn:   1,
		UpdatesSent:       1,
		Families:          []string{"ipv4/unicast"},
		Peers: []bgptypes.PeerCommitResult{
			{Address: "10.0.0.2", Name: "up", State: "established", RoutesWithdrawn: 1, UpdatesSent: 1},
			{Address: "10.0.0.3", Name: "down", State: "connecting",
				Reasons: []string{bgptypes.CommitReasonNotEstablished}},
		},
	}
}

// TestCommitEndAnswersErrorAndKeepsThePeerRows covers the status rule and the
// sentence a shortfall produces.
//
// VALIDATES: AC-3 -- the status is error, the sentence names each peer that took
// nothing and why, and the payload still carries every peer row.
// PREVENTS: a `done` envelope over work that reached no peer, which tells a
// script reading the exit code nothing at all.
func TestCommitEndAnswersErrorAndKeepsThePeerRows(t *testing.T) {
	ctx := startAndWithdraw(t, &mockReactor{commitResult: twoPeerShortfall()}, "short")

	resp, err := handleCommit(ctx, commandtest.Args("end", "short"))
	require.ErrorIs(t, err, errCommitNotCarriedInFull)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)

	// The sentence is what every transport carries on the error path, so it
	// names the peer and the reason rather than a count.
	assert.Contains(t, resp.Error, "10.0.0.3")
	assert.Contains(t, resp.Error, bgptypes.CommitReasonNotEstablished)
	assert.NotContains(t, resp.Error, "10.0.0.2", "a peer that took everything is not named")

	// The same sentence is the ERROR's own text. Asserting resp.Error alone
	// passes over a caller that never sees it: dispatchCommandResponse
	// (internal/component/plugin/server/dispatch.go) discards the whole response
	// when a handler returns an error beside it, so a plugin driving this
	// command receives err.Error() and nothing else.
	assert.Equal(t, resp.Error, err.Error(), "the transport that survives carries the sentence")

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "the payload survives on the response itself")
	peers, ok := data[jsonKeyPeers].([]map[string]any)
	require.True(t, ok)
	require.Len(t, peers, 2, "every matched peer keeps its row")

	down := peers[1]
	assert.Equal(t, "10.0.0.3", down[jsonKeyAddress])
	assert.Equal(t, "down", down[jsonKeyName])
	assert.Equal(t, 0, down[jsonKeyRoutesWdr])
	assert.Equal(t, []string{bgptypes.CommitReasonNotEstablished}, down[jsonKeyReasons])
}

// TestCommitEndAnswersDoneWhenEveryPeerTookEverything is the other half of the
// status rule.
//
// VALIDATES: AC-4 -- the status is done and no peer row carries a reason.
// PREVENTS: a routine commit answering error because the status rule reads a
// zero count rather than a stated reason.
func TestCommitEndAnswersDoneWhenEveryPeerTookEverything(t *testing.T) {
	ctx := startAndWithdraw(t, &mockReactor{}, "full")

	resp, err := handleCommit(ctx, commandtest.Args("end", "full"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Empty(t, resp.Error)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 1, data[jsonKeyWithdrawalsQd])
	assert.Equal(t, 1, data[jsonKeyRoutesWdr])

	assert.Equal(t, 1, data[jsonKeyUpdatesSent])

	peers, ok := data[jsonKeyPeers].([]map[string]any)
	require.True(t, ok)
	require.Len(t, peers, 1)
	assert.Equal(t, mockCommitPeerAddress, peers[0][jsonKeyAddress])
	for _, row := range peers {
		_, hasReasons := row[jsonKeyReasons]
		assert.False(t, hasReasons, "peer %s took everything, so it carries no reason", row[jsonKeyAddress])
	}
}

// TestCommitEORReportsTheMarkersThatLeft covers the End-of-RIB half through the
// handler. `eor-sent` used to echo the operator's request, so a marker that
// never left was reported as sent.
//
// VALIDATES: AC-6 -- each row reports the markers that left for that peer, and
// the top level states the request separately from the count.
// PREVENTS: `request commit eor` claiming an End-of-RIB reached a peer whose
// send failed.
func TestCommitEORReportsTheMarkersThatLeft(t *testing.T) {
	result := &bgptypes.TransactionResult{
		WithdrawalsQueued: 1,
		RoutesWithdrawn:   2,
		UpdatesSent:       3,
		EORSent:           1,
		EORRequested:      true,
		Families:          []string{"ipv4/unicast"},
		Peers: []bgptypes.PeerCommitResult{
			{Address: "10.0.0.2", State: "established", RoutesWithdrawn: 1, UpdatesSent: 2, EORSent: 1},
			{Address: "10.0.0.3", State: "established", RoutesWithdrawn: 1, UpdatesSent: 1, EORSent: 0,
				Reasons: []string{bgptypes.CommitReasonEORRefused}},
		},
	}
	ctx := startAndWithdraw(t, &mockReactor{commitResult: result}, "markers")

	resp, err := handleCommit(ctx, commandtest.Args("eor", "markers"))
	require.ErrorIs(t, err, errCommitNotCarriedInFull)
	assert.Equal(t, plugin.StatusError, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, actionEOR, data[jsonKeyAction])
	assert.Equal(t, true, data[jsonKeyEORRequested], "the request is stated as a request")
	assert.Equal(t, 1, data[jsonKeyEORSent], "one of the two markers left")

	peers, ok := data[jsonKeyPeers].([]map[string]any)
	require.True(t, ok)
	require.Len(t, peers, 2)
	accepted, refused := peers[0], peers[1]
	assert.Equal(t, "10.0.0.2", accepted[jsonKeyAddress])
	assert.Equal(t, 1, accepted[jsonKeyEORSent])
	assert.Equal(t, "10.0.0.3", refused[jsonKeyAddress])
	assert.Equal(t, 0, refused[jsonKeyEORSent])
	assert.Equal(t, []string{bgptypes.CommitReasonEORRefused}, refused[jsonKeyReasons])
}

// kebabKey matches the one key spelling ai/rules/cli.md admits.
var kebabKey = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// TestCommitAnswerKeysAreKebabCase reads every key of every commit answer.
//
// VALIDATES: AC-7 -- no key is snake_case or camelCase, at the top level or
// inside a peer row.
// PREVENTS: `routes_announced`, `routes_withdrawn`, `updates_sent`, `eor_sent`
// and `routes_discarded` coming back, each of which shipped in this answer.
func TestCommitAnswerKeysAreKebabCase(t *testing.T) {
	ctx := startAndWithdraw(t, &mockReactor{commitResult: twoPeerShortfall()}, "keys")

	commands := [][]string{
		{"list"},
		{"start", "other"},
		{"show", "other"},
		{"withdraw", "other", "route", "10.9.0.0/24"},
		{"rollback", "other"},
		{"end", "keys"},
	}
	rowsRead := 0
	for _, args := range commands {
		resp, _ := handleCommit(ctx, commitArgs(t, args...))
		require.NotNil(t, resp, "%v", args)
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			continue
		}
		for key, value := range data {
			assert.Regexp(t, kebabKey, key, "top-level key of %v", args)
			rows, isRows := value.([]map[string]any)
			if !isRows {
				continue
			}
			for _, row := range rows {
				rowsRead++
				for field := range row {
					assert.Regexp(t, kebabKey, field, "row key of %v", args)
				}
			}
		}
	}
	assert.GreaterOrEqual(t, rowsRead, 2, "the two peer rows were read")
}

// peerRowOf answers the row of the peers list that carries address.
func peerRowOf(t *testing.T, data plugin.Map, address string) map[string]any {
	t.Helper()
	rows, ok := data[jsonKeyPeers].([]map[string]any)
	require.True(t, ok, "peers is %T", data[jsonKeyPeers])
	for _, row := range rows {
		if row[jsonKeyAddress] == address {
			return row
		}
	}
	require.Fail(t, "no peer row", "address %s in %v", address, rows)
	return nil
}

// outcomeReactor settles each withdrawal batch by the test's own function.
type outcomeReactor struct {
	*mockReactor
	settle func(batch bgptypes.NLRIBatch) error
}

func (r *outcomeReactor) WithdrawNLRIBatch(_ context.Context, _ *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	return r.settle(batch)
}

// VALIDATES: a withdrawal lost at one peer fails the command, whose text gives
// the command that withdraws the lost route, and only it, from that peer alone.
// PREVENTS: a retry for every peer, or a loss that names no peer.
func TestCommitEndOffersTheLostWithdrawalOfOnePeer(t *testing.T) {
	ctx := newTestContext(&outcomeReactor{mockReactor: &mockReactor{}, settle: func(batch bgptypes.NLRIBatch) error {
		// Offered out of address order: the rows are sorted as numbers.
		failed := batch.Report.Offer("10.0.0.10", "edge10", "established", 2)
		failed.Wrote(1, 0, 1)
		failed.Sent(1, 1)
		failed.LoseWithdrawals(batch.NLRIs[1:], bgptypes.CommitReasonSendFailed)
		took := batch.Report.Offer("10.0.0.9", "edge9", "established", 2)
		took.Wrote(1, 0, 2)
		took.Sent(2, 2)
		return nil
	}})
	commitDone(t, ctx, "start", "lost")
	commitDone(t, ctx, "withdraw", "lost", "route", "10.1.0.0/24")
	commitDone(t, ctx, "withdraw", "lost", "route", "10.2.0.0/24")

	resp, err := handleCommit(ctx, commitArgs(t, "end", "lost"))
	require.ErrorIs(t, err, errCommitNotCarriedInFull)
	assert.Contains(t, err.Error(), "10.0.0.10 ("+bgptypes.CommitReasonSendFailed+")")
	assert.NotContains(t, err.Error(), "10.0.0.9")

	var fixes []string
	for line := range strings.SplitSeq(err.Error(), "\n") {
		if strings.HasPrefix(line, "fix: ") {
			fixes = append(fixes, line)
		}
	}
	require.Len(t, fixes, 1, err.Error())
	assert.Contains(t, fixes[0], "send bgp 10.0.0.10 update text")
	assert.Contains(t, fixes[0], "10.2.0.0/24")
	assert.NotContains(t, fixes[0], "10.1.0.0/24", "the route that left is not withdrawn again")

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 3, data[jsonKeyRoutesWdr], "the sum of what the peers were sent")
	assert.Equal(t, 2, data[jsonKeyUpdatesSent])
	rows, ok := data[jsonKeyPeers].([]map[string]any)
	require.True(t, ok)
	require.Len(t, rows, 2)
	assert.Equal(t, "10.0.0.9", rows[0][jsonKeyAddress], "rows are in address order")
	assert.Equal(t, 1, rows[1][jsonKeyLost])
}

// VALIDATES: a withdrawal that waits, or that the RIB decides, is no loss: the
// command answers done, and the row says where the withdrawal is.
// PREVENTS: a peer whose session is down failing every commit, and a queued
// withdrawal counted as sent.
func TestCommitEndAnswersDoneForWorkThatWaits(t *testing.T) {
	ctx := newTestContext(&outcomeReactor{mockReactor: &mockReactor{}, settle: func(batch bgptypes.NLRIBatch) error {
		batch.Report.Offer("10.0.0.3", "down", "idle", 1).Wait(1, bgptypes.CommitReasonNotEstablished)
		batch.Report.Offer("10.0.0.4", "", "established", 1).Decide(1)
		return nil
	}})
	commitDone(t, ctx, "start", "waits")
	commitDone(t, ctx, "withdraw", "waits", "route", "10.1.0.0/24")
	data := commitDone(t, ctx, "end", "waits")

	assert.Equal(t, 0, data[jsonKeyRoutesWdr], "nothing was sent yet")
	waits := peerRowOf(t, data, "10.0.0.3")
	assert.Equal(t, 1, waits[jsonKeyWaiting])
	assert.Equal(t, 0, waits[jsonKeyLost])
	assert.Equal(t, []string{bgptypes.CommitReasonNotEstablished}, waits[jsonKeyReasons])
	decided := peerRowOf(t, data, "10.0.0.4")
	assert.Equal(t, 1, decided[jsonKeyRIBDecides])
	assert.NotContains(t, decided, jsonKeyName, "a peer with no configured name has no name field")
}

// VALIDATES: a send that stops with a route unsettled loses it, names the cause,
// and offers each route of the send once.
// PREVENTS: a stopped send answered as done.
func TestCommitEndCountsAnUnsettledWithdrawalAsLost(t *testing.T) {
	ctx := newTestContext(&outcomeReactor{mockReactor: &mockReactor{}, settle: func(batch bgptypes.NLRIBatch) error {
		row := batch.Report.Offer("10.0.0.3", "", "established", 2)
		row.LoseWithdrawals(batch.NLRIs[:1], bgptypes.CommitReasonSendFailed)
		return errors.New("intake stopped")
	}})
	commitDone(t, ctx, "start", "stopped")
	commitDone(t, ctx, "withdraw", "stopped", "route", "10.1.0.0/24")
	commitDone(t, ctx, "withdraw", "stopped", "route", "10.2.0.0/24")

	_, err := handleCommit(ctx, commitArgs(t, "end", "stopped"))
	require.ErrorIs(t, err, errCommitNotCarriedInFull)
	assert.Contains(t, err.Error(), bgptypes.CommitReasonSendStopped)
	assert.Contains(t, err.Error(), "intake stopped")
	assert.Equal(t, 1, strings.Count(err.Error(), "10.1.0.0/24"), err.Error())
	assert.Equal(t, 1, strings.Count(err.Error(), "10.2.0.0/24"), err.Error())
}

// TestCommitEndAnswerRendersAsRows drives the answer through the renderer an
// operator reaches with `| table`.
//
// VALIDATES: AC-7 -- the payload is structured data that marshals to JSON, so
// `| json` and `| yaml` render it, and `| table` prints one row per peer.
// PREVENTS: the peer outcome being written as a finished sentence, which would
// pick the reader's format for them (ai/rules/cli.md).
func TestCommitEndAnswerRendersAsRows(t *testing.T) {
	ctx := startAndWithdraw(t, &mockReactor{commitResult: twoPeerShortfall()}, "render")

	resp, _ := handleCommit(ctx, commandtest.Args("end", "render"))
	require.NotNil(t, resp)

	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err, "the payload must be renderable as JSON")

	table := command.ApplyTable(string(encoded))
	require.NotEqual(t, string(encoded), table, "the table renderer must have recognized the payload")
	for _, address := range []string{"10.0.0.2", "10.0.0.3"} {
		assert.True(t, strings.Contains(table, address), "table must carry a row for %s:\n%s", address, table)
	}

	// The default rendering stops at a bounded depth and summarizes a peer
	// row below it (docs/architecture/api/commands.md, the 2026-12-07 row on
	// one rich data tree per subject), so the operator reads the row's fields
	// with `| recursive`, which expands every level.
	_, format, problem := command.ProcessPipesDefaultFormatChecked("request commit | recursive | table", "")
	require.Empty(t, problem, "the recursive table chain must be accepted")
	expanded := format(string(encoded))
	assert.Contains(t, expanded, bgptypes.CommitReasonNotEstablished,
		"the reason is a field on the row, so the recursive renderer shows it:\n%s", expanded)
}
