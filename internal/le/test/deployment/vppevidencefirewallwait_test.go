// Design: docs/architecture/testing/interop.md -- unit tests for firewall-links-wait and firewall-limit-rate helpers
// Related: vppevidencefirewallwait.go -- config builders and pure parsers
// Related: vppevidencelimitrate.go -- AC-14 trace and rate parsers
package testdeployment

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// TestVPPFirewallWaitConfigsAndProbes validates config rendering for managed,
// SNAT, FlowSpec, tunnels, dual-stack BGP, OSPF, PPPoE, and AC-14 limit-rate
// scenarios, plus probe selection predicates.
//
// VALIDATES: rendered configurations include every required YANG block and
// needsFirewallWaitProbe/needsNetns select only the scenarios that need them.
// PREVENTS: malformed lab configs or missing probe builds when selecting one
// scenario with `./le test deployment vpp scenario <name>`.
func TestVPPFirewallWaitConfigsAndProbes(t *testing.T) {
	snatCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withIn3:      true,
		withFirewall: true,
		withSNAT:     true,
	})
	for _, want := range []string{
		"enabled true;",
		"startup-cli-file " + fwWaitPortsCLIPath + ";",
		"memory { main-heap 128M; buffers 8192; hugepage-size default; }",
		"recovery { alive-time 60; deadline 120; long-read-time 60; }",
		"af-packet true;",
		"hook prerouting;",
		"priority -101;",
		`snat { to "10.61.2.10-10.61.2.11"; }`,
		"ethernet in3 {",
	} {
		if !strings.Contains(snatCfg, want) {
			t.Fatalf("SNAT config missing %q:\n%s", want, snatCfg)
		}
	}

	dnatIn3Cfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:     fwWaitPortsCLIPath,
		withLCP:        true,
		withInOut:      true,
		withIn3:        true,
		useHostNameIn3: true,
		withFirewall:   true,
		dnatIn3Port:    55555,
	})
	for _, want := range []string{
		"memory { main-heap 384M; buffers 4096; hugepage-size default; }",
		"family ip;",
		"hook prerouting;",
		"priority -101;",
		"ethernet " + fwWaitVPPIn3 + " {",
		"output-interface " + fwWaitVPPIn3 + ";",
		"input-interface " + fwWaitVPPIn3 + ";",
		"destination-port 55555;",
		`dnat { to "10.61.1.2:55555"; }`,
	} {
		if !strings.Contains(dnatIn3Cfg, want) {
			t.Fatalf("dnatIn3 config missing %q:\n%s", want, dnatIn3Cfg)
		}
	}

	tunCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withWireguard: true,
		withLCP:       true,
		withInOut:     true,
		withTunnels:   true,
		wgRouterPriv:  "privkey",
		wgFarPub:      "pubkey",
		withFirewall:  true,
		useOutputHook: true,
		withFlowSpec:  true,
		flowSpecPort:  fwWaitFlowSpecPort,
	})
	for _, want := range []string{
		"tunnel ipiptun0 {",
		"tunnel gretun0 {",
		"wireguard wgtun0 {",
		"hook output;",
		"internal flowspec-firewall;",
		"ipv4/flow",
	} {
		if !strings.Contains(tunCfg, want) {
			t.Fatalf("tunnel+FlowSpec config missing %q:\n%s", want, tunCfg)
		}
	}

	lrCfg := vppLimitRateConfig()
	for _, want := range []string{
		"api-socket " + vppManagedAPISock + ";",
		"socket-path " + vppManagedStatsSock + ";",
		"hugepage-size default;",
		"recovery { alive-time 20; deadline 45; long-read-time 30; }",
		"dpdk false;",
		"startup-cli-file " + lrPortsCLIPath + ";",
		"rate 500kbytes/second;",
		"burst 80000;",
		"destination-port 41001;",
		"destination-port 41002;",
		"destination-port 41003;",
	} {
		if !strings.Contains(lrCfg, want) {
			t.Fatalf("limit-rate config missing %q:\n%s", want, lrCfg)
		}
	}

	natTraceCfg := vppLimitRateNATTraceConfig()
	for _, want := range []string{
		"memory { main-heap 384M; buffers 4096; hugepage-size default; }",
		"recovery { alive-time 20; deadline 45; long-read-time 30; }",
		"ethernet " + lrVPPOut + " {",
		"hook prerouting;",
		"type nat;",
		"output-interface " + lrVPPOut + ";",
		"masquerade;",
		"traffic {",
		"interface " + lrVPPIn + " {",
		"match protocol { value 17; }",
	} {
		if !strings.Contains(natTraceCfg, want) {
			t.Fatalf("NAT trace config missing %q:\n%s", want, natTraceCfg)
		}
	}
	if strings.Contains(natTraceCfg, "limit-rate") {
		t.Fatalf("NAT trace config must not combine limit-rate with nat:\n%s", natTraceCfg)
	}

	if !strings.Contains(snatCfg, "api-socket "+vppManagedAPISock+";") {
		t.Fatalf("managed firewall-links-wait config missing %s:\n%s", vppManagedAPISock, snatCfg)
	}
	extCfg := vppFWWaitConfig(fwWaitConfigSpec{externalVPP: true, withLCP: true})
	if !strings.Contains(extCfg, "api-socket /run/vpp/api.sock;") {
		t.Fatalf("external firewall-links-wait config missing /run/vpp/api.sock:\n%s", extCfg)
	}

	v := newVPP(t.TempDir())
	defaultSteps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("select default scenarios: %v", err)
	}
	if !slices.ContainsFunc(defaultSteps, func(step vppEvidenceRunStep) bool {
		return step.name == VPPScenarioFirewallLinksWaitPPPoE
	}) {
		t.Fatalf("default selectedScenarioRuns() did not include %q", VPPScenarioFirewallLinksWaitPPPoE)
	}

	v.Scenarios = []string{VPPScenarioFirewallLinksWait}
	steps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("select firewall-links-wait: %v", err)
	}
	if !needsFirewallWaitProbe(steps) || !needsNetns(steps) || needsNAT44Probe(steps) {
		t.Fatalf("unexpected probe selection for firewall-links-wait: fwWait=%v netns=%v nat44=%v",
			needsFirewallWaitProbe(steps), needsNetns(steps), needsNAT44Probe(steps))
	}

	v.Scenarios = []string{VPPScenarioFirewallLinksWaitPPPoE}
	steps, err = v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("select firewall-links-wait-pppoe: %v", err)
	}
	if !needsFirewallWaitProbe(steps) || !needsNetns(steps) || needsNAT44Probe(steps) {
		t.Fatalf("unexpected probe selection for firewall-links-wait-pppoe: fwWait=%v netns=%v nat44=%v",
			needsFirewallWaitProbe(steps), needsNetns(steps), needsNAT44Probe(steps))
	}

	v.Scenarios = []string{VPPScenarioFirewallLimitRate}
	steps, err = v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("select firewall-limit-rate: %v", err)
	}
	if !needsFirewallWaitProbe(steps) || !needsNetns(steps) {
		t.Fatalf("unexpected probe selection for firewall-limit-rate: fwWait=%v netns=%v",
			needsFirewallWaitProbe(steps), needsNetns(steps))
	}
}

// TestHasFlowSpecPassBetweenCommitParts validates Row 4's log-window check.
//
// VALIDATES: a FlowSpec pass strictly between interface reload and firewall
// reload returns true, while passes outside that window return false.
// PREVENTS: AC-4 passing when no FlowSpec pass actually raced the commit.
func TestHasFlowSpecPassBetweenCommitParts(t *testing.T) {
	outside := []string{
		"firewall: apply pass completed owners=flowspec result=applied",
		"interface config reloaded via transaction",
		"firewall config reloaded",
		"firewall: apply pass completed owners=flowspec result=applied",
	}
	if hasFlowSpecPassBetweenCommitParts(outside) {
		t.Fatal("accepted FlowSpec passes outside the interface..firewall commit window")
	}

	inside := []string{
		"interface config reloaded via transaction",
		"firewall: apply pass completed owners=flowspec result=applied is-config-apply=false",
		"firewall config reloaded",
	}
	if !hasFlowSpecPassBetweenCommitParts(inside) {
		t.Fatal("missed FlowSpec pass strictly between interface and firewall commit parts")
	}
}

// TestVPPTraceAndRateParsers validates AC-14's trace parser, order checker,
// feature-arc parser, and 10% rate tolerance check.
//
// VALIDATES: parseVPPTraceNodes extracts VPP graph nodes in order,
// traceOrderFault distinguishes ACL-before-policer from reversed order,
// parseFeatureArcOrder extracts ip4-unicast features, and withinRateTolerance
// enforces +/-10%.
// PREVENTS: silent false passes on misordered VPP graph nodes or rates
// outside the AC-14 10% band.
func TestVPPTraceAndRateParsers(t *testing.T) {
	trace := `Packet 1

00:01:23:456789: af-packet-input
  af_packet: hw_if_index 1 next-index 4
00:01:23:456790: ethernet-input
  IP4: 02:fe:00:00:62:02 -> 02:fe:00:00:62:01
00:01:23:456791: ip4-input-no-checksum
  UDP: 10.62.1.2 -> 10.62.2.2
00:01:23:456792: acl-plugin-in-ip4-fa
  acl-plugin: sw_if_index 1
00:01:23:456793: ip4-policer-classify
  policer_classify: sw_if_index 1
00:01:23:456794: nat44-ed-in2out
  NAT44_IN2OUT_ED_FAST_PATH
00:01:23:456795: ip4-lookup
  fib 0 dpo-idx 5
`
	packets := parseVPPTraceNodes(trace)
	if len(packets) != 1 {
		t.Fatalf("parsed %d packets, want 1", len(packets))
	}
	wantNodes := []string{
		"af-packet-input",
		"ethernet-input",
		"ip4-input-no-checksum",
		"acl-plugin-in-ip4-fa",
		"ip4-policer-classify",
		"nat44-ed-in2out",
		"ip4-lookup",
	}
	if !slices.Equal(packets[0], wantNodes) {
		t.Fatalf("nodes = %v, want %v", packets[0], wantNodes)
	}
	if _, fault := traceOrderFault(packets, lrNodeACL, lrNodePolicer); fault != "" {
		t.Fatalf("traceOrderFault(ACL, policer) unexpected fault: %s", fault)
	}
	if _, fault := traceOrderFault(packets, lrNodeACL, "nat44"); fault != "" {
		t.Fatalf("traceOrderFault(ACL, nat44) unexpected fault: %s", fault)
	}
	if _, fault := traceOrderFault(packets, lrNodePolicer, lrNodeACL); fault == "" {
		t.Fatal("traceOrderFault accepted reversed policer-before-ACL order")
	}

	featText := `[15] ip4-unicast:
  [ 0]: acl-plugin-in-ip4-fa
  [ 1]: ip4-policer-classify
  [ 2]: nat44-ed-in2out
[16] ip4-output:
  [ 0]: acl-plugin-out-ip4-fa
`
	arc := parseFeatureArcOrder(featText, "ip4-unicast")
	if !slices.Equal(arc, []string{"acl-plugin-in-ip4-fa", "ip4-policer-classify", "nat44-ed-in2out"}) {
		t.Fatalf("ip4-unicast arc = %v", arc)
	}

	if !withinRateTolerance(512000) {
		t.Fatal("exact target rate failed tolerance")
	}
	if !withinRateTolerance(461000) || !withinRateTolerance(563000) {
		t.Fatal("rate inside +/-10% failed tolerance")
	}
	if withinRateTolerance(450000) || withinRateTolerance(570000) {
		t.Fatal("rate outside +/-10% passed tolerance")
	}
}

// TestFWWaitCLIParsersAndPPPoELatency validates JSON decoders for OSPF, BGP,
// deny-ACL detection, and PPPoE R-7 maximum latency calculation.
//
// VALIDATES: OSPF/BGP JSON parsers read live states, denyACLTagPresent detects
// ze-hold/deny, and computePPPoEMaxWaitMs returns exact max ms and missing IPs.
// PREVENTS: silent decode drift hiding down BGP/OSPF sessions or silent PPPoE
// sessions.
func TestFWWaitCLIParsersAndPPPoELatency(t *testing.T) {
	if !denyACLTagPresent("acl-index 0 count 2 tag {ze-hold/deny}\n") {
		t.Fatal("denyACLTagPresent missed ze-hold/deny")
	}
	if denyACLTagPresent("acl-index 0 count 2 tag {ze/ze_edge/filter-main}\n") {
		t.Fatal("denyACLTagPresent matched unrelated tag")
	}

	state, ok, err := parseOSPFInterfaceState(`[{"name":"in0","state":"Down"}]`)
	if err != nil || !ok || state != "Down" {
		t.Fatalf("parseOSPFInterfaceState = (%q, %v, %v)", state, ok, err)
	}
	envState, envOK, envErr := parseOSPFInterfaceState(`{"interfaces":[{"name":"in0","state":"Point-to-Point"}]}`)
	if envErr != nil || !envOK || envState != "Point-to-Point" {
		t.Fatalf("parseOSPFInterfaceState(envelope) = (%q, %v, %v)", envState, envOK, envErr)
	}
	bgpStates, err := parseBGPNeighborStates(`[{"name":"bgp4","state":"Established"},{"name":"bgp6","state":"Established"}]`)
	if err != nil || bgpStates["bgp4"] != "Established" || bgpStates["bgp6"] != "Established" {
		t.Fatalf("parseBGPNeighborStates = (%v, %v)", bgpStates, err)
	}

	base := time.Now().UnixNano()
	rep := fwWaitPPPoEReport{
		Requested: 2,
		Opened:    2,
		Sessions: []fwWaitPPPoESessionReport{
			{Index: 0, IP: "10.61.200.2", PPPUpUnixNs: base},
			{Index: 1, IP: "10.61.200.3", PPPUpUnixNs: base},
		},
	}
	recv := fwWaitRecvSnapshot{
		BySource: map[string]fwWaitRecvBucket{
			"10.61.200.2": {Permitted: 5, FirstPermitNs: base + int64(12*time.Millisecond)},
			"10.61.200.3": {Permitted: 5, FirstPermitNs: base + int64(45*time.Millisecond)},
		},
	}
	maxMs, missing := computePPPoEMaxWaitMs(rep, recv)
	if len(missing) != 0 || maxMs < 44.9 || maxMs > 45.1 {
		t.Fatalf("computePPPoEMaxWaitMs = (%.2f, %v), want (45.0, nil)", maxMs, missing)
	}
}

func TestFWWaitVPPInterfaceNamesFitIFNAMSIZ(t *testing.T) {
	for _, name := range []string{fwWaitVPPIn, fwWaitVPPOut, fwWaitVPPIn3, fwWaitVPPPPPoE} {
		if name == "" {
			t.Fatal("VPP LCP interface name is empty")
		}
		if len(name) > 15 {
			t.Fatalf("VPP LCP interface name %q has length %d, max 15", name, len(name))
		}
	}
}
