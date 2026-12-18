package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func plugin01AdjRIBInQuery(ctx context.Context, plugin *sdk.Plugin) error {
	if !plugin01TotalRoutes(ctx, plugin, 40) {
		data, status, err := plugin01DispatchMap(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in | status")
		if err != nil {
			return fmt.Errorf("adj-rib-in stored no inbound route: status=%q data=%v error=%w", status, data, err)
		}
		return fmt.Errorf("adj-rib-in stored no inbound route: status=%q data=%v error=<nil>", status, data)
	}
	if err := plugin01WaitEORAndQuiesce(ctx, plugin); err != nil {
		return err
	}
	if _, err := plugin01RequireDone(ctx, plugin, "show rib | limit protocol bgp | received"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: adj-rib-in query returned done")
	return nil
}

func plugin01ReplaySetup(ctx context.Context, plugin *sdk.Plugin, peers int, source, route string, attempts int) error {
	if !plugin01WaitPeers(ctx, plugin, peers, attempts) {
		return fmt.Errorf("%d peers did not establish", peers)
	}
	if !plugin01WaitCounter(ctx, plugin, source, "eor-sent", 1, attempts/2) {
		return errors.New("ze never sent its initial-sync EOR to the source peer")
	}
	if _, _, err := plugin.UpdateRoute(ctx, source, route); err != nil {
		return err
	}
	if err := plugin01Quiesce(ctx, plugin); err != nil {
		return err
	}
	if !plugin01TotalRoutes(ctx, plugin, attempts/2) {
		return errors.New("adj-rib-in stored no route from the source peer")
	}
	return nil
}

func plugin01ReplayOne(ctx context.Context, plugin *sdk.Plugin, peer string) error {
	data, err := plugin01RequireDone(ctx, plugin, "request bgp adj-rib-in replay peer "+peer+" 0")
	if err != nil {
		return err
	}
	replayed := plugin01Number(data["replayed"])
	if replayed < 1 {
		return fmt.Errorf("replay to %s selected no route: %v", peer, data)
	}
	fmt.Fprintf(os.Stderr, "OK: replay to %s selected %.0f route(s)\n", peer, replayed)
	return nil
}

func plugin01ReplayAddPath(ctx context.Context, plugin *sdk.Plugin) error {
	if !plugin01WaitCounter(ctx, plugin, "dest-addpath", "connections-established", 1, 40) {
		return errors.New("ADD-PATH destination did not establish")
	}
	if !plugin01WaitCounter(ctx, plugin, "dest-plain", "connections-established", 1, 40) {
		return errors.New("plain destination did not establish")
	}
	destinations := []string{addrLoopbackSecond, addrLoopbackThird}
	// The API marker retains its ID too. It holds 1, so the live/replayed
	// source path takes 2 (ze never issues 0), distinct from the marker's 1.
	if err := plugin01ReplaySetup(ctx, plugin, 3, "source-peer",
		"update text origin igp nhop 1.1.1.1 nlri path-information 1 add 192.0.2.0/24", 40); err != nil {
		return err
	}
	for _, peer := range destinations {
		if !Poll(ctx, 20, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, peer) >= 1 }) {
			return fmt.Errorf("%s was never sent the live forward", peer)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: both destinations were sent the live forward")
	for _, peer := range destinations {
		if err := plugin01ReplayOne(ctx, plugin, peer); err != nil {
			return err
		}
	}
	for _, peer := range destinations {
		if !Poll(ctx, 24, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, peer) >= 2 }) {
			return fmt.Errorf("%s was never sent the relayed copy", peer)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: both destinations were sent the relayed copy")
	// The fourth peer's script expects ze's initial-sync End-of-RIB first. Its
	// session is Established while its option=await-file holds its own sends,
	// so ze sends that End-of-RIB before the collision scenario releases it,
	// and the daemon must not stop before it has.
	if !plugin01WaitCounter(ctx, plugin, "source-collision", "eor-sent", 1, 40) {
		return errors.New("ze never sent its initial-sync EOR to the collision source peer")
	}
	return nil
}

func plugin01ReplayOnPeerUp(ctx context.Context, plugin *sdk.Plugin) error {
	const destination = "127.0.0.2"
	if !plugin01WaitCounter(ctx, plugin, "dest-peer", "connections-established", 1, 32) {
		return errors.New("destination did not establish")
	}
	if err := plugin01ReplaySetup(ctx, plugin, 2, "source-peer",
		"update text origin igp nhop 1.1.1.1 nlri add 192.0.2.0/24", 32); err != nil {
		return err
	}
	if !Poll(ctx, 16, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, destination) >= 1 }) {
		return errors.New("dest peer was never sent the live forward")
	}
	fmt.Fprintln(os.Stderr, "OK: dest was sent the live forward")
	if err := plugin01ReplayOne(ctx, plugin, destination); err != nil {
		return err
	}
	if !Poll(ctx, 20, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, destination) >= 2 }) {
		return errors.New("dest peer was never sent the relayed copy")
	}
	fmt.Fprintln(os.Stderr, "OK: dest was sent the relayed copy")
	return nil
}

func plugin01ReplayRFC2545(ctx context.Context, plugin *sdk.Plugin) error {
	const source, destination = "2001:db8::1", "2001:db8::2"
	if err := plugin01ReplaySetup(ctx, plugin, 2, source,
		"update text origin igp nhop 2001:db8:ffff::1 mp ipv6/unicast add 2001:db8:ffff::/48", 40); err != nil {
		return err
	}
	if !Poll(ctx, 20, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, destination) >= 1 }) {
		return errors.New("destination was never sent the live forward")
	}
	fmt.Fprintln(os.Stderr, "OK: the destination was sent the live forward")
	if err := plugin01ReplayOne(ctx, plugin, destination); err != nil {
		return err
	}
	if !Poll(ctx, 24, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, destination) >= 2 }) {
		return errors.New("destination was never sent the relayed copy")
	}
	fmt.Fprintln(os.Stderr, "OK: the destination was sent the relayed copy")
	// The namespace fixture owns shutdown after the recipient has read both
	// exact wire copies. Sent counters alone do not fence those TCP reads.
	<-ctx.Done()
	return nil
}

func plugin01ReplayUnownedPeer(ctx context.Context, plugin *sdk.Plugin) error {
	const source, destination = "127.0.0.1", "127.0.0.2"
	if !plugin01WaitPeers(ctx, plugin, 2, 32) {
		return errors.New("both peers did not establish")
	}
	if !plugin01WaitCounter(ctx, plugin, "source-peer", "eor-sent", 1, 20) {
		return errors.New("ze never sent its initial-sync EOR to the source peer")
	}
	if !plugin01WaitCounter(ctx, plugin, "dest-peer", "eor-sent", 1, 20) {
		return errors.New("ze never sent its initial-sync EOR to the destination peer")
	}
	if _, _, err := plugin.UpdateRoute(ctx, source, "update text origin igp nhop 1.1.1.1 nlri add 192.0.2.0/24"); err != nil {
		return err
	}
	if err := plugin01Quiesce(ctx, plugin); err != nil {
		return err
	}
	if !plugin01TotalRoutes(ctx, plugin, 20) {
		return errors.New("adj-rib-in stored no route from the source peer")
	}
	fmt.Fprintln(os.Stderr, "OK: the source route is stored")
	sessions := plugin01PeerCounter(ctx, plugin, destination, "connections-established")
	if sessions != 1 {
		return fmt.Errorf("expected the first destination session before the marker, got %v", sessions)
	}
	if _, _, err := plugin.UpdateRoute(ctx, destination, "update text origin igp nhop 2.2.2.2 nlri add 203.0.113.0/24"); err != nil {
		return err
	}
	if err := plugin01Quiesce(ctx, plugin); err != nil {
		return err
	}
	if !Poll(ctx, 20, plugin01PollDelay, func() bool { return plugin01RouteUpdates(ctx, plugin, destination) >= 1 }) {
		return errors.New("observer marker never reached the dest peer")
	}
	// The reactor replays standing direct origins when a peer reconnects.
	// The first connection therefore closes only after the peer reads this
	// withdrawal, leaving the stored source route as the only replay candidate.
	if _, _, err := plugin.UpdateRoute(ctx, destination, "update text nlri del 203.0.113.0/24"); err != nil {
		return fmt.Errorf("withdraw destination marker: %w", err)
	}
	if err := plugin01Quiesce(ctx, plugin); err != nil {
		return err
	}
	if !Poll(ctx, 60, plugin01PollDelay, func() bool {
		return plugin01PeerCounter(ctx, plugin, destination, "connections-established") > sessions
	}) {
		return errors.New("dest peer never established a second session")
	}
	fmt.Fprintln(os.Stderr, "OK: dest established its second session")
	// ClearStats resets the UPDATE counters on teardown. The peer writes
	// this receipt only after checking every byte on the second connection.
	if !plugin01WaitForFile(ctx, "replay.received") {
		return errors.New("destination did not confirm the stored route on the second connection")
	}
	fmt.Fprintln(os.Stderr, "OK: dest was replayed the stored route")
	return nil
}
