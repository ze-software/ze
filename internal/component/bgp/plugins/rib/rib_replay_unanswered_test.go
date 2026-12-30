// Design: docs/architecture/bgp/replay-cursor.md -- a replay request that got no answer
// Related: rib_replay.go -- replayGroupsContext, offerInitialReplay
// RFC naming: untagged -- the RFC 4724 tags and their discrimination records are owed by the proof phase of the graceful restart spec

package rib

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const unansweredPeer = "192.0.2.90"

// unansweredReplay replays three groups to unansweredPeer: 10.1.0.0/24, then
// 10.2.0.0/24 and 10.2.1.0/24, then 10.3.0.0/24. The engine answers the second one
// with what second returns.
type unansweredReplay struct {
	sent    []string // route commands that the engine took
	reports []string // session-ready reports
	issues  []sdk.Issue
}

func runUnansweredReplay(t *testing.T, instance string, second func(cancel context.CancelFunc) error) unansweredReplay {
	t.Helper()
	r := newTestRIBManager(t)
	r.networkInstance = instance
	publisher := attachTestIssues(t, r)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var run unansweredReplay
	r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		if strings.Contains(input.Command, "10.2.0.0/24") {
			return second(cancel)
		}
		return nil
	}
	r.updateHook = func(command string, _ map[string]any) {
		if command != "update cursor done" {
			run.sent = append(run.sent, command)
		}
	}
	r.dispatchHook = func(command string) { run.reports = append(run.reports, command) }

	origin := attribute.OriginIGP
	group := func(as uint32, prefixes ...string) replayGroup {
		return replayGroup{
			Route:    &Route{Origin: &origin, NextHop: "10.0.0.1", ASPath: []uint32{as}, Family: ipv4Unicast},
			Prefixes: prefixes, Family: ipv4Unicast, LocalOrigin: true,
		}
	}
	r.runPeerUpReplay(ctx, &peerUpReplay{address: unansweredPeer, cameUp: true, initialReplay: 7, groups: []replayGroup{
		group(65001, "10.1.0.0/24"),
		group(65002, "10.2.0.0/24", "10.2.1.0/24"),
		group(65003, "10.3.0.0/24"),
	}})

	r.issues.Flush()
	run.issues = publisher.issues()
	return run
}

// requireOtherGroupsSent requires the first and the third group, the third one with
// its full attributes, because the cursor was cleared.
func requireOtherGroupsSent(t *testing.T, run unansweredReplay) {
	t.Helper()
	require.Len(t, run.sent, 2)
	assert.Contains(t, run.sent[0], "10.1.0.0/24")
	assert.Contains(t, run.sent[1], "10.3.0.0/24")
	assert.Contains(t, run.sent[1], "next-hop 10.0.0.1")
}

// TestUnansweredReplayGroupDoesNotReport proves when a replay of the Adj-RIB-Out
// counts as done.
//
// VALIDATES: child 2 AC-4 (f), (g): of three groups, the engine gives no answer for
// the second, or refuses it. The first and the third go out both times. bgp-rib
// reports the session only after the refusal. Without an answer it raises an error
// with the number of routes, the code of a failed request and the fix. A session
// that ended meanwhile gets neither.
//
// PREVENTS: an End-of-RIB that tells the peer that the update is complete while
// routes of it are missing, so that a helper removes the ones it kept.
func TestUnansweredReplayGroupDoesNotReport(t *testing.T) {
	ready := []string{"request peer " + unansweredPeer + " plugin session ready session 7"}

	t.Run("no answer", func(t *testing.T) {
		run := runUnansweredReplay(t, "", func(context.CancelFunc) error { return context.DeadlineExceeded })
		requireOtherGroupsSent(t, run)
		assert.Empty(t, run.reports)
		require.Len(t, run.issues, 1)
		issue := run.issues[0]
		assert.Equal(t, codeDoctorBGPForwardRefused, issue.Code)
		assert.Equal(t, unansweredPeer, issue.Subject)
		assert.Contains(t, issue.Message, "no answer within 10 seconds for 2 of 4 routes")
		assert.Contains(t, issue.Message, "when the replay fence falls")
		assert.Equal(t, "ze request peer "+unansweredPeer+" teardown 4", issue.Fix)
	})
	t.Run("refused", func(t *testing.T) {
		// The text names a deadline, and the type does not.
		refusal := errors.New("route refused: context deadline exceeded")
		run := runUnansweredReplay(t, "", func(context.CancelFunc) error { return refusal })
		requireOtherGroupsSent(t, run)
		assert.Equal(t, ready, run.reports)
		require.Len(t, run.issues, 1)
		assert.Contains(t, run.issues[0].Message, refusal.Error())
	})
	t.Run("the session ended", func(t *testing.T) {
		for name, second := range map[string]func(context.CancelFunc) error{
			"here": func(cancel context.CancelFunc) error {
				cancel()
				return context.DeadlineExceeded
			},
			"at the engine": func(context.CancelFunc) error {
				return fmt.Errorf("update-route: %w", rpc.ErrTargetSessionRetired)
			},
		} {
			run := runUnansweredReplay(t, "", second)
			assert.Len(t, run.sent, 1, name)
			assert.Empty(t, run.reports, name)
			assert.Empty(t, run.issues, name)
		}
	})
}

// TestUnansweredReplayNamesTheInstance gives the replay to a peer of network instance
// blue no answer.
//
// VALIDATES: the error names the peer with its instance, and the fix resets that peer.
// PREVENTS: a fix that resets the peer of the same address in the default instance.
func TestUnansweredReplayNamesTheInstance(t *testing.T) {
	run := runUnansweredReplay(t, "blue", func(context.CancelFunc) error { return context.DeadlineExceeded })
	require.Len(t, run.issues, 1)
	issue := run.issues[0]
	assert.Contains(t, issue.Message, "for peer 192.0.2.90 of network instance blue failed")
	assert.Equal(t, "ze request network instance blue peer 192.0.2.90 teardown 4", issue.Fix)
}
