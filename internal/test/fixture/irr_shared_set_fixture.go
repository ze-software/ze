// Design: docs/architecture/bgp/filter-irr.md -- the observers of update and clear, and of a restart
// Related: register_irr_session_policy.go -- fixture registration
// Related: irr_session_policy_fixture.go -- the policies, checks and routes these observers read
// Related: irr_owner_fixture.go -- the marker a first run leaves for the second, and the query log

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The peers of test/plugin/filter-irr-shared-set-commands.ci. The first two
// enforce AS-TEST: PeeringDB names it for irrMemberFirstASN, and the second
// states it. The third enforces AS-V4ONLY.
const (
	irrPeerDiscovered = "discovered"
	irrPeerStated     = "stated"
	irrPeerApart      = "apart"
)

// irrSharedSetCommands observes test/plugin/filter-irr-shared-set-commands.ci.
// Its goal is to prove that each command of the irr plugin that acts on a set
// acts on every session that enforces it, and on no other. Method: the
// generation of the stored copy each row enforces says which command reached
// which session. A command raises the generation of the sets it stores, so the
// two sessions on AS-TEST move together, and the third stays where it was until
// `update irr all`. A clear leaves the two with no list: the observer asks them
// for their routes again, the filter refuses and holds them, and the next update
// brings them back.
func irrSharedSetCommands(ctx context.Context, p *sdk.Plugin) error {
	discovered := irrPolicy{peers: []string{irrPeerDiscovered}, asn: irrMemberFirstASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeeringDB, status: irrPolicyOK}
	stated := irrPolicy{peers: []string{irrPeerStated}, asn: irrPolicyASN + 1, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	apart := irrPolicy{peers: []string{irrPeerApart}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	enforced := []irrPolicy{discovered, stated, apart}
	routes := map[string][]string{
		addrLoopback:       {irrListedPrefix},
		addrLoopbackSecond: {irrListedPrefix},
		addrLoopbackThird:  {irrV4OnlyPrefix},
	}

	if err := irrReleaseOnPolicies(ctx, p, enforced); err != nil {
		return err
	}
	// The peers on AS-TEST expect a ROUTE-REFRESH, so each session has to be up
	// before the observer may end.
	if err := waitPeersEOR08(ctx, p, addrLoopback, addrLoopbackSecond, addrLoopbackThird); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, routes); err != nil {
		return err
	}

	generations, err := irrUpdatesMoveTheSharedSet(ctx, p)
	if err != nil {
		return err
	}

	if err := irrClearNamesTheFilter(ctx, p, irrTestASSet); err != nil {
		return err
	}
	discovered.status, stated.status = irrPolicyPending, irrPolicyPending
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{discovered, stated, apart}); err != nil {
		return fmt.Errorf("after the clear: %w", err)
	}
	if err := irrRequireChecks(ctx, p, []irrCheck{
		{peer: addrLoopback, prefix: irrListedPrefix, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeeringDB, reason: irrReasonNoList},
		{peer: addrLoopbackSecond, prefix: irrListedPrefix, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, reason: irrReasonNoList},
		{peer: addrLoopbackThird, prefix: irrV4OnlyPrefix, accepted: true, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer},
	}); err != nil {
		return fmt.Errorf("after the clear: %w", err)
	}
	for _, peer := range []string{addrLoopback, addrLoopbackSecond} {
		command := "request peer " + peer + " refresh ipv4/unicast"
		if asked := command07(ctx, p, command); asked.status != statusDone {
			return fmt.Errorf("%s: status=%s error=%w", command, asked.status, asked.err)
		}
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopbackThird: {irrV4OnlyPrefix}}); err != nil {
		return fmt.Errorf("after the clear and a refresh of both sessions: %w", err)
	}
	afterClear, err := irrGenerations(command07(ctx, p, cmdShowBGPIRR))
	if err != nil {
		return err
	}
	if afterClear[irrPeerApart] != generations[irrPeerApart] {
		return fmt.Errorf("the clear of %s changed the copy of %s: generation %d, want %d", irrTestASSet, irrV4OnlyASSet, afterClear[irrPeerApart], generations[irrPeerApart])
	}

	if _, err := updateASSet07(ctx, p, irrTestASSet); err != nil {
		return err
	}
	if err := irrAwaitPolicies(ctx, p, enforced); err != nil {
		return fmt.Errorf("after the update that follows the clear: %w", err)
	}
	if err := irrAwaitStoredRoutes(ctx, p, routes); err != nil {
		return fmt.Errorf("a route refused after the clear did not come back after the update: %w", err)
	}
	_ = textbuf.New().Str("OK: each command on ").Str(irrTestASSet).Str(" acted on its two sessions and on no other\n").StdErr()
	return nil
}

// irrUpdatesMoveTheSharedSet runs the three updates and requires each to move
// the rows of the sets it stores, and no other row. It answers the generation
// each peer's row enforces after the last one.
func irrUpdatesMoveTheSharedSet(ctx context.Context, p *sdk.Plugin) (map[string]int, error) {
	held, err := irrGenerations(command07(ctx, p, cmdShowBGPIRR))
	if err != nil {
		return nil, err
	}
	for _, command := range []string{
		"update irr as-set " + irrTestASSet,
		"update irr asn " + textbuf.New().Int(irrMemberFirstASN).String(),
	} {
		result := done07(ctx, p, command)
		if result.status != statusDone {
			return nil, fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
		}
		stored := number07(object07(result.data)[irrFieldGeneration])
		if stored <= held[irrPeerDiscovered] {
			return nil, fmt.Errorf("%s stored generation %d, want one above %d: %s", command, stored, held[irrPeerDiscovered], text07(result.data))
		}
		held = map[string]int{irrPeerDiscovered: stored, irrPeerStated: stored, irrPeerApart: held[irrPeerApart]}
		if err := irrAwaitGenerations(ctx, p, held); err != nil {
			return nil, fmt.Errorf("after %s: %w", command, err)
		}
	}

	const command = "update irr all"
	result := done07(ctx, p, command)
	if result.status != statusDone {
		return nil, fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
	}
	stored := make(map[string]int)
	for _, raw := range array07(object07(result.data)["datasets"]) {
		row := object07(raw)
		if asSet, named := row[irrFieldASSet].(string); named {
			stored[asSet] = number07(row[irrFieldGeneration])
		}
	}
	after := map[string]int{irrPeerDiscovered: stored[irrTestASSet], irrPeerStated: stored[irrTestASSet], irrPeerApart: stored[irrV4OnlyASSet]}
	for peer, generation := range after {
		if generation <= held[peer] {
			return nil, fmt.Errorf("%s did not store the set of %s again: generation %d, want one above %d: %s", command, peer, generation, held[peer], text07(result.data))
		}
	}
	if err := irrAwaitGenerations(ctx, p, after); err != nil {
		return nil, fmt.Errorf("after %s: %w", command, err)
	}
	return after, nil
}

// irrGenerations answers the generation of the stored copy each row of one
// `show bgp irr` enforces, by the one peer the row lists. A row with no list has
// generation 0.
func irrGenerations(result commandResult07) (map[string]int, error) {
	if result.status != statusDone {
		return nil, fmt.Errorf("%s: status=%s error=%w", cmdShowBGPIRR, result.status, result.err)
	}
	entries := array07(object07(result.data)["entries"])
	generations := make(map[string]int, len(entries))
	for _, raw := range entries {
		row := object07(raw)
		peers := array07(row["peers"])
		if len(peers) != 1 {
			return nil, fmt.Errorf("%s has a row of %d peers, want one: %s", cmdShowBGPIRR, len(peers), text07(row))
		}
		name, named := peers[0].(string)
		if !named {
			return nil, fmt.Errorf("%s has a row whose peer is no name: %s", cmdShowBGPIRR, text07(row))
		}
		generations[name] = number07(row[irrFieldGeneration])
	}
	return generations, nil
}

// irrAwaitGenerations polls `show bgp irr` until its rows enforce exactly the
// generations want names.
func irrAwaitGenerations(ctx context.Context, p *sdk.Plugin, want map[string]int) error {
	mismatch := errors.New("the command was never sent")
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		generations, err := irrGenerations(command07(ctx, p, cmdShowBGPIRR))
		if err != nil {
			mismatch = err
			return false
		}
		mismatch = fmt.Errorf("the rows enforce generations %v, want %v", generations, want)
		return maps.Equal(generations, want)
	}) {
		return nil
	}
	return mismatch
}

// irrRestartTwoSetsOneAS observes test/plugin/irr-restart-two-sets-one-as.ci,
// which runs one daemon block twice and stops the IRR server between the two.
// Its goal is to prove that after a restart each of two sessions of one AS
// enforces its own stored list. Method: in both runs each peer sends the prefix
// of both sets, the refused one first, and each Adj-RIB-In must hold its own
// set's prefix alone. No session negotiates Route Refresh, so an UPDATE judged
// before its list was there would never be sent again. The restart requires the
// copies the first run stored, by the time each was refreshed. It then requires an
// update of one set to answer that it stored nothing, which says that no server was
// there to give a list, and both lists to stay enforced. That a start sends no
// query is the question of test/plugin/irr-restart-keeps-bgp-list.ci: here the
// server, which keeps the query log, is gone before the second start.
func irrRestartTwoSetsOneAS(ctx context.Context, p *sdk.Plugin) error {
	first, restart, err := irrReadFirstRun()
	if err != nil {
		return err
	}
	policies := []irrPolicy{
		{peers: []string{irrPeerASTest}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK},
		{peers: []string{irrPeerASV4Only}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrV4OnlyASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK},
	}
	if err := irrReleaseOnPolicies(ctx, p, policies); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
		addrLoopback:       {irrListedPrefix},
		addrLoopbackSecond: {irrV4OnlyPrefix},
	}); err != nil {
		return err
	}
	refreshedAt := make(map[string]string, 2)
	for _, asSet := range []string{irrTestASSet, irrV4OnlyASSet} {
		row, err := irrStoredRow(ctx, p, asSet)
		if err != nil {
			return err
		}
		at, _ := row["refreshed-at"].(string)
		if at == "" {
			return fmt.Errorf("stored %s has no refreshed-at: %s", asSet, text07(row))
		}
		refreshedAt[asSet] = at
	}
	if !restart {
		return irrEndFirstRunOfTwoSets(irrFirstRun{RefreshedAt: refreshedAt})
	}

	if !maps.Equal(refreshedAt, first.RefreshedAt) {
		return fmt.Errorf("the restart changed a stored copy: refreshed-at %v, before it %v", refreshedAt, first.RefreshedAt)
	}
	if err := irrRequireNothingStored(ctx, p, irrTestASSet); err != nil {
		return err
	}
	if err := irrAwaitPolicies(ctx, p, policies); err != nil {
		return fmt.Errorf("after an update that reached no server: %w", err)
	}
	_ = textbuf.New().Str("OK: after the restart two sessions of AS 65001 each enforced their own stored set, with no IRR server\n").StdErr()
	return nil
}

// irrRequireNothingStored requires an update of asSet to fail on the fetch itself,
// in the words the irr plugin has for a server that gave no list to store
// (fetchAnswer, internal/plugins/irr/command.go). Any other failure, such as a
// command no plugin answers, says nothing about the server.
func irrRequireNothingStored(ctx context.Context, p *sdk.Plugin, asSet string) error {
	update := "update irr as-set " + asSet
	refusal := update + " stored nothing"
	result := command07(ctx, p, update)
	if result.status == statusDone {
		return fmt.Errorf("%s succeeded, so an IRR server was reachable: %s", update, text07(result.data))
	}
	if result.err == nil {
		return fmt.Errorf("%s: status=%s and no error, want %q", update, result.status, refusal)
	}
	if !strings.Contains(result.err.Error(), refusal) {
		return fmt.Errorf("%s: status=%s error=%w, want %q", update, result.status, result.err, refusal)
	}
	return nil
}

// irrEndFirstRunOfTwoSets leaves the marker the restart reads.
func irrEndFirstRunOfTwoSets(run irrFirstRun) error {
	encoded, err := json.Marshal(run)
	if err != nil {
		return err
	}
	if err := writeAtomicFile(irrFirstRunMarker, encoded, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", irrFirstRunMarker, err)
	}
	_ = textbuf.New().Str("OK: first run stored two sets for AS 65001\n").StdErr()
	return nil
}
