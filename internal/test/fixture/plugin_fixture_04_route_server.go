package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func summaryFlat04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	_, value, err := pollCommand04(ctx, p, 40, "show bgp", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		peer := findPeer04(data)
		return status == statusDone && peer != nil && peer[fieldPeerState] == stateEstablished
	})
	if err != nil {
		return err
	}
	data, _ := value.(map[string]any)
	peer := findPeer04(data)
	if peer == nil {
		return fmt.Errorf("the peer never reached established: %v", data)
	}
	if peer[fieldPeerState] != stateEstablished {
		return fmt.Errorf("the peer never reached established: %v", data)
	}
	if _, ok := data["summary"]; ok {
		return fmt.Errorf("the summary envelope is back")
	}
	for _, key := range []string{fieldRouterID, fieldLocalAS, columnUptime, fieldPeersConfigured, fieldPeersEstablished} {
		if _, ok := data[key]; !ok {
			return fmt.Errorf("%s is not a top-level key", key)
		}
	}
	if _, ok := data["peers"].([]any); !ok {
		return fmt.Errorf("peers is %T, want a list beside the aggregates", data["peers"])
	}
	for _, key := range []string{fieldFamily, "peers-in-family"} {
		if _, ok := data[key]; ok {
			return fmt.Errorf("%s appeared without a family filter", key)
		}
	}
	// A family selection is a selection of peers, so it is made on `show bgp
	// peer`, which answers the selected rows as a list with no speaker figures.
	filtered, err := peerRowsInFamily04(ctx, p, familyIPv4Unicast)
	if err != nil {
		return err
	}
	if len(filtered) != 1 {
		return fmt.Errorf("show bgp peer | limit family %s = %v, want the one row of %s", familyIPv4Unicast, filtered, peerAddress04)
	}
	if filtered[0][fieldAddress] != peerAddress04 {
		return fmt.Errorf("show bgp peer | limit family %s = %v, want the one row of %s", familyIPv4Unicast, filtered, peerAddress04)
	}
	// family-negotiated is written only under `| limit family`, so it proves the
	// answer was scoped to the family, which the one peer's row alone cannot.
	if filtered[0][fieldFamilyNegotiated] != true {
		return fmt.Errorf("show bgp peer | limit family %s row has family-negotiated %v, want true: the answer is not scoped to the family", familyIPv4Unicast, filtered[0][fieldFamilyNegotiated])
	}
	// The figures only bare `show bgp` writes, over every peer
	// (buildBgpOverviewResponse). router-id and local-as are not among them: a
	// full peer row carries the BGP Identifier and the AS this speaker uses for
	// that session (addPeerDetailFields, addSummarySessionFields), which may
	// differ from peer to peer.
	for _, key := range []string{fieldPeersConfigured, fieldPeersEstablished, fieldPeersNotEstablished, fieldPeers} {
		if _, ok := filtered[0][key]; ok {
			return fmt.Errorf("speaker figure %s appeared in a peer row: %v", key, filtered[0])
		}
	}
	fmt.Fprintf(os.Stderr, "OK: flat summary payload verified\n")
	return nil
}

func summaryCounts04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	_, value, err := pollCommand04(ctx, p, 100, "show bgp", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		peer := findPeer04(data)
		return status == statusDone && peer != nil && number04(peer[fieldRoutesAccepted]) >= 1 && number04(peer["eor-sent"]) >= 1
	})
	if err != nil {
		return err
	}
	data, _ := value.(map[string]any)
	peer := findPeer04(data)
	if peer == nil {
		return errors.New("127.0.0.1 not in summary peers")
	}
	accepted, acceptedOK := peer[fieldRoutesAccepted]
	_, sentOK := peer["routes-sent"]
	if !acceptedOK {
		return fmt.Errorf("summary peer row missing route-count keys: %v", peer)
	}
	if !sentOK {
		return fmt.Errorf("summary peer row missing route-count keys: %v", peer)
	}
	if number04(accepted) < 1 {
		return fmt.Errorf("invalid accepted count: %v", accepted)
	}
	// routes-received is the peer session's count of the routes the peer holds
	// before import policy, written beside the RIB's routes-accepted.
	received, receivedOK := peer[fieldRoutesReceived]
	if !receivedOK {
		return fmt.Errorf("summary peer row missing routes-received: %v", peer)
	}
	if number04(received) < 1 {
		return fmt.Errorf("invalid received count: %v", received)
	}
	if _, ok := peer["routes-filtered"]; ok {
		return fmt.Errorf("routes-filtered present; Ze does not track filtered routes")
	}
	_, _, err = pollCommand04(ctx, p, 100, "show bgp", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		return status == statusDone && number04(findPeer04(data)[fieldRoutesAccepted]) >= 2
	})
	if err != nil {
		return err
	}
	if _, err := requireDone04(ctx, p, "request bgp rib inject 127.0.0.1 ipv6/unicast 2001:db8::/32 origin igp nexthop 2001:db8::1"); err != nil {
		return err
	}
	both, err := requireDone04(ctx, p, "show bgp")
	if err != nil {
		return err
	}
	v4Rows, err := peerRowsInFamily04(ctx, p, familyIPv4Unicast)
	if err != nil {
		return err
	}
	v4, _ := bgpPeerRowFor(v4Rows, peerAddress04)
	if number04(findPeer04(both)[fieldRoutesAccepted]) != 2 {
		return fmt.Errorf("all-family routes-accepted is not 2: %v", both)
	}
	if number04(v4[fieldRoutesAccepted]) != 1 {
		return fmt.Errorf("ipv4/unicast routes-accepted is not 1: %v", v4Rows)
	}
	// The one IPv4 route the peer sent over its session. The injected IPv6
	// route reached the RIB without passing the session, so it counts in
	// routes-accepted alone.
	if number04(v4[fieldRoutesReceived]) != 1 {
		return fmt.Errorf("ipv4/unicast routes-received is not 1: %v", v4Rows)
	}
	if number04(findPeer04(both)["accepted-prefixes"]) != 2 {
		return fmt.Errorf("distinct learned prefixes did not stay scoped after synthetic injection: all=%v ipv4=%v", both, v4)
	}
	if number04(v4["accepted-prefixes"]) != 1 {
		return fmt.Errorf("distinct learned prefixes did not stay scoped after synthetic injection: all=%v ipv4=%v", both, v4)
	}
	fmt.Fprintln(os.Stderr, "OK: summary route counts merged and family scoped")
	return nil
}

// rsObserver04 waits until the route server has replayed to every client, then
// shuts the daemon down. Each requiredSeries is a whole Prometheus exposition
// line, name, labels and value, that "show metrics values" MUST answer once the
// forwards were seen; the .ci then needs telemetry enabled.
func rsObserver04(expected int, prefix string, requireReplay bool, requiredSeries ...string) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("unexpected arguments: %v", args)
		}
		declaration := &sdk.Registration{
			Receives: bgpReceiveDecls([]string{eventUpdate}, nil),
		}
		if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
			return err
		}
		p, err := newObserver("fixture-rs-observer-04")
		if err != nil {
			return err
		}
		defer p.Close() //nolint:errcheck // fixture teardown
		events := make(chan string, expected+16)
		p.OnEvent(func(event string) error {
			var decoded map[string]any
			if json.Unmarshal([]byte(event), &decoded) != nil {
				return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
			}
			bgp, _ := decoded["bgp"].(map[string]any)
			message, _ := bgp["message"].(map[string]any)
			if message["direction"] != directionSent {
				return nil
			}
			if !requireReplay && prefix != "" && !strings.Contains(event, prefix) {
				return nil
			}
			select {
			case events <- event:
			default:
			}
			return nil
		})
		p.SetEventFormat("parsed")
		result := make(chan error, 1)
		started := make(chan struct{})
		p.OnAllPluginsReady(func() error {
			close(started)
			go func() {
				idleTimeout := WaitBudget(60, 30*time.Second)
				idleDeadline := time.Now().Add(idleTimeout)
				hardDeadline := time.Now().Add(idleTimeout * 8)
				needEOR := expected
				eorPeers := make(map[string]struct{}, needEOR)
				// Every peer but the source (conn=1) receives the forward, and
				// each test expects it on each of them: stopping after the
				// first would Cease the others before theirs is sent.
				needForward := 0
				if prefix != "" {
					needForward = expected - 1
				}
				forwardPeers := make(map[string]struct{}, needForward)
				forwardSeen := needForward == 0
				if !requireReplay {
					forwardSeen = false
					needEOR = 0
				}
				for (len(eorPeers) < needEOR || !forwardSeen) && ctx.Err() == nil {
					deadline := idleDeadline
					if hardDeadline.Before(deadline) {
						deadline = hardDeadline
					}
					remaining := time.Until(deadline)
					if remaining <= 0 {
						break
					}
					timer := time.NewTimer(remaining)
					select {
					case event := <-events:
						if !timer.Stop() {
							select {
							case <-timer.C:
							default:
							}
						}
						if !requireReplay {
							forwardSeen = true
							idleDeadline = time.Now().Add(idleTimeout)
							continue
						}
						var decoded map[string]any
						if json.Unmarshal([]byte(event), &decoded) != nil {
							continue
						}
						bgp, _ := decoded["bgp"].(map[string]any)
						update, _ := bgp["update"].(map[string]any)
						nlri, present := update["nlri"]
						emptyNLRI := !present || nlri == nil
						switch value := nlri.(type) {
						case []any:
							emptyNLRI = len(value) == 0
						case string:
							emptyNLRI = value == ""
						case map[string]any:
							emptyNLRI = len(value) == 0
						}
						address := sentToAddress04(bgp)
						if address == "" {
							continue
						}
						if emptyNLRI {
							before := len(eorPeers)
							eorPeers[address] = struct{}{}
							if len(eorPeers) != before {
								idleDeadline = time.Now().Add(idleTimeout)
							}
							continue
						}
						encoded, _ := json.Marshal(update)
						if !strings.Contains(string(encoded), prefix) {
							continue
						}
						before := len(forwardPeers)
						forwardPeers[address] = struct{}{}
						if len(forwardPeers) != before {
							idleDeadline = time.Now().Add(idleTimeout)
						}
						forwardSeen = len(forwardPeers) >= needForward
					case <-timer.C:
					case <-ctx.Done():
						if !timer.Stop() {
							select {
							case <-timer.C:
							default:
							}
						}
					}
				}
				var scenarioErr error
				if !requireReplay {
					if !forwardSeen {
						scenarioErr = fmt.Errorf("route server did not forward %q; inspect the source and receiver peer logs", prefix)
					}
					if scenarioErr == nil {
						scenarioErr = p12WaitPeersEOR(ctx, p, "source-peer")
					}
				}
				if requireReplay && (len(eorPeers) < needEOR || !forwardSeen) {
					scenarioErr = fmt.Errorf("route server did not replay (EOR peers=%d/%d, forward peers=%d/%d)", len(eorPeers), needEOR, len(forwardPeers), needForward)
				}
				if scenarioErr == nil && len(requiredSeries) > 0 {
					scenarioErr = requireSeries04(ctx, p, requiredSeries)
				}
				if scenarioErr == nil {
					// Sent events precede flush, so the final forward needs this barrier.
					scenarioErr = plugin01Quiesce(ctx, p)
				}
				ReportFailure(scenarioErr)
				result <- scenarioErr
				shutdownCtx, cancel := context.WithTimeout(context.Background(), WaitBudget(25, 15*time.Second))
				defer cancel()
				_, _, _ = p.DispatchCommand(shutdownCtx, "request shutdown")
			}()
			return nil
		})
		runErr := runObserver(ctx, p, declaration)
		return awaitObserverResult(started, result, runErr)
	}
}

// sentToAddress04 names the peer a sent UPDATE event went to, from
// `peer.remote.address` or, in the flat form, `peer.address`. It answers "" when
// the event names neither, and the caller then skips the event.
func sentToAddress04(bgp map[string]any) string {
	peer, _ := bgp["peer"].(map[string]any)
	remote, _ := peer["remote"].(map[string]any)
	address, _ := remote["address"].(string)
	if address != "" {
		return address
	}
	address, _ = peer["address"].(string)
	return address
}

// requireSeries04 answers an error naming every required exposition line that
// "show metrics values" does not hold, or nil when it holds them all. A counter
// stepped before the forward was queued is already in the answer when the sent
// event arrives, so one read decides.
func requireSeries04(ctx context.Context, p *sdk.Plugin, requiredSeries []string) error {
	data, err := requireDone04(ctx, p, "show metrics values")
	if err != nil {
		return err
	}
	text, _ := data["metrics"].(string)
	if text == "" {
		return errors.New("show metrics values answered no metrics: is telemetry prometheus enabled in the .ci config?")
	}
	lines := make(map[string]struct{})
	for line := range strings.SplitSeq(text, "\n") {
		lines[line] = struct{}{}
	}
	var missing []string
	for _, series := range requiredSeries {
		if _, ok := lines[series]; !ok {
			missing = append(missing, series)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("show metrics values lacks %q", missing)
	}
	return nil
}

// peerRowsInFamily04 answers the rows of `show bgp peer | limit family
// <family>`: the peers that negotiated the family, as a list.
func peerRowsInFamily04(ctx context.Context, p *sdk.Plugin, family string) ([]map[string]any, error) {
	command := cmdShowBGP + " | limit family " + family
	status, value, err := command04(ctx, p, command)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s", command, status)
	}
	rows, err := bgpPeerRowsOf(value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	return rows, nil
}
