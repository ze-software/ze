// Design: docs/architecture/bgp/filter-irr.md -- the observers of the IRR policies that change under a session
// Related: register_irr_live_policy.go -- fixture registration
// Related: irr_commit_gate_fixture.go -- the transaction participant and the UPDATE stream two of these tests run
// Related: irr_session_policy_fixture.go -- irrPolicy, irrCheck and the readers used here
//
// These tests change what judges a live session: a commit, a refused commit, or
// another AS connecting from the address a listen range already served. The
// Adj-RIB-In is again the proof. A prefix a peer sends once and the import chain
// accepts stays there until that peer sends it again, so a wrong verdict at any
// moment is still visible when the observer reads.

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	irrSelectedByPeeringDB = "peeringdb"
	irrSelectedByASNumber  = "as-number"

	// irrMovingPeer is the peer of the reload tests whose policy a commit changes.
	irrMovingPeer = "moves"

	// irrMemberName is the name the engine gives the member of a listen range
	// that connected from 127.0.0.1.
	irrMemberName = "dyn-" + addrLoopback
	// irrMemberLeft releases the second member of filter-irr-dynamic-member.ci,
	// which starts once this file exists.
	irrMemberLeft = "member-left"

	irrMemberFirstASN = 65003
	// irrMemberSecondASN registers no AS-SET in `le mock peeringdb`, so its
	// routes are judged by the prefixes registered to the AS number itself.
	irrMemberSecondASN   = 65004
	irrMemberSecondASSet = "AS65004"
	// irrMemberSecondPrefix is the one prefix `le mock irr` lists for AS65004.
	irrMemberSecondPrefix = "203.0.113.0/24"

	// irrNextConfig is the tmpfs file of each reload test that holds the
	// configuration to commit.
	irrNextConfig  = "config2.conf"
	irrReloadOK    = "applied"
	irrReloadFails = "failed"
)

// irrOneSessionChangesSet observes test/reload/irr-one-session-changes-set.ci.
// Its goal is to prove that a live AS-SET change reaches one session alone.
// Method: both peers hold one refused prefix and one accepted one, then a commit
// moves the second peer to a third set. Every read that waits for its new route
// also requires the first peer's routes and its whole `show bgp irr` row, stored
// generation included, to be the ones read before the commit.
func irrOneSessionChangesSet(ctx context.Context, p *sdk.Plugin) error {
	stays := irrPolicy{peers: []string{"stays"}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	moves := irrPolicy{peers: []string{irrMovingPeer}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	if err := irrReleaseOnPolicies(ctx, p, []irrPolicy{stays, moves}); err != nil {
		return err
	}
	// The scripted peers expect ze's wire output, so each session has to be up
	// before the observer may end.
	if err := waitPeersEOR08(ctx, p, addrLoopback, addrLoopbackSecond); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
		addrLoopback:       {irrListedPrefix},
		addrLoopbackSecond: {irrV4OnlyPrefix},
	}); err != nil {
		return err
	}
	before, err := irrRowText(ctx, p, stays.peers)
	if err != nil {
		return err
	}

	if err := irrReload(ctx, p, irrReloadOK); err != nil {
		return err
	}
	moves.asSet = irrCustomersASSet
	if err := irrAwaitMoveBeside(ctx, p, stays.peers, before, []irrPolicy{stays, moves}); err != nil {
		return err
	}
	if err := irrAwaitInterest(ctx, p, map[string]bool{irrTestASSet: true, irrCustomersASSet: true, irrV4OnlyASSet: false}); err != nil {
		return err
	}
	if err := irrRequireChecks(ctx, p, []irrCheck{
		{peer: addrLoopback, prefix: irrListedPrefix, accepted: true, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer},
		{peer: addrLoopback, prefix: irrCustomersPrefix, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNotInList},
		{peer: addrLoopbackSecond, prefix: irrCustomersPrefix, accepted: true, filter: irrFilterBare, asSet: irrCustomersASSet, selectedBy: irrSelectedByPeer},
		{peer: addrLoopbackSecond, prefix: irrV4OnlyPrefix, filter: irrFilterBare, asSet: irrCustomersASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNotInList},
	}); err != nil {
		return err
	}
	fetches, err := irrCountQueries(irrQueryV4)
	if err != nil {
		return err
	}
	if fetches != 1 {
		return fmt.Errorf("%s was fetched %d times, want once: the commit does not touch the session that enforces it", irrTestASSet, fetches)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback, addrLoopbackSecond); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: one session of AS 65001 moved to ").Str(irrCustomersASSet).Str(" and the other kept its list and routes\n").StdErr()
	return nil
}

// irrPolicyRollback observes test/reload/irr-policy-rollback.ci. Its goal is to
// prove that a refused commit leaves both sessions under the policies they had.
// Method: the commit moves one session to another set and the other to a named
// reference, and reload/irr-commit-gate refuses it after the filter and BGP
// applied it. The peers send nothing until the refusal is over, so every route
// in the Adj-RIB-In was judged by what the rollback left.
func irrPolicyRollback(ctx context.Context, p *sdk.Plugin) error {
	earlier := []irrPolicy{
		{peers: []string{irrPeerASTest}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK},
		{peers: []string{irrPeerASV4Only}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK},
	}
	if err := irrAwaitPolicies(ctx, p, earlier); err != nil {
		return err
	}
	if !waitPeersEOR03(ctx, p, len(earlier)) {
		return errors.New("the two sessions were not up before the commit")
	}
	if err := irrReload(ctx, p, irrReloadFails); err != nil {
		return err
	}
	if _, err := os.Stat(irrGateRefused); err != nil {
		return fmt.Errorf("the commit failed before the participant that refuses it ran: %w", err)
	}
	if err := irrAwaitInterest(ctx, p, map[string]bool{irrTestASSet: true, irrV4OnlyASSet: true, irrCustomersASSet: false}); err != nil {
		return fmt.Errorf("after the refused commit: %w", err)
	}
	if err := irrReleaseOnPolicies(ctx, p, earlier); err != nil {
		return fmt.Errorf("after the refused commit: %w", err)
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
		addrLoopback:       {irrListedPrefix},
		addrLoopbackSecond: {irrV4OnlyPrefix},
	}); err != nil {
		return fmt.Errorf("after the refused commit: %w", err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback, addrLoopbackSecond); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: a refused commit left both earlier IRR policies in force\n").StdErr()
	return nil
}

// irrOptOutCommitWindow observes test/reload/irr-opt-out-commit-window.ci. Its
// goal is to prove that no route outside both configurations is accepted while a
// commit that opts a peer out of IRR filtering, or back in, is applying. Method:
// reload/irr-update-stream sends prefixes neither configuration accepts, each
// one once, with the one prefix each configuration accepts, again and again.
// reload/irr-commit-gate keeps each commit open until the filter judged routes
// of that stream on both sides of BGP's apply. One leaked prefix stays in the
// Adj-RIB-In, which must hold exactly one prefix after each commit.
func irrOptOutCommitWindow(ctx context.Context, p *sdk.Plugin) error {
	filtered := irrPolicy{peers: []string{"member"}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	optedOut := irrPolicy{peers: filtered.peers, asn: irrPolicyASN, filter: irrFilterBare, status: irrPolicyOptedOut}
	original, err := os.ReadFile(fileBGPConf)
	if err != nil {
		return fmt.Errorf("read the running configuration: %w", err)
	}
	if err := irrReleaseOnPolicies(ctx, p, []irrPolicy{filtered}); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopback: {irrListedPrefix}}); err != nil {
		return fmt.Errorf("before any commit: %w", err)
	}

	if err := irrReload(ctx, p, irrReloadOK); err != nil {
		return err
	}
	if err := irrSettledAfterWindow(ctx, p, 1, optedOut, irrV4OnlyPrefix); err != nil {
		return fmt.Errorf("the commit that opts the peer out and adds STRICT: %w", err)
	}

	if err := policyFinalReload(ctx, p, string(original), irrReloadOK); err != nil {
		return err
	}
	if err := irrSettledAfterWindow(ctx, p, 2, filtered, irrListedPrefix); err != nil {
		return fmt.Errorf("the commit that removes the opt-out and STRICT: %w", err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: two commits crossed the UPDATE stream and no route outside both configurations was accepted\n").StdErr()
	return nil
}

// irrSettledAfterWindow requires the gate to have held the given commit on both
// sides of BGP's apply, the policy to be the one the commit leaves, and the
// Adj-RIB-In to hold accepted alone, now and after the filter judged more of the
// stream.
func irrSettledAfterWindow(ctx context.Context, p *sdk.Plugin, commit int, policy irrPolicy, accepted string) error {
	for _, side := range []string{irrGateBeforeBGP, irrGateAfterBGP} {
		if _, err := os.Stat(irrGateReceipt(side, commit)); err != nil {
			return fmt.Errorf("the gate did not hold it %s: %w", side, err)
		}
	}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{policy}); err != nil {
		return err
	}
	want := map[string][]string{addrLoopback: {accepted}}
	if err := irrAwaitStoredRoutes(ctx, p, want); err != nil {
		return err
	}
	if err := irrAwaitJudged(ctx, p); err != nil {
		return err
	}
	held, err := irrStoredRoutes(ctx, p)
	if err != nil {
		return err
	}
	if err := irrMatchRoutes(held, want); err != nil {
		return fmt.Errorf("after it completed, the Adj-RIB-In: %w", err)
	}
	return nil
}

// irrReferenceChangeReadmits observes
// test/reload/irr-reference-change-readmits.ci. Its goal is to prove that what a
// session held under one reference is asked for again when a commit moves it to
// a reference that admits it. Method: the peer sends one prefix of each set. The
// commit to bgp-filter-irr:AS-TEST, then the one back, must each bring in the
// prefix the reference before it refused, which reaches Ze again only because
// the peer answers a ROUTE-REFRESH.
func irrReferenceChangeReadmits(ctx context.Context, p *sdk.Plugin) error {
	bare := irrPolicy{peers: []string{irrMovingPeer}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	named := irrPolicy{peers: bare.peers, asn: irrPolicyASN, filter: irrFilterNamed, asSet: irrTestASSet, selectedBy: irrSelectedByFilter, status: irrPolicyOK}
	original, err := os.ReadFile(fileBGPConf)
	if err != nil {
		return fmt.Errorf("read the running configuration: %w", err)
	}
	if err := irrReleaseOnPolicies(ctx, p, []irrPolicy{bare}); err != nil {
		return err
	}
	// The scripted peer expects ze's wire output, so its session has to be up
	// before the observer may end.
	if err := waitPeersEOR08(ctx, p, addrLoopback); err != nil {
		return err
	}
	underBare := map[string][]string{addrLoopback: {irrV4OnlyPrefix}}
	if err := irrAwaitStoredRoutes(ctx, p, underBare); err != nil {
		return err
	}

	if err := irrReload(ctx, p, irrReloadOK); err != nil {
		return err
	}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{named}); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopback: {irrListedPrefix}}); err != nil {
		return fmt.Errorf("under %s: %w", irrFilterNamed, err)
	}

	if err := policyFinalReload(ctx, p, string(original), irrReloadOK); err != nil {
		return err
	}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{bare}); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, underBare); err != nil {
		return fmt.Errorf("back under %s: %w", irrFilterBare, err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: each reference change brought in the prefix the one before it refused\n").StdErr()
	return nil
}

// irrDynamicMember observes test/plugin/filter-irr-dynamic-member.ci. Its goal
// is to prove that a member of a listen range is judged by the set of the AS in
// its own OPEN, and that the next member from that address is too, from its
// first UPDATE. Method: both members send the prefix of both sets in one UPDATE,
// once, over a session that ze opens when the list of their AS is stored. They fail
// on a ROUTE-REFRESH. The first member's prefix, accepted from the second at any
// moment, would still be in the Adj-RIB-In at the end.
func irrDynamicMember(ctx context.Context, p *sdk.Plugin) error {
	first := irrPolicy{peers: []string{irrMemberName}, asn: irrMemberFirstASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeeringDB, status: irrPolicyOK}
	// The member sends its routes once its session is up, so nothing below can hold
	// before that.
	if err := waitPeersEOR08(ctx, p, addrLoopback); err != nil {
		return err
	}
	if err := irrMemberIsFiltered(ctx, p, first, irrListedPrefix, irrMemberSecondPrefix); err != nil {
		return fmt.Errorf("the member of AS %d: %w; %s", first.asn, err, irrMemberEvidence(ctx, p))
	}

	const teardown = "request peer " + addrLoopback + " teardown 4"
	if answer := command07(ctx, p, teardown); answer.status != statusDone {
		return fmt.Errorf("%s: status=%s error=%w", teardown, answer.status, answer.err)
	}
	if err := irrAwaitNoSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, nil); err != nil {
		return fmt.Errorf("after the first member left: %w", err)
	}
	if err := os.WriteFile(irrMemberLeft, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", irrMemberLeft, err)
	}

	second := irrPolicy{peers: first.peers, asn: irrMemberSecondASN, filter: irrFilterBare, asSet: irrMemberSecondASSet, selectedBy: irrSelectedByASNumber, status: irrPolicyOK}
	if err := irrMemberIsFiltered(ctx, p, second, irrMemberSecondPrefix, irrListedPrefix); err != nil {
		return fmt.Errorf("the member of AS %d: %w; %s", second.asn, err, irrMemberEvidence(ctx, p))
	}
	_ = textbuf.New().Str("OK: two members from one address were each judged by the set of their own AS\n").StdErr()
	return nil
}

// irrMemberIsFiltered waits until the member's one stored route is own, its
// policy has a row, and the check accepts own and refuses other, asked by the
// member's name and by its address. The row and the check are polled: the filter
// follows a member in a worker pass, which is also when it stops following the one
// that held the address before.
func irrMemberIsFiltered(ctx context.Context, p *sdk.Plugin, policy irrPolicy, own, other string) error {
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopback: {own}}); err != nil {
		return err
	}
	if err := irrAwaitRow(ctx, p, policy); err != nil {
		return err
	}
	checks := []irrCheck{
		{peer: irrMemberName, prefix: own, accepted: true, filter: policy.filter, asSet: policy.asSet, selectedBy: policy.selectedBy},
		{peer: addrLoopback, prefix: other, filter: policy.filter, asSet: policy.asSet, selectedBy: policy.selectedBy, reason: irrReasonNotInList},
	}
	mismatch := errors.New("the check was never asked")
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		mismatch = irrRequireChecks(ctx, p, checks)
		return mismatch == nil
	}) {
		return nil
	}
	return mismatch
}

// irrMemberEvidence is what ze shows of a member that was not filtered as wanted:
// its session with its counters, the list the filter has for it, and what the irr
// plugin fetched. A member with no route reads the same whichever of them is missing.
func irrMemberEvidence(ctx context.Context, p *sdk.Plugin) string {
	var evidence textbuf.Buffer
	for i, command := range []string{cmdShowBGP + " | recursive", cmdShowBGPIRR, "show irr"} {
		if i > 0 {
			evidence.Str("; ")
		}
		result := command07(ctx, p, command)
		evidence.Str(command).Str(": status=").Str(result.status).Str(" data=").Str(text07(result.data))
		if result.err != nil {
			evidence.Str(" error=").Err(result.err)
		}
	}
	return evidence.String()
}

// irrReload commits irrNextConfig by SIGHUP and requires the reload to end with
// outcome.
func irrReload(ctx context.Context, p *sdk.Plugin, outcome string) error {
	next, err := os.ReadFile(irrNextConfig)
	if err != nil {
		return fmt.Errorf("read the next configuration: %w", err)
	}
	return policyFinalReload(ctx, p, string(next), outcome)
}

// irrRowText answers the `show bgp irr` row of exactly these peers, as JSON.
func irrRowText(ctx context.Context, p *sdk.Plugin, peers []string) (string, error) {
	result := command07(ctx, p, cmdShowBGPIRR)
	if result.status != statusDone {
		return "", fmt.Errorf("%s: status=%s error=%w", cmdShowBGPIRR, result.status, result.err)
	}
	row, found := irrRowOfPeers(array07(object07(result.data)["entries"]), peers)
	if !found {
		return "", fmt.Errorf("%s lists no row of %v: %s", cmdShowBGPIRR, peers, text07(result.data))
	}
	return text07(row), nil
}

// irrAwaitRow polls `show bgp irr` until one of its rows is the one want
// describes, whatever the others are.
func irrAwaitRow(ctx context.Context, p *sdk.Plugin, want irrPolicy) error {
	matched := func(r commandResult07) bool {
		return r.status == statusDone && slices.ContainsFunc(array07(object07(r.data)["entries"]), func(entry any) bool {
			row, found := irrRowOfPeers([]any{entry}, want.peers)
			return found && want.matches(row) == nil
		})
	}
	result := until07(ctx, p, cmdShowBGPIRR, 50, 200*time.Millisecond, matched)
	if !matched(result) {
		return fmt.Errorf("%s has no row for %v with AS %d and %s: status=%s data=%s error=%w", cmdShowBGPIRR, want.peers, want.asn, want.asSet, result.status, text07(result.data), result.err)
	}
	return nil
}

// irrAwaitMoveBeside polls until the second peer of
// irr-one-session-changes-set.ci holds the route of its new set under policies.
// It fails at the first read in which the peers of the unchanged session hold
// another route, or their row is not the text before.
func irrAwaitMoveBeside(ctx context.Context, p *sdk.Plugin, unchanged []string, before string, policies []irrPolicy) error {
	var disturbed error
	pending := errors.New("nothing was read")
	done := Poll(ctx, 50, 200*time.Millisecond, func() bool {
		held, err := irrStoredRoutes(ctx, p)
		if err != nil {
			pending = err
			return false
		}
		if kept := held[addrLoopback]; !slices.Equal(kept, []string{irrListedPrefix}) {
			disturbed = fmt.Errorf("the commit of one session changed the routes of the other: it holds %v, want %s", kept, irrListedPrefix)
			return true
		}
		row, err := irrRowText(ctx, p, unchanged)
		if err != nil {
			pending = err
			return false
		}
		if row != before {
			disturbed = fmt.Errorf("the commit of one session changed the policy of the other: %s, want %s", row, before)
			return true
		}
		pending = irrMatchPolicies(command07(ctx, p, cmdShowBGPIRR), policies)
		if pending != nil {
			return false
		}
		pending = irrMatchRoutes(held, map[string][]string{
			addrLoopback:       {irrListedPrefix},
			addrLoopbackSecond: {irrCustomersPrefix},
		})
		return pending == nil
	})
	if disturbed != nil {
		return disturbed
	}
	if !done {
		return fmt.Errorf("the session that moved never enforced its new set: %w", pending)
	}
	return nil
}

// irrAwaitInterest polls `show irr` until the BGP filter is a consumer of each
// set wanted true and of none wanted false. A set with no row has no consumer.
func irrAwaitInterest(ctx context.Context, p *sdk.Plugin, want map[string]bool) error {
	mismatch := errors.New("the command was never sent")
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		mismatch = irrMatchInterest(command07(ctx, p, "show irr"), want)
		return mismatch == nil
	}) {
		return nil
	}
	return fmt.Errorf("show irr: %w", mismatch)
}

// irrMatchInterest says which set of want has or lacks the BGP filter as a
// consumer in one answer of `show irr`, or nil.
func irrMatchInterest(result commandResult07, want map[string]bool) error {
	if result.status != statusDone {
		return fmt.Errorf("status=%s error=%w", result.status, result.err)
	}
	rows, listed := object07(result.data)["datasets"].([]any)
	if !listed {
		return fmt.Errorf("no datasets list: %s", text07(result.data))
	}
	consumed := make(map[string]bool, len(rows))
	for _, raw := range rows {
		row := object07(raw)
		name, named := row[irrFieldASSet].(string)
		if !named {
			return fmt.Errorf("a dataset with no name: %s", text07(raw))
		}
		consumed[name] = slices.Contains(array07(row["consumers"]), any(irrFilterBare))
	}
	for name, wanted := range want {
		if consumed[name] != wanted {
			return fmt.Errorf("%s is a consumer of %s: %t, want %t: %s", irrFilterBare, name, consumed[name], wanted, text07(result.data))
		}
	}
	return nil
}

// irrRequireOneSession requires each peer to be in the one session it started
// with.
func irrRequireOneSession(ctx context.Context, p *sdk.Plugin, addresses ...string) error {
	for _, address := range addresses {
		row, err := peerRow07(ctx, p, address)
		if err != nil {
			return err
		}
		if row[fieldState] != stateEstablished {
			return fmt.Errorf("peer %s is %v, want %s", address, row[fieldState], stateEstablished)
		}
		if sessions := number07(row[fieldConnectionsEstablished]); sessions != 1 {
			return fmt.Errorf("peer %s established %d sessions, want the one it started with", address, sessions)
		}
	}
	return nil
}

// irrAwaitNoSession polls the peers until none at address is established.
func irrAwaitNoSession(ctx context.Context, p *sdk.Plugin, address string) error {
	problem := errors.New("the peers were never read")
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		rows, err := peerRows03(ctx, p, "*")
		if err != nil {
			problem = err
			return false
		}
		row, present := rows[address]
		if !present {
			return true
		}
		problem = fmt.Errorf("peer %s is still %v", address, row[fieldState])
		return row[fieldState] != stateEstablished
	}) {
		return nil
	}
	return problem
}
