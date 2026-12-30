// Design: docs/architecture/plugin/rib-storage-design.md -- a route that a refresh cannot send.
package rib

import (
	"context"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	unsettledFirst  = "198.51.102.0/24"
	unsettledSecond = "198.51.103.0/24"
	unsettledThird  = "198.51.104.0/24"
	unsettledOther  = "198.51.105.0/24"
	// unfiltered follows an offer that asked no plugin's filter.
	unfiltered = " unfiltered"
)

// resendRoutesWithCursor is resendGroupsWithCursor for a test that reads only the
// counts and the requests, not what the refresh learned.
func (r *RIBManager) resendRoutesWithCursor(target replayDestination, groups []replayGroup) (resent, refused int) {
	return r.resendGroupsWithCursor(target, groups, &refreshOffers{})
}

// offerVerdict is what the engine does with one offer of one route.
type offerVerdict uint8

const (
	offerVerdictUnspecified offerVerdict = iota
	offerSent
	// offerSentLate is a route whose filter did not answer in time and has
	// on-error accept.
	offerSentLate
	// offerOwed is a route that an election owes. A replay transaction is
	// prepared, and its commit is withheld.
	offerOwed
	// offerOwedAtOffer is the same, refused before the engine prepares anything.
	offerOwedAtOffer
	// offerSourceEnded and offerSourceEndedAtOffer are a route whose source can no
	// longer send it, at the same two places.
	offerSourceEnded
	offerSourceEndedAtOffer
	offerUnanswered
	offerUnansweredLate
	offerDenied
	offerRefused
	offerLost
)

// offerEngine is endOfRIBEngine with a verdict for each offer, on the replay
// transactions or on plain commands.
type offerEngine struct {
	*endOfRIBEngine
	// verdict judges offer number n, from 1, of prefix.
	verdict func(prefix string, n int) offerVerdict
	offers  []string
	counts  map[string]int
	// receipt is the sent receipt that the last offer of a prefix named.
	receipt map[string]string
	// actions holds the action of every replay transaction request.
	actions []string
	// withheld holds what the commit of a prepared transaction answers.
	withheld map[uint64]rpc.UpdateRouteFailureCause
	// restored holds the prefix that the commit of a prepared transaction sends
	// again after policy withdrew it.
	restored map[uint64]string
}

// unsettledRefreshRIB gives owner 703 three IPv4 unicast routes and a sent
// End-of-RIB. The engine sends every offer until a test sets verdict.
func unsettledRefreshRIB(t *testing.T, transactions bool) *offerEngine {
	t.Helper()
	e := &offerEngine{endOfRIBEngine: postponedRefreshRIB(t), counts: map[string]int{}, receipt: map[string]string{},
		withheld: map[uint64]rpc.UpdateRouteFailureCause{}, restored: map[uint64]string{},
		verdict: func(string, int) offerVerdict { return offerSent }}
	e.sendEndOfRIB(false)
	e.setRow(family.IPv4Unicast, unsettledSecond, 1801)
	e.setRow(family.IPv4Unicast, unsettledThird, 1802)
	markers := e.rib.updateRefuseHook
	e.rib.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		if input.PeerMarker == "" {
			return nil
		}
		return markers(input)
	}
	e.rib.updateAnswerHook = e.answer
	e.rib.replayTxSupportOverride = &transactions
	if transactions {
		e.rib.replaySendHook = func(_ context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			if err := e.rib.updateRefuseHook(input); err != nil {
				return nil, err
			}
			return e.answer(input)
		}
	}
	return e
}

// setRow stores prefix as sent to owner 703 under message sent.
func (e *offerEngine) setRow(fam family.Family, prefix string, sent uint64) {
	first := ribOutKey{Prefix: netip.MustParsePrefix(unsettledFirst)}
	row, found := e.rib.ribOut.Get(postponedTestOwner, family.IPv4Unicast, first)
	if !found {
		panic("BUG: the fixture lost its first route")
	}
	row.MsgID = sent
	row.addRefs()
	if previous, replaced := e.rib.ribOut.Set(postponedTestOwner, fam, ribOutKey{Prefix: netip.MustParsePrefix(prefix)}, row); replaced {
		previous.release()
	}
}

func (e *offerEngine) answer(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	output := &rpc.UpdateRouteOutput{}
	fail := func(cause rpc.UpdateRouteFailureCause, reason string) {
		if cause != rpc.UpdateRouteFailureUnspecified && (input.DestinationOwner == 0 || input.DestinationSession == 0) {
			panic("BUG: the engine never gives an unbound request a cause")
		}
		output.ReplayResult = nil
		output.Failure, output.FailureCause = reason, cause
	}
	command := input.Command
	action, transaction := input.Meta[bgptypes.ReplayActionMeta].(string)
	if action == replayControlActionRenew {
		// A renewal names its route in the metadata, and is judged like an offer.
		native, _ := input.Meta[bgptypes.ReplayKeyNLRIMeta].(string)
		command = " " + native
	}
	if transaction {
		e.actions = append(e.actions, action)
		text, _ := input.Meta[bgptypes.ReplayTxMeta].(string)
		number, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			return nil, err
		}
		output.ReplayResult = &rpc.ReplayResult{Phase: rpc.ReplayPhaseCancelled, TxID: number, Digest: "aa",
			Destination: input.PeerSelector, DestinationSession: input.DestinationSession, StatusOnly: true}
		if cause, held := e.withheld[number]; held && action == replayControlActionCommit {
			fail(cause, "the engine wrote nothing for the prepared route")
			refusal := output.Err()
			return output, refusal
		}
		if again, held := e.restored[number]; held && action == replayControlActionCommit {
			delete(e.restored, number)
			e.wire[postponedTestOwner] = append(e.wire[postponedTestOwner], again)
			output.Announced = 1
			output.ReplayResult.Phase, output.ReplayResult.StatusOnly = rpc.ReplayPhaseCommitted, false
			output.ReplayResult.Restored, output.ReplayResult.FinalMessageID = true, 9000
			return output, nil
		}
	}
	prefix := ""
	for candidate, native := range map[string]string{unsettledFirst: "18c63366", unsettledSecond: "18c63367",
		unsettledThird: "18c63368", unsettledOther: "18c63369"} {
		if strings.HasSuffix(strings.ToLower(command), " "+native) {
			prefix = candidate
		}
	}
	if transaction && action != replayControlActionOffer && action != replayControlActionRenew {
		return output, nil
	}
	if input.PeerMarker != "" {
		return output, nil
	}
	if transaction {
		output.ReplayResult.Phase, output.ReplayResult.StatusOnly = rpc.ReplayPhaseCommitted, false
		output.ReplayResult.FinalMessageID = 9000
	}
	if prefix == "" {
		return output, nil // The route of another destination.
	}
	offered := prefix
	if input.Meta[bgptypes.SkipPluginFiltersMeta] == true {
		offered += unfiltered
	}
	e.offers = append(e.offers, offered)
	e.counts[prefix]++
	e.receipt[prefix], _ = input.Meta[bgptypes.SentOwnerMessageMeta].(string)

	// holdBack answers cause at the commit of a transaction, or at once.
	holdBack := func(cause rpc.UpdateRouteFailureCause, atCommit bool) {
		if !transaction || !atCommit {
			fail(cause, "the engine left the offered route alone")
			return
		}
		e.withheld[output.ReplayResult.TxID] = cause
		output.ReplayResult.Phase, output.ReplayResult.FinalMessageID = rpc.ReplayPhasePrepared, 0
		output.ReplayResult.Candidate = []byte{1}
	}
	verdict := e.verdict(prefix, e.counts[prefix])
	switch verdict {
	case offerSent, offerSentLate:
		output.FilterTimedOut = verdict == offerSentLate
		_, withdrawn := input.Meta[bgptypes.ReplayDenialReceiptMeta]
		if withdrawn || action == replayControlActionRenew {
			// The engine only prepares a route that policy withdrew earlier, and
			// writes it at the commit (reactor/replay_transition.go).
			e.restored[output.ReplayResult.TxID] = prefix
			output.ReplayResult.Phase, output.ReplayResult.FinalMessageID = rpc.ReplayPhasePrepared, 0
			output.ReplayResult.Restored = true
			third := netip.MustParsePrefix(prefix).Addr().As4()[2]
			output.ReplayResult.Candidate = buildTestIPv4UpdateBody(nil,
				[]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}, []byte{24, 198, 51, third})
			break
		}
		e.wire[postponedTestOwner] = append(e.wire[postponedTestOwner], prefix)
	case offerDenied:
		if transaction {
			output.ReplayResult.Denied, output.ReplayResult.DenialReceipt = true, "w"
		}
		e.wire[postponedTestOwner] = append(e.wire[postponedTestOwner], "withdraw "+prefix)
	case offerOwed, offerOwedAtOffer:
		holdBack(rpc.UpdateRouteFailureUnsettled, verdict == offerOwed)
	case offerSourceEnded, offerSourceEndedAtOffer:
		holdBack(rpc.UpdateRouteFailureSourceEnded, verdict == offerSourceEnded)
	case offerUnanswered, offerUnansweredLate:
		fail(rpc.UpdateRouteFailureFilterUnanswered, `export filter "acme:deny" did not answer`)
		output.FilterTimedOut = verdict == offerUnansweredLate
	case offerRefused:
		fail(rpc.UpdateRouteFailureUnspecified, "transport failed")
	case offerLost:
		return nil, context.DeadlineExceeded
	case offerVerdictUnspecified:
		panic("BUG: a test gave no verdict")
	}
	refusal := output.Err()
	return output, refusal
}

// taken answers what left for owner 703 since the last call.
func (e *offerEngine) taken() []string {
	wire := e.wire[postponedTestOwner]
	e.wire[postponedTestOwner] = nil
	return wire
}

// requireRefresh requires one BoRR, routes in any order, and one EoRR when ended.
func requireRefresh(t *testing.T, wire []string, ended bool, routes ...string) {
	t.Helper()
	require.NotEmpty(t, wire)
	require.Equal(t, peerMarkerBoRR, wire[0])
	rest := wire[1:]
	if ended {
		require.NotEmpty(t, rest)
		require.Equal(t, peerMarkerEoRR, rest[len(rest)-1])
		rest = rest[:len(rest)-1]
	}
	require.ElementsMatch(t, routes, rest)
}

// refreshAsker starts a refresh of IPv4 unicast for owner 703. A ROUTE-REFRESH
// answers nobody, so tells is false and result is empty.
type refreshAsker struct {
	name  string
	tells bool
	ask   func(t *testing.T, e *offerEngine) (result, reason string)
}

func refreshAskers() []refreshAsker {
	return []refreshAsker{
		{"ROUTE-REFRESH, internal", false, func(_ *testing.T, e *offerEngine) (string, string) {
			e.refresh(false)
			return "", ""
		}},
		{"ROUTE-REFRESH, forked", false, func(_ *testing.T, e *offerEngine) (string, string) {
			e.refresh(true)
			return "", ""
		}},
		{"clear bgp rib out", true, func(t *testing.T, e *offerEngine) (string, string) {
			t.Helper()
			status, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
			if err != nil {
				require.Equal(t, statusError, status)
				return boundReplayResultFailed, err.Error()
			}
			answer, isObject := data.(map[string]any)
			require.True(t, isObject)
			rows, postponed := answer[ribevents.PostponedRefreshesKey].([]ribevents.PostponedRefresh)
			if postponed {
				require.Len(t, rows, 1)
				return boundReplayResultPostponed, rows[0].Reason
			}
			return "replayed", ""
		}},
		{"peer-group soft reset", true, func(t *testing.T, e *offerEngine) (string, string) {
			t.Helper()
			_, data, err := e.rib.handleCommand(boundReplayCommand, "*", []string{"703", "43", "ipv4/unicast"})
			require.NoError(t, err)
			answer, typed := data.(boundReplayResult)
			require.True(t, typed)
			return answer.Result, answer.Reason
		}},
	}
}

// eachRefresh runs check for every way to ask for a refresh, with and without
// replay transactions.
func eachRefresh(t *testing.T, check func(t *testing.T, e *offerEngine, asker refreshAsker)) {
	t.Helper()
	for _, asker := range refreshAskers() {
		for rail, transactions := range map[string]bool{"commands": false, "transactions": true} {
			t.Run(asker.name+", "+rail, func(t *testing.T) {
				check(t, unsettledRefreshRIB(t, transactions), asker)
			})
		}
	}
}

// TestRefreshEndWaitsForOwedPrefix asks for a refresh of three prefixes while an
// election owes one.
//
// VALIDATES: the other two are sent and the caller returns, a command says
// postponed and why; no EoRR leaves until the prefix is sent with the row of that
// moment, or has no row; a new request starts with a new BoRR; the end of the
// session drops what was kept; an owner-excluded command that sent its own BoRR
// makes the kept answer start again as a whole after it. A route whose source
// ended is TestRefreshKeepsRouteTheEngineHoldsBack's.
// PREVENTS: an EoRR on which the peer removes a route that Ze records as sent, a
// refresh that stops at the owed route, and two pairs of markers inside each other.
// Break: in finishRefresh, send the EoRR when unsettled is not empty.
//
// RFC requirement: RFC7313-4-2 positive -- one EoRR follows once every route was sent or settled.
// RFC requirement: RFC7313-4-2 negative -- no EoRR leaves while a route of the family is still owed.
func TestRefreshEndWaitsForOwedPrefix(t *testing.T) {
	owing := func(prefix string, _ int) offerVerdict {
		if prefix == unsettledSecond {
			return offerOwed
		}
		return offerSent
	}
	sendAll := func(string, int) offerVerdict { return offerSent }
	kept := func(t *testing.T, e *offerEngine, asker refreshAsker) {
		t.Helper()
		e.verdict = owing
		result, reason := asker.ask(t, e)
		if asker.tells {
			require.Equal(t, boundReplayResultPostponed, result)
			require.Contains(t, reason, "election")
		}
		requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
	}

	t.Run("decided", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			kept(t, e, asker)
			e.offers = nil
			e.after(time.Second)
			require.Empty(t, e.taken(), "the election has not decided")
			require.NotEmpty(t, e.offers, "offered again after a second")
			require.NotContains(t, e.offers, unsettledFirst)
			require.NotContains(t, e.offers, unsettledThird)

			e.setRow(family.IPv4Unicast, unsettledSecond, 1999)
			e.verdict = sendAll
			e.after(time.Second)
			require.Equal(t, []string{unsettledSecond, peerMarkerEoRR}, e.taken())
			require.Equal(t, "1999", e.receipt[unsettledSecond], "the row of that moment")
			e.after(time.Minute)
			require.Empty(t, e.taken(), "one EoRR")
		})
	})

	t.Run("no row left", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			kept(t, e, asker)
			row, found := e.rib.ribOut.Delete(postponedTestOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix(unsettledSecond)})
			require.True(t, found)
			row.release()
			e.after(time.Second)
			require.Equal(t, []string{peerMarkerEoRR}, e.taken())
		})
	})

	t.Run("new request", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			kept(t, e, asker)
			asker.ask(t, e)
			e.after(0)
			requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
			e.verdict = sendAll
			e.after(time.Second)
			require.Equal(t, []string{unsettledSecond, peerMarkerEoRR}, e.taken())
			e.after(time.Minute)
			require.Empty(t, e.taken())
		})
	})

	t.Run("session ends", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			kept(t, e, asker)
			e.rib.peerMu.Lock()
			e.rib.retireReplaySessionLocked(postponedTestOwner, postponedTestSession)
			e.rib.peerMeta[postponedTestOwner].refreshSession = postponedTestSession + 1
			e.rib.peerMu.Unlock()
			e.verdict = sendAll
			e.after(time.Minute)
			require.Empty(t, e.taken())
			require.Empty(t, e.rib.postponed.kept)
			require.Empty(t, e.rib.postponed.brackets)
		})
	})

	t.Run("owner-excluded command", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			kept(t, e, asker)
			during := false
			e.verdict = func(prefix string, _ int) offerVerdict {
				if prefix != unsettledSecond {
					return offerSent
				}
				during = true
				before := len(e.wire[postponedTestOwner])
				e.after(time.Second)
				e.refresh(false)
				require.Len(t, e.wire[postponedTestOwner], before, "nothing of a kept or a new refresh leaves inside the other markers")
				return offerRefused
			}
			_, _, err := e.rib.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
			require.ErrorContains(t, err, postponedTestPeer)
			require.True(t, during)
			require.NotContains(t, e.taken(), peerMarkerEoRR, "the failed command leaves its markers open")

			e.verdict = sendAll
			e.after(time.Second)
			requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
			e.after(time.Minute)
			require.Empty(t, e.taken(), "one answer")
		})
	})
}

// TestRefreshWithoutFilterAnswerSendsNoEoRR asks for a refresh of three prefixes
// while an export filter gives no answer.
//
// VALIDATES: the other routes are sent, no EoRR leaves, and the route is not
// offered again; the error names the peer, the family and the filter; the next
// refresh is whole. A filter that did not answer in time, or an answer that was
// lost, makes each later offer of that family ask no filter, and no offer of
// another family. A rejection is followed by the EoRR.
// PREVENTS: an EoRR on which the peer removes a route no filter judged, a refresh
// that stops there, and a filter that hangs being asked for each route.
// Break: in finishRefresh, drop the unanswered case.
//
// RFC requirement: RFC7313-4-2 positive -- the refresh in which every route was sent ends with one EoRR.
// RFC requirement: RFC7313-4-2 negative -- no EoRR leaves when a route was neither sent nor withdrawn.
func TestRefreshWithoutFilterAnswerSendsNoEoRR(t *testing.T) {
	sendAll := func(string, int) offerVerdict { return offerSent }
	only := func(prefix string, verdict offerVerdict) func(string, int) offerVerdict {
		return func(offered string, _ int) offerVerdict {
			if offered == prefix {
				return verdict
			}
			return offerSent
		}
	}
	// first gives verdict to the first offer of all.
	first := func(e *offerEngine, verdict offerVerdict) func(string, int) offerVerdict {
		return func(string, int) offerVerdict {
			if len(e.offers) == 1 {
				return verdict
			}
			return offerSent
		}
	}
	requireFailed := func(t *testing.T, asker refreshAsker, result, reason, log string) {
		t.Helper()
		if asker.tells {
			require.Equal(t, boundReplayResultFailed, result)
		} else {
			require.Contains(t, log, codeDoctorBGPSelectedOutput)
			reason = log
		}
		require.Contains(t, reason, postponedTestPeer)
		require.Contains(t, reason, "ipv4/unicast")
		require.Contains(t, reason, "acme:deny")
	}

	t.Run("no answer", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			log := captureRIBLog(t)
			e.verdict = only(unsettledSecond, offerUnanswered)
			result, reason := asker.ask(t, e)
			requireFailed(t, asker, result, reason, log.String())
			requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
			require.ElementsMatch(t, []string{unsettledFirst, unsettledSecond, unsettledThird}, e.offers, "a filter that fails at once is asked again")
			e.after(time.Minute)
			require.Equal(t, 1, e.counts[unsettledSecond])

			e.verdict = sendAll
			asker.ask(t, e)
			requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
		})
	})

	for name, verdict := range map[string]offerVerdict{"hangs, on-error reject": offerUnansweredLate, "hangs, on-error accept": offerSentLate} {
		t.Run(name, func(t *testing.T) {
			eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
				e.verdict = first(e, verdict)
				result, _ := asker.ask(t, e)
				require.Len(t, e.offers, 3)
				require.NotContains(t, e.offers[0], unfiltered)
				require.Contains(t, e.offers[1], unfiltered)
				require.Contains(t, e.offers[2], unfiltered)
				if verdict == offerSentLate {
					requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
					return
				}
				if asker.tells {
					require.Equal(t, boundReplayResultFailed, result)
				}
				require.NotContains(t, e.taken(), peerMarkerEoRR)

				e.offers, e.verdict = nil, sendAll
				asker.ask(t, e)
				require.ElementsMatch(t, []string{unsettledFirst, unsettledSecond, unsettledThird}, e.offers, "the next refresh asks the filters")
			})
		})
	}

	t.Run("answer lost", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			e.verdict = first(e, offerLost)
			asker.ask(t, e)
			require.Len(t, e.offers, 4)
			require.Equal(t, e.offers[0]+unfiltered, e.offers[1], "the next try of the same route")
			require.Contains(t, e.offers[2], unfiltered)
			require.Contains(t, e.offers[3], unfiltered)
			requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
		})
	})

	t.Run("another family", func(t *testing.T) {
		e := unsettledRefreshRIB(t, false)
		e.setRow(family.IPv4Multicast, unsettledOther, 1803)
		e.verdict = only(unsettledOther, offerSentLate)
		_, _, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer})
		require.NoError(t, err)
		require.Equal(t, unsettledOther, e.offers[0], "multicast is sent first")
		require.ElementsMatch(t, []string{unsettledFirst, unsettledSecond, unsettledThird}, e.offers[1:])
	})

	t.Run("another route is owed", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			log := captureRIBLog(t)
			e.verdict = func(prefix string, _ int) offerVerdict {
				switch prefix {
				case unsettledSecond:
					return offerUnanswered
				case unsettledThird:
					return offerOwed
				}
				return offerSent
			}
			result, reason := asker.ask(t, e)
			requireFailed(t, asker, result, reason, log.String())
			requireRefresh(t, e.taken(), false, unsettledFirst)
			require.Empty(t, e.rib.postponed.kept)
			e.verdict = sendAll
			e.after(time.Minute)
			require.Empty(t, e.taken())
		})
	})

	t.Run("while a kept family is offered again", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			e.verdict = only(unsettledSecond, offerOwed)
			asker.ask(t, e)
			e.taken()
			require.Len(t, e.rib.postponed.kept, 1)
			log := captureRIBLog(t)
			e.verdict = only(unsettledSecond, offerUnanswered)
			e.after(time.Second)
			require.Empty(t, e.rib.postponed.kept)
			require.Contains(t, log.String(), codeDoctorBGPSelectedOutput)
			require.Contains(t, log.String(), "acme:deny")
			offered := e.counts[unsettledSecond]
			e.after(time.Minute)
			require.Equal(t, offered, e.counts[unsettledSecond])
			require.Empty(t, e.taken())
		})
	})

	t.Run("a kept family takes the filter rule along", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			e.verdict = func(prefix string, _ int) offerVerdict {
				if prefix == unsettledSecond {
					return offerOwed
				}
				return offerSentLate
			}
			asker.ask(t, e)
			e.offers = nil
			e.after(time.Second)
			require.NotEmpty(t, e.offers)
			require.Equal(t, unsettledSecond+unfiltered, e.offers[0])
		})
	})

	t.Run("the filter rejects", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			e.verdict = only(unsettledSecond, offerDenied)
			asker.ask(t, e)
			requireRefresh(t, e.taken(), true, unsettledFirst, "withdraw "+unsettledSecond, unsettledThird)
		})
	})
}
