// Design: docs/architecture/bgp/filter-irr.md -- a peer waits until its lists are stored
// Related: snapshot.go -- the policies and the lists a question is answered from
// Related: members.go -- askMember, which follows the AS number a question carries
// Related: peer_waits.go -- the peers told to wait, and the notice that their lists are stored

package filter_irr

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// peerQuestion is one peer-ready question: may this peer start, as far as these
// filters are concerned. peerWaits keeps the one of a peer told to wait, and nothing
// writes it.
type peerQuestion struct {
	session session
	// asn is the peer's AS number, 0 while the engine does not know it. session has
	// it for a listen-range member alone.
	asn     uint32
	filters []string
}

// readyState is what the filter holds for one question.
type readyState uint8

const (
	readyUnspecified readyState = iota
	// readyNow: every list the filters need is stored, or they need none.
	readyNow
	// readyNeedsAS: the peer's AS number names a list, and the question has none.
	readyNeedsAS
	// readyNoList: the list readyVerdict.missing is not stored.
	readyNoList
	// readyNoPolicy: no configuration has the filter for this peer.
	readyNoPolicy
	// readyRestoring: a restore is replacing the configuration and the lists.
	readyRestoring
)

type readyVerdict struct {
	state   readyState
	missing datasetRef // readyNoList alone
}

// starts reports whether the peer has nothing more to wait for here. The engine
// asks again with the AS number after needs-as, so that is no wait either.
func (v readyVerdict) starts() bool { return v.state == readyNow || v.state == readyNeedsAS }

// answerPeerReady answers peer-ready from what the filter holds, and fetches
// nothing: the AS number of a listen-range member enters the interest key, which
// makes the irr plugin fetch its list. Safe for concurrent use.
func (plug *irrPlugin) answerPeerReady(in *sdk.PeerReadyInput) *sdk.PeerReadyOutput {
	asked := peerQuestion{
		session: newSession(in.Peer, in.Group, in.RemoteAS),
		asn:     in.RemoteAS,
		filters: slices.Clone(in.Filters),
	}
	inst := plug.lookupInstanceFast(in.NetworkInstance)
	if inst == nil {
		verdict := readyVerdict{state: readyNoPolicy}
		reason, fix := plug.explainWaitInInstance(nil, in, verdict, memberKnown)
		return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyWait, Reason: oneLine(reason), Fix: oneLine(fix)}
	}
	standing := plug.askMemberInInstance(inst, asked.session, in.Address)
	verdict := plug.readinessOfInInstance(inst, &asked)
	if verdict.state == readyNeedsAS {
		// It says nothing about the AS number an earlier question carried. A member
		// that waited for the list of that number and left is still named once it is
		// stored.
		return startAnswer(verdict)
	}
	if verdict.starts() {
		inst.waits.forget(in.Peer)
		return startAnswer(verdict)
	}
	// Recorded before the worker looks again, so a list published since the verdict
	// still names the peer.
	inst.waits.record(in.Peer, asked)
	inst.waits.poke()
	reason, fix := plug.explainWaitInInstance(inst, in, verdict, standing)
	return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyWait, Reason: oneLine(reason), Fix: oneLine(fix)}
}

func startAnswer(verdict readyVerdict) *sdk.PeerReadyOutput {
	if verdict.state == readyNeedsAS {
		return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyNeedsAS}
	}
	return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyStart}
}

// readinessOf judges a question by the published snapshot. The caller MUST NOT hold
// plug.mu: a publisher takes the restore gate first.
func (plug *irrPlugin) readinessOf(q *peerQuestion) readyVerdict {
	return plug.readinessOfInInstance(&plug.irrInstanceState, q)
}

func (plug *irrPlugin) readinessOfInInstance(inst *irrInstanceState, q *peerQuestion) readyVerdict {
	if inst == nil {
		return readyVerdict{state: readyNoPolicy}
	}
	verdict := readyVerdict{state: readyRestoring}
	epoch, available := plug.restore.Generation()
	if !available {
		return verdict
	}
	plug.restore.Publish(epoch, func() { verdict = inst.snapshot.Load().readiness(q) })
	return verdict
}

// readiness judges every filter of the question. A list that is missing makes the
// peer wait whatever its AS number is, so it comes before needs-as.
func (snap *irrSnapshot) readiness(q *peerQuestion) readyVerdict {
	answer := readyVerdict{state: readyNow}
	for _, filter := range q.filters {
		under := snap.readyUnder(q, filter)
		if !under.starts() {
			return under
		}
		if under.state == readyNeedsAS {
			answer = under
		}
	}
	return answer
}

// readyUnder judges one filter, by every configuration that judges a route now: each
// of them must accept a route (rulingOf), so each of them needs its list.
func (snap *irrSnapshot) readyUnder(q *peerQuestion, filter string) readyVerdict {
	answer := readyVerdict{state: readyNoPolicy}
	if snap == nil {
		return answer
	}
	for i := range snap.configs {
		config := &snap.configs[i]
		asn := q.asn
		if asn == 0 {
			// Zero for a member, whose policies do not read it.
			asn = config.sessions[q.session.name].asn
		}
		policy, found := policyNamed(config.policies(q.session, asn), filter)
		if !found {
			continue
		}
		if answer.state == readyNoPolicy {
			answer.state = readyNow
		}
		if policy.optedOut {
			continue
		}
		ref := policy.ref
		if policy.byMember {
			ref = datasetRef{asn: q.asn}
		}
		if ref == (datasetRef{}) {
			answer.state = readyNeedsAS
			continue
		}
		if snap.datasets[ref].list == nil {
			return readyVerdict{state: readyNoList, missing: ref}
		}
	}
	return answer
}

// explainWait says why the peer waits and which command ends it.
func (plug *irrPlugin) explainWait(in *sdk.PeerReadyInput, verdict readyVerdict, standing memberStanding) (reason, fix string) {
	return plug.explainWaitInInstance(&plug.irrInstanceState, in, verdict, standing)
}

func (plug *irrPlugin) explainWaitInInstance(inst *irrInstanceState, in *sdk.PeerReadyInput, verdict readyVerdict, standing memberStanding) (reason, fix string) {
	var why textbuf.Buffer
	switch verdict.state {
	case readyRestoring:
		return "a configuration restore is replacing the IRR prefix lists, and the peer starts once it ends", fixShowBGPIRR
	case readyNoPolicy:
		why.Str("the IRR filter's configuration has no policy for peer ").Str(in.Peer)
		if in.RemoteAS != 0 {
			why.Str(" with AS number ").Uint32(in.RemoteAS)
		}
		if label := formatInstanceLabel(normalizeNetworkInstance(in.NetworkInstance)); label != "" {
			why.Str(label)
		}
		return why.Str(", so it would reject every route").String(), fixShowBGPIRR
	case readyNoList:
		if standing == memberRefused {
			why.Str("the IRR filter follows ").Int(memberMax).
				Str(" members of listen ranges, the most it can, so it cannot ask for the prefix list of AS").
				Uint32(in.RemoteAS).Str(" until another member has left")
			return why.String(), "ze " + fixGroupASSet(in.Group)
		}
		return plug.explainMissingInInstance(inst, verdict.missing)
	case readyUnspecified, readyNow, readyNeedsAS:
	}
	panic("BUG: filter_irr: a peer that may start was told to wait")
}

// explainMissingInInstance says which list is missing and what the IRR server did about it.
func (plug *irrPlugin) explainMissingInInstance(inst *irrInstanceState, ref datasetRef) (reason, fix string) {
	asSet, problem := ref.asSet, ""
	plug.mu.RLock()
	// A member just recorded has no state yet.
	if st := plug.datasets[ref]; st != nil {
		asSet, problem = st.asSet, st.problem()
	}
	plug.mu.RUnlock()

	var why textbuf.Buffer
	if asSet == "" {
		number := textbuf.StringUint32(ref.asn)
		why.Str("no IRR prefix list is stored for AS").Str(number)
		if problem != "" {
			return why.Str(": the stored AS-SET of this AS number cannot be used (").Str(problem).Byte(')').String(), "ze update irr asn " + number
		}
		return why.Str(": ze has not learned yet which AS-SET this AS number registers").String(), "ze update irr asn " + number
	}
	why.Str("no IRR prefix list is stored for ").Str(asSet).Str(": ")
	if problem == "" {
		var waits *peerWaits
		if inst != nil {
			waits = inst.waits
		}
		waits.describeFetch(&why, asSet)
	} else {
		why.Str("the stored copy cannot be used (").Str(problem).Byte(')')
	}
	return why.String(), "ze " + fixFetchAgain(asSet)
}

// oneLine makes text one that PeerReadyOutput.Check admits. An error of the store
// can be longer than the bound or hold a line end.
func oneLine(text string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		if r >= 0x7f && r <= 0x9f {
			return ' '
		}
		return r
	}, text)
	return fitReportText(clean, rpc.PeerReadyTextLenMax)
}
