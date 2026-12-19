// Design: docs/architecture/bgp/structural-forwarding.md -- the peer-up cut splits UPDATEs between the two rails.
// Related: server_forward.go -- replayCovers decides whether an UPDATE with no live target was discarded.
// Related: replay_sources_test.go -- the wait that makes a withdrawal below the cut safe to leave to the replay.
package rs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// discardSeverities returns the severity of every forward-discarded event
// raised so far.
func discardSeverities(published *rsDoctorIssueCapture, queue *issuequeue.Queue) []rpc.ReportSeverity {
	queue.Flush()
	var severities []rpc.ReportSeverity
	for _, issue := range published.snapshot() {
		if issue.Code == codeDoctorBGPRSForwardDiscarded {
			severities = append(severities, issue.Severity)
		}
	}
	return severities
}

// VALIDATES: an UPDATE with no live target is not reported as discarded when
// every client it concerns is covered by its peer-up replay, and it is still
// reported, a withdrawal as an error, when one of them is not. Each row changes
// one fact of the client, the UPDATE, the receive store or the validation gate,
// and the test reads the raised event and the log line.
// PREVENTS: an error telling the operator that clients may keep stale routes
// for an UPDATE every client received, and the opposite, a lost route or a
// stale route that raises nothing.
func TestForwardWithNoLiveTargetReportsOnlyADiscard(t *testing.T) {
	const (
		cut = uint64(20)
		// late is the place of an UPDATE taken after the client came up.
		late = uint64(1)
	)
	source := rsFixtureKey("192.0.2.51", 951, 61)
	client := rsFixtureKey("192.0.2.52", 952, 62)
	other := rsFixtureKey("192.0.2.53", 953, 63)
	flowSpecV4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	ipv4 := map[family.Family]bool{family.IPv4Unicast: true}
	ipv6 := map[family.Family]bool{family.IPv6Unicast: true}
	flowSpec := map[family.Family]bool{flowSpecV4: true}
	mixed := map[family.Family]bool{family.IPv4Unicast: true, flowSpecV4: true}
	attached := func(p *PeerState) { p.InitialReplay = 0 }
	failed := func(p *PeerState) { p.replayFailure = errors.New("store read refused") }
	refused := func(p *PeerState) { p.DestinationSession = 0 }
	otherFamily := func(p *PeerState) { p.Families = ipv6 }

	for _, test := range []struct {
		name        string
		msgID       uint64
		taken       uint64
		families    map[family.Family]bool // of the UPDATE and of the client; nil is IPv4 unicast
		change      func(*PeerState)
		storeAbsent bool
		validation  bool // receive validation is on
		second      bool // a second client, up with the same cut, is covered
		announced   bool // an announcement is reported, as a warning
		withdrawn   bool // a withdrawal is reported, as an error
	}{
		{name: "at the cut", msgID: cut},
		{name: "below the cut", msgID: cut - 1},
		{name: "client down", msgID: cut, change: func(p *PeerState) { p.Up = false }, announced: true, withdrawn: true},
		{name: "not a route-server client", msgID: cut, change: func(p *PeerState) { p.RSClient = false }, announced: true, withdrawn: true},
		{name: "attached client owed no replay", msgID: cut, change: attached, announced: true, withdrawn: true},
		{name: "replay failed", msgID: cut, change: failed, announced: true, withdrawn: true},
		{name: "replay refused at the start", msgID: cut, change: refused, announced: true, withdrawn: true},
		{name: "family not negotiated", msgID: cut, change: otherFamily, announced: true, withdrawn: true},
		{name: "attached client beside a covered one", msgID: cut, change: attached, second: true, announced: true, withdrawn: true},
		{name: "failed replay beside a covered client", msgID: cut, change: failed, second: true, announced: true, withdrawn: true},
		{name: "refused replay beside a covered client", msgID: cut, change: refused, second: true, announced: true, withdrawn: true},
		{name: "family not negotiated beside a covered client", msgID: cut, change: otherFamily, second: true},
		{name: "taken after the client came up", msgID: cut - 1, taken: late, announced: true, withdrawn: true},
		{name: "taken after one client of two came up", msgID: cut - 1, taken: late, second: true, announced: true, withdrawn: true},
		{name: "taken after the client came up with validation on", msgID: cut - 1, taken: late, validation: true, announced: true},
		{name: "FlowSpec taken after the client came up", msgID: cut - 1, taken: late, families: flowSpec},
		{name: "below the cut with validation on", msgID: cut - 1, validation: true},
		{name: "no receive store", msgID: cut, storeAbsent: true, announced: true, withdrawn: true},
		{name: "FlowSpec with no receive store", msgID: cut, families: flowSpec, storeAbsent: true},
		{name: "FlowSpec beside unicast with no receive store", msgID: cut, families: mixed, storeAbsent: true, announced: true, withdrawn: true},
	} {
		for _, withdraw := range []bool{false, true} {
			kind, reported, severity := "announcement", test.announced, rpc.ReportWarning
			if withdraw {
				kind, reported, severity = "withdrawal", test.withdrawn, rpc.ReportError
			}
			t.Run(test.name+"/"+kind, func(t *testing.T) {
				families := test.families
				if families == nil {
					families = ipv4
				}
				if test.validation {
					always := func(ribevents.ValidationRoute) bool { return true }
					ribevents.RegisterValidationLookup(func(ribevents.ValidationRoute, uint64) bool { return true }, always)
					t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
				}
				logs := captureRSDoctorLogs(t)
				rs := &routeServer{
					peers:             make(map[workerKey]*PeerState),
					releaseCachedHook: func([]uint64) {},
					replayStoreAbsent: test.storeAbsent,
				}
				published, queue := startRSDoctorQueue(t, rs)
				rs.peers[source] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 161, Families: families}
				destination := &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 162,
					Families: families, ForwardFrom: cut, InitialReplay: cut + 1}
				if test.change != nil {
					test.change(destination)
				}
				rs.peers[client] = destination
				if test.second {
					rs.peers[other] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 163,
						Families: families, ForwardFrom: cut, forwardFromTaken: test.taken, InitialReplay: cut + 1}
				}

				rs.forwardUpdate(source, "192.0.2.51", updateFacts{msgID: test.msgID, taken: test.taken, families: families, withdraws: withdraw})

				severities := discardSeverities(published, queue)
				if !reported {
					require.Empty(t, severities, "the clients' replays account for this UPDATE")
					require.NotContains(t, logs.String(), "forward matched no target")
					return
				}
				require.Equal(t, []rpc.ReportSeverity{severity}, severities)
				require.Contains(t, logs.String(), "forward matched no target")
			})
		}
	}
}

// VALIDATES: a multiprotocol End-of-RIB that no client takes raises nothing,
// and a real withdrawal in the same attribute, sent the same way, is an error.
// Both go through processForward as received wire bytes, with no client up.
// PREVENTS: an error about stale routes for a marker that names no route
// (RFC 4724 Section 2), which every source sends after its table.
func TestEndOfRIBWithNoTargetIsNotADiscard(t *testing.T) {
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	source := rsFixtureKey("192.0.2.51", 951, 61)
	for _, test := range []struct {
		name string
		body []byte
		want []rpc.ReportSeverity
	}{
		// No withdrawn routes, then MP_UNREACH_NLRI (type 15) of ipv6/unicast.
		{name: "marker", body: []byte{0, 0, 0, 6, 0x80, 15, 3, 0, 2, 1}},
		{name: "withdrawal of 2001:db8::/32", body: []byte{0, 0, 0, 11, 0x80, 15, 8, 0, 2, 1, 32, 0x20, 0x01, 0x0d, 0xb8},
			want: []rpc.ReportSeverity{rpc.ReportError}},
	} {
		t.Run(test.name, func(t *testing.T) {
			rs := &routeServer{
				peers:             map[workerKey]*PeerState{source: {Up: true, RSClient: true, StateSeen: true, DestinationSession: 161}},
				releaseCachedHook: func([]uint64) {},
			}
			published, queue := startRSDoctorQueue(t, rs)
			rs.processForward(source, workItem{msgID: 7, sourcePeer: "192.0.2.51", sourceOwner: source.owner,
				msg: &bgptypes.RawMessage{RawBytes: test.body, WireUpdate: wireu.NewWireUpdate(test.body, encoding), MessageID: 7,
					SourceOwner: source.owner, SourceConnectionID: source.connectionID}})
			require.Equal(t, test.want, discardSeverities(published, queue))
		})
	}
}

// VALIDATES: the route server takes bgp-adj-rib-in as absent from the answer to
// its last command, be it the ownership claim, a replay's question about its
// sources or a replay page, and an answer that proves neither changes nothing.
// Each step is read through what a lost unicast announcement would do. A
// missing store is never a failed replay.
// PREVENTS: a lost announcement with no event while no receive store runs, and
// a false one for every late UPDATE after the store was loaded.
func TestReplayStoreAbsenceFollowsTheLastAnswer(t *testing.T) {
	const cut = uint64(20)
	source := rsFixtureKey("192.0.2.51", 951, 61)
	client := rsFixtureKey("192.0.2.52", 952, 62)
	rs := newTestRouteServer(t)
	rs.peers[source] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 161}
	rs.peers[client] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 162,
		ForwardFrom: cut, InitialReplay: cut + 1, ReplayGen: 1}

	unknown := errors.New(errUnknownCommandMarker)
	// The engine's refusal of a command no running plugin serves, as the
	// question about source progress reads it.
	notServed := errors.New(`the command "` + ribevents.ReplayRoutesCommand + `" is not available: no running plugin serves it`)
	replay := func(sources ...ribevents.ReplaySource) func() {
		return func() {
			rs.peers[client].replaySources = sources
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			ctx = context.WithValue(ctx, replayTargetKey{}, rsFixtureTarget(client.address.String(), client.owner, 162))
			rs.replayForPeer(ctx, client, 1, cut, cut+1, make(chan struct{}))
			require.NoError(t, rs.peers[client].replayFailure)
		}
	}
	sent := ribevents.ReplaySource{Address: source.address, PeerOwner: source.owner, ConnectionID: source.connectionID, MessageID: cut}
	for _, step := range []struct {
		name   string
		answer error
		run    func()
		absent bool
	}{
		{name: "claim answered", run: rs.claimReplayOwnership},
		{name: "claim unknown", answer: unknown, run: rs.claimReplayOwnership, absent: true},
		{name: "claim refused", answer: errors.New("claim refused"), run: rs.claimReplayOwnership, absent: true},
		{name: "claim answered again", run: rs.claimReplayOwnership},
		{name: "replay page unknown", answer: unknown, run: replay(), absent: true},
		{name: "replay page answered", run: replay()},
		{name: "source question not served", answer: notServed, run: replay(sent), absent: true},
		{name: "source question answered", run: replay(sent)},
	} {
		rs.dispatchCommandHook = func(_ string, args []string, _ string) (string, json.RawMessage, error) {
			if step.answer != nil {
				return statusError, nil, step.answer
			}
			if isSourceQuestion(args) {
				return statusDone, json.RawMessage(`{"covered":true}`), nil
			}
			return statusDone, json.RawMessage(`{"routes":[],"last-index":0,"more":false,"ingested-msg-id":20}`), nil
		}
		step.run()
		rs.mu.RLock()
		covered := rs.replayCovers(source, updateFacts{msgID: cut, families: map[family.Family]bool{family.IPv4Unicast: true}})
		rs.mu.RUnlock()
		require.Equal(t, !step.absent, covered, step.name)
	}
}
