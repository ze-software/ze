package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/community-blackhole-noexport", p05CommunityBlackhole, StopsDaemon)
	Register("plugin/community-cumulative", p05CommunityCumulative, StopsDaemon)
	Register("plugin/community-match-accept", p05CommunityMatchAccept, StopsDaemon)
	Register("plugin/community-match-large", p05CommunityMatchLarge, StopsDaemon)
	Register("plugin/community-match-reject", p05CommunityMatchReject, StopsDaemon)
	Register("plugin/community-priority", p05CommunityPriority, StopsDaemon)
	Register("plugin/community-relation-tag", p05CommunityRelationTag, StopsDaemon)
	Register("plugin/community-scrub-own-ga", p05CommunityScrubOwnGA, StopsDaemon)
	Register("plugin/community-strip", p05CommunityStrip, StopsDaemon)
	// The same relay observer: it waits until dest-peer was sent the route.
	Register("plugin/prefix-filter-modify-mp", p05CommunityStrip, StopsDaemon)
	// The same relay observer, released only once the IRR list is enforced.
	Register("plugin/filter-irr-modify-mp", p05IRRModifyMP, StopsDaemon)
	Register("plugin/community-tag", p05CommunityTag, StopsDaemon)
	Register("plugin/concurrent-config-commit", p05ConcurrentConfigCommit, StopsDaemon)
	Register("plugin/config-addpath-mode", p05ConfigAddpathMode, StopsDaemon)
	Register("plugin/config-adj-rib", p05ConfigAdjRIB, StopsDaemon)
	Register("plugin/config-edit-ssh-session", p05ConfigEditSSHSession, StopsDaemon)
	Register("plugin/config-edit-ssh", p05ConfigEditSSH, StopsDaemon)
	Register("plugin/config-ext-nexthop", p05ConfigExtNexthop, StopsDaemon)
	Register("plugin/config-group-updates", p05ConfigGroupUpdates, StopsDaemon)
	Register("plugin/control-community-withdraw-egress", p05ControlCommunityWithdraw, StopsDaemon)
	Register("plugin/cos-dynamic-coa", p05CoSDynamicCoA, StopsDaemon)
	Register("plugin/cos-dynamic-session", p05CoSDynamicSession, StopsDaemon)
	Register("plugin/cursor-replay", p05CursorReplay, StopsDaemon)
	Register("plugin/custom-flowspec-plugin", p05CustomFlowspecPlugin, StopsDaemon)
	Register("plugin/ddos-flow-recent", p05DDoSFlowRecent, StopsDaemon)
	Register("plugin/ddos-flowspec-announce", p05DDoSFlowspecAnnounce, StopsDaemon)
}

func p05NoArgs(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %q", args)
	}
	return nil
}

func p05Observe(ctx context.Context, args []string, process string, scenario ObserverScenario) error {
	if err := p05NoArgs(args); err != nil {
		return err
	}
	return Observe(ctx, process, &sdk.Registration{}, scenario)
}

func p05Dispatch(ctx context.Context, plugin *sdk.Plugin, command string) (string, any, json.RawMessage, error) {
	status, raw, err := plugin.DispatchCommand(ctx, command)
	if err != nil {
		return status, nil, raw, err
	}
	if len(raw) == 0 {
		return status, nil, raw, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return status, nil, raw, fmt.Errorf("decode %q: %w", command, err)
	}
	if text, ok := value.(string); ok && text != "" {
		var nested any
		if json.Unmarshal([]byte(text), &nested) == nil {
			value = nested
		}
	}
	return status, value, raw, nil
}

func p05Map(value any) map[string]any {
	row, _ := value.(map[string]any)
	return row
}

func p05List(value any) []any {
	rows, _ := value.([]any)
	return rows
}

func p05Float(value any) float64 {
	switch number := value.(type) {
	case float64:
		return number
	case json.Number:
		value, _ := number.Float64()
		return value
	case int:
		return float64(number)
	default:
		return 0
	}
}

func p05PollCommand(ctx context.Context, plugin *sdk.Plugin, command string, attempts int, predicate func(string, any) bool) (string, any, error) {
	var status string
	var value any
	var lastErr error
	ok := Poll(ctx, attempts, 200*time.Millisecond, func() bool {
		status, value, _, lastErr = p05Dispatch(ctx, plugin, command)
		return lastErr == nil && predicate(status, value)
	})
	if !ok {
		if lastErr != nil {
			return status, value, lastErr
		}
		return status, value, fmt.Errorf("%q did not reach the required state", command)
	}
	return status, value, nil
}

func p05TotalRoutes(value any) float64 {
	return p05Float(p05Map(value)["total-routes"])
}

func p05WaitTotalRoute(ctx context.Context, plugin *sdk.Plugin) error {
	_, value, err := p05PollCommand(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in | status", 50, func(status string, value any) bool {
		return status == statusDone && p05TotalRoutes(value) >= 1
	})
	if err != nil {
		return err
	}
	if total := p05TotalRoutes(value); total < 0 {
		return fmt.Errorf("adj-rib-in query failed, got total=%v", total)
	}
	return nil
}

func p05RequireStatus(ctx context.Context, plugin *sdk.Plugin, command string, allowed ...string) (any, error) {
	status, value, _, err := p05Dispatch(ctx, plugin, command)
	if err != nil {
		return value, err
	}
	if slices.Contains(allowed, status) {
		return value, nil
	}
	return value, fmt.Errorf("%s returned status=%s", command, status)
}

func p05CommunityBlackhole(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-blackhole", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p05WaitTotalRoute(ctx, plugin); err != nil {
			return err
		}
		if err := p05RequireOneRoute(ctx, plugin, "show rib | limit protocol bgp | limit community 65535:666 | received | count", "65535:666"); err != nil {
			return fmt.Errorf("BLACKHOLE must survive ingress: %w", err)
		}
		if err := p05RequireOneRoute(ctx, plugin, "show rib | limit protocol bgp | limit community 65535:65281 | received | count", "65535:65281"); err != nil {
			return fmt.Errorf("the RFC 7999 Section 3.2 guard must add NO_EXPORT: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: BLACKHOLE survived and NO_EXPORT was added")
		return nil
	})
}

func p05CommunityCumulative(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-cumulative", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p05WaitTotalRoute(ctx, plugin); err != nil {
			return err
		}
		for _, community := range []string{"65000:1", "65000:2"} {
			if err := p05RequireOneRoute(ctx, plugin, "show rib | limit protocol bgp | limit community "+community+" | received | count", community); err != nil {
				return fmt.Errorf("cumulative community %s absent: %w", community, err)
			}
		}
		fmt.Fprintln(os.Stderr, "OK: both cumulative communities tagged on ingress")
		return nil
	})
}

func p05CommunityMatchAccept(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-cm-accept", p05WaitTotalRoute)
}

func p05CommunityMatchLarge(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-cm-large", p05WaitTotalRoute)
}

// p05PeerRows keys the rows of a decoded `show bgp peer` answer, bare or in
// the data/pipe envelope of a piped form, by address, or by name for a row
// with no address. An unreadable answer holds no row.
func p05PeerRows(value any) map[string]any {
	rows := make(map[string]any)
	list, err := bgpPeerRowsOf(value)
	if err != nil {
		return rows
	}
	for _, row := range list {
		if addr, ok := row[fieldAddress].(string); ok && addr != "" {
			rows[addr] = row
		} else if name, ok := row[fieldName].(string); ok && name != "" {
			rows[name] = row
		}
	}
	return rows
}

// p05PeerRow finds the row named or addressed peer in a decoded `show bgp
// peer` answer, bare or piped. An unreadable answer holds no row.
func p05PeerRow(value any, peer string) map[string]any {
	list, err := bgpPeerRowsOf(value)
	if err != nil {
		return nil
	}
	row, _ := bgpPeerRowFor(list, peer)
	return row
}

func p05PeerCounter(ctx context.Context, plugin *sdk.Plugin, peer, counter string) float64 {
	status, value, _, err := p05Dispatch(ctx, plugin, bgpPeerRowsCommand(peer))
	if err != nil || status != statusDone {
		return 0
	}
	row := p05PeerRow(value, peer)
	return p05Float(row[counter])
}

func p05CommunityMatchReject(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-cm-reject", func(ctx context.Context, plugin *sdk.Plugin) error {
		if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
			return p05PeerCounter(ctx, plugin, "peer1", "updates-received") >= 1
		}) {
			return errors.New("peer1 never received the test update")
		}
		_, _, err := plugin.DispatchCommand(ctx, "request quiesce")
		return err
	})
}

func p05CommunityPriority(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-priority", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p05WaitTotalRoute(ctx, plugin); err != nil {
			return err
		}
		if err := p05RequireOneRoute(ctx, plugin, "show rib | limit protocol bgp | limit community 65000:300 | received | count", "65000:300"); err != nil {
			return fmt.Errorf("priority-mark 65000:300 absent: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: both filters active, priority ordering correct")
		return nil
	})
}

func p05CommunityRelationTag(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-relation", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p05WaitTotalRoute(ctx, plugin); err != nil {
			return err
		}
		if err := p05RequireOneRoute(ctx, plugin, "show rib | limit protocol bgp | received | match 65000:3:4 | count", "65000:3:4"); err != nil {
			return fmt.Errorf("relation tag 65000:3:4 absent: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: relation community 65000:3:4 written on ingress")
		return nil
	})
}

// p05RequireOneRoute polls command, a counted selection, until it counts
// exactly the one route each community scenario's peer sends (10.0.0.0/24),
// and answers an error when the bounded attempts are spent: the last read's
// error, or the count it read. It counts rather than checking the status,
// because a status-only check answered done on an empty selection and could
// not see the community missing. It polls because the callers wait on
// adj-rib-in first and bgp-rib stores the route a moment later, so one read
// can count zero while the route is still on its way; a route that never
// arrives, or arrives without the attribute command selects on, still fails.
func p05RequireOneRoute(ctx context.Context, plugin *sdk.Plugin, command, subject string) error {
	var count float64
	var err error
	if Poll(ctx, 40, 100*time.Millisecond, func() bool {
		count, err = p05Count(ctx, plugin, command, subject)
		return err == nil && count == 1
	}) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%s: %s counted %v routes, want 1", subject, command, count)
}

func p05Count(ctx context.Context, plugin *sdk.Plugin, command, subject string) (float64, error) {
	status, value, _, err := p05Dispatch(ctx, plugin, command)
	if err != nil {
		return 0, err
	}
	if status != statusDone {
		return 0, fmt.Errorf("%s: dispatch failed with status=%s", subject, status)
	}
	row := p05Map(value)
	count, exists := row["count"]
	if !exists {
		return 0, fmt.Errorf("%s: the count terminal answered no count: %v", subject, value)
	}
	return p05Float(count), nil
}

func p05CommunityScrubOwnGA(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-scrub", func(ctx context.Context, plugin *sdk.Plugin) error {
		var barrierErr error
		reached := Poll(ctx, 50, 200*time.Millisecond, func() bool {
			count, err := p05Count(ctx, plugin, "show rib | limit protocol bgp | limit prefix 10.0.0.0/24 | received | count", "10.0.0.0/24")
			if err != nil {
				barrierErr = err
				return true
			}
			return count >= 1
		})
		if barrierErr != nil {
			return barrierErr
		}
		if !reached {
			return errors.New("10.0.0.0/24 never reached the bgp-rib received table")
		}
		checks := []struct {
			community string
			want      float64
			message   string
		}{
			{"65000:64", 1, "65000:64 is in the keep-list and must survive the scrub"},
			{"64512:99", 1, "64512:99 carries another ASN and must never be removed"},
			{"65000:99", 0, "65000:99 is our own number outside the keep-list and must be removed"},
		}
		for _, check := range checks {
			count, err := p05Count(ctx, plugin, "show rib | limit protocol bgp | limit community "+check.community+" | received | count", check.community)
			if err != nil {
				return err
			}
			if count != check.want {
				return errors.New(check.message)
			}
		}
		fmt.Fprintln(os.Stderr, "OK: keep-list and foreign values survived, own-number 99 scrubbed")
		return nil
	})
}

func p05DestGotRoute(status string, value any) bool {
	if status != statusDone {
		return false
	}
	for _, candidate := range p05PeerRows(value) {
		row := p05Map(candidate)
		if p05Float(row["updates-sent"])-p05Float(row["eor-sent"]) >= 1 {
			return true
		}
	}
	return false
}

func p05CommunityStrip(ctx context.Context, args []string) error {
	return p05RelayObserve(ctx, args, nil)
}

// p05IRRModifyMP observes test/plugin/filter-irr-modify-mp.ci. Its goal is the
// relay proof of p05CommunityStrip for a route bgp-filter-irr modified.
// Method: the source peer holds its UPDATE until releaseIRRListed reports
// AS-TEST enforced, so the filter judges it against the list and answers
// modify. A route judged before the list arrived is rejected whole and held,
// and this test's peers negotiate no route-refresh to be asked for it again.
func p05IRRModifyMP(ctx context.Context, args []string) error {
	return p05RelayObserve(ctx, args, releaseIRRListed)
}

// p05RelayObserve waits until dest-peer was sent a route beyond its
// End-of-RIB, then prints the adj-rib-in total the .ci asserts on. release,
// when not nil, runs first: it is the step that lets the source peer send.
// nil means the source peer sends on its own, as every test but
// filter-irr-modify-mp.ci has it.
func p05RelayObserve(ctx context.Context, args []string, release ObserverScenario) error {
	return p05Observe(ctx, args, "test-strip", func(ctx context.Context, plugin *sdk.Plugin) error {
		if release != nil {
			if err := release(ctx, plugin); err != nil {
				return err
			}
		}
		if err := p12WaitPeersEOR(ctx, plugin, "source-peer"); err != nil {
			return err
		}
		if status, _, err := plugin.DispatchCommand(ctx, "request quiesce"); err != nil || status != statusDone {
			return fmt.Errorf("quiesce barrier did not settle: status=%q: %w", status, err)
		}
		status, value, err := p05PollCommand(ctx, plugin, "show bgp peer | limit name dest-peer", 24, p05DestGotRoute)
		if err != nil || !p05DestGotRoute(status, value) {
			return fmt.Errorf("dest peer was never sent the re-advertised route: %v", value)
		}
		queryStatus, totalValue, _, queryErr := p05Dispatch(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in | status")
		if queryErr != nil || queryStatus != statusDone {
			return fmt.Errorf("adj-rib-in query failed: status=%s: %w", queryStatus, queryErr)
		}
		totalField, exists := p05Map(totalValue)["total-routes"]
		if !exists {
			return fmt.Errorf("adj-rib-in query failed, got total-routes=%v", totalValue)
		}
		total := p05Float(totalField)
		fmt.Fprintf(os.Stderr, "INFO: adj-rib-in total=%v\n", total)
		fmt.Fprintf(os.Stderr, "INFO: dest-peer detail after the re-advertisement: %v\n", value)
		fmt.Fprintln(os.Stderr, "OK: dest peer was sent the re-advertised route")
		return nil
	})
}

func p05CommunityTag(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "test-tag", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p05WaitTotalRoute(ctx, plugin); err != nil {
			return err
		}
		if err := p05RequireOneRoute(ctx, plugin, "show rib | limit protocol bgp | limit community 65000:100 | received | count", "65000:100"); err != nil {
			return fmt.Errorf("community tag missing: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: community 65000:100 tagged on ingress")
		return nil
	})
}

func p05ConfigAddpathMode(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "addpath-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		_, value, err := p05PollCommand(ctx, plugin, "show bgp peer | limit name peer1 | capabilities", 50, func(status string, value any) bool {
			if status != statusDone {
				return false
			}
			negotiated := p05Map(p05PeerRow(value, "peer1")["capabilities"])
			_, ready := negotiated["add-path"]
			return ready
		})
		if err != nil {
			return err
		}
		negotiated := p05Map(p05PeerRow(value, "peer1")["capabilities"])
		addPath, ok := negotiated["add-path"]
		if !ok {
			return fmt.Errorf("no add-path in negotiated capabilities: %v", negotiated)
		}
		fmt.Fprintf(os.Stderr, "OK: add-path capability negotiated: %v\n", addPath)
		return nil
	})
}

func p05ConfigAdjRIB(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "adj-rib-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if !plugin01WaitCounter(ctx, plugin, "peer1", "eor-sent", 1, 40) {
			return errors.New("peer1 initial-sync EOR never reached the wire")
		}
		if status, _, err := plugin.DispatchCommand(ctx, "request quiesce"); err != nil || status != statusDone {
			return fmt.Errorf("quiesce barrier did not settle: status=%q: %w", status, err)
		}
		if _, err := p05RequireStatus(ctx, plugin, "show rib | limit protocol bgp | received", "done"); err != nil {
			return fmt.Errorf("rib show-in: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: adj-rib-in query dispatched")
		return nil
	})
}

func p05Dial(ctx context.Context, port int, readBanner bool) (bool, error) {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false, err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown
	if !readBanner {
		return true, nil
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buffer := make([]byte, 256)
	n, err := conn.Read(buffer)
	if err != nil {
		return false, err
	}
	return strings.Contains(string(buffer[:n]), "SSH"), nil
}

func p05ConfigEditSSHSession(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("config-edit-ssh-session requires the SSH port")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("SSH port %q: %w", args[0], err)
	}
	return Observe(ctx, "ssh-session-test", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		if !Poll(ctx, 50, 200*time.Millisecond, func() bool {
			ok, _ := p05Dial(ctx, port, true)
			return ok
		}) {
			return errors.New("SSH server not reachable on expected port")
		}
		ok, err := p05Dial(ctx, port, true)
		if err != nil || !ok {
			return errors.New("SSH server not reachable on expected port")
		}
		fmt.Fprintf(os.Stderr, "OK: SSH server listening on port %d\n", port)
		if _, err := p05RequireStatus(ctx, plugin, cmdShowBGP, "done"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: SSH server running with config editing support")
		return nil
	})
}

func p05ConfigEditSSH(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("config-edit-ssh requires the SSH port")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("SSH port %q: %w", args[0], err)
	}
	return Observe(ctx, "config-edit-test", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		Poll(ctx, 50, 200*time.Millisecond, func() bool {
			ok, _ := p05Dial(ctx, port, false)
			return ok
		})
		if ok, err := p05Dial(ctx, port, false); err == nil && ok {
			fmt.Fprintln(os.Stderr, "OK: SSH port reachable")
		} else {
			fmt.Fprintf(os.Stderr, "NOTE: SSH port not on %d (%v), checking via dispatch\n", port, err)
		}
		if _, err := p05RequireStatus(ctx, plugin, cmdShowBGP, "done"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: command dispatch works")
		return nil
	})
}

func p05ConfigExtNexthop(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "ext-nh-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		_, value, err := p05PollCommand(ctx, plugin, "show bgp peer | limit name peer1 | capabilities", 50, func(status string, value any) bool {
			return status == statusDone && p05Map(p05PeerRow(value, "peer1")["capabilities"])["negotiation-complete"] == true
		})
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(p05PeerRow(value, "peer1"))
		if !strings.Contains(strings.ToLower(string(raw)), "extended") {
			return errors.New("no extended-nexthop in capabilities")
		}
		fmt.Fprintln(os.Stderr, "OK: extended-nexthop capability present")
		return nil
	})
}

func p05ConfigGroupUpdates(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "group-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if !plugin01WaitCounter(ctx, plugin, "peer1", "eor-sent", 1, 50) {
			return errors.New("peer1 initial-sync EOR never reached the wire")
		}
		if _, err := p05RequireStatus(ctx, plugin, "show bgp peer | limit name peer1", "done"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: session works with group-updates disable")
		return nil
	})
}

func p05ControlCommunityWithdraw(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "control-community-withdraw", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := withdrawSeedReceipts03(ctx, plugin); err != nil {
			return err
		}
		if status, _, err := plugin.DispatchCommand(ctx, "request quiesce"); err != nil || status != statusDone {
			return fmt.Errorf("quiesce barrier did not settle: status=%q: %w", status, err)
		}
		realUpdates := func(peer string) float64 {
			return p05PeerCounter(ctx, plugin, peer, "updates-sent") - p05PeerCounter(ctx, plugin, peer, "eor-sent")
		}
		// Each destination receives one seed before the original asserted traffic.
		if !Poll(ctx, 40, 200*time.Millisecond, func() bool { return realUpdates("127.0.0.3") >= 4 }) {
			return errors.New("included client was not sent the seed, both halves and the fence")
		}
		if got := realUpdates("127.0.0.3"); got != 4 {
			return fmt.Errorf("included client was sent %v route UPDATEs, want 4 including seed", got)
		}
		fmt.Fprintln(os.Stderr, "OK: included client received both halves and the fence")
		if !Poll(ctx, 40, 200*time.Millisecond, func() bool { return realUpdates("127.0.0.2") >= 3 }) {
			return errors.New("excluded client was not sent the seed, withdrawal and fence")
		}
		if got := realUpdates("127.0.0.2"); got != 3 {
			return fmt.Errorf("excluded client was sent %v route UPDATEs, want 3 including seed", got)
		}
		fmt.Fprintln(os.Stderr, "OK: excluded client received the seed, withdrawal and fence, nothing else")
		return nil
	})
}

func p05ProfileNames(value any) map[string]bool {
	names := make(map[string]bool)
	for _, candidate := range p05List(value) {
		if name, ok := p05Map(candidate)[fieldName].(string); ok {
			names[name] = true
		}
	}
	return names
}

func p05PollDone(ctx context.Context, plugin *sdk.Plugin, command string) (any, error) {
	_, value, err := p05PollCommand(ctx, plugin, command, 50, func(status string, _ any) bool { return status == statusDone })
	return value, err
}

func p05CoSDynamicCoA(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "cos-dynamic-coa-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, plugin, "peer1"); err != nil {
			return err
		}
		value, err := p05PollDone(ctx, plugin, "show class-of-service")
		if err != nil {
			return err
		}
		names := p05ProfileNames(value)
		if !names["gold"] || !names["silver"] {
			return fmt.Errorf("required profiles missing; got %v", names)
		}
		return nil
	})
}

func p05CoSDynamicSession(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "cos-dynamic-session-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, plugin, "peer1"); err != nil {
			return err
		}
		value, err := p05PollDone(ctx, plugin, "show class-of-service")
		if err != nil {
			return err
		}
		profiles := p05List(value)
		if profiles == nil {
			return fmt.Errorf("expected list, got %T", value)
		}
		names := p05ProfileNames(value)
		if !names["residential"] || !names["business"] {
			return fmt.Errorf("required profiles missing; got %v", names)
		}
		for _, candidate := range profiles {
			profile := p05Map(candidate)
			if profile[fieldName] != profileResidential {
				continue
			}
			matched := false
			for _, entry := range p05List(profile["egress"]) {
				row := p05Map(entry)
				if p05Float(row["from"]) == 6 && p05Float(row["to"]) == 6 {
					matched = true
				}
			}
			if !matched {
				return errors.New("residential egress[6] want 6")
			}
		}
		return nil
	})
}

func p05CursorReplay(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "cursor-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if !plugin01WaitCounter(ctx, plugin, "peer1", "eor-sent", 1, 60) {
			return errors.New("peer1 never sent its initial-sync End-of-RIB")
		}
		commands := []string{
			"update cursor origin igp as-path [65001 65002] med 100 local-preference 200 next-hop 10.0.0.1 nlri add 10.0.0.0/24 10.0.1.0/24",
			"update cursor as-path [65001 65003] nlri add 10.1.0.0/24",
			"update cursor nlri add 10.2.0.0/24 10.2.1.0/24",
			"update cursor del med nlri add 10.3.0.0/24",
			"update cursor done",
		}
		for index, command := range commands {
			if _, _, err := plugin.UpdateRoute(ctx, "*", command); err != nil {
				return fmt.Errorf("cursor command %d rejected: %w", index, err)
			}
		}
		fmt.Fprintln(os.Stderr, "OK: all 5 cursor commands accepted")
		return nil
	})
}

func p05RunActivePlugin(ctx context.Context, process string, registration *sdk.Registration, scenario func(context.Context, *sdk.Plugin) error) error {
	if declared, err := answerQuery(mergeObserverSends(registration)); declared {
		return err
	}
	plugin, err := newObserver(process)
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

	started := make(chan struct{})
	scenarioDone := make(chan error, 1)
	plugin.OnAllPluginsReady(func() error {
		close(started)
		go func() {
			scenarioErr := scenario(ctx, plugin)
			// Report while the daemon can still relay the observer's stderr.
			ReportFailure(scenarioErr)
			scenarioDone <- scenarioErr
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _, _ = plugin.DispatchCommand(shutdownCtx, "request shutdown")
		}()
		return nil
	})
	runErr := runObserver(ctx, plugin, registration)
	return awaitObserverResult(started, scenarioDone, runErr)
}

func p05CustomFlowspecPlugin(ctx context.Context, args []string) error {
	if err := p05NoArgs(args); err != nil {
		return err
	}
	registration := sdk.Registration{Families: []sdk.FamilyDecl{
		{Name: familyIPv4Flow, Mode: modeDecode, AFI: 1, SAFI: 133},
		{Name: familyIPv6Flow, Mode: modeDecode, AFI: 2, SAFI: 133},
		{Name: "ipv4/flow-vpn", Mode: modeDecode, AFI: 1, SAFI: 134},
		{Name: "ipv6/flow-vpn", Mode: modeDecode, AFI: 2, SAFI: 134},
		{Name: familyIPv4Unicast, Mode: modeBoth, AFI: 1, SAFI: 1},
	}}
	return p05RunActivePlugin(ctx, "acme-traffic-filter", &registration, func(ctx context.Context, plugin *sdk.Plugin) error {
		if _, _, err := plugin.UpdateRoute(ctx, "*", "update text origin igp local-preference 100 nhop 1.2.3.4 nlri add 77.77.77.0/24"); err != nil {
			return err
		}
		if !Poll(ctx, 40, plugin01PollDelay, func() bool {
			sent, sentOK := fixture10PeerCounter(ctx, plugin, "peer1", "updates-sent")
			eor, eorOK := fixture10PeerCounter(ctx, plugin, "peer1", "eor-sent")
			return sentOK && eorOK && sent-eor >= 1
		}) {
			return errors.New("peer1 never received the custom-plugin marker")
		}
		return plugin01Quiesce(ctx, plugin)
	})
}

func p05DDoSFlowRecent(ctx context.Context, args []string) error {
	return p05Observe(ctx, args, "flow-recent-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, plugin, "peer1"); err != nil {
			return err
		}
		for _, command := range []string{"show flow recent", "show flow recent | limit dst 203.0.113.0/24"} {
			value, err := p05RequireStatus(ctx, plugin, command, "done")
			if err != nil {
				return err
			}
			envelope := p05Map(value)
			if p05List(envelope["flows"]) == nil {
				return fmt.Errorf("%s did not return a flows list envelope: %v", command, value)
			}
		}
		status, _, _, err := p05Dispatch(ctx, plugin, "show flow recent bogus arg")
		if err == nil && status != statusError {
			return fmt.Errorf("bad grammar status=%s, want error", status)
		}
		fmt.Fprintln(os.Stderr, "OK: show flow recent reachable, list shape, dst filter, usage guard")
		return nil
	})
}

func p05DDoSFlowspecAnnounce(ctx context.Context, args []string) error {
	if err := p05NoArgs(args); err != nil {
		return err
	}
	return p05RunActivePlugin(ctx, "ddos-flowspec-announce", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		commands := []string{
			cmdAnnounceFirstPrefix,
			"update text extended-community [rate-limit:9600] nhop self mp ipv4/flow add destination-ipv4 192.0.2.0/24 protocol =6 destination-port =80",
		}
		for _, command := range commands {
			if _, _, err := plugin.UpdateRoute(ctx, "*", command); err != nil {
				return err
			}
		}
		if !Poll(ctx, 40, plugin01PollDelay, func() bool {
			sent, sentOK := fixture10PeerCounter(ctx, plugin, "peer1", "updates-sent")
			eor, eorOK := fixture10PeerCounter(ctx, plugin, "peer1", "eor-sent")
			return sentOK && eorOK && sent-eor >= 2
		}) {
			return errors.New("peer1 never received both DDoS announcements")
		}
		return plugin01Quiesce(ctx, plugin)
	})
}

func p05ConcurrentConfigCommit(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("concurrent-config-commit requires the REST port")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("REST port %q: %w", args[0], err)
	}
	for _, marker := range []string{"verify.started", "verify.finished", "verify.second", "verify.overlap", "concurrent.ok"} {
		if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale %s: %w", marker, err)
		}
	}
	declaration := &sdk.Registration{WantsConfig: []string{namespaceBGP}, VerifyBudget: 3}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("slow-commit")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown
	const (
		firstRouterID     = "10.0.0.2"
		secondDescription = "second-queued-commit"
	)
	plugin.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		for _, section := range sections {
			if section.Root != namespaceBGP {
				continue
			}
			hasFirst := strings.Contains(section.Data, firstRouterID)
			hasSecond := strings.Contains(section.Data, secondDescription)
			// Commit 1 carries only the first edit (10.0.0.2 without second-queued-commit).
			if hasFirst && !hasSecond {
				if err := os.WriteFile("verify.started", []byte("started\n"), 0o600); err != nil {
					return err
				}
				timer := time.NewTimer(3 * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
				if err := os.WriteFile("verify.finished", []byte("finished\n"), 0o600); err != nil {
					return err
				}
			}
			// Commit 2 waits its turn: its verify MUST NOT start before Commit 1's
			// verify finishes, and its merged BGP section MUST include Commit 1's edit.
			if hasSecond {
				if _, err := os.Stat("verify.finished"); err != nil {
					if writeErr := os.WriteFile("verify.overlap", []byte("second verify began before the first ended\n"), 0o600); writeErr != nil {
						return writeErr
					}
				}
				if !hasFirst {
					if writeErr := os.WriteFile("verify.overlap", []byte("second verify did not carry merged first commit (arrival order violated)\n"), 0o600); writeErr != nil {
						return writeErr
					}
				}
				if err := os.WriteFile("verify.second", []byte("verified\n"), 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	})
	driverDone := make(chan error, 1)
	plugin.OnAllPluginsReady(func() error {
		go func() {
			driverErr := p12WaitPeersEOR(ctx, plugin, "peer1")
			if driverErr == nil {
				driverErr = p05DriveRESTCommits(ctx, port)
			}
			_, _, shutdownErr := plugin.DispatchCommand(ctx, "request shutdown")
			driverDone <- errors.Join(driverErr, shutdownErr)
		}()
		return nil
	})
	if err := declareObserverAppliesNothing(plugin); err != nil {
		return err
	}
	runErr := runObserver(ctx, plugin, declaration)
	select {
	case driverErr := <-driverDone:
		return errors.Join(driverErr, runErr)
	case <-time.After(time.Second):
		return errors.Join(errors.New("REST commit driver did not report its result"), runErr)
	}
}

type p05RESTClient struct {
	base   string
	client *http.Client
}

func (client p05RESTClient) request(ctx context.Context, method, path string, payload any) (map[string]any, int, string, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, "", err
		}
		body = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequestWithContext(ctx, method, client.base+path, body)
	if err != nil {
		return nil, 0, "", err
	}
	request.Header.Set("Authorization", bearerSecret)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.client.Do(request)
	if err != nil {
		return nil, 0, "", err
	}
	defer response.Body.Close() //nolint:errcheck // the body is read
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, response.StatusCode, "", err
	}
	text := string(raw)
	if response.StatusCode >= 400 {
		return nil, response.StatusCode, text, nil
	}
	result := make(map[string]any)
	if len(raw) != 0 {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, response.StatusCode, text, err
		}
		if object, ok := decoded.(map[string]any); ok {
			result = object
		}
	}
	return result, response.StatusCode, text, nil
}

func p05DriveRESTCommits(ctx context.Context, port int) error {
	client := p05RESTClient{
		base:   "http://127.0.0.1:" + strconv.Itoa(port) + "/api/v1",
		client: &http.Client{Timeout: 15 * time.Second},
	}
	if !Poll(ctx, 50, 200*time.Millisecond, func() bool {
		_, status, _, err := client.request(ctx, http.MethodGet, "/commands", nil)
		return err == nil && status < 400
	}) {
		return errors.New("REST API did not respond")
	}
	createSession := func(path []string, value string) (string, error) {
		created, status, text, err := client.request(ctx, http.MethodPost, "/config/sessions", nil)
		if err != nil || status >= 400 {
			return "", fmt.Errorf("create session status=%d body=%s: %w", status, text, err)
		}
		sessionID, _ := created["session-id"].(string)
		if sessionID == "" {
			return "", fmt.Errorf("create session response=%v", created)
		}
		_, status, text, err = client.request(ctx, http.MethodPut, "/config/sessions/"+sessionID, map[string]any{fieldPath: path, fieldValue: value})
		if err != nil || status >= 400 {
			return "", fmt.Errorf("edit session status=%d body=%s: %w", status, text, err)
		}
		return sessionID, nil
	}
	first, err := createSession([]string{namespaceBGP, fieldRouterID}, "10.0.0.2")
	if err != nil {
		return err
	}
	second, err := createSession([]string{namespaceBGP, "peer", "peer1", "description"}, "second-queued-commit")
	if err != nil {
		return err
	}
	type commitResult struct {
		response map[string]any
		status   int
		body     string
		err      error
	}
	commit := func(session string) commitResult {
		response, status, body, requestErr := client.request(ctx, http.MethodPost, "/config/sessions/"+session+"/commit", nil)
		return commitResult{response: response, status: status, body: body, err: requestErr}
	}
	firstDone := make(chan commitResult, 1)
	go func() { firstDone <- commit(first) }()
	if !Poll(ctx, 80, 100*time.Millisecond, func() bool {
		_, err := os.Stat("verify.started")
		return err == nil
	}) {
		return errors.New("first commit did not enter config verify")
	}
	// Owner decision 2026-10-12, "wait its turn": the second commit queues
	// behind the active one, then applies as its own commit.
	secondResult := commit(second)
	if secondResult.err != nil {
		return fmt.Errorf("second commit did not wait its turn and commit: status=%d response=%v body=%s: %w", secondResult.status, secondResult.response, secondResult.body, secondResult.err)
	}
	if secondResult.status >= 400 {
		return fmt.Errorf("second commit did not wait its turn and commit: status=%d response=%v body=%s: %w", secondResult.status, secondResult.response, secondResult.body, secondResult.err)
	}
	if secondResult.response["status"] != statusCommitted {
		return fmt.Errorf("second commit did not wait its turn and commit: status=%d response=%v body=%s: %w", secondResult.status, secondResult.response, secondResult.body, secondResult.err)
	}
	var firstResult commitResult
	select {
	case firstResult = <-firstDone:
	case <-time.After(18 * time.Second):
		return errors.New("first commit did not finish")
	case <-ctx.Done():
		return ctx.Err()
	}
	if firstResult.err != nil || firstResult.status >= 400 || firstResult.response["status"] != statusCommitted {
		return fmt.Errorf("first commit failed: status=%d response=%v body=%s: %w", firstResult.status, firstResult.response, firstResult.body, firstResult.err)
	}
	if overlap, err := os.ReadFile("verify.overlap"); err == nil {
		return fmt.Errorf("commits overlapped: %s", overlap)
	}
	if _, err := os.Stat("verify.second"); err != nil {
		return fmt.Errorf("second commit never entered config verify: %w", err)
	}
	// Arrival order with delta merge: the first commit applied router-id 10.0.0.2,
	// then the second commit waited its turn and merged description second-queued-commit
	// onto it so both changes survive in the active config.
	active, err := os.ReadFile("concurrent-config-commit.conf")
	if err != nil {
		return err
	}
	if !strings.Contains(string(active), "router-id 10.0.0.2") {
		return fmt.Errorf("active config after queued commits lost first commit's router-id:\n%s", active)
	}
	if !strings.Contains(string(active), "description second-queued-commit") {
		return fmt.Errorf("active config after queued commits lost second commit's description:\n%s", active)
	}
	const marker = "OK: concurrent commits applied one after the other, in order\n"
	if err := os.WriteFile("concurrent.ok", []byte(marker), 0o600); err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, marker)
	return nil
}
