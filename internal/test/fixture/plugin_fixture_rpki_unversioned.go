// Design: docs/architecture/plugin/rib-storage-design.md -- Validation eligibility
// Related: plugin_fixture_13.go -- shared command, poll, and counter helpers

package fixture

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	rpkiUnversionedPeerName = "peer1"
	rpkiUnversionedPeerAddr = "127.0.0.1"
	rpkiUnversionedPrefix   = "10.0.1.0/24"
	rpkiUnversionedFamily   = "ipv4/unicast"
	rpkiUnversionedAttempts = 80
	rpkiUnversionedDelay    = 100 * time.Millisecond
)

func rpkiUnversionedAfterWithdrawDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	return Observe(ctx, "rpki-unversioned-after-withdraw", &sdk.Registration{}, rpkiUnversionedAfterWithdraw)
}

// rpkiUnversionedAfterWithdraw proves AC-3 and AC-4 end to end through the
// daemon: an unversioned accept-routes command sent after a route was withdrawn
// answers dropped:true without buffering, so a subsequent re-announcement of
// the same prefix stays pending rather than being promoted as Valid.
func rpkiUnversionedAfterWithdraw(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, rpkiUnversionedPeerName, rpkiUnversionedAttempts); err != nil {
		return err
	}

	enableRes := command13(ctx, plugin, "request bgp adj-rib-in enable-validation timeout 60")
	if err := requireDone13("enable-validation", enableRes); err != nil {
		return err
	}

	// Release 1: peer announces 10.0.1.0/24 then withdraws it.
	rel1 := command13(ctx, plugin, "send bgp peer1 update text origin igp local-preference 100 nhop 1.1.1.1 nlri add 198.51.100.0/24")
	if err := requireDone13("release announce+withdraw", rel1); err != nil {
		return err
	}
	if err := awaitPeerUpdatesReceived(ctx, plugin, rpkiUnversionedPeerName, 2); err != nil {
		return err
	}
	if err := requireDone13("quiesce after withdraw", command13(ctx, plugin, "request quiesce")); err != nil {
		return err
	}

	// Send an unversioned accept-routes (no msgID) after the withdrawal.
	acceptAfterWithdraw := command13(ctx, plugin, "request bgp adj-rib-in accept-routes "+rpkiUnversionedPeerAddr+" "+rpkiUnversionedFamily+" "+rpkiUnversionedPrefix+" 0 1")
	fmt.Fprintln(os.Stderr, "rpki-unversioned: accept-routes after withdraw =", acceptAfterWithdraw.status, string(acceptAfterWithdraw.raw))
	if err := requireDone13("accept-routes after withdraw", acceptAfterWithdraw); err != nil {
		return err
	}
	if err := checkUnversionedDroppedAnswer(acceptAfterWithdraw.object()); err != nil {
		return err
	}

	// Release 2: peer announces 10.0.1.0/24 again.
	rel2 := command13(ctx, plugin, "send bgp peer1 update text origin igp local-preference 100 nhop 1.1.1.1 nlri add 198.51.101.0/24")
	if err := requireDone13("release re-announce", rel2); err != nil {
		return err
	}
	if err := awaitPeerUpdatesReceived(ctx, plugin, rpkiUnversionedPeerName, 3); err != nil {
		return err
	}
	if err := requireDone13("quiesce after re-announce", command13(ctx, plugin, "request quiesce")); err != nil {
		return err
	}

	// The re-announced route MUST still be pending (absent from installed
	// show rib | limit protocol bgp | adj-rib-in) rather than promoted as Valid by the old verdict.
	ribBefore := command13(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in")
	if err := requireDone13("show rib | limit protocol bgp | adj-rib-in before fresh verdict", ribBefore); err != nil {
		return err
	}
	if err := checkPrefixNotInstalled(ribBefore.object()); err != nil {
		return err
	}

	// Positively prove the re-announced route IS waiting in pending by accepting
	// it now as NotFound (state 2) and verifying it installs with state 2.
	acceptPending := command13(ctx, plugin, "request bgp adj-rib-in accept-routes "+rpkiUnversionedPeerAddr+" "+rpkiUnversionedFamily+" "+rpkiUnversionedPrefix+" 0 2")
	fmt.Fprintln(os.Stderr, "rpki-unversioned: accept-routes for pending re-announce =", acceptPending.status, string(acceptPending.raw))
	if err := requireDone13("accept-routes pending re-announce", acceptPending); err != nil {
		return err
	}
	if err := checkUnversionedAppliedAnswer(acceptPending.object()); err != nil {
		return err
	}

	ribAfter := command13(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in")
	if err := requireDone13("show rib | limit protocol bgp | adj-rib-in after fresh verdict", ribAfter); err != nil {
		return err
	}
	if err := checkPrefixInstalledWithState(ribAfter.object(), 2); err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "OK: unversioned accept-routes dropped after withdrawal and re-announcement stayed pending")
	return nil
}

func awaitPeerUpdatesReceived(ctx context.Context, plugin *sdk.Plugin, selector string, want int) error {
	result := pollCommand13(ctx, plugin, "show bgp peer | limit peer "+selector, rpkiUnversionedAttempts, rpkiUnversionedDelay,
		func(r commandResult13) bool {
			return peerCounter13(r, "updates-received") >= want
		})
	got := peerCounter13(result, "updates-received")
	if got < want {
		return fmt.Errorf("peer %s updates-received=%d, want >=%d: %s", selector, got, want, result.raw)
	}
	return nil
}

// checkUnversionedDroppedAnswer verifies the answer of an unversioned
// accept-routes command when no route is present: dropped must be true and
// early must not be true.
func checkUnversionedDroppedAnswer(answer map[string]any) error {
	if answer == nil {
		return fmt.Errorf("accept-routes returned nil JSON object")
	}
	if answer["status"] != "ok" {
		return fmt.Errorf("accept-routes status=%v, want ok: %v", answer["status"], answer)
	}
	if answer["early"] == true {
		return fmt.Errorf("unversioned accept-routes after withdrawal buffered early decision instead of dropping: %v", answer)
	}
	if answer["dropped"] != true {
		return fmt.Errorf("unversioned accept-routes after withdrawal did not report dropped=true: %v", answer)
	}
	return nil
}

// checkUnversionedAppliedAnswer verifies the answer of an unversioned
// accept-routes command that applied immediately to a present pending route.
func checkUnversionedAppliedAnswer(answer map[string]any) error {
	if answer == nil {
		return fmt.Errorf("accept-routes returned nil JSON object")
	}
	if answer["status"] != "ok" {
		return fmt.Errorf("accept-routes status=%v, want ok: %v", answer["status"], answer)
	}
	if answer["dropped"] == true {
		return fmt.Errorf("accept-routes dropped a pending re-announced route instead of applying: %v", answer)
	}
	if answer["early"] == true {
		return fmt.Errorf("accept-routes buffered early instead of applying to pending re-announced route: %v", answer)
	}
	return nil
}

// rpkiUnversionedFindRoute locates one route for rpkiUnversionedPeerAddr in a
// show rib | limit protocol bgp | adj-rib-in payload and returns its attributes.
func rpkiUnversionedFindRoute(rib map[string]any, prefix string) (map[string]any, bool) {
	rows, ok := rib["routes"].([]any)
	if !ok {
		return nil, false
	}
	wantKey := rpkiUnversionedFamily + ":" + prefix
	for _, item := range rows {
		row, isMap := item.(map[string]any)
		if !isMap {
			continue
		}
		attrs, isAttrs := row[fieldAttributes].(map[string]any)
		if !isAttrs {
			continue
		}
		if attrs[columnAddress] == rpkiUnversionedPeerAddr && attrs["key"] == wantKey {
			return attrs, true
		}
	}
	return nil, false
}

// checkPrefixNotInstalled verifies rpkiUnversionedPrefix is absent from
// installed show rib | limit protocol bgp | adj-rib-in rows (i.e. still
// pending, not promoted from an old verdict).
func checkPrefixNotInstalled(rib map[string]any) error {
	if route, found := rpkiUnversionedFindRoute(rib, rpkiUnversionedPrefix); found {
		return fmt.Errorf("re-announced %s was already installed (validation-state=%v) instead of staying pending: %v",
			rpkiUnversionedPrefix, route["validation-state"], route)
	}
	return nil
}

// checkPrefixInstalledWithState verifies rpkiUnversionedPrefix is present in
// show rib | limit protocol bgp | adj-rib-in with the expected validation-state.
func checkPrefixInstalledWithState(rib map[string]any, wantState int) error {
	route, found := rpkiUnversionedFindRoute(rib, rpkiUnversionedPrefix)
	if !found {
		return fmt.Errorf("expected %s to be installed after fresh verdict, got: %v", rpkiUnversionedPrefix, rib)
	}
	got := number13(route["validation-state"])
	if got != wantState {
		return fmt.Errorf("installed %s has validation-state=%d, want %d: %v", rpkiUnversionedPrefix, got, wantState, route)
	}
	return nil
}
