// Design: docs/architecture/bgp/filter-irr.md -- the observers of the per-session IRR policy tests
// Related: register_irr_session_policy.go -- fixture registration
// Related: irr_owner_fixture.go -- the mock's query log and the `show irr` readers
// Related: plugin_fixture_07_irr.go -- the observers of the one-session IRR tests
//
// Each test here gives several BGP sessions an IRR policy and asks which list
// judged each one. The observers read three things, always as state:
//
//   - `show bgp irr`, one row per policy, waited for until every list is
//     enforced. Only then is irr-listed written, which releases the peers: an
//     UPDATE judged before its list is there is rejected and held by design.
//   - the Adj-RIB-In, which holds what the import chain accepted. Each peer
//     sends the prefix its policy refuses BEFORE the one it admits, over one
//     session, so the admitted prefix in the Adj-RIB-In proves the refused one
//     was judged already and is absent because it was refused.
//   - `show bgp irr check`, the answer an operator gets for one peer.

package fixture

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	cmdShowBGPIRR = "show bgp irr"

	irrFilterBare  = "bgp-filter-irr"
	irrFilterNamed = irrFilterBare + ":" + irrTestASSet

	irrV4OnlyASSet = "AS-V4ONLY"
	// irrV4OnlyPrefix is the one prefix `le mock irr` lists for AS-V4ONLY.
	// AS-TEST does not hold it, and AS-V4ONLY does not hold irrListedPrefix.
	irrV4OnlyPrefix = "192.0.2.0/24"

	irrCustomersASSet = "AS64500:AS-CUSTOMERS"
	// irrCustomersPrefix is the one prefix `le mock irr` lists for
	// irrCustomersASSet.
	irrCustomersPrefix = "198.51.100.0/24"

	// irrQueryAnyV4 starts every IPv4 prefix query whatever set it names: one
	// line of the log that starts with it is one fetch of one set.
	irrQueryAnyV4 = "!a4"

	irrFieldASSet      = "as-set"
	irrFieldFilter     = "filter"
	irrFieldSelectedBy = "selected-by"
	irrFieldReason     = "reason"
	irrFieldGeneration = "generation"

	irrSelectedByPeer   = "peer"
	irrSelectedByGroup  = "group"
	irrSelectedByFilter = "filter"

	irrPolicyOK       = "ok"
	irrPolicyPending  = "pending"
	irrPolicyOptedOut = "opted-out"

	irrReasonNotInList = "not-in-list"
	irrReasonNoList    = "no-list-yet"

	// Peer names shared by the .ci configurations.
	irrPeerASTest    = "as-test"
	irrPeerASV4Only  = "as-v4only"
	irrPeerSecond    = "second"
	irrPeerInherits  = "inherits"
	irrPeerEdgeUpper = "EDGE"
	irrPeerEdgeLower = "edge"
	irrPeerEdgeMixed = "Edge"
	irrPeerEdgeFold  = "eDgE"
	irrPeerWest      = "West"
	irrWordAmbiguous = "ambiguous"

	irrTransportInternal = "internal"
	irrTransportForked   = "forked"

	// irrPolicyASN is the AS number of the first peer of every test here.
	irrPolicyASN = 65001
)

// irrPolicy is one row `show bgp irr` must hold. The row is found by its
// peers. An opted-out row enforces no set, so it names neither the set nor how
// one was selected, and neither is compared.
type irrPolicy struct {
	peers      []string
	asn        int
	filter     string
	asSet      string
	selectedBy string
	status     string
}

// irrCheck is one answer `show bgp irr check` must give. An empty asSet leaves
// the set and its selection uncompared; an empty reason means the answer must
// carry none.
type irrCheck struct {
	peer       string
	prefix     string
	accepted   bool
	filter     string
	asSet      string
	selectedBy string
	reason     string
}

// irrTwoSetsOneAS observes test/plugin/filter-irr-two-sets-one-as.ci and its
// -forked twin. Its goal is to prove that two sessions of AS 65001 that share
// one group chain are each judged by the AS-SET the session names. Method:
// both peers send the prefix of both sets, and each session's Adj-RIB-In must
// end up holding its own set's prefix alone. transport is the one the engine
// must have reached the filter by, read from its filter counters, so the
// forked test cannot pass over a filter that ran inside the daemon.
func irrTwoSetsOneAS(transport string) ObserverScenario {
	return func(ctx context.Context, p *sdk.Plugin) error {
		first := irrPolicy{peers: []string{irrPeerASTest}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
		second := irrPolicy{peers: []string{irrPeerASV4Only}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
		if err := irrReleaseOnPolicies(ctx, p, []irrPolicy{first, second}); err != nil {
			return err
		}
		if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
			addrLoopback:       {irrListedPrefix},
			addrLoopbackSecond: {irrV4OnlyPrefix},
		}); err != nil {
			return err
		}
		if err := irrRequireChecks(ctx, p, []irrCheck{
			{peer: addrLoopback, prefix: irrListedPrefix, accepted: true, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer},
			{peer: addrLoopback, prefix: irrV4OnlyPrefix, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNotInList},
			{peer: addrLoopbackSecond, prefix: irrV4OnlyPrefix, accepted: true, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer},
			{peer: addrLoopbackSecond, prefix: irrListedPrefix, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNotInList},
		}); err != nil {
			return err
		}
		if err := irrRequireTransport(ctx, p, transport); err != nil {
			return err
		}
		_ = textbuf.New().Str("OK: two sessions of AS 65001 each enforced their own AS-SET, filter ").Str(transport).Byte('\n').StdErr()
		return nil
	}
}

// irrNamedSet observes test/plugin/filter-irr-named-set.ci. Its goal is to
// prove that one AS-SET named in the chain serves every session that names it,
// from its fetch through a refresh and a clear. Method: three peers of three
// AS numbers import through bgp-filter-irr:AS-TEST. The third states AS-V4ONLY
// in its session, and its route for that set must be refused and the set never
// fetched. A refresh must move every row to the new generation. After a clear
// the observer asks each peer for its routes again: the prefix accepted before
// is then refused, which takes it out of the Adj-RIB-In. The update after the
// clear makes the filter itself ask each peer again, which it does only for a
// prefix it refused and held, and the prefix comes back.
func irrNamedSet(ctx context.Context, p *sdk.Plugin) error {
	peers := []string{addrLoopback, addrLoopbackSecond, addrLoopbackThird}
	names := []string{"first", irrPeerSecond, "third"} // the same peers, as `show bgp irr` lists them
	policies := func(status string) []irrPolicy {
		rows := make([]irrPolicy, 0, len(names))
		for i, name := range names {
			rows = append(rows, irrPolicy{peers: []string{name}, asn: irrPolicyASN + i, filter: irrFilterNamed, asSet: irrTestASSet, selectedBy: irrSelectedByFilter, status: status})
		}
		return rows
	}
	listed := make(map[string][]string, len(peers))
	none := make(map[string][]string, len(peers))
	for _, peer := range peers {
		listed[peer] = []string{irrListedPrefix}
		none[peer] = nil
	}

	if err := irrReleaseOnPolicies(ctx, p, policies(irrPolicyOK)); err != nil {
		return err
	}
	// Each scripted peer expects a ROUTE-REFRESH, so each session has to be up
	// before the observer may end.
	if err := waitPeersEOR08(ctx, p, addrLoopback, addrLoopbackSecond, addrLoopbackThird); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, listed); err != nil {
		return err
	}
	if err := irrRequireOneFetch(ctx, p, irrTestASSet); err != nil {
		return err
	}

	refreshed, err := updateASSet07(ctx, p, irrTestASSet)
	if err != nil {
		return err
	}
	if err := irrAwaitGeneration(ctx, p, number07(refreshed[irrFieldGeneration]), len(peers)); err != nil {
		return err
	}

	if err := irrClearNamesTheFilter(ctx, p, irrTestASSet); err != nil {
		return err
	}
	if err := irrAwaitPolicies(ctx, p, policies(irrPolicyPending)); err != nil {
		return fmt.Errorf("after the clear: %w", err)
	}
	for _, peer := range peers {
		if err := irrRequireChecks(ctx, p, []irrCheck{
			{peer: peer, prefix: irrListedPrefix, filter: irrFilterNamed, asSet: irrTestASSet, selectedBy: irrSelectedByFilter, reason: irrReasonNoList},
		}); err != nil {
			return fmt.Errorf("after the clear: %w", err)
		}
		command := "request peer " + peer + " refresh ipv4/unicast"
		if asked := command07(ctx, p, command); asked.status != statusDone {
			return fmt.Errorf("%s: status=%s error=%w", command, asked.status, asked.err)
		}
	}
	if err := irrAwaitStoredRoutes(ctx, p, none); err != nil {
		return fmt.Errorf("a session still accepts after the clear: %w", err)
	}

	if _, err := updateASSet07(ctx, p, irrTestASSet); err != nil {
		return err
	}
	if err := irrAwaitPolicies(ctx, p, policies(irrPolicyOK)); err != nil {
		return fmt.Errorf("after the update that follows the clear: %w", err)
	}
	if err := irrAwaitStoredRoutes(ctx, p, listed); err != nil {
		return fmt.Errorf("a prefix refused after the clear did not come back after the update: %w", err)
	}
	_ = textbuf.New().Str("OK: one ").Str(irrTestASSet).Str(" served three sessions through fetch, update and clear\n").StdErr()
	return nil
}

// irrHierarchicalSet observes test/plugin/filter-irr-hierarchical-set.ci. Its
// goal is to prove that a set name holding a colon, written in two cases by
// two peers, is one policy over one dataset. Method: the mock answers the
// upper case name alone, so a name cut at its colon or sent as typed fetches
// nothing. `show bgp irr`, `show irr` and the query log must name one set,
// fetched once, and both sessions must hold its prefix.
func irrHierarchicalSet(ctx context.Context, p *sdk.Plugin) error {
	if err := irrReleaseOnPolicies(ctx, p, []irrPolicy{
		{peers: []string{"upper", "lower"}, asn: irrPolicyASN, filter: irrFilterBare + ":" + irrCustomersASSet, asSet: irrCustomersASSet, selectedBy: irrSelectedByFilter, status: irrPolicyOK},
	}); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
		addrLoopback:       {irrCustomersPrefix},
		addrLoopbackSecond: {irrCustomersPrefix},
	}); err != nil {
		return err
	}
	if err := irrRequireOneFetch(ctx, p, irrCustomersASSet); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: two spellings of ").Str(irrCustomersASSet).Str(" are one dataset\n").StdErr()
	return nil
}

// irrGroupPolicy observes test/plugin/filter-irr-group-policy.ci. Its goal is
// to prove what one bare reference in a group chain enforces for each kind of
// member: the group's set, the member's own set, or nothing for a member that
// opted out. Method: all three members send the prefix of both sets, and the
// Adj-RIB-In of each must hold what its own policy admits.
func irrGroupPolicy(ctx context.Context, p *sdk.Plugin) error {
	if err := irrReleaseOnPolicies(ctx, p, []irrPolicy{
		{peers: []string{irrPeerInherits}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByGroup, status: irrPolicyOK},
		{peers: []string{"overrides"}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK},
		{peers: []string{"opted-out"}, asn: irrPolicyASN, filter: irrFilterBare, status: irrPolicyOptedOut},
	}); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
		addrLoopback:       {irrListedPrefix},
		addrLoopbackSecond: {irrV4OnlyPrefix},
		addrLoopbackThird:  {irrListedPrefix, irrV4OnlyPrefix},
	}); err != nil {
		return err
	}
	if err := irrRequireChecks(ctx, p, []irrCheck{
		{peer: addrLoopbackThird, prefix: irrListedPrefix, accepted: true, filter: irrFilterBare, reason: irrPolicyOptedOut},
	}); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: one group chain enforced the group's set, a member's own set and an opt-out\n").StdErr()
	return nil
}

// irrPeerCase observes test/plugin/filter-irr-peer-case.ci. Its goal is to
// prove through the running daemon that `show bgp irr check`,
// `show bgp irr | limit peer`, and `show bgp irr | status` respect peer names
// that differ only in case, keep exact unenrolled spellings distinct from
// ambiguity, and still accept a case-folded spelling when only one peer matches.
func irrPeerCase(ctx context.Context, p *sdk.Plugin) error {
	upper := irrPolicy{peers: []string{irrPeerEdgeUpper}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	lower := irrPolicy{peers: []string{irrPeerEdgeLower}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	unique := irrPolicy{peers: []string{irrPeerWest}, asn: irrPolicyASN + 1, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{upper, lower, unique}); err != nil {
		return err
	}
	for _, tc := range []struct {
		selector string
		want     irrPolicy
	}{
		{irrPeerEdgeUpper, upper},
		{irrPeerEdgeLower, lower},
		{"west", unique},
	} {
		limitCmd := cmdShowBGPIRR + " | limit peer " + tc.selector
		if err := irrMatchPolicies(command07(ctx, p, limitCmd), []irrPolicy{tc.want}); err != nil {
			return fmt.Errorf("%s: %w", limitCmd, err)
		}
		statusCmd := cmdShowBGPIRR + " | limit peer " + tc.selector + " | status"
		statusRes := command07(ctx, p, statusCmd)
		if err := irrMatchPolicies(statusRes, []irrPolicy{tc.want}); err != nil {
			return fmt.Errorf("%s: %w", statusCmd, err)
		}
		if got := number07(object07(statusRes.data)["total-policies"]); got != 1 {
			return fmt.Errorf("%s: total-policies %d, want 1: %s", statusCmd, got, text07(statusRes.data))
		}
	}
	if err := irrRequireChecks(ctx, p, []irrCheck{
		{peer: irrPeerEdgeUpper, prefix: irrListedPrefix, accepted: true, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer},
		{peer: irrPeerEdgeUpper, prefix: irrV4OnlyPrefix, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNotInList},
		{peer: irrPeerEdgeLower, prefix: irrV4OnlyPrefix, accepted: true, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer},
		{peer: irrPeerEdgeLower, prefix: irrListedPrefix, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNotInList},
		{peer: "west", prefix: irrV4OnlyPrefix, accepted: true, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer},
	}); err != nil {
		return err
	}
	// Exact unenrolled spelling Edge must be refused as not found, never ambiguous.
	for _, cmd := range []string{
		cmdShowBGPIRR + " check " + irrPeerEdgeMixed + " " + irrListedPrefix,
		cmdShowBGPIRR + " | limit peer " + irrPeerEdgeMixed,
		cmdShowBGPIRR + " | limit peer " + irrPeerEdgeMixed + " | status",
	} {
		res := command07(ctx, p, cmd)
		if res.status == statusDone {
			return fmt.Errorf("%s: succeeded unexpectedly: %s", cmd, text07(res.data))
		}
		msg := irrFailureText(res)
		if !strings.Contains(msg, irrPeerEdgeMixed) {
			return fmt.Errorf("%s: refusal %q does not name %s", cmd, msg, irrPeerEdgeMixed)
		}
		if strings.Contains(msg, irrWordAmbiguous) {
			return fmt.Errorf("%s: exact unenrolled peer %s reported as ambiguous: %q", cmd, irrPeerEdgeMixed, msg)
		}
	}
	// Case-folded spelling eDgE matches both EDGE and edge and must be refused as ambiguous.
	for _, cmd := range []string{
		cmdShowBGPIRR + " check " + irrPeerEdgeFold + " " + irrListedPrefix,
		cmdShowBGPIRR + " | limit peer " + irrPeerEdgeFold,
		cmdShowBGPIRR + " | limit peer " + irrPeerEdgeFold + " | status",
	} {
		res := command07(ctx, p, cmd)
		if res.status == statusDone {
			return fmt.Errorf("%s: succeeded unexpectedly: %s", cmd, text07(res.data))
		}
		msg := irrFailureText(res)
		if !strings.Contains(msg, irrWordAmbiguous) {
			return fmt.Errorf("%s: refusal %q does not report ambiguity", cmd, msg)
		}
		if !strings.Contains(msg, irrPeerEdgeUpper) {
			return fmt.Errorf("%s: refusal %q does not name %s", cmd, msg, irrPeerEdgeUpper)
		}
		if !strings.Contains(msg, irrPeerEdgeLower) {
			return fmt.Errorf("%s: refusal %q does not name %s", cmd, msg, irrPeerEdgeLower)
		}
	}
	_ = textbuf.New().Str("OK: case-sensitive IRR peer selectors answered check, limit peer and status for EDGE, edge, Edge and West\n").StdErr()
	return nil
}

func irrFailureText(res commandResult07) string {
	if res.err != nil {
		return res.err.Error()
	}
	return text07(res.data)
}

// irrReleaseOnPolicies waits for `show bgp irr` to hold exactly the wanted
// rows, then writes the file every peer of these tests holds its first UPDATE
// for (option=await-file).
func irrReleaseOnPolicies(ctx context.Context, p *sdk.Plugin, want []irrPolicy) error {
	if err := irrAwaitPolicies(ctx, p, want); err != nil {
		return err
	}
	if err := writeAtomicFile(filterIRRListedMarker, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", filterIRRListedMarker, err)
	}
	return nil
}

// irrAwaitPolicies polls `show bgp irr` until it holds exactly the rows want
// names: each one as described, and no other.
func irrAwaitPolicies(ctx context.Context, p *sdk.Plugin, want []irrPolicy) error {
	mismatch := errors.New("the command was never sent")
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		mismatch = irrMatchPolicies(command07(ctx, p, cmdShowBGPIRR), want)
		return mismatch == nil
	}) {
		return nil
	}
	return fmt.Errorf("%s: %w", cmdShowBGPIRR, mismatch)
}

// irrMatchPolicies says how one answer of `show bgp irr` differs from want, or
// nil when it does not.
func irrMatchPolicies(result commandResult07, want []irrPolicy) error {
	if result.status != statusDone {
		return fmt.Errorf("status=%s error=%w", result.status, result.err)
	}
	entries := array07(object07(result.data)["entries"])
	if len(entries) != len(want) {
		return fmt.Errorf("%d rows, want %d: %s", len(entries), len(want), text07(result.data))
	}
	for i := range want {
		row, found := irrRowOfPeers(entries, want[i].peers)
		if !found {
			return fmt.Errorf("no row lists exactly the peers %v: %s", want[i].peers, text07(result.data))
		}
		if err := want[i].matches(row); err != nil {
			return fmt.Errorf("the row of %v has %w: %s", want[i].peers, err, text07(row))
		}
	}
	return nil
}

// irrRowOfPeers answers the row whose peers are exactly the given names,
// in any order, and whether there is one.
func irrRowOfPeers(entries []any, peers []string) (map[string]any, bool) {
	for _, raw := range entries {
		row := object07(raw)
		listed := array07(row["peers"])
		if len(listed) != len(peers) {
			continue
		}
		if slices.ContainsFunc(peers, func(peer string) bool { return !slices.Contains(listed, any(peer)) }) {
			continue
		}
		return row, true
	}
	return nil, false
}

// matches says which field of row is not the one the policy describes, or nil.
func (w *irrPolicy) matches(row map[string]any) error {
	if number07(row["asn"]) != w.asn {
		return fmt.Errorf("asn %v, want %d", row["asn"], w.asn)
	}
	if row[irrFieldFilter] != w.filter {
		return fmt.Errorf("filter %v, want %s", row[irrFieldFilter], w.filter)
	}
	if row[fieldStatus] != w.status {
		return fmt.Errorf("status %v, want %s", row[fieldStatus], w.status)
	}
	selectedBy, selected := row[irrFieldSelectedBy]
	reason, _ := row[irrFieldReason].(string)
	if w.status == irrPolicyOptedOut {
		if selected {
			return fmt.Errorf("selected-by %v, want none: no set is enforced", selectedBy)
		}
		if reason == "" {
			return errors.New("no reason, want one: the filter passes this peer's routes")
		}
		return nil
	}
	if selectedBy != w.selectedBy {
		return fmt.Errorf("selected-by %v, want %s", selectedBy, w.selectedBy)
	}
	if row[irrFieldASSet] != w.asSet {
		return fmt.Errorf("as-set %v, want %s", row[irrFieldASSet], w.asSet)
	}
	if reason != "" {
		return fmt.Errorf("reason %q, want none: the reference filters this peer", reason)
	}
	return nil
}

// irrRequireChecks runs `show bgp irr check` for each wanted answer. The
// caller has settled the policies, so each is asked once.
func irrRequireChecks(ctx context.Context, p *sdk.Plugin, want []irrCheck) error {
	for i := range want {
		command := cmdShowBGPIRR + " check " + want[i].peer + " " + want[i].prefix
		result := command07(ctx, p, command)
		if result.status != statusDone {
			return fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
		}
		if err := want[i].matches(object07(result.data)); err != nil {
			return fmt.Errorf("%s has %w: %s", command, err, text07(result.data))
		}
	}
	return nil
}

// matches says which field of answer is not the wanted one, or nil.
func (w *irrCheck) matches(answer map[string]any) error {
	if answer["accepted"] != w.accepted {
		return fmt.Errorf("accepted %v, want %t", answer["accepted"], w.accepted)
	}
	if answer[irrFieldFilter] != w.filter {
		return fmt.Errorf("filter %v, want %s", answer[irrFieldFilter], w.filter)
	}
	reason, _ := answer[irrFieldReason].(string)
	if reason != w.reason {
		return fmt.Errorf("reason %q, want %q", reason, w.reason)
	}
	if w.asSet == "" {
		return nil
	}
	if answer[irrFieldASSet] != w.asSet {
		return fmt.Errorf("as-set %v, want %s", answer[irrFieldASSet], w.asSet)
	}
	if answer[irrFieldSelectedBy] != w.selectedBy {
		return fmt.Errorf("selected-by %v, want %s", answer[irrFieldSelectedBy], w.selectedBy)
	}
	return nil
}

// irrAwaitStoredRoutes polls the Adj-RIB-In until the peers want names hold
// exactly those prefixes, and no other peer holds any.
func irrAwaitStoredRoutes(ctx context.Context, p *sdk.Plugin, want map[string][]string) error {
	mismatch := errors.New("the command was never sent")
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		held, err := irrStoredRoutes(ctx, p)
		if err != nil {
			mismatch = err
			return false
		}
		mismatch = irrMatchRoutes(held, want)
		return mismatch == nil
	}) {
		return nil
	}
	return fmt.Errorf("the Adj-RIB-In: %w", mismatch)
}

// irrMatchRoutes says how held differs from want, or nil. The order of a
// peer's prefixes carries no meaning and is not compared.
func irrMatchRoutes(held, want map[string][]string) error {
	for peer, prefixes := range held {
		if _, expected := want[peer]; !expected {
			return fmt.Errorf("%s holds %v, and no route of it was expected", peer, prefixes)
		}
	}
	for peer, prefixes := range want {
		if !slices.Equal(slices.Sorted(slices.Values(held[peer])), slices.Sorted(slices.Values(prefixes))) {
			return fmt.Errorf("%s holds %v, want %v", peer, held[peer], prefixes)
		}
	}
	return nil
}

// irrStoredRoutes reads the Adj-RIB-In as the prefixes each peer address
// holds. A row it cannot read is an error, never a route that is not there.
func irrStoredRoutes(ctx context.Context, p *sdk.Plugin) (map[string][]string, error) {
	const command = cmdShowBGPRIB + " | adj-rib-in"
	result := command07(ctx, p, command)
	if result.status != statusDone {
		return nil, fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
	}
	rows, listed := object07(result.data)["routes"].([]any)
	if !listed {
		return nil, fmt.Errorf("%s answered no routes list: %s", command, text07(result.data))
	}
	held := make(map[string][]string)
	for _, raw := range rows {
		row := object07(raw)
		address, hasAddress := object07(row[fieldAttributes])[fieldAddress].(string)
		if !hasAddress {
			return nil, fmt.Errorf("%s answered a route with no peer address: %s", command, text07(raw))
		}
		prefix, hasPrefix := row["prefix"].(string)
		if !hasPrefix {
			return nil, fmt.Errorf("%s answered a route with no prefix: %s", command, text07(raw))
		}
		held[address] = append(held[address], prefix)
	}
	return held, nil
}

// irrRequireOneFetch requires asSet to be the one set the irr plugin stores or
// is asked for, and the IRR server to have been asked for its list once and for
// no other. The rows of `show irr` are the union of what is stored and what a
// consumer references, so a set with no row is neither fetched nor about to be.
func irrRequireOneFetch(ctx context.Context, p *sdk.Plugin, asSet string) error {
	result := command07(ctx, p, "show irr")
	if result.status != statusDone {
		return fmt.Errorf("show irr: status=%s error=%w", result.status, result.err)
	}
	datasets := array07(object07(result.data)["datasets"])
	if len(datasets) != 1 {
		return fmt.Errorf("show irr lists %d sets, want %s alone: %s", len(datasets), asSet, text07(result.data))
	}
	if row := object07(datasets[0]); row[irrFieldASSet] != asSet {
		return fmt.Errorf("show irr lists %v, want %s: %s", row[irrFieldASSet], asSet, text07(result.data))
	}
	ofSet, err := irrCountQueries(irrQueryAnyV4 + asSet)
	if err != nil {
		return err
	}
	if ofSet != 1 {
		return fmt.Errorf("%s was fetched %d times, want once", asSet, ofSet)
	}
	all, err := irrCountQueries(irrQueryAnyV4)
	if err != nil {
		return err
	}
	if all != 1 {
		return fmt.Errorf("the IRR server was asked for %d lists, want that of %s alone", all, asSet)
	}
	return nil
}

// irrClearNamesTheFilter runs `clear irr as-set` once and requires it to have
// removed the stored copy and to name the BGP filter among the consumers that
// still reference the set.
func irrClearNamesTheFilter(ctx context.Context, p *sdk.Plugin, asSet string) error {
	command := "clear irr as-set " + asSet
	result := command07(ctx, p, command)
	if result.status != statusDone {
		return fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
	}
	answer := object07(result.data)
	if answer["removed"] != true {
		return fmt.Errorf("%s removed nothing: %s", command, text07(answer))
	}
	if !slices.Contains(array07(answer["consumers"]), any(irrFilterBare)) {
		return fmt.Errorf("%s does not name %s as a consumer: %s", command, irrFilterBare, text07(answer))
	}
	return nil
}

// irrAwaitGeneration polls `show bgp irr` until each of its rows enforces the
// stored copy of the given generation.
func irrAwaitGeneration(ctx context.Context, p *sdk.Plugin, generation, rows int) error {
	if generation == 0 {
		return errors.New("the update answered no generation, so no row can be compared with it")
	}
	enforced := func(r commandResult07) bool {
		if r.status != statusDone {
			return false
		}
		entries := array07(object07(r.data)["entries"])
		if len(entries) != rows {
			return false
		}
		return !slices.ContainsFunc(entries, func(entry any) bool {
			return number07(object07(entry)[irrFieldGeneration]) != generation
		})
	}
	result := until07(ctx, p, cmdShowBGPIRR, 50, 200*time.Millisecond, enforced)
	if !enforced(result) {
		return fmt.Errorf("%s never reported generation %d on all %d rows: status=%s data=%s error=%w", cmdShowBGPIRR, generation, rows, result.status, text07(result.data), result.err)
	}
	return nil
}

// irrRequireTransport requires the engine to have reached its filter plugin by
// transport alone. No other plugin filter is in these tests' chains, so the
// counters are the IRR filter's.
func irrRequireTransport(ctx context.Context, p *sdk.Plugin, transport string) error {
	counts, err := filterWireTransportsCounts(ctx, p)
	if err != nil {
		return err
	}
	used, unused := counts[0], counts[1]
	if transport == irrTransportForked {
		used, unused = unused, used
	}
	if used == 0 {
		return fmt.Errorf("no route reached the IRR filter %s: typed slot %v, encoded batch %v", transport, counts[0], counts[1])
	}
	if unused != 0 {
		return fmt.Errorf("%v routes did not reach the IRR filter %s: typed slot %v, encoded batch %v", unused, transport, counts[0], counts[1])
	}
	return nil
}
