package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// filterIRRListedMarker is the file releaseIRRListed writes once the filter
// enforces AS-TEST; the source peer of filter-irr.ci and of
// filter-irr-modify-mp.ci sends nothing until it exists.
const filterIRRListedMarker = "irr-listed"

// releaseIRRListed writes filterIRRListedMarker once the filter enforces
// AS-TEST. A first start stores nothing, so the filter enforces AS-TEST only
// once the irr plugin fetched and stored it and the filter read the stored
// copy on the owner's notice; an UPDATE judged before that is rejected and
// held by design (docs/architecture/bgp/filter-irr.md), and a peer that
// negotiates no route-refresh is never asked for it again. The peer holds its
// UPDATE until the marker exists (option=await-file).
func releaseIRRListed(ctx context.Context, p *sdk.Plugin) error {
	if err := awaitBGPIRRListed(ctx, p); err != nil {
		return err
	}
	if err := os.WriteFile(filterIRRListedMarker, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", filterIRRListedMarker, err)
	}
	return nil
}

// awaitBGPIRRListed polls `show bgp irr` until bgp-filter-irr reports AS-TEST
// enforced: status ok, which filter_irr showIRR answers only once apply
// installed a stored copy holding prefixes, under the lock that also publishes
// the evaluator's snapshot. Before that point the filter rejects every
// announcement it judges.
func awaitBGPIRRListed(ctx context.Context, p *sdk.Plugin) error {
	listed := until07(ctx, p, "show bgp irr", 50, 200*time.Millisecond, func(r commandResult07) bool {
		entry := irrBGPEntry(r)
		return entry != nil && entry["status"] == "ok"
	})
	if entry := irrBGPEntry(listed); entry == nil || entry["status"] != "ok" {
		return fmt.Errorf("show bgp irr never reported %s enforced: status=%s error=%w data=%s", irrTestASSet, listed.status, listed.err, text07(listed.data))
	}
	return nil
}

// filterIRRDecision07 observes test/plugin/filter-irr.ci. Its goal is to hold
// the daemon up until the IRR import filter has decided the one UPDATE the
// peer sends, and to check that decision kept 10.0.0.0/24 and dropped
// 192.168.0.0/24. Method: the reactor delivers a received UPDATE to an attached
// process only after the import chain accepted or modified it
// (reactor_notify.go, "Route rejected by filter; don't cache or dispatch"), so
// the update event IS the decision. The peer's updates-received counter is
// not: it counts the UPDATE before the chain runs, and an observer that
// returned on it stopped ze while the filter was still waiting for its first
// IRR resolution, which then failed with "bridge closed".
func filterIRRDecision07(ctx context.Context, _ []string) error {
	const name = "plugin/filter-irr"
	updates := make(chan string, 4)
	setup := func(p *sdk.Plugin) error {
		p.OnEvent(func(event string) error {
			var decoded map[string]any
			if json.Unmarshal([]byte(event), &decoded) != nil {
				return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
			}
			bgp, _ := decoded["bgp"].(map[string]any)
			message, _ := bgp["message"].(map[string]any)
			if message["direction"] != directionReceived {
				return nil
			}
			update, _ := bgp["update"].(map[string]any)
			if _, hasNLRI := update["nlri"]; !hasNLRI {
				return nil
			}
			select {
			case updates <- text07(update):
			default:
			}
			return nil
		})
		p.SetEventFormat("parsed")
		return nil
	}
	scenario := func(ctx context.Context, p *sdk.Plugin) error {
		if err := releaseIRRListed(ctx, p); err != nil {
			return err
		}
		wait := WaitBudget(50, 10*time.Second)
		var update string
		select {
		case update = <-updates:
		case <-time.After(wait):
			return fmt.Errorf("no filtered UPDATE reached the observer within %s: the IRR import filter rejected it or never decided", wait)
		case <-ctx.Done():
			return ctx.Err()
		}
		if !strings.Contains(update, "10.0.0.0/24") {
			return fmt.Errorf("the IRR filter dropped the in-list prefix 10.0.0.0/24: update=%s", update)
		}
		if strings.Contains(update, "192.168.0.0/24") {
			return fmt.Errorf("the IRR filter kept the out-of-list prefix 192.168.0.0/24: update=%s", update)
		}
		return nil
	}
	reg := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventUpdate}, nil),
	}
	return observeConfigured(ctx, name, reg, setup, scenario)
}

// filterIRRReadmit07 observes test/plugin/filter-irr-readmit.ci. Its goal is
// to prove that a route rejected because its ASN's IRR list could not be
// resolved is accepted once the list arrives, with no action by the peer's
// operator. Method: the mock IRR fails the first query, so AS-TEST is failing
// until the observer runs `update irr all`, which stores it. ze starts the peer
// only then, so the observer removes the list under the session, and only after
// that does the peer send its UPDATE, which is
// rejected as no-prefix-list. Once the peer's following End-of-RIB is counted,
// the initial filter verdict and held-route tracking have completed. The
// observer refreshes the set the way an operator does (`update irr all`, which
// also ends the hold of `clear irr`); the filter must then send a
// ROUTE-REFRESH (the peer's script checks it before sending the route again).
// Shutdown waits for that route here, announced (an add entry) only after the
// import chain accepted it (reactor_notify.go). The rejection reaches the
// observer as the withdrawal of 10.0.0.0/24 (readUpdateRoutes), which is no
// acceptance and is passed over.
func filterIRRReadmit07(ctx context.Context, _ []string) error {
	const name = "plugin/filter-irr-readmit"
	updates := make(chan updateRoutes, 4)
	setup := func(p *sdk.Plugin) error {
		p.OnEvent(func(event string) error {
			var decoded map[string]any
			if json.Unmarshal([]byte(event), &decoded) != nil {
				return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
			}
			bgp, _ := decoded["bgp"].(map[string]any)
			message, _ := bgp["message"].(map[string]any)
			if message["direction"] != directionReceived {
				return nil
			}
			update, _ := bgp["update"].(map[string]any)
			if _, hasNLRI := update["nlri"]; !hasNLRI {
				return nil
			}
			select {
			case updates <- readUpdateRoutes(update):
			default:
			}
			return nil
		})
		p.SetEventFormat("parsed")
		return nil
	}
	scenario := func(ctx context.Context, p *sdk.Plugin) error {
		// The failed fetch is the irr plugin's: it reports AS-TEST failing
		// (internal/plugins/irr/command.go rowOf), and the filter holds no list.
		var failed map[string]any
		var failedErr error
		if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
			failed, failedErr = irrStoredRow(ctx, p, "AS-TEST")
			return failedErr == nil && failed["status"] == "failing"
		}) {
			return fmt.Errorf("AS-TEST never reported its initial IRR failure: row=%s error=%w", text07(failed), failedErr)
		}
		if result := done07(ctx, p, "update irr all"); result.status != statusDone {
			return fmt.Errorf("update irr all after the failed fetch: status=%s error=%w", result.status, result.err)
		}
		// The peer sends nothing before irr-list-gone, so its route meets no list.
		if err := irrClearUnderSession(ctx, p); err != nil {
			return err
		}
		if err := writeAtomicFile(irrListGone, []byte("ok"), 0o600); err != nil {
			return err
		}
		// updates-received advances before the import filter runs. The next
		// frame's EOR counter advances only after that verdict and hold finish.
		var received commandResult07
		if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
			received = command07(ctx, p, "show bgp peer | limit ip 127.0.0.1")
			if received.status != statusDone {
				return false
			}
			// The piped form answers its rows in the data/pipe envelope.
			rows, err := bgpPeerRowsOf(received.data)
			if err != nil {
				return false
			}
			for _, peer := range rows {
				if peer[fieldAddress] == addrLoopback && number07(peer["eor-received"]) >= 1 {
					return true
				}
			}
			return false
		}) {
			return fmt.Errorf("the End-of-RIB following the initial rejected UPDATE never arrived: status=%s data=%s error=%w", received.status, text07(received.data), received.err)
		}
		// Every event queued so far came before the list: none may announce.
		for drained := false; !drained; {
			select {
			case update := <-updates:
				if update.defect != nil {
					return update.defect
				}
				if len(update.announced) > 0 {
					return fmt.Errorf("the IRR filter accepted a route before its list resolved: update=%s", update.text)
				}
			default:
				drained = true
			}
		}
		if result := done07(ctx, p, "update irr all"); result.status != statusDone {
			return fmt.Errorf("update irr all status=%s error=%w", result.status, result.err)
		}
		wait := WaitBudget(50, 10*time.Second)
		deadline := time.After(wait)
		for {
			select {
			case update := <-updates:
				if update.defect != nil {
					return update.defect
				}
				if len(update.announced) == 0 {
					// The rejection's withdrawal, delivered after the drain.
					continue
				}
				if !slices.Equal(update.announced, []string{prefixTenZero}) {
					return fmt.Errorf("the route sent again is not 10.0.0.0/24: update=%s", update.text)
				}
				return nil
			case <-deadline:
				return fmt.Errorf("the route rejected while the IRR list was missing was not accepted within %s of the list arriving", wait)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	reg := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventUpdate}, nil),
	}
	return observeConfigured(ctx, name, reg, setup, scenario)
}

// filterIRRFail07 observes test/plugin/filter-irr-fail.ci. Its goal is to
// prove that an IRR fetch that stores no list is reported as a failure, on the
// command and in `show irr`, and that the BGP filter then enforces no list for
// the ASN rather than an empty one. Method: PeeringDB names no AS-SET for
// 65100, so the irr plugin binds the literal AS65100 (owner.go discoverASN,
// resolver.go discover), and the IRR server at 127.0.0.1:1 never answers. The
// observer waits for `show irr` to report AS65100 failing (the fetch at start
// failed, owner.go refreshSet), runs `update irr asn 65100` and requires the
// refusal of a fetch that stored nothing (command.go fetchAnswer), then
// requires `show irr` to still report AS65100 failing with no prefix and
// `show bgp irr` to report ASN 65100 pending: nothing stored, nothing enforced.
// The peer must then be waiting for that list, with the failed fetch as its
// reason and the command that repeats it.
func filterIRRFail07(ctx context.Context, p *sdk.Plugin) error {
	failing := func() (map[string]any, bool) {
		row, err := irrStoredRow(ctx, p, "AS65100")
		return row, err == nil && row["status"] == "failing"
	}
	if !Poll(ctx, 20, 500*time.Millisecond, func() bool { _, ok := failing(); return ok }) {
		row, _ := failing()
		return fmt.Errorf("show irr does not report AS65100 failing after the fetch at start: %s", text07(row))
	}
	// The refresh must fail on the IRR fetch itself (updateASN, command.go).
	// A status alone was also satisfied by the usage error the plugin answered
	// when the forwarder dropped the ASN argument.
	result := command07(ctx, p, "update irr asn 65100")
	if result.status != statusError {
		return fmt.Errorf("update irr asn 65100 status=%s, want error", result.status)
	}
	if result.err == nil {
		return errors.New("update irr asn 65100 returned no error, want the failed fetch of AS65100")
	}
	if !strings.Contains(result.err.Error(), "update irr as-set AS65100 stored nothing") {
		return fmt.Errorf("update irr asn 65100 error=%w, want the failed fetch of AS65100", result.err)
	}
	if row, ok := failing(); !ok || number07(row["ipv4-count"]) != 0 || number07(row["ipv6-count"]) != 0 {
		return fmt.Errorf("show irr after the failed update: %s, want AS65100 failing with no prefix", text07(row))
	}
	result = command07(ctx, p, "show bgp irr")
	if result.status != statusDone {
		return fmt.Errorf("show bgp irr status=%s, want done", result.status)
	}
	for _, row := range array07(object07(result.data)["entries"]) {
		entry := object07(row)
		if number07(entry["asn"]) != 65100 {
			continue
		}
		if entry["status"] != "pending" {
			return fmt.Errorf("show bgp irr reports ASN 65100 %s, want pending: nothing is stored to enforce", text07(entry))
		}
		_, err := irrAwaitDataWait(ctx, p, addrLoopback, "AS65100", "did not answer", "fix: ze update irr as")
		return err
	}
	return fmt.Errorf("show bgp irr has no row for ASN 65100: %s", text07(result.data))
}

func filterIRRUpdate07(ctx context.Context, p *sdk.Plugin) error {
	if err := waitForPeerUpdate07()(ctx, p); err != nil {
		return err
	}
	if result := done07(ctx, p, "update irr all"); result.status != statusDone {
		return fmt.Errorf("update irr all status=%s error=%w", result.status, result.err)
	}
	if result := command07(ctx, p, "show bgp irr"); result.status != statusDone {
		return fmt.Errorf("show bgp irr status=%s error=%w", result.status, result.err)
	}
	result := command07(ctx, p, "show bgp irr")
	if result.status != statusDone {
		return fmt.Errorf("show bgp irr via dispatch status=%s error=%w", result.status, result.err)
	}
	if _, ok := object07(result.data)["entries"]; !ok {
		return errors.New("show bgp irr missing entries after refresh")
	}
	return quiesce07(ctx, p)
}

func updateASSet07(ctx context.Context, p *sdk.Plugin, name string) (map[string]any, error) {
	result := done07(ctx, p, "update irr as-set "+name)
	if result.status != statusDone {
		return nil, fmt.Errorf("update irr as-set %s: status=%s error=%w", name, result.status, result.err)
	}
	return object07(result.data), nil
}

func firewallIRRColdCache07(ctx context.Context, p *sdk.Plugin) error {
	lan := until07(ctx, p, "show firewall ruleset | limit name lan", 50, 100*time.Millisecond, func(r commandResult07) bool { return r.status == statusDone })
	if lan.status != statusDone {
		return fmt.Errorf("lan was not programmed while wan waited: status=%s", lan.status)
	}
	if wan := done07(ctx, p, "show firewall ruleset | limit name wan"); wan.status == statusDone {
		return errors.New("wan was programmed with an unregistered IRR set")
	}
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil || number07(data["ipv4-count"]) < 1 {
		return fmt.Errorf("no prefixes cached for AS-TEST: data=%s error=%w", text07(data), err)
	}
	wan := until07(ctx, p, "show firewall ruleset | limit name wan", 50, 100*time.Millisecond, func(r commandResult07) bool {
		return r.status == statusDone && strings.Contains(text07(r.data), "from-as-test")
	})
	dumped := text07(wan.data)
	if wan.status != statusDone || !strings.Contains(dumped, "from-as-test") || !strings.Contains(dumped, "from-as-test_v6") {
		return fmt.Errorf("wan ruleset incomplete after IRR update: %s", dumped)
	}
	// The .ci asserts this exact line. Returning nil silently made the test
	// unpassable: every check above can succeed and the run still fails on a
	// pattern nobody writes.
	fmt.Fprintln(os.Stderr, "lan stayed programmed, and the update brought wan back")
	return nil
}

func firewallIRRCommit07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "OK: cached AS-TEST: v4=%d v6=%d\n", number07(data["ipv4-count"]), number07(data["ipv6-count"]))
	if result := done07(ctx, p, "update irr all"); result.status != statusDone {
		return fmt.Errorf("update irr all: status=%s error=%w", result.status, result.err)
	}
	return nil
}

// updateEmptyAnswer07 runs `update irr as-set <name>` over a stored list and
// requires the answer to say the refresh learned nothing. An empty answer over
// a stored list keeps that list and answers its row marked stale, with
// stale-since set (internal/plugins/irr/command.go fetchAnswer and rowOf). A
// done status alone proves nothing: a fresh full answer is done too, and its
// row is stored, not stale.
func updateEmptyAnswer07(ctx context.Context, p *sdk.Plugin, name string) error {
	result := done07(ctx, p, "update irr as-set "+name)
	if result.status != statusDone {
		return fmt.Errorf("refresh of %s that learned nothing over a stored list: status=%s error=%w", name, result.status, result.err)
	}
	row := object07(result.data)
	if row["status"] != statusStale {
		return fmt.Errorf("refresh of %s answered %s, want status stale: the refresh must report that it learned nothing", name, text07(row))
	}
	if since, ok := row["stale-since"].(string); !ok || since == "" {
		return fmt.Errorf("refresh of %s answered %s, want stale-since set: the refresh must report that it learned nothing", name, text07(row))
	}
	return nil
}

func firewallIRREmptyAnswer07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil {
		return err
	}
	v4, v6 := number07(data["ipv4-count"]), number07(data["ipv6-count"])
	if v4 < 1 {
		return fmt.Errorf("expected v4 prefixes on first refresh, got %d", v4)
	}
	// AC-4: the refresh reports that it learned nothing.
	if err := updateEmptyAnswer07(ctx, p, "AS-TEST"); err != nil {
		return err
	}
	shown := done07(ctx, p, "show firewall irr")
	if shown.status != statusDone {
		return fmt.Errorf("show firewall irr: status=%s error=%w", shown.status, shown.err)
	}
	for _, row := range array07(object07(shown.data)["entries"]) {
		entry := object07(row)
		if entry[fieldName] != irrTestASSet {
			continue
		}
		if number07(entry["ipv4-count"]) != v4 || number07(entry["ipv6-count"]) != v6 || entry["status"] != statusStale || entry["stale-since"] == nil {
			return fmt.Errorf("last-good entry not preserved as stale: %s", text07(entry))
		}
		return nil
	}
	return fmt.Errorf("AS-TEST missing from show output: %s", text07(shown.data))
}

func firewallIRRIfaceCommit07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err == nil {
		fmt.Fprintf(os.Stderr, "OK: cached AS-TEST: v4=%d v6=%d\n", number07(data["ipv4-count"]), number07(data["ipv6-count"]))
	}
	return err
}

func firewallIRRIfaceNoBlackhole07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil || number07(data["ipv4-count"]) < 1 {
		return fmt.Errorf("initial update did not return v4 prefixes: data=%s error=%w", text07(data), err)
	}
	// The precondition: the second refresh got the empty answer.
	if err := updateEmptyAnswer07(ctx, p, "AS-TEST"); err != nil {
		return err
	}
	result := done07(ctx, p, "show firewall ruleset | limit name irr_iface")
	if result.status != statusDone || !strings.Contains(text07(result.data), "iface_eth1_v4") {
		return fmt.Errorf("eth1 lost its accept rule: status=%s data=%s", result.status, text07(result.data))
	}
	return nil
}

func firewallIRRRefresh07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil || number07(data["ipv4-count"]) < 1 {
		return fmt.Errorf("initial cache missing v4 prefixes: data=%s error=%w", text07(data), err)
	}
	if result := done07(ctx, p, "show firewall irr"); result.status != statusDone {
		return fmt.Errorf("show after refresh: status=%s error=%w", result.status, result.err)
	}
	return nil
}

func firewallIRRShow07(ctx context.Context, p *sdk.Plugin) error {
	if _, err := updateASSet07(ctx, p, "AS-TEST"); err != nil {
		return err
	}
	// The firewall lists the references its config names, each with the copy
	// it enforces; the copy arrives on the irr plugin's notice, after the
	// update answered, so the observer waits for the entry to be enforced.
	var entry map[string]any
	shown := until07(ctx, p, "show firewall irr", 40, 250*time.Millisecond, func(r commandResult07) bool {
		entry = nil
		if r.status != statusDone {
			return false
		}
		for _, row := range array07(object07(r.data)["entries"]) {
			if candidate := object07(row); candidate[fieldName] == irrTestASSet {
				entry = candidate
			}
		}
		return entry != nil && entry["status"] == "ok"
	})
	if entry == nil || entry["status"] != "ok" {
		return fmt.Errorf("show firewall irr never listed AS-TEST enforced: status=%s data=%s error=%w", shown.status, text07(shown.data), shown.err)
	}
	if server, ok := entry["server"].(string); !ok || server == "" {
		return fmt.Errorf("show firewall irr entry AS-TEST names no server: %s", text07(entry))
	}
	if number07(entry["ipv4-count"]) < 1 {
		return fmt.Errorf("show firewall irr entry AS-TEST lists no ipv4 prefixes: %s", text07(entry))
	}
	prefixes := done07(ctx, p, "show firewall irr prefix | limit name AS-TEST")
	ipv4 := array07(object07(prefixes.data)["ipv4"])
	if prefixes.status != statusDone || len(ipv4) < 1 {
		return fmt.Errorf("show firewall irr prefix missing ipv4: status=%s data=%s", prefixes.status, text07(prefixes.data))
	}
	return nil
}

func firewallIRRTableTermCommit07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil || number07(data["ipv4-count"]) < 1 || number07(data["ipv6-count"]) < 1 {
		return fmt.Errorf("AS-TEST must cache both families: data=%s error=%w", text07(data), err)
	}
	data, err = updateASSet07(ctx, p, "AS-V4ONLY")
	if err != nil || number07(data["ipv4-count"]) < 1 || number07(data["ipv6-count"]) != 0 {
		return fmt.Errorf("AS-V4ONLY family counts invalid: data=%s error=%w", text07(data), err)
	}
	if err := os.WriteFile("observer.fetched", []byte("ok"), 0o600); err != nil {
		return err
	}
	if !Poll(ctx, 200, 100*time.Millisecond, func() bool { _, err := os.Stat("reload.done"); return err == nil }) {
		return errors.New("reload trigger never created reload.done marker")
	}
	result := until07(ctx, p, "show firewall ruleset | limit name wan", 100, 100*time.Millisecond, func(r commandResult07) bool {
		return r.status == statusDone && strings.Contains(text07(r.data), "from-v4only_v6")
	})
	dumped := text07(result.data)
	for _, term := range []string{"from-as-test", "from-as-test_v6", "from-v4only", "from-v4only_v6"} {
		if !strings.Contains(dumped, term) {
			return fmt.Errorf("term %s missing from kernel ruleset: %s", term, dumped)
		}
	}
	// The .ci asserts this exact line; see firewallIRRColdCache07 for why a
	// silent success is a test that cannot pass.
	fmt.Fprintln(os.Stderr, "both table terms and their IPv6 twins are in the kernel ruleset")
	return nil
}

// firewallIRRRefusedCommit07 observes a test whose reload commits an IRR
// reference the irr plugin holds nothing for. It signals the reload driver,
// waits for the server's matching post-reload refusal record, and requires
// table to stay out of the kernel. reload.done records SIGHUP delivery only;
// the server reports refusal after the failed transaction has returned.
func firewallIRRRefusedCommit07(table, expectedRefusal string) ObserverScenario {
	return func(ctx context.Context, p *sdk.Plugin) error {
		if err := os.WriteFile("observer.ready", []byte("ok"), 0o600); err != nil {
			return err
		}
		if !Poll(ctx, 200, 100*time.Millisecond, func() bool {
			_, err := os.Stat("reload.done")
			// refuse-by-default: guards Poll -- only a successful marker read opens readiness; exhaustion fails the scenario.
			return err == nil
		}) {
			return errors.New("reload trigger never created reload.done marker")
		}
		match := func(entry map[string]any) bool {
			if entry["source"] != "plugin-server" {
				return false
			}
			if entry["code"] != pluginserver.CodeDoctorConfigReloadRefused {
				return false
			}
			if entry["subject"] != "config-reload" {
				return false
			}
			if entry[fieldSeverity] != severityError {
				return false
			}
			message, _ := entry["message"].(string)
			// opererr.Error ends the problem line at the reference, before
			// its why and fix. A longer ASN or AS-SET must not satisfy it.
			for line := range strings.SplitSeq(message, "\n") {
				if strings.HasSuffix(line, expectedRefusal) {
					return true
				}
			}
			return false
		}
		if _, err := fixture06Errors(ctx, p, 200, match); err != nil {
			return fmt.Errorf("reload never reported refusal %q before checking firewall table %q: %w", expectedRefusal, table, err)
		}
		kernelTable := domainGroupTablePrefix + table
		absent, err := domainGroupTableAbsent(ctx, kernelTable)
		if err != nil {
			return fmt.Errorf("check refused firewall table %q in the kernel: %w", kernelTable, err)
		}
		if !absent {
			return fmt.Errorf("refused config reached kernel: table %q remains present", kernelTable)
		}
		return nil
	}
}

func firewallIRRUpdate07(ctx context.Context, p *sdk.Plugin) error {
	data, err := updateASSet07(ctx, p, "AS-TEST")
	if err != nil || data["ipv4-count"] == nil || number07(data["ipv4-count"]) < 1 {
		return fmt.Errorf("update response missing positive ipv4-count: data=%s error=%w", text07(data), err)
	}
	return nil
}

// irrUnresolvedUpdate is the fetch filterIRRUnresolved07 keeps in flight.
const irrUnresolvedUpdate = "update irr as-set " + irrTestASSet

// filterIRRUnresolved07 observes test/plugin/filter-wire-irr-unresolved.ci
// (spec-filter-wire-0-umbrella AC-32). Its goal is to prove that an UPDATE
// arriving while the IRR fetch of its missing list is in flight is judged from
// what the plugin holds: its announced prefix takes the filter's on-error verdict
// (reject), its withdrawal still applies, and the prefix is accepted once the
// list arrives. Method: the daemon starts on a stored list, which the observer
// removes under the session. It then runs `update irr as-set` in the background;
// the mock IRR logs that first query and holds it longer than
// rpc.FilterUpdateTimeout, and only the logged query releases the peer's script.
// The observer waits for the End-of-RIB that follows the UPDATE, which the
// session counts only after the import verdict, and requires `show bgp irr` to
// still report the ASN pending and the update to be unanswered then: the verdict
// came before the list. The UPDATE event that carries the withdrawal of
// 10.9.0.0/24 must not announce 10.0.0.0/24: the rejection reaches the
// observer as the withdrawal of 10.0.0.0/24 (readUpdateRoutes), beside it or in
// an event of its own, and only an announcement is an acceptance. Once the
// mock answers, the readmitter's ROUTE-REFRESH (checked by the peer's script)
// brings the route back, and the observer waits for it announced, after the
// 10.9.0.0/24 withdrawal. The End-of-RIB is an UPDATE (RFC 4724 Section 2)
// and reaches the plugin as an UPDATE event once the ingress pass leaves it
// unjudged (reactor_notify.go), so the observer counts it apart from the route
// events and requires it delivered before the route sent again.
func filterIRRUnresolved07(ctx context.Context, _ []string) error {
	const name = "plugin/filter-wire-irr-unresolved"
	updates := make(chan updateRoutes, 4)
	var markers atomic.Int32
	setup := func(p *sdk.Plugin) error {
		p.OnEvent(func(event string) error {
			var decoded map[string]any
			if json.Unmarshal([]byte(event), &decoded) != nil {
				return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
			}
			bgp, _ := decoded["bgp"].(map[string]any)
			message, _ := bgp["message"].(map[string]any)
			if message["direction"] != directionReceived {
				return nil
			}
			// Only UPDATE events are subscribed, so a received event with no
			// update object is a defect of the event: it reaches the scenario
			// as its defect, which then names it in the failure.
			observed := updateRoutes{text: event, defect: errors.New("no update object in the received event: " + event)}
			if update, isUpdate := bgp["update"].(map[string]any); isUpdate {
				// RFC 4724 Section 2: the End-of-RIB marker carries no NLRI and
				// no withdrawn routes, so it is counted, not judged as a route.
				if _, isMarker := update["eor"]; isMarker && len(update) == 1 {
					markers.Add(1)
					return nil
				}
				observed = readUpdateRoutes(update)
			}
			select {
			case updates <- observed:
			default:
			}
			return nil
		})
		p.SetEventFormat("parsed")
		return nil
	}
	scenario := func(ctx context.Context, p *sdk.Plugin) error {
		if err := irrClearUnderSession(ctx, p); err != nil {
			return err
		}
		before, err := irrCountQueries("")
		if err != nil {
			return fmt.Errorf("count the IRR queries before the update: %w", err)
		}
		if before != 0 {
			return fmt.Errorf("the IRR server got %d queries before the update, want none", before)
		}
		fetched := make(chan commandResult07, 1)
		go sendCommand07(ctx, p, irrUnresolvedUpdate, fetched)
		// The mock logs a query before it holds it, so one line is one held fetch.
		sent, countErr := 0, error(nil)
		if !Poll(ctx, 40, 100*time.Millisecond, func() bool {
			sent, countErr = irrCountQueries("")
			return countErr == nil && sent > 0
		}) {
			return fmt.Errorf("%s sent the IRR server no query: %w", irrUnresolvedUpdate, countErr)
		}
		if err := writeAtomicFile(irrListGone, []byte("ok"), 0o600); err != nil {
			return err
		}
		var received commandResult07
		if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
			received = command07(ctx, p, "show bgp peer | limit ip 127.0.0.1")
			if received.status != statusDone {
				return false
			}
			// The piped form answers its rows in the data/pipe envelope.
			rows, err := bgpPeerRowsOf(received.data)
			if err != nil {
				return false
			}
			for _, peer := range rows {
				if peer[fieldAddress] == "127.0.0.1" && number07(peer["eor-received"]) >= 1 {
					return true
				}
			}
			return false
		}) {
			return fmt.Errorf("the End-of-RIB following the unresolved UPDATE never arrived: status=%s data=%s error=%w", received.status, text07(received.data), received.err)
		}
		pending := command07(ctx, p, "show bgp irr")
		if pending.status != statusDone {
			return fmt.Errorf("show bgp irr status=%s error=%w", pending.status, pending.err)
		}
		listed := false
		for _, row := range array07(object07(pending.data)["entries"]) {
			entry := object07(row)
			if number07(entry["asn"]) != 65001 {
				continue
			}
			listed = true
			if entry["status"] != "pending" {
				return fmt.Errorf("ASN 65001 was %v when its UPDATE was judged, want pending (the mock IRR had not answered): data=%s", entry["status"], text07(pending.data))
			}
		}
		if !listed {
			return fmt.Errorf("show bgp irr does not list ASN 65001: data=%s", text07(pending.data))
		}
		select {
		case answer := <-fetched:
			return fmt.Errorf("%s had answered when the UPDATE was judged (status=%s error=%w): the filter waited for the list, or this host took longer than the mock's delay", irrUnresolvedUpdate, answer.status, answer.err)
		default:
		}
		wait := WaitBudget(50, 20*time.Second)
		deadline := time.After(wait)
		withdrawalApplied := false
		for {
			var update updateRoutes
			select {
			case update = <-updates:
			case <-deadline:
				if !withdrawalApplied {
					return fmt.Errorf("the withdrawal of 10.9.0.0/24 did not apply beside the unresolved announcement within %s", wait)
				}
				return fmt.Errorf("the route rejected while the IRR list was unresolved was not accepted within %s", wait)
			case <-ctx.Done():
				return ctx.Err()
			}
			if update.defect != nil {
				return update.defect
			}
			if slices.Contains(update.withdrawn, "10.9.0.0/24") {
				// The judged UPDATE itself: it carries the withdrawal and
				// announces nothing the unresolved list could have authorized.
				if len(update.announced) > 0 {
					return fmt.Errorf("the IRR filter accepted %v before its list resolved: update=%s", update.announced, update.text)
				}
				withdrawalApplied = true
				continue
			}
			if len(update.announced) == 0 {
				// The rejection's withdrawal of 10.0.0.0/24 in an event of its own.
				continue
			}
			if !withdrawalApplied {
				return fmt.Errorf("the IRR filter accepted %v before the withdrawal of 10.9.0.0/24 applied, while its list was unresolved: update=%s", update.announced, update.text)
			}
			if !slices.Equal(update.announced, []string{"10.0.0.0/24"}) {
				return fmt.Errorf("the route sent again is not 10.0.0.0/24: update=%s", update.text)
			}
			// Events reach the plugin in arrival order, and the peer sent its
			// End-of-RIB before the ROUTE-REFRESH that brought the route back.
			if markers.Load() == 0 {
				return errors.New("the End-of-RIB the session counted never reached the plugin as an UPDATE event")
			}
			select {
			case answer := <-fetched:
				if answer.status != statusDone {
					return fmt.Errorf("%s: status=%s error=%w", irrUnresolvedUpdate, answer.status, answer.err)
				}
			case <-deadline:
				return fmt.Errorf("%s stored the list and never answered", irrUnresolvedUpdate)
			case <-ctx.Done():
				return ctx.Err()
			}
			return nil
		}
	}
	reg := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventUpdate}, nil),
	}
	return observeConfigured(ctx, name, reg, setup, scenario)
}
