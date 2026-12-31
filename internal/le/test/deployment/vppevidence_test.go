package testdeployment

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestVPPScenarioTableNamesEveryProducerScenario validates the complete and
// ordered producer population.
//
// VALIDATES: the eight legacy effective-VPP scenarios, mpls-label-pop,
// fib-ecmp, fib-stale-sweep, fib-vrf-table, firewall-nat44,
// firewall-links-wait, firewall-links-wait-pppoe, firewall-limit-rate, and
// telemetry-stat-groups are represented as data, in execution order.
// PREVENTS: a scenario disappearing while the command still reports a pass.
func TestVPPScenarioTableNamesEveryProducerScenario(t *testing.T) {
	want := []string{
		VPPScenarioIPsec,
		VPPScenarioIPv4FIB,
		VPPScenarioMPLSFIB,
		VPPScenarioMPLSLabelPop,
		VPPScenarioFIBECMP,
		VPPScenarioFIBStaleSweep,
		VPPScenarioFIBVRFTable,
		VPPScenarioTrafficInterface,
		VPPScenarioTrafficProtocol,
		VPPScenarioTrafficDSCP,
		VPPScenarioTrafficMultiClass,
		VPPScenarioFirewall,
		VPPScenarioFirewallNAT44,
		VPPScenarioFirewallLinksWait,
		VPPScenarioFirewallLinksWaitPPPoE,
		VPPScenarioFirewallLimitRate,
		VPPScenarioTelemetryStatGroups,
	}
	got := make([]string, 0, len(want))
	for _, step := range newVPP(t.TempDir()).scenarioRuns() {
		got = append(got, step.name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scenarioRuns() = %v, want %v", got, want)
	}
	if len(want) != 17 {
		t.Fatalf("the absolute scenario count is %d, want 17", len(want))
	}
}

// TestParseVPPInterfaceAnswersTheCreatedLoopback validates both VPP output
// forms and the producer's fallback.
//
// VALIDATES: the created loopback is used for every later scenario.
// PREVENTS: a parser selecting an unrelated token from VPP output.
func TestParseVPPInterfaceAnswersTheCreatedLoopback(t *testing.T) {
	for _, tt := range []struct {
		name string
		text string
		want string
	}{
		{name: "named", text: "loop7\n", want: "loop7"},
		{name: "sentence", text: "create loopback interface loop12\n", want: "loop12"},
		{name: "fallback", text: "created\n", want: "loop0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseVPPInterface(tt.text); got != tt.want {
				t.Fatalf("parseVPPInterface(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

// TestParseVPPInterfaceIndexRejectsMissingAndInvalidIndexes validates the
// boundary that feeds the IPsec probe.
//
// VALIDATES: only the exact interface row supplies its numeric index.
// PREVENTS: an absent or malformed index silently becoming zero.
func TestParseVPPInterfaceIndexRejectsMissingAndInvalidIndexes(t *testing.T) {
	if got, err := parseVPPInterfaceIndex("loop0 7 up\n", "loop0"); err != nil || got != 7 {
		t.Fatalf("parse index = %d, %v", got, err)
	}
	for _, text := range []string{"loop1 7 up\n", "loop0 nope up\n"} {
		if _, err := parseVPPInterfaceIndex(text, "loop0"); err == nil {
			t.Fatalf("parseVPPInterfaceIndex(%q) succeeded", text)
		}
	}
}

// TestParseIPsecProbeRequiresEveryCleanupAndStateID validates the probe report
// as one complete boundary.
//
// VALIDATES: the probe ran both the close-cleanup and persistent-state halves.
// PREVENTS: a partial probe output becoming valid IPsec evidence.
func TestParseIPsecProbeRequiresEveryCleanupAndStateID(t *testing.T) {
	valid := "ze-vpp-ipsec:spd-id=41\n" +
		"ze-vpp-ipsec:sad-id=42\n" +
		"ze-vpp-ipsec:close-removed-spi=43\n" +
		"ze-vpp-ipsec:close-removed-spd-id=44\n"
	ids, err := parseIPsecProbe(valid)
	if err != nil {
		t.Fatalf("parse valid output: %v", err)
	}
	if ids.SPD != "41" || ids.CloseSPD != "44" {
		t.Fatalf("parsed ids = %#v", ids)
	}

	for _, remove := range []string{
		"ze-vpp-ipsec:spd-id=41\n",
		"ze-vpp-ipsec:sad-id=42\n",
		"ze-vpp-ipsec:close-removed-spi=43\n",
		"ze-vpp-ipsec:close-removed-spd-id=44\n",
	} {
		broken := valid
		broken = removeOne(broken, remove)
		if _, err := parseIPsecProbe(broken); err == nil {
			t.Fatalf("probe without %q succeeded", remove)
		}
	}
	if _, err := parseIPsecProbe(valid + "--- SKIP: TestVPPRealDataplaneInstalls\n"); err == nil {
		t.Fatal("a skipped probe succeeded")
	}
}

// TestVPPQueryFailureIsAnOperatingError validates the fail-closed difference
// from the script.
//
// VALIDATES: failed VPP queries do not contribute payload evidence.
// PREVENTS: an error line that repeats the query needle becoming a pass.
func TestVPPQueryFailureIsAnOperatingError(t *testing.T) {
	_, err := requireVPPQuery("show ip fib 10.20.0.0/24: unknown input", false, "show ip fib")
	if err == nil {
		t.Fatal("a failed query was accepted")
	}
	if got, err := requireVPPQuery("10.20.0.0/24 via 10.0.0.1", true, "show ip fib"); err != nil || got == "" {
		t.Fatalf("a successful query returned %q, %v", got, err)
	}
}

// TestVPPFailureStopsAtTheFirstScenario validates the report branch used by
// every scenario runner.
//
// VALIDATES: later scenarios do not run after the shared VPP state is untrusted.
// PREVENTS: a final pass overwriting an earlier proof failure.
func TestVPPFailureStopsAtTheFirstScenario(t *testing.T) {
	if empty := finishVPPScenario(VPPScenarioIPsec, nil); empty.Verdict != VPPProofFail {
		t.Fatalf("a scenario with no checks answered %s", empty.Verdict.String())
	}
	report := VPPReport{}
	appendVPPScenario(&report, VPPScenarioReport{Scenario: VPPScenarioIPsec, Verdict: VPPProofPass})
	if !appendVPPScenario(&report, VPPScenarioReport{Scenario: VPPScenarioIPv4FIB, Verdict: VPPProofFail}) {
		t.Fatal("the failed scenario did not request a stop")
	}
	if len(report.Scenarios) != 2 || report.Passed {
		t.Fatalf("report after failure = %#v", report)
	}
}

// TestVPPBuildErrorsStayOperatingErrors validates that the action does not
// manufacture a report verdict for a missing prerequisite.
//
// VALIDATES: operating failures are errors, not proof failures.
// PREVENTS: a missing Docker binary producing a valid-looking failed scenario.
func TestVPPBuildErrorsStayOperatingErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	run := newVPP(t.TempDir())
	run.Progress = nil
	report, err := run.Run(t.Context())
	if err == nil {
		t.Fatal("a run without docker returned no operating error")
	}
	if len(report.Scenarios) != 0 {
		t.Fatalf("an operating error manufactured %d scenario verdicts", len(report.Scenarios))
	}
	if vppExitCode(report.Passed, err) != 1 {
		t.Fatal("an operating error exited zero")
	}
}

// TestVPPSelectedScenariosFilterAndOrder validates scenario filtering,
// declaration-order preservation, and conditional IPsec probe selection.
//
// VALIDATES: an empty selector runs all seventeen scenarios; a non-empty selector
// runs only the named scenarios in declaration order and drops the IPsec probe
// build whenever ipsec is not selected.
// PREVENTS: scenario filtering reordering steps, duplicating runs, or forcing
// an unrelated ike/dataplane build during FIB/MPLS runs.
func TestVPPSelectedScenariosFilterAndOrder(t *testing.T) {
	v := newVPP(t.TempDir())
	all, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("empty selection failed: %v", err)
	}
	if len(all) != 17 {
		t.Fatalf("empty selection returned %d scenarios, want 17", len(all))
	}
	if !needsIPsecProbe(all) {
		t.Fatal("default selection did not request the IPsec probe")
	}
	if !needsNAT44Probe(all) {
		t.Fatal("default selection did not request the NAT44 probe")
	}
	if !needsFirewallWaitProbe(all) {
		t.Fatal("default selection did not request the firewall-wait probe")
	}

	v.Scenarios = []string{VPPScenarioFIBStaleSweep, VPPScenarioIPv4FIB, VPPScenarioFIBECMP, VPPScenarioIPv4FIB}
	fibSteps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("FIB selection failed: %v", err)
	}
	gotFIB := make([]string, 0, len(fibSteps))
	for _, step := range fibSteps {
		gotFIB = append(gotFIB, step.name)
	}
	wantFIB := []string{VPPScenarioIPv4FIB, VPPScenarioFIBECMP, VPPScenarioFIBStaleSweep}
	if !reflect.DeepEqual(gotFIB, wantFIB) {
		t.Fatalf("FIB selection = %v, want %v", gotFIB, wantFIB)
	}
	if needsIPsecProbe(fibSteps) {
		t.Fatal("FIB selection requested the IPsec probe without ipsec selected")
	}
	if needsNAT44Probe(fibSteps) {
		t.Fatal("FIB selection requested the NAT44 probe without firewall-nat44 selected")
	}
	if !needsExternalVPP(fibSteps) {
		t.Fatal("FIB selection containing fib-stale-sweep did not request external VPP")
	}

	v.Scenarios = []string{
		VPPScenarioIPv4FIB,
		VPPScenarioMPLSFIB,
		VPPScenarioMPLSLabelPop,
		VPPScenarioFIBECMP,
		VPPScenarioFIBVRFTable,
		VPPScenarioFirewallLinksWaitPPPoE,
		VPPScenarioFirewallLimitRate,
		VPPScenarioTelemetryStatGroups,
	}
	managedSteps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("managed evidence selection failed: %v", err)
	}
	if needsExternalVPP(managedSteps) {
		t.Fatal("managed evidence selection unexpectedly requested external VPP")
	}

	if !strings.Contains(vppExternalConfig, "api-socket /run/vpp/api.sock;") {
		t.Fatalf("vppExternalConfig must use external /run/vpp/api.sock:\n%s", vppExternalConfig)
	}
	if extFIB := vppStaticFIBConfig(nil); !strings.Contains(extFIB, "api-socket /run/vpp/api.sock;") {
		t.Fatalf("vppStaticFIBConfig must use external /run/vpp/api.sock:\n%s", extFIB)
	}
	if managedFIB := vppStaticFIBConfigWithPorts(nil, ""); !strings.Contains(managedFIB, "api-socket "+vppManagedAPISock+";") {
		t.Fatalf("vppStaticFIBConfigWithPorts must use %s:\n%s", vppManagedAPISock, managedFIB)
	}
	if mplsFIB := vppFIBConfigWithPorts(true, ""); !strings.Contains(mplsFIB, "api-socket "+vppManagedAPISock+";") {
		t.Fatalf("vppFIBConfigWithPorts must use %s:\n%s", vppManagedAPISock, mplsFIB)
	}

	v.Scenarios = []string{VPPScenarioFirewall, VPPScenarioIPsec}
	withIPsec, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("ipsec selection failed: %v", err)
	}
	gotIPsec := make([]string, 0, len(withIPsec))
	for _, step := range withIPsec {
		gotIPsec = append(gotIPsec, step.name)
	}
	wantIPsec := []string{VPPScenarioIPsec, VPPScenarioFirewall}
	if !reflect.DeepEqual(gotIPsec, wantIPsec) {
		t.Fatalf("ipsec selection = %v, want %v", gotIPsec, wantIPsec)
	}
	if !needsIPsecProbe(withIPsec) {
		t.Fatal("selection containing ipsec did not request the IPsec probe")
	}
}

// TestVPPUnknownScenarioRefusedBeforeDocker validates that unknown scenario
// names are refused before looking up binaries, building daemons, or starting
// Docker, and that the CLI action exits with the usage code.
//
// VALIDATES: an unknown scenario name returns an error naming both the bad
// input and every declared scenario, and `test deployment vpp scenario <bad>`
// exits 2 without invoking Docker.
// PREVENTS: a typo burning minutes on a daemon build or silently running zero
// scenarios and reporting a pass.
func TestVPPUnknownScenarioRefusedBeforeDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	run := newVPP(t.TempDir())
	run.Progress = nil
	run.Scenarios = []string{VPPScenarioIPv4FIB, "no-such-scenario"}

	report, err := run.Run(t.Context())
	if err == nil {
		t.Fatal("unknown scenario succeeded")
	}
	msg := err.Error()
	if !strings.Contains(msg, "no-such-scenario") {
		t.Fatalf("error did not name the unknown scenario: %s", msg)
	}
	for _, step := range run.scenarioRuns() {
		if !strings.Contains(msg, step.name) {
			t.Fatalf("error did not list valid scenario %q: %s", step.name, msg)
		}
	}
	if len(report.Scenarios) != 0 {
		t.Fatalf("unknown scenario produced %d scenario verdicts", len(report.Scenarios))
	}

	_, code := Answer([]string{"vpp", vppScenarioKeyword, "no-such-scenario"})
	if code != composeUsageExit {
		t.Fatalf("Answer with unknown scenario exited %d, want %d", code, composeUsageExit)
	}
}

func removeOne(text, part string) string {
	at := -1
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			at = i
			break
		}
	}
	if at < 0 {
		return text
	}
	return text[:at] + text[at+len(part):]
}

// TestVPPNAT44ConfigAndParsers validates the pure configuration renderer and
// output parsers of the firewall-nat44 scenario.
//
// VALIDATES: vppNAT44Config renders exact masquerade, snat, dnat and filter
// blocks; nat44ParsePeer, nat44ParseICMPSource, nat44ShowAddressesMatches and
// nat44CleanStateFault distinguish translated, untranslated and leaked state.
// PREVENTS: malformed scenario configs or parsers accepting untranslated
// replies as translated NAT proof.
func TestVPPNAT44ConfigAndParsers(t *testing.T) {
	masq := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		withDNAT:        true,
		withExtraFilter: true,
	})
	for _, want := range []string{
		"output-interface tap42;",
		"masquerade;",
		"input-interface tap42;",
		"destination-address 203.0.113.1/32;",
		`dnat { to "10.44.1.2:8080"; }`,
		"priority -101;",
	} {
		if !strings.Contains(masq, want) {
			t.Fatalf("masquerade config missing %q:\n%s", want, masq)
		}
	}

	flushFalse := false
	snat := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceSNAT,
		snatRange:       nat44SNATPoolInitial,
		flushOnShutdown: &flushFalse,
	})
	for _, want := range []string{
		"flush-on-shutdown false;",
		`snat { to "203.0.113.10-203.0.113.12"; }`,
	} {
		if !strings.Contains(snat, want) {
			t.Fatalf("snat config missing %q:\n%s", want, snat)
		}
	}

	tun := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIface:        nat44TunnelName,
		outIfaceAddr:    nat44FollowLiveIP + "/24",
		greTunnelLocal:  nat44TunnelLocalIP,
		greTunnelRemote: nat44TunnelRemote2IP,
		greTunnelAddr:   nat44TunnelOverlayRtr + "/24",
	})
	for _, want := range []string{
		"ethernet tap42 {",
		"address [ 203.0.113.3/24 ];",
		"tunnel gretun0 {",
		"local { ip 203.0.113.1; }",
		"remote { ip 203.0.113.30; }",
		"address [ 198.51.100.1/24 ];",
		"output-interface gretun0;",
	} {
		if !strings.Contains(tun, want) {
			t.Fatalf("tunnel/address-follow config missing %q:\n%s", want, tun)
		}
	}

	peer, ok := nat44ParsePeer("noise\nNAT44-REPLY:outside peer=203.0.113.1 data=hello\n")
	if !ok || peer != "203.0.113.1" {
		t.Fatalf("nat44ParsePeer = (%q, %v), want (203.0.113.1, true)", peer, ok)
	}
	if _, ok := nat44ParsePeer("no reply marker"); ok {
		t.Fatal("nat44ParsePeer accepted output without reply prefix")
	}

	icmpSrc, ok := nat44ParseICMPSource("NAT44-ICMP-SRC:203.0.113.10\n")
	if !ok || icmpSrc != "203.0.113.10" {
		t.Fatalf("nat44ParseICMPSource = (%q, %v), want (203.0.113.10, true)", icmpSrc, ok)
	}
	if _, ok := nat44ParseICMPSource("NAT44-ICMP-SRC:   "); ok {
		t.Fatal("nat44ParseICMPSource accepted blank address")
	}

	if !nat44ShowAddressesMatches("203.0.113.10\n203.0.113.11\n", []string{nat44SNATAddr0, nat44SNATAddr1}, []string{nat44SNATAddr2}) {
		t.Fatal("nat44ShowAddressesMatches rejected exact shrunk pool")
	}
	if nat44ShowAddressesMatches("203.0.113.10\n203.0.113.11\n203.0.113.12\n", []string{nat44SNATAddr0, nat44SNATAddr1}, []string{nat44SNATAddr2}) {
		t.Fatal("nat44ShowAddressesMatches accepted leftover address")
	}
	if fault := nat44CleanStateFault("NAT44 pool addresses:\n", "NAT44 static mappings:\n", "NAT44 interfaces:\n"); fault != "" {
		t.Fatalf("nat44CleanStateFault reported %q on empty state", fault)
	}
	if fault := nat44CleanStateFault("203.0.113.10", "", ""); fault == "" {
		t.Fatal("nat44CleanStateFault missed leftover pool address")
	}
	if fault := nat44CleanStateFault(nat44SwapExtraIP, "", ""); fault == "" {
		t.Fatal("nat44CleanStateFault missed leftover swap pool address")
	}
	if fault := nat44CleanStateFault("", " tcp local 10.44.1.2:8080 external 203.0.113.1:8443 vrf 0 out2in-only\n", ""); fault == "" {
		t.Fatal("nat44CleanStateFault missed leftover DNAT mapping")
	}
	if fault := nat44CleanStateFault("", " RESERVED local 127.0.0.1:65535 external tap42:65535 vrf 0\n", ""); fault == "" {
		t.Fatal("nat44CleanStateFault missed leftover ownership mapping")
	}
	if fault := nat44CleanStateFault("", "", " tap42 output-feature in out\n"); fault == "" {
		t.Fatal("nat44CleanStateFault missed leftover output interface")
	}
}

// TestVPPNAT44LifecycleHelpers validates the Phase 5 config rendering, refusal
// matching, single-listing validation, and delayed-socket startup config.
//
// VALIDATES: custom dnatDestIP renders in vppNAT44Config, nat44ReloadRefusalFault
// requires the foreign IP and foreign/fix text, nat44SingleListingFault accepts
// single-listed state (including A-7's resolved+bound outside pair) and catches
// every duplicate or missing object, and nat44DelayedSocketStartupConfig binds
// api.early without disturbing cli.sock or linux-cp.
// PREVENTS: silent duplicate VPP NAT objects after Ze restart or false passes
// when a reload refusal omits the foreign pool address.
func TestVPPNAT44LifecycleHelpers(t *testing.T) {
	swapCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:       nat44SourceSNAT,
		outIfaceAddr: nat44FollowOfflineIP + "/24",
		snatRange:    nat44SwapRange,
		withDNAT:     true,
		dnatDestIP:   nat44FollowOfflineIP,
	})
	for _, want := range []string{
		"address [ 203.0.113.4/24 ];",
		`snat { to "203.0.113.4-203.0.113.5"; }`,
		"destination-address 203.0.113.4/32;",
		`dnat { to "10.44.1.2:8080"; }`,
	} {
		if !strings.Contains(swapCfg, want) {
			t.Fatalf("swap config missing %q:\n%s", want, swapCfg)
		}
	}

	if fault := nat44ReloadRefusalFault(
		"reload error: VPP NAT44 pool holds foreign address 203.0.113.12",
		"fix: vppctl nat44 add address 203.0.113.12 del",
	); fault != "" {
		t.Fatalf("nat44ReloadRefusalFault rejected valid refusal: %s", fault)
	}
	if fault := nat44ReloadRefusalFault(
		"reload error: VPP NAT44 pool holds foreign address 203.0.113.99",
		"",
	); fault == "" {
		t.Fatal("nat44ReloadRefusalFault accepted refusal missing expected foreign IP")
	}
	if fault := nat44ReloadRefusalFault(
		"reload error: timeout on 203.0.113.12",
		"",
	); fault == "" {
		t.Fatal("nat44ReloadRefusalFault accepted refusal without foreign or nat44 add address")
	}

	goodAddrs := "NAT44 pool addresses:\n203.0.113.1\n  tenant VRF independent\nNAT44 twice-nat pool addresses:\n"
	goodMappings := "NAT44 static mappings:\n" +
		" tcp local 10.44.1.2:8080 external 203.0.113.1:8443 vrf 0 out2in-only\n" +
		" RESERVED local 127.0.0.1:65535 external 203.0.113.1:65535 vrf 0 out2in-only\n" +
		" RESERVED local 127.0.0.1:65535 external tap42:65535 vrf 0\n"
	goodIfaces := "NAT44 interfaces:\n tap42 output-feature in out\n"

	if fault := nat44SingleListingFault(goodAddrs, goodMappings, goodIfaces); fault != "" {
		t.Fatalf("nat44SingleListingFault rejected valid A-7 state: %s", fault)
	}

	badCases := []struct {
		name                    string
		addrs, mappings, ifaces string
	}{
		{
			name:     "duplicate pool address",
			addrs:    goodAddrs + "203.0.113.1\n",
			mappings: goodMappings,
			ifaces:   goodIfaces,
		},
		{
			name:     "wrong pool address",
			addrs:    "NAT44 pool addresses:\n203.0.113.4\n",
			mappings: goodMappings,
			ifaces:   goodIfaces,
		},
		{
			name:     "duplicate DNAT mapping",
			addrs:    goodAddrs,
			mappings: goodMappings + " tcp local 10.44.1.2:8080 external 203.0.113.1:8443 vrf 0 out2in-only\n",
			ifaces:   goodIfaces,
		},
		{
			name:     "leftover pool record",
			addrs:    goodAddrs,
			mappings: goodMappings + " RESERVED local 203.0.113.11:1 external 203.0.113.10:1 vrf 0 out2in-only\n",
			ifaces:   goodIfaces,
		},
		{
			name:     "duplicate outside record line",
			addrs:    goodAddrs,
			mappings: goodMappings + " RESERVED local 127.0.0.1:65535 external tap42:65535 vrf 0\n",
			ifaces:   goodIfaces,
		},
		{
			name:     "missing outside record",
			addrs:    goodAddrs,
			mappings: "NAT44 static mappings:\n tcp local 10.44.1.2:8080 external 203.0.113.1:8443 vrf 0 out2in-only\n",
			ifaces:   goodIfaces,
		},
		{
			name:     "duplicate interface line",
			addrs:    goodAddrs,
			mappings: goodMappings,
			ifaces:   goodIfaces + " tap42 output-feature in out\n",
		},
		{
			name:     "interface missing output-feature",
			addrs:    goodAddrs,
			mappings: goodMappings,
			ifaces:   "NAT44 interfaces:\n tap42 out\n",
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if fault := nat44SingleListingFault(tc.addrs, tc.mappings, tc.ifaces); fault == "" {
				t.Fatalf("nat44SingleListingFault accepted %s", tc.name)
			}
		})
	}

	delayed := nat44DelayedSocketStartupConfig()
	if !strings.Contains(delayed, "socket-name "+nat44EarlyAPISocket) {
		t.Fatalf("delayed startup config missing %s:\n%s", nat44EarlyAPISocket, delayed)
	}
	if strings.Contains(delayed, "socket-name "+nat44APISocket) {
		t.Fatalf("delayed startup config still binds %s:\n%s", nat44APISocket, delayed)
	}
	if !strings.Contains(delayed, "linux_cp_plugin.so") {
		t.Fatalf("delayed startup config lost linux-cp plugin:\n%s", delayed)
	}
	if !hasTap42OutputFeature(goodIfaces) {
		t.Fatal("hasTap42OutputFeature rejected valid tap42 output-feature line")
	}
	if hasTap42OutputFeature("NAT44 interfaces:\n tap42 in\n") {
		t.Fatal("hasTap42OutputFeature accepted tap42 without output-feature")
	}
}

// TestVPPEvidenceContainerSpecScopesSysAdmin validates that SYS_ADMIN is
// granted to the VPP evidence container only when a selected scenario needs
// `ip netns add` (firewall-nat44), never --privileged, and without mutating
// vppIface.containerSpec.
//
// VALIDATES: evidenceContainerSpec adds SYS_ADMIN if and only if withNetns is
// true, never passes --privileged to docker create, and leaves containerSpec
// with NET_ADMIN alone.
// PREVENTS: granting SYS_ADMIN or --privileged to unrelated VPP scenarios or
// failing firewall-nat44 with EPERM on `ip netns add`.
func TestVPPEvidenceContainerSpecScopesSysAdmin(t *testing.T) {
	v := newVPP(t.TempDir())
	work := filepath.Join(v.Tree, "tmp", "evidence", "vpp-real-1")

	withoutNetns := v.evidenceContainerSpec("ze-vpp-evidence-1", work, false)
	if slices.Contains(withoutNetns.Capabilities, bgpCapabilitySysAdmin) {
		t.Fatalf("evidenceContainerSpec(withNetns=false) unexpectedly granted %s: %v",
			bgpCapabilitySysAdmin, withoutNetns.Capabilities)
	}
	if !slices.Contains(withoutNetns.Capabilities, capabilityNetAdmin) {
		t.Fatalf("evidenceContainerSpec(withNetns=false) missing %s: %v",
			capabilityNetAdmin, withoutNetns.Capabilities)
	}
	if line := strings.Join(detachedArgv(t, withoutNetns), " "); strings.Contains(line, "--privileged") {
		t.Fatalf("evidenceContainerSpec(withNetns=false) passed --privileged: %s", line)
	}

	withNetns := v.evidenceContainerSpec("ze-vpp-evidence-1", work, true)
	if !slices.Contains(withNetns.Capabilities, capabilityNetAdmin) {
		t.Fatalf("evidenceContainerSpec(withNetns=true) missing %s: %v",
			capabilityNetAdmin, withNetns.Capabilities)
	}
	if !slices.Contains(withNetns.Capabilities, bgpCapabilitySysAdmin) {
		t.Fatalf("evidenceContainerSpec(withNetns=true) missing %s: %v",
			bgpCapabilitySysAdmin, withNetns.Capabilities)
	}
	line := strings.Join(detachedArgv(t, withNetns), " ")
	if strings.Contains(line, "--privileged") {
		t.Fatalf("evidenceContainerSpec(withNetns=true) passed --privileged: %s", line)
	}
	if !strings.Contains(line, "--cap-add "+bgpCapabilitySysAdmin) {
		t.Fatalf("evidenceContainerSpec(withNetns=true) missing --cap-add %s in argv: %s",
			bgpCapabilitySysAdmin, line)
	}

	// Ensure vppIface.containerSpec remains untouched with NET_ADMIN alone.
	base := v.containerSpec("ze-vpp-iface-1", work)
	if slices.Contains(base.Capabilities, bgpCapabilitySysAdmin) {
		t.Fatalf("vppIface.containerSpec was mutated to include %s: %v",
			bgpCapabilitySysAdmin, base.Capabilities)
	}
}
