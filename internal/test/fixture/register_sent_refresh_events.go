// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: plugin_fixture_02_events.go -- eventObserverWithSends02, nextEvent02, eventFacts02

package fixture

import (
	"context"
	"fmt"
	"os"
	"time"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The observer of refresh-sent-events.ci. It receives bgp:refresh in the sent
// direction alone, so the answers of the peer never reach it.
func init() {
	Register("plugin/refresh-sent-events", eventObserverWithSends02(
		"refresh-sent-events",
		[]string{bgpevents.EventRefresh + " direction sent"},
		[]sdk.MessageSendDecl{
			{Message: bgpevents.Namespace + ":" + bgpevents.SendRefresh},
			{Message: "cli:request peer"},
			{Message: busMsgShowBGP},
			{Message: observerSendQuiesce},
			{Message: observerSendShutdown},
		},
		refreshSentEvents,
	), StopsDaemon)
}

// refreshSentEvents has Ze send the three kinds of ROUTE-REFRESH and then the
// first kind again, and fails unless the events it is fed are those four, in
// that order. The fourth closes the list: a message published twice, or not at
// all, puts another kind in a later place.
func refreshSentEvents(ctx context.Context, plugin *sdk.Plugin, events <-chan string, shutdown <-chan struct{}) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	kinds := []string{bgpevents.EventRefresh, "borr", "eorr", bgpevents.EventRefresh}
	for _, kind := range kinds {
		if _, err := requireDone02(ctx, plugin, "request peer peer1 "+kind+" ipv4/unicast"); err != nil {
			return err
		}
	}
	for place, want := range kinds {
		raw, ok := nextEvent02(ctx, events, shutdown, 20*time.Second)
		if !ok {
			return fmt.Errorf("event %d: none arrived, want a sent %s", place+1, want)
		}
		_, kind, direction := eventFacts02(raw)
		if kind != want {
			return fmt.Errorf("event %d: type %q, want %s: %.300s", place+1, kind, want, raw)
		}
		if direction != directionSent {
			return fmt.Errorf("event %d: direction %q, want sent: %.300s", place+1, direction, raw)
		}
		fam, _ := eventBody02(raw)[want].(map[string]any)
		if fam["afi"] != familyShortIPv4 {
			return fmt.Errorf("event %d: family %v, want afi ipv4: %.300s", place+1, fam, raw)
		}
		if fam["safi"] != "unicast" {
			return fmt.Errorf("event %d: family %v, want safi unicast: %.300s", place+1, fam, raw)
		}
	}
	fmt.Fprintln(os.Stderr, "REFRESH-SENT-EVENTS: each message Ze sent was published once")
	requestShutdownAsync02(ctx, plugin)
	return nil
}
