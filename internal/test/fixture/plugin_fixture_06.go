package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/fixturedecl"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const fixture06PollDelay = 250 * time.Millisecond

func init() {
	observers := map[string]ObserverScenario{
		"plugin/ddos-show":                      fixture06DDOSShow,
		"plugin/deadpeer-holddown":              fixture06DeadpeerHolddown,
		"plugin/decode-mp-reach":                fixture06DecodeMPReach,
		"plugin/decode-mp-unreach":              fixture06DecodeMPUnreach,
		"plugin/decode-update":                  fixture06DecodeUpdate,
		"plugin/diag-capture":                   fixture06DiagCapture,
		"plugin/dispatch-command-single-decode": fixture06DispatchSingleDecode,
		"plugin/dns-cache-show":                 fixture06DNSCacheShow,
		"plugin/dns-lookup-show":                fixture06DNSLookupShow,
		"plugin/dns-stub-answer-change":         dnsStubAnswerChange,
		"plugin/dns-stub-lookup":                dnsStubLookup,
		"plugin/doctor-owner-check-show":        fixture06DoctorOwnerCheck,
		"plugin/doctor-bgp-session-stuck":       fixtureDoctorBGPSessionStuck,
		"plugin/enricher-external-show-checker": fixture06EnricherExternalChecker,
		"plugin/enricher-fakeenrich-show":       fixture06EnricherFakeChecker,
		"plugin/eor-per-family":                 fixture06EORPerFamily,
		"plugin/errors-received-show":           fixture06ErrorsReceived,
		"plugin/errors-sent-show":               fixture06ErrorsSent,
		"plugin/event-monitor-basic":            fixture06EventMonitorBasic,
		"plugin/event-monitor-exclude":          fixture06EventMonitorExclude,
		"plugin/event-monitor-include":          fixture06EventMonitorInclude,
		"plugin/event-monitor-peer":             fixture06EventMonitorPeer,
		"plugin/event-predicate-wait":           fixture06EventPredicateWait,
		"plugin/explicit-plugin-config":         fixture06ExplicitPluginConfig,
		"plugin/fib-blackhole":                  fixture06FIBBlackhole,
		"plugin/fib-ecmp-realtime":              fixture06FIBECMPRealtime,
		"plugin/fib-ecmp":                       fixture06FIBECMP,
		"plugin/fib-metric":                     fixture06FIBMetric,
		"plugin/fib-mpls-kernel":                fixture06FIBMPLSKernel,
		"plugin/fib-recursive":                  fixture06FIBRecursive,
	}
	for name, scenario := range observers {
		Register(name, func(ctx context.Context, _ []string) error {
			return Observe(ctx, name, fixture06Registration(name), scenario)
		}, StopsDaemon)
	}

	// The one fixture06 observer that wants the bgp root reads no leaf, so it
	// declares that a reload has nothing for it to apply.
	Register("plugin/errors-config-abort-show", func(ctx context.Context, _ []string) error {
		registration := sdk.Registration{WantsConfig: []string{namespaceBGP}}
		return observeConfigured(ctx, "plugin/errors-config-abort-show", &registration, declareObserverAppliesNothing, fixture06ErrorsConfigAbort)
	}, StopsDaemon)
	Register("plugin/enricher-external-show-provider", fixture06EnricherExternalProvider)
	Register(fixturedecl.DoctorBGPEncodeOnly, doctorBGPEncodeOnly)
	Register("plugin/exabgp-bridge-helper", fixture06ExaBGPHelper)
	Register("plugin/exabgp-bridge-bare-helper", fixture06ExaBGPBareHelper)
	Register("plugin/exabgp-shutdown-helper", exabgpShutdownHelper)
	Register("plugin/exec-answer-unconditional-frame-check", fixture06FrameCheck)
}

// doctorBGPEncodeOnly declares a private-use family without a decoder. The
// negative cold-boot test expects the daemon to close while the declaration
// awaits its Stage 1 reply.
func doctorBGPEncodeOnly(ctx context.Context, args []string) error {
	expectEarlyRefusal := slices.Equal(args, []string{"expect-early-refusal"})
	if !expectEarlyRefusal {
		if len(args) != 0 {
			return fmt.Errorf("doctor-bgp-encode-only accepts only expect-early-refusal, got %q", args)
		}
	}
	reg := mergeObserverSends(&sdk.Registration{Families: fixturedecl.Families(fixturedecl.DoctorBGPEncodeOnly)})
	if declared, err := answerQuery(reg); declared {
		return err
	}
	p, err := newObserver(fixturedecl.DoctorBGPEncodeOnly)
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown
	runErr := p.Run(ctx, reg)
	if !expectEarlyRefusal {
		return runErr
	}
	if runErr == nil {
		return errors.New("daemon did not close the encoder's connection during Stage 1")
	}
	startup, ok := errors.AsType[*sdk.StartupError](runErr)
	if !ok {
		return runErr
	}
	if startup.Stage != 1 {
		return runErr
	}
	// The .ci requires the daemon to name the later peer's typo, which it
	// can reach only after using this encoder's declaration for the first peer.
	switch {
	case errors.Is(startup.Err, io.EOF), errors.Is(startup.Err, net.ErrClosed):
		slogutil.PluginLogger("test.observer", "").Info("encoder saw the expected Stage 1 transport close", "error", runErr)
		return nil
	default:
		return runErr
	}
}

func fixture06Registration(name string) *sdk.Registration {
	// enumeration: exempt (the explicit-plugin-config fixture declares only the codecs it simulates, independently of the daemon's family registry)
	switch name {
	case "plugin/enricher-external-show-checker":
		return &sdk.Registration{}
	case "plugin/event-predicate-wait":
		return &sdk.Registration{
			Receives: []sdk.MessageReceiveDecl{{Message: busMsgBGPUpdate}},
		}
	case "plugin/fib-recursive":
		return &sdk.Registration{
			Sends: []sdk.MessageSendDecl{
				{Message: busMsgSysRIBInst},
				{Message: "cli:request bgp rib inject"},
				{Message: "cli:show bgp rib"},
				{Message: busMsgShowBGP},
				{Message: "cli:show rib"},
				{Message: "cli:show nexthop-table"},
				{Message: "cli:show ecmp-groups"},
			},
		}
	case "plugin/explicit-plugin-config":
		return &sdk.Registration{Families: []sdk.FamilyDecl{
			{Name: "ipv4/flow", Mode: modeDecode, AFI: 1, SAFI: 133},
			{Name: familyIPv6Flow, Mode: modeDecode, AFI: 2, SAFI: 133},
			{Name: "ipv4/flow-vpn", Mode: modeDecode, AFI: 1, SAFI: 134},
			{Name: "ipv6/flow-vpn", Mode: modeDecode, AFI: 2, SAFI: 134},
			{Name: familyIPv4Unicast, Mode: modeBoth, AFI: 1, SAFI: 1},
		}}
	default:
		return &sdk.Registration{}
	}
}

func fixture06DispatchObject(ctx context.Context, p *sdk.Plugin, command string) (map[string]any, error) {
	var value map[string]any
	status, err := Dispatch(ctx, p, command, &value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s", command, status)
	}
	if value == nil {
		return nil, fmt.Errorf("%s: expected object", command)
	}
	return value, nil
}

func fixture06DispatchArray(ctx context.Context, p *sdk.Plugin, command string) ([]map[string]any, error) {
	var value []map[string]any
	status, err := Dispatch(ctx, p, command, &value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s", command, status)
	}
	return value, nil
}

func fixture06DispatchDone(ctx context.Context, p *sdk.Plugin, command string) error {
	status, _, err := p.DispatchCommand(ctx, command)
	if err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return fmt.Errorf("%s: status=%s", command, status)
	}
	return nil
}

func fixture06PollObject(ctx context.Context, p *sdk.Plugin, command string, attempts int, predicate func(map[string]any) bool) (map[string]any, error) {
	var last map[string]any
	var lastErr error
	if !Poll(ctx, attempts, fixture06PollDelay, func() bool {
		last, lastErr = fixture06DispatchObject(ctx, p, command)
		return lastErr == nil && predicate(last)
	}) {
		if lastErr != nil {
			return nil, lastErr
		}
		return last, fmt.Errorf("%s: predicate not satisfied after %d attempts", command, attempts)
	}
	return last, nil
}

// fixture06RIBCommand is the only command fixture06PollArray polls.
const fixture06RIBCommand = "show rib"

func fixture06PollArray(ctx context.Context, p *sdk.Plugin, attempts int, predicate func([]map[string]any) bool) ([]map[string]any, error) {
	var last []map[string]any
	var lastErr error
	if !Poll(ctx, attempts, fixture06PollDelay, func() bool {
		last, lastErr = fixture06DispatchArray(ctx, p, fixture06RIBCommand)
		return lastErr == nil && predicate(last)
	}) {
		if lastErr != nil {
			return nil, lastErr
		}
		return last, fmt.Errorf("%s: predicate not satisfied after %d attempts", fixture06RIBCommand, attempts)
	}
	return last, nil
}

func fixture06Number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func fixture06StringSlice(v any) ([]string, bool) {
	values, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, len(values))
	for i, value := range values {
		out[i], ok = value.(string)
		if !ok {
			return nil, false
		}
	}
	return out, true
}

func fixture06WaitEOR(ctx context.Context, p *sdk.Plugin, minimum float64) error {
	_, err := fixture06PollObject(ctx, p, "show bgp | limit peer peer1 | extensive", 60, func(data map[string]any) bool {
		peers, ok := data["peers"].([]any)
		if !ok {
			return false
		}
		for _, raw := range peers {
			peer, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if count, ok := fixture06Number(peer["eor-sent"]); ok && count >= minimum {
				return true
			}
		}
		return false
	})
	if err != nil {
		return fmt.Errorf("peer1 never sent %.0f End-of-RIB marker(s): %w", minimum, err)
	}
	return nil
}

func fixture06DDOSShow(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	check := func(command string, keys ...string) (map[string]any, error) {
		data, err := fixture06DispatchObject(ctx, p, command)
		if err != nil {
			return nil, err
		}
		if data["enabled"] != true {
			return nil, fmt.Errorf("%s: enabled != true: %v", command, data)
		}
		for _, key := range keys {
			if _, ok := data[key]; !ok {
				return nil, fmt.Errorf("%s: missing %q in %v", command, key, data)
			}
		}
		fmt.Fprintf(os.Stderr, "OK: %s -> %v\n", command, data)
		return data, nil
	}
	status, err := check("show ddos | status", "active-attacks", "incidents-count")
	if err != nil {
		return err
	}
	if active, ok := fixture06Number(status["active-attacks"]); !ok || active != 0 {
		return fmt.Errorf("show ddos | status: active-attacks != 0: %v", status)
	}
	incidents, err := check("show ddos | incidents", "incidents")
	if err != nil {
		return err
	}
	if _, ok := incidents["incidents"].([]any); !ok {
		return fmt.Errorf("show ddos | incidents: incidents is not a list: %v", incidents)
	}
	local, err := check("show ddos local", "active")
	if err != nil {
		return err
	}
	if local["active"] != false {
		return fmt.Errorf("show ddos local: active != false: %v", local)
	}
	flowspec, err := check("show ddos flowspec", "active")
	if err != nil {
		return err
	}
	if flowspec["active"] != false {
		return fmt.Errorf("show ddos flowspec: active != false: %v", flowspec)
	}
	return nil
}

func fixture06DeadpeerHolddown(ctx context.Context, p *sdk.Plugin) error {
	const metric = `ze_peer_session_flaps_total{peer="127.0.0.1"}`
	_, err := fixture06PollObject(ctx, p, "show metrics values", 20, func(data map[string]any) bool {
		text, _ := data["metrics"].(string)
		for line := range strings.SplitSeq(text, "\n") {
			if strings.HasPrefix(line, "#") || !strings.Contains(line, metric) {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) == 0 {
				continue
			}
			value, parseErr := strconv.ParseFloat(parts[len(parts)-1], 64)
			return parseErr == nil && value >= 1
		}
		return false
	})
	if err != nil {
		return errors.New("silent peer still up 5.0s after establishing, with a 3s hold time: RFC 4271 Section 8.2.2 Event 10 requires teardown on the first expiry")
	}
	fmt.Fprintln(os.Stderr, "OK: silent peer torn down on its first hold expiry, within 5.0s")
	return nil
}

func fixture06DNSCacheShow(ctx context.Context, p *sdk.Plugin) error {
	// The .ci asserts the session's End-of-RIB reached the peer, and Observe
	// asks the daemon to stop as soon as this scenario returns. The cache
	// commands answer in milliseconds, so without this wait a loaded host
	// shut the session down from OpenConfirm: the peer read Cease 6/2 where
	// it expected the EOR (CI 2026-10-17, dns-cache-show).
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	checkShape := func(command string, expected []string) (map[string]any, error) {
		data, err := fixture06DispatchObject(ctx, p, command)
		if err != nil {
			return nil, err
		}
		actual := make([]string, 0, len(data))
		for key := range data {
			actual = append(actual, key)
		}
		slices.Sort(actual)
		slices.Sort(expected)
		if strings.Join(actual, "\x00") != strings.Join(expected, "\x00") {
			return nil, fmt.Errorf("%s: keys=%v, want %v", command, actual, expected)
		}
		fmt.Fprintf(os.Stderr, "OK: %s returned keys %v\n", command, actual)
		return data, nil
	}
	stats, err := checkShape("show dns cache list | statistics", []string{"capacity", fieldEntries, "evictions", "expired", "hit-rate", "hits", "miss-rate", "misses", "pipe"})
	if err != nil {
		return err
	}
	for key, value := range stats {
		if key == "pipe" {
			continue
		}
		if _, ok := fixture06Number(value); !ok {
			return fmt.Errorf("show dns cache list | statistics: %s=%v, want number", key, value)
		}
	}
	const listCommand = "show dns cache list"
	data, err := checkShape(listCommand, []string{fieldCount, fieldEntries})
	if err != nil {
		return err
	}
	count, counted := fixture06Number(data["count"])
	if !counted {
		return fmt.Errorf("%s: count=%v, want number", listCommand, data["count"])
	}
	entries, listed := data["entries"].([]any)
	if !listed {
		return fmt.Errorf("%s: entries=%v, want list", listCommand, data["entries"])
	}
	// The cache is empty here: nothing in this test resolves a name. A
	// `| limit name` value the cache does not hold is refused, naming the
	// value, saying the cache holds no record, and fixing with the list,
	// never answered as an empty table (AC-13 of
	// spec-cli-command-rationalization-families, the name exception;
	// handleDNSCacheRecord, unknownCacheRecord).
	if count != 0 {
		return fmt.Errorf("%s: count=%v, want an empty cache", listCommand, count)
	}
	if len(entries) != 0 {
		return fmt.Errorf("%s: entries=%v, want an empty cache", listCommand, entries)
	}
	return requireRefused04(ctx, p, "show dns cache record | limit name localhost",
		`dns cache record: no cached record is named "localhost"`,
		"the DNS cache holds no record",
		"fix: "+listCommand)
}

func fixture06DNSLookupShow(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	data, err := fixture06DispatchObject(ctx, p, "show dns lookup localhost type A")
	if err != nil {
		return err
	}
	if data[fieldName] != "localhost" {
		return fmt.Errorf("dns lookup name=%v, want localhost", data[fieldName])
	}
	if _, ok := data["records"]; !ok {
		return fmt.Errorf("dns lookup missing records: %v", data)
	}
	if _, ok := data["query-time-ms"]; !ok {
		return fmt.Errorf("dns lookup missing query-time-ms: %v", data)
	}
	records, err := json.Marshal(data["records"])
	if err != nil {
		return fmt.Errorf("dns lookup records do not encode: %w", err)
	}
	var okLine textbuf.Buffer
	okLine.Str("OK: dns lookup name=localhost records=").Str(string(records)).Byte('\n')
	if err := okLine.StdErr(); err != nil {
		return err
	}
	return nil
}

func fixture06DoctorOwnerCheck(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	data, err := fixture06PollObject(ctx, p, "show doctor config doctor-missing-plugin.conf", 60, func(map[string]any) bool { return true })
	if err != nil {
		return err
	}
	diagnostics, ok := data["diagnostics"].([]any)
	if !ok {
		return fmt.Errorf("show doctor diagnostics=%v, want list", data["diagnostics"])
	}
	for _, raw := range diagnostics {
		diagnostic, _ := raw.(map[string]any)
		if diagnostic["code"] == "doctor-plugin-missing" {
			return nil
		}
	}
	return fmt.Errorf("show doctor missing owner-registered plugin check: %v", diagnostics)
}

func fixture06EnricherExternalProvider(ctx context.Context, _ []string) error {
	declaration := &sdk.Registration{Enrichers: []sdk.EnricherDecl{{Command: "show test enrich", Key: "ext-cos"}}}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	p, err := newObserver("plugin/enricher-external-show-provider")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown
	p.OnEnrichShow(func(command, key, _ string, _ map[string]any) (map[string]any, error) {
		if command == "show test enrich" && key == "ext-cos" {
			return map[string]any{"cos-profile": profileResidential, "ext-source": "enricher-provider"}, nil
		}
		return map[string]any{}, nil
	})
	return runObserver(ctx, p, declaration)
}

func fixture06EnricherExternalChecker(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	data, err := fixture06PollObject(ctx, p, "show test enrich", 60, func(data map[string]any) bool {
		return data["cos-profile"] == profileResidential && data["ext-source"] == "enricher-provider"
	})
	if err != nil {
		return fmt.Errorf("show test enrich external data missing: %v: %w", data, err)
	}
	return nil
}

func fixture06EnricherFakeChecker(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	data, err := fixture06PollObject(ctx, p, "show test enrich", 60, func(data map[string]any) bool {
		return data["fakeenrich"] == "present"
	})
	if err != nil {
		return fmt.Errorf("expected fakeenrich=present, got %v: %w", data, err)
	}
	return nil
}

func fixture06EORPerFamily(ctx context.Context, p *sdk.Plugin) error {
	return fixture06WaitEOR(ctx, p, 2)
}

func fixture06ExplicitPluginConfig(ctx context.Context, p *sdk.Plugin) error {
	if err := fixture06WaitEOR(ctx, p, 1); err != nil {
		return err
	}
	announced, _, err := p.UpdateRoute(ctx, "*", "update text origin igp local-preference 100 nhop 1.2.3.4 nlri add 99.99.99.0/24")
	if err != nil {
		return err
	}
	if announced != 1 {
		return fmt.Errorf("marker update announced %d NLRIs, want 1", announced)
	}
	if !Poll(ctx, 40, plugin01PollDelay, func() bool {
		sent, sentOK := fixture10PeerCounter(ctx, p, "peer1", "updates-sent")
		eor, eorOK := fixture10PeerCounter(ctx, p, "peer1", "eor-sent")
		return sentOK && eorOK && sent-eor >= 1
	}) {
		return errors.New("peer1 never received the explicit-plugin marker")
	}
	return fixture06DispatchDone(ctx, p, "request quiesce")
}
