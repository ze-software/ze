// Design: docs/guide/graceful-restart.md -- Peer Restarts
// RFC: standards/rfc/short/rfc4724.md -- RFC4724-4.2-3 route retention and stale marking, RFC4724-4-2 NOTIFICATION normal procedures
// Related: plugin_fixture_gr_sender_facts.go -- grStateRow helper
// Related: plugin_fixture_13.go -- command13, pollCommand13, number13 helpers

package fixture

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	grRetentionPeerName    = "source"
	grRetentionPeerAddr    = "127.0.0.1"
	grRetentionRestartTime = 120
	grRetentionRouteCount  = 3
	grRetentionAttempts    = 80
	grRetentionDelay       = 100 * time.Millisecond
)

var grRetentionPrefixes = []string{
	"10.87.1.0/24",
	"10.87.2.0/24",
	"10.87.3.0/24",
}

func grRetentionDriver(observerName string, expectRetained bool) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("unexpected arguments: %v", args)
		}
		return Observe(ctx, observerName, &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
			return grRetentionScenario(ctx, plugin, expectRetained)
		})
	}
}

// grRetentionScenario verifies RFC 4724 Section 4.2 retention on TCP loss
// (expectRetained=true, AC-9/AC-10) and RFC 4724 Section 4 non-retention on
// NOTIFICATION close (expectRetained=false, AC-11).
func grRetentionScenario(ctx context.Context, plugin *sdk.Plugin, expectRetained bool) error {
	if err := fixture10WaitEOR(ctx, plugin, grRetentionPeerName, grRetentionAttempts); err != nil {
		return err
	}

	// Wait until Ze has received all 3 routes (fresh) and the peer's End-of-RIB
	// before releasing the peer to drop TCP or send NOTIFICATION.
	if err := awaitGRInitialRoutesAndEOR(ctx, plugin); err != nil {
		return err
	}

	releaseRes := command13(ctx, plugin, "send bgp source update text origin igp local-preference 100 nhop 1.1.1.1 nlri add 198.51.100.0/24")
	if err := requireDone13("release peer disconnect", releaseRes); err != nil {
		return err
	}

	if err := awaitGRPeerDisconnected(ctx, plugin, expectRetained); err != nil {
		return err
	}
	if err := requireDone13("quiesce after disconnect", command13(ctx, plugin, "request quiesce")); err != nil {
		return err
	}

	if expectRetained {
		return verifyGRRoutesRetained(ctx, plugin)
	}
	return verifyGRNotificationRetainsNothing(ctx, plugin)
}

func awaitGRInitialRoutesAndEOR(ctx context.Context, plugin *sdk.Plugin) error {
	var lastPeer, lastStatus commandResult13
	ok := Poll(ctx, grRetentionAttempts, grRetentionDelay, func() bool {
		lastPeer = command13(ctx, plugin, "show bgp peer | limit peer "+grRetentionPeerName)
		if peerCounter13(lastPeer, "eor-received") < 1 {
			return false
		}
		lastStatus = command13(ctx, plugin, "show rib | limit protocol bgp | status")
		if !done13(lastStatus) {
			return false
		}
		obj := lastStatus.object()
		if number13(obj["routes-in"]) != grRetentionRouteCount {
			return false
		}
		peerIn, ok := ribStatusPeerIn(obj, grRetentionPeerAddr)
		if !ok {
			return false
		}
		if peerIn != grRetentionRouteCount {
			return false
		}
		return number13(obj["stale-routes"]) == 0
	})
	if !ok {
		return fmt.Errorf("initial 3 fresh routes + EOR never converged: peer=%s rib-status=%s", lastPeer.raw, lastStatus.raw)
	}
	return nil
}

func awaitGRPeerDisconnected(ctx context.Context, plugin *sdk.Plugin, expectRetained bool) error {
	var lastPeer commandResult13
	ok := Poll(ctx, grRetentionAttempts, grRetentionDelay, func() bool {
		lastPeer = command13(ctx, plugin, "show bgp peer | limit peer "+grRetentionPeerName)
		if peerCounter13(lastPeer, "connections-dropped") < 1 {
			return false
		}
		state, _ := peerField13(lastPeer, "state")
		if state == "Established" {
			return false
		}
		if !expectRetained {
			notif, present := peerNotificationsReceived(lastPeer)
			return present && notif >= 1
		}
		return true
	})
	if !ok {
		return fmt.Errorf("peer %s did not disconnect as expected (expectRetained=%v): %s",
			grRetentionPeerName, expectRetained, lastPeer.raw)
	}
	if expectRetained {
		notif, present := peerNotificationsReceived(lastPeer)
		if !present {
			return fmt.Errorf("TCP-loss scenario missing messages.received.notifications counter: %s", lastPeer.raw)
		}
		if notif != 0 {
			return fmt.Errorf("TCP-loss scenario observed %d received NOTIFICATION(s), want 0: %s", notif, lastPeer.raw)
		}
	}
	return nil
}

func verifyGRRoutesRetained(ctx context.Context, plugin *sdk.Plugin) error {
	statusRes := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | status", 40, grRetentionDelay, func(r commandResult13) bool {
		return done13(r) && grStateRow(r, grRetentionPeerAddr) != nil
	})
	fmt.Fprintln(os.Stderr, "gr-retention: show rib | limit protocol bgp | status =", statusRes.status, string(statusRes.raw))
	if err := requireDone13("show rib | limit protocol bgp | status after TCP loss", statusRes); err != nil {
		return err
	}
	if err := checkGRRetainedStatus(statusRes, grRetentionPeerAddr, grRetentionRouteCount, grRetentionRestartTime); err != nil {
		return err
	}

	for _, prefix := range grRetentionPrefixes {
		routeRes := command13(ctx, plugin, "show rib | limit protocol bgp | limit prefix "+prefix+" | received")
		if err := requireDone13("show rib | limit protocol bgp | limit prefix "+prefix+" | received", routeRes); err != nil {
			return err
		}
		if err := checkGRRouteStale(routeRes.object(), prefix, 1); err != nil {
			return err
		}
	}

	fmt.Fprintln(os.Stderr, "OK: GR retained 3 stale routes on TCP loss")
	return nil
}

func verifyGRNotificationRetainsNothing(ctx context.Context, plugin *sdk.Plugin) error {
	statusRes := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | status", 40, grRetentionDelay, func(r commandResult13) bool {
		if !done13(r) {
			return false
		}
		obj := r.object()
		return number13(obj["routes-in"]) == 0 && grStateRow(r, grRetentionPeerAddr) == nil
	})
	fmt.Fprintln(os.Stderr, "gr-notification: show rib | limit protocol bgp | status =", statusRes.status, string(statusRes.raw))
	if err := requireDone13("show rib | limit protocol bgp | status after NOTIFICATION", statusRes); err != nil {
		return err
	}
	if err := checkGRNotificationClearedStatus(statusRes, grRetentionPeerAddr); err != nil {
		return err
	}

	countRes := command13(ctx, plugin, "show rib | limit protocol bgp | received | count")
	if err := requireDone13("show rib | limit protocol bgp | received | count after NOTIFICATION", countRes); err != nil {
		return err
	}
	got, ok := countFrom13(countRes)
	if !ok {
		return fmt.Errorf("could not parse received route count: %s", countRes.raw)
	}
	if got != 0 {
		return fmt.Errorf("received RIB still holds %d route(s) after NOTIFICATION, want 0", got)
	}

	fmt.Fprintln(os.Stderr, "OK: NOTIFICATION close retained 0 routes and created no gr-state row")
	return nil
}

func peerNotificationsReceived(result commandResult13) (int, bool) {
	rawMessages, ok := peerField13(result, "messages")
	if !ok {
		return 0, false
	}
	messages, ok := rawMessages.(map[string]any)
	if !ok {
		return 0, false
	}
	received, ok := messages["received"].(map[string]any)
	if !ok {
		return 0, false
	}
	rawCount, ok := received["notifications"]
	if !ok {
		return 0, false
	}
	return number13(rawCount), true
}

func ribStatusPeerIn(status map[string]any, peerAddr string) (int, bool) {
	rows, ok := status["route-counts"].([]any)
	if !ok {
		return 0, false
	}
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if row[columnAddress] != peerAddr {
			continue
		}
		rawIn, ok := row["in"]
		if !ok {
			return 0, false
		}
		return number13(rawIn), true
	}
	return 0, false
}

// checkGRRetainedStatus validates show rib | limit protocol bgp | status after
// a GR peer's TCP loss: exact routes-in, per-peer in count, stale-routes, and
// gr-state row.
func checkGRRetainedStatus(statusRes commandResult13, peerAddr string, wantRoutes, wantRestartTime int) error {
	obj := statusRes.object()
	if obj == nil {
		return fmt.Errorf("show rib | limit protocol bgp | status returned nil JSON object: %s", statusRes.raw)
	}
	row := grStateRow(statusRes, peerAddr)
	if row == nil {
		return fmt.Errorf("missing gr-state row for %s after TCP loss: %s", peerAddr, statusRes.raw)
	}
	if err := requireRestartTime(row, wantRestartTime); err != nil {
		return err
	}
	if got := number13(obj["routes-in"]); got != wantRoutes {
		return fmt.Errorf("show rib | limit protocol bgp | status routes-in=%d after TCP loss, want %d: %s", got, wantRoutes, statusRes.raw)
	}
	peerIn, ok := ribStatusPeerIn(obj, peerAddr)
	if !ok {
		return fmt.Errorf("show rib | limit protocol bgp | status missing route-counts[%s].in after TCP loss: %s", peerAddr, statusRes.raw)
	}
	if peerIn != wantRoutes {
		return fmt.Errorf("show rib | limit protocol bgp | status route-counts[%s].in=%d after TCP loss, want %d: %s", peerAddr, peerIn, wantRoutes, statusRes.raw)
	}
	if got := number13(obj["stale-routes"]); got != wantRoutes {
		return fmt.Errorf("show rib | limit protocol bgp | status stale-routes=%d after TCP loss, want %d: %s", got, wantRoutes, statusRes.raw)
	}
	return nil
}

// checkGRRouteStale validates that show rib | limit protocol bgp | limit prefix
// <prefix> | received returns exactly one route marked stale at wantLevel.
func checkGRRouteStale(payload map[string]any, prefix string, wantLevel int) error {
	if payload == nil {
		return fmt.Errorf("show rib | limit protocol bgp | received for %s returned nil object", prefix)
	}
	rows, ok := payload["routes"].([]any)
	if !ok {
		return fmt.Errorf("show rib | limit protocol bgp | received for %s missing routes array: %v", prefix, payload)
	}
	if len(rows) != 1 {
		return fmt.Errorf("show rib | limit protocol bgp | received for %s returned %d rows, want 1: %v", prefix, len(rows), rows)
	}
	row, ok := rows[0].(map[string]any)
	if !ok {
		return fmt.Errorf("show rib | limit protocol bgp | received for %s row is not an object: %v", prefix, rows[0])
	}
	attrs, ok := row[fieldAttributes].(map[string]any)
	if !ok {
		return fmt.Errorf("retained route %s is missing attributes object: %v", prefix, row)
	}
	if attrs["stale"] != true {
		return fmt.Errorf("retained route %s is missing stale=true: %v", prefix, row)
	}
	if got := number13(attrs["stale-level"]); got != wantLevel {
		return fmt.Errorf("retained route %s has stale-level=%d, want %d: %v", prefix, got, wantLevel, row)
	}
	return nil
}

// checkGRNotificationClearedStatus validates show rib | limit protocol bgp | status
// after a peer closes with a BGP NOTIFICATION: zero routes retained and no
// gr-state row.
func checkGRNotificationClearedStatus(statusRes commandResult13, peerAddr string) error {
	obj := statusRes.object()
	if obj == nil {
		return fmt.Errorf("show rib | limit protocol bgp | status returned nil JSON object: %s", statusRes.raw)
	}
	if row := grStateRow(statusRes, peerAddr); row != nil {
		return fmt.Errorf("NOTIFICATION close unexpectedly created gr-state row for %s: %v", peerAddr, row)
	}
	if got := number13(obj["routes-in"]); got != 0 {
		return fmt.Errorf("NOTIFICATION close retained routes-in=%d, want 0: %s", got, statusRes.raw)
	}
	if peerIn, ok := ribStatusPeerIn(obj, peerAddr); ok && peerIn != 0 {
		return fmt.Errorf("NOTIFICATION close retained route-counts[%s].in=%d, want 0: %s", peerAddr, peerIn, statusRes.raw)
	}
	if got := number13(obj["stale-routes"]); got != 0 {
		return fmt.Errorf("NOTIFICATION close left stale-routes=%d, want 0: %s", got, statusRes.raw)
	}
	return nil
}
