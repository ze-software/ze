package testdeployment

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// ipsecTunnelMissingCapsDocker is a docker stub that records every invocation
// and refuses kernel-capabilities with an absent IPsec capability, while
// failing image inspect so any run reaching readyImage is caught.
const ipsecTunnelMissingCapsDocker = `#!/bin/sh
echo "$*" >> "$DOCKER_RECORD"
case "$*" in
*KernelVersion*) echo 6.8.0-117-generic ;;
*SecurityOptions*) echo '["name=seccomp,profile=builtin","name=cgroupns"]' ;;
*kernel-capabilities*)
  echo '{"ready": false, "capabilities": [{"subsystem": "ipsec", "kernel": "CONFIG_XFRM_USER", "state": "absent", "reason": "NETLINK_XFRM: protocol not supported"}]}'
  exit 1 ;;
"image inspect"*) exit 1 ;;
esac
exit 0
`

// TestVPPIPsecTunnelScenarioWiringAndCapabilities validates opt-in registration
// of ipsec-vpp-tunnel, scenario-scoped kernel capabilities, netns/CAP_SYS_ADMIN
// scoping, and pre-flight refusal on a stub Docker host lacking IPsec kernel
// capabilities.
//
// VALIDATES: scenarioRuns stays 17 pure-VPP scenarios with
// KernelCapabilitiesNone; optInScenarioRuns registers ipsec-vpp-tunnel;
// selecting ipsec-vpp-tunnel requests KernelCapabilitiesRequired("ipsec",
// "ipsec-esp-*", "ipsec-transform-*") and needsNetns (CAP_SYS_ADMIN, never
// --privileged), drops unrelated probes, and refuses a host lacking IPsec
// capabilities before image inspect.
// PREVENTS: turning the default pure-VPP run kernel-dependent, granting
// --privileged, or letting ipsec-vpp-tunnel start VPP on a host without Linux
// IPsec support.
func TestVPPIPsecTunnelScenarioWiringAndCapabilities(t *testing.T) {
	v := newVPP(t.TempDir())
	defaultSteps := v.scenarioRuns()
	if len(defaultSteps) != 17 {
		t.Fatalf("scenarioRuns() count = %d, want 17", len(defaultSteps))
	}
	for _, step := range defaultSteps {
		if step.name == VPPScenarioIPsecVPPTunnel {
			t.Fatalf("default scenarioRuns() must not include opt-in scenario %q", VPPScenarioIPsecVPPTunnel)
		}
	}
	if got := evidenceKernelCapabilities(defaultSteps); !reflect.DeepEqual(got, interoplab.KernelCapabilitiesNone()) {
		t.Fatalf("evidenceKernelCapabilities(default) = %#v, want KernelCapabilitiesNone", got)
	}

	optIn := v.optInScenarioRuns()
	foundOptIn := false
	for _, step := range optIn {
		if step.name == VPPScenarioIPsecVPPTunnel {
			foundOptIn = true
			break
		}
	}
	if !foundOptIn {
		t.Fatalf("optInScenarioRuns() does not include %q", VPPScenarioIPsecVPPTunnel)
	}

	v.Scenarios = []string{VPPScenarioIPsecVPPTunnel}
	tunnelSteps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("selectedScenarioRuns(%q) failed: %v", VPPScenarioIPsecVPPTunnel, err)
	}
	if len(tunnelSteps) != 1 || tunnelSteps[0].name != VPPScenarioIPsecVPPTunnel {
		t.Fatalf("selectedScenarioRuns = %v, want [%s]", tunnelSteps, VPPScenarioIPsecVPPTunnel)
	}
	if needsIPsecProbe(tunnelSteps) {
		t.Fatal("ipsec-vpp-tunnel unexpectedly requested the GoVPP ipsec probe binary")
	}
	if needsNAT44Probe(tunnelSteps) {
		t.Fatal("ipsec-vpp-tunnel unexpectedly requested the NAT44 probe binary")
	}
	if needsFirewallWaitProbe(tunnelSteps) {
		t.Fatal("ipsec-vpp-tunnel unexpectedly requested the firewall-wait probe binary")
	}

	wantCaps := interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")
	if got := evidenceKernelCapabilities(tunnelSteps); !reflect.DeepEqual(got, wantCaps) {
		t.Fatalf("evidenceKernelCapabilities(tunnel) = %#v, want %#v", got, wantCaps)
	}
	if !needsNetns(tunnelSteps) {
		t.Fatal("needsNetns(ipsec-vpp-tunnel) = false, want true")
	}

	v.Scenarios = []string{VPPScenarioIPsec, VPPScenarioIPv4FIB}
	pureSteps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("selectedScenarioRuns(pure) failed: %v", err)
	}
	if needsNetns(pureSteps) {
		t.Fatal("needsNetns(ipsec, ipv4-fib) = true, want false")
	}
	if got := evidenceKernelCapabilities(pureSteps); !reflect.DeepEqual(got, interoplab.KernelCapabilitiesNone()) {
		t.Fatalf("evidenceKernelCapabilities(pure) = %#v, want KernelCapabilitiesNone", got)
	}

	work := filepath.Join(v.Tree, "tmp", "evidence", "vpp-real-ipsec-tunnel")
	spec := v.evidenceContainerSpec("ze-vpp-evidence-ipsec-tunnel", work, needsNetns(tunnelSteps))
	if !slices.Contains(spec.Capabilities, capabilityNetAdmin) {
		t.Fatalf("container spec missing %s: %v", capabilityNetAdmin, spec.Capabilities)
	}
	if !slices.Contains(spec.Capabilities, bgpCapabilitySysAdmin) {
		t.Fatalf("container spec missing %s: %v", bgpCapabilitySysAdmin, spec.Capabilities)
	}
	if line := strings.Join(detachedArgv(t, spec), " "); strings.Contains(line, "--privileged") {
		t.Fatalf("container spec passed --privileged: %s", line)
	}

	// Pre-flight refusal on a stub Docker host missing IPsec kernel capabilities.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(ipsecTunnelMissingCapsDocker), 0o755); err != nil { //nolint:gosec // test stub executable on isolated PATH
		t.Fatalf("write docker stub: %v", err)
	}
	record := filepath.Join(bin, "record")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_RECORD", record)
	t.Setenv("DOCKER_HOST", stubDaemon)
	t.Setenv("NO_BUILD", "1")

	tree := t.TempDir()
	run := newVPP(tree)
	run.Progress = nil
	run.Scenarios = []string{VPPScenarioIPsecVPPTunnel}
	daemon := filepath.Join(tree, daemonRel(run.Goarch))
	if err := os.MkdirAll(filepath.Dir(daemon), 0o750); err != nil {
		t.Fatalf("mkdir daemon dir: %v", err)
	}
	if err := os.WriteFile(daemon, []byte("stand-in"), 0o600); err != nil {
		t.Fatalf("write stand-in daemon: %v", err)
	}

	_, runErr := run.Run(t.Context())
	if runErr == nil {
		t.Fatal("ipsec-vpp-tunnel proceeded on a host lacking IPsec kernel capabilities")
	}
	for _, want := range []string{"ipsec", "CONFIG_XFRM_USER", "6.8.0-117-generic"} {
		if !strings.Contains(runErr.Error(), want) {
			t.Errorf("pre-flight refusal does not name %q: %v", want, runErr)
		}
	}
	recorded, readErr := os.ReadFile(record) //nolint:gosec // test's own temp record file
	if readErr != nil {
		t.Fatalf("read docker record: %v", readErr)
	}
	log := string(recorded)
	for _, want := range []string{"kernel-capabilities", "ipsec", "ipsec-esp-*", "ipsec-transform-*"} {
		if !strings.Contains(log, want) {
			t.Errorf("docker record missing %q:\n%s", want, log)
		}
	}
	for line := range strings.SplitSeq(log, "\n") {
		if strings.HasPrefix(line, "image inspect ") || strings.HasPrefix(line, "pull ") {
			t.Errorf("ipsec-vpp-tunnel reached image lookup before kernel refusal: %s", line)
		}
	}
}

// TestVPPIPsecTunnelConfigs validates the rendered Ze #1 (VPP gateway) and
// Ze #2 (kernel peer) configurations for ipsec-vpp-tunnel.
//
// VALIDATES: both configs contain exact plane-matched VPP/kernel leaves,
// unmatched bypass, application-override allow, icmp-error-check false,
// mirrored traffic-selector 1 prefixes, and zero test override hooks.
// PREVENTS: config drift, mixed-plane settings, or test override shortcuts.
func TestVPPIPsecTunnelConfigs(t *testing.T) {
	gw := vppIPsecTunnelGWConfig(vppShowLoginConfig("test-hash"))
	for _, want := range []string{
		"enabled true;",
		"api-socket /run/ze-vpp/api.sock;",
		"socket-path /run/ze-vpp/stats.sock; }",
		"startup-cli-file /run/vpp/ipsec-tunnel-ports.cli;",
		"dpdk false;",
		"ethernet tap51 {",
		"address [ 10.151.1.1/24 ];",
		"ethernet tap52 {",
		"address [ 192.0.2.1/24 ];",
		"route 10.151.2.0/24 {",
		"backend vpp;",
		"interface tap52;",
		"unmatched bypass;",
		"application-override allow;",
		"peer branch-1 {",
		"connection-type initiate;",
		"local-address 192.0.2.1;",
		"remote-address 192.0.2.2;",
		"icmp-error-check false;",
		"traffic-selector 1 {",
		"prefix 10.151.1.0/24;",
		"prefix 10.151.2.0/24;",
		`password "test-hash"`,
	} {
		if !strings.Contains(gw, want) {
			t.Fatalf("Ze #1 config missing %q:\n%s", want, gw)
		}
	}
	if got := strings.Count(gw, "backend vpp;"); got != 2 {
		t.Fatalf("Ze #1 names VPP %d times, want it for the interfaces and for IPsec:\n%s", got, gw)
	}
	if strings.Contains(gw, "lcp {") {
		t.Fatalf("Ze #1 changes LCP, and IKE needs the Linux side of tap52 that it makes by default:\n%s", gw)
	}
	ports := ipsecTunnelPortsCLI()
	for _, want := range []string{
		"create tap id 51 host-if-name " + ipsecTunnelLanHostIf + "\n",
		"create tap id 52 host-if-name " + ipsecTunnelWanHostIf + "\n",
	} {
		if !strings.Contains(ports, want) {
			t.Fatalf("the startup file of VPP misses %q:\n%s", want, ports)
		}
	}
	if strings.Contains(gw, "ze.test.ike") {
		t.Fatalf("Ze #1 config unexpectedly contains a test override:\n%s", gw)
	}

	peer := vppIPsecTunnelPeerConfig()
	for _, want := range []string{
		"backend kernel;",
		"unmatched bypass;",
		"application-override allow;",
		"peer vpp-gw {",
		"connection-type respond;",
		"local-address 192.0.2.2;",
		"remote-address 192.0.2.1;",
		"icmp-error-check false;",
		"traffic-selector 1 {",
		"prefix 10.151.2.0/24;",
		"prefix 10.151.1.0/24;",
	} {
		if !strings.Contains(peer, want) {
			t.Fatalf("Ze #2 config missing %q:\n%s", want, peer)
		}
	}
	if got := strings.Count(peer, "backend kernel;"); got != 2 {
		t.Fatalf("Ze #2 names the kernel %d times, want it for the interfaces and for IPsec:\n%s", got, peer)
	}
	if strings.Contains(peer, "backend vpp") {
		t.Fatalf("Ze #2 config unexpectedly references VPP backend:\n%s", peer)
	}
	if strings.Contains(peer, "ze.test.ike") {
		t.Fatalf("Ze #2 config unexpectedly contains a test override:\n%s", peer)
	}
}

// TestParseIPsecTunnelShowJSON validates strict parsing of
// `show vpn ipsec | json` for both AC-12a establishment and AC-12c counter
// readback, including numeric SPI and packet boundaries.
//
// VALIDATES: established peer with valid non-zero SPIs (including boundaries 1
// and 4294967295) and counters >= 5 passes; missing peer, non-established
// state, missing child-sa, zero SPI, counters-known=false, null counters, or
// counters below threshold fail.
// PREVENTS: accepting half-open tunnels, zero SPIs, or unmeasured counters.
func TestParseIPsecTunnelShowJSON(t *testing.T) {
	validEstablish := `[{
		"peer-name": "branch-1",
		"state": "established",
		"child-sa": {
			"inbound-spi": 1,
			"outbound-spi": 4294967295,
			"counters-known": false,
			"packets-in": null,
			"packets-out": null,
			"bytes-in": null,
			"bytes-out": null
		}
	}]`
	got, err := parseIPsecTunnelShowJSON([]byte(validEstablish), ipsecTunnelGWPeerName, false, 0)
	if err != nil {
		t.Fatalf("parse established show JSON: %v", err)
	}
	if got.InboundSPI != 1 || got.OutboundSPI != 4294967295 {
		t.Fatalf("parsed SPIs = (%d, %d), want (1, 4294967295)", got.InboundSPI, got.OutboundSPI)
	}

	validCounters := `[{
		"peer-name": "branch-1",
		"state": "established",
		"child-sa": {
			"inbound-spi": 305419896,
			"outbound-spi": 2271560481,
			"counters-known": true,
			"packets-in": 5,
			"packets-out": 5,
			"bytes-in": 1,
			"bytes-out": 1
		}
	}]`
	got, err = parseIPsecTunnelShowJSON([]byte(validCounters), ipsecTunnelGWPeerName, true, ipsecTunnelPingCount)
	if err != nil {
		t.Fatalf("parse counter show JSON: %v", err)
	}
	if !got.CountersKnown || got.PacketsIn != 5 || got.PacketsOut != 5 || got.BytesIn != 1 || got.BytesOut != 1 {
		t.Fatalf("parsed counters = %+v", got)
	}
	if _, err := parseIPsecTunnelShowJSON([]byte(validEstablish), "other-peer", false, 0); err == nil {
		t.Fatal("parseIPsecTunnelShowJSON matched wrong peerName \"other-peer\"")
	}

	invalidCases := []struct {
		name            string
		raw             string
		requireCounters bool
	}{
		{"malformed JSON", "{not-json", false},
		{"wrapped object", `{"sas": []}`, false},
		{"null array", `null`, false},
		{"missing peer", `[]`, false},
		{"non-established", `[{"peer-name": "branch-1", "state": "auth-sent", "child-sa": {"inbound-spi": 1, "outbound-spi": 2}}]`, false},
		{"missing child-sa", `[{"peer-name": "branch-1", "state": "established"}]`, false},
		{"zero inbound spi", `[{"peer-name": "branch-1", "state": "established", "child-sa": {"inbound-spi": 0, "outbound-spi": 2}}]`, false},
		{"zero outbound spi", `[{"peer-name": "branch-1", "state": "established", "child-sa": {"inbound-spi": 1, "outbound-spi": 0}}]`, false},
		{"counters-known false", strings.Replace(validCounters, `"counters-known": true`, `"counters-known": false`, 1), true},
		{"packets-in below 5", strings.Replace(validCounters, `"packets-in": 5`, `"packets-in": 4`, 1), true},
		{"packets-out below 5", strings.Replace(validCounters, `"packets-out": 5`, `"packets-out": 4`, 1), true},
		{"bytes-in zero", strings.Replace(validCounters, `"bytes-in": 1`, `"bytes-in": 0`, 1), true},
		{"bytes-out zero", strings.Replace(validCounters, `"bytes-out": 1`, `"bytes-out": 0`, 1), true},
		{"null packets-in", strings.Replace(validCounters, `"packets-in": 5`, `"packets-in": null`, 1), true},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if res, err := parseIPsecTunnelShowJSON([]byte(tc.raw), ipsecTunnelGWPeerName, tc.requireCounters, ipsecTunnelPingCount); err == nil {
				t.Fatalf("%s accepted %+v, want error", tc.name, res)
			}
		})
	}
}

// TestParseIPsecTunnelDataplaneJSON validates strict parsing of
// `show vpn ipsec dataplane sa | json`, `policy | json`, and `drift | json`.
//
// VALIDATES: VPP dataplane SA rows require exact negotiated SPIs, if-id=0,
// proto=esp, mode=tunnel, null bytes-hard/packets-hard, packets>=5, bytes>0;
// policy rows require spd=tap52, positive matching if-index, PROTECT pair, and
// UDP 500/4500 IKE BYPASS rows with zero foreign roles; drift requires an
// explicit empty array.
// PREVENTS: accepting Linux XFRM rows (non-null hard limits), wrong SPD/index,
// leftover probe SAs, missing IKE bypass policies, or non-empty drift.
func TestParseIPsecTunnelDataplaneJSON(t *testing.T) {
	const (
		outSPI uint32 = 0x11223344
		inSPI  uint32 = 0x55667788
	)

	validSA := `[
		{
			"spi": 287454020,
			"src": "192.0.2.1",
			"dst": "192.0.2.2",
			"if-id": 0,
			"proto": "esp",
			"mode": "tunnel",
			"direction": "out",
			"bytes": 1,
			"packets": 5,
			"bytes-hard": null,
			"packets-hard": null
		},
		{
			"spi": 1432778632,
			"src": "192.0.2.2",
			"dst": "192.0.2.1",
			"if-id": 0,
			"proto": "esp",
			"mode": "tunnel",
			"direction": "in",
			"bytes": 1,
			"packets": 5,
			"bytes-hard": null,
			"packets-hard": null
		}
	]`
	if sas, err := parseIPsecTunnelDataplaneSAJSON([]byte(validSA), outSPI, inSPI, ipsecTunnelPingCount); err != nil || len(sas) != 2 {
		t.Fatalf("parse valid dataplane SA JSON = (%d, %v), want (2, nil)", len(sas), err)
	}
	if sas, err := parseIPsecTunnelDataplaneSAJSON([]byte(validSA), outSPI, inSPI, 1); err != nil || len(sas) != 2 {
		t.Fatalf("parse valid dataplane SA JSON with minPackets=1 = (%d, %v), want (2, nil)", len(sas), err)
	}

	badSAs := []struct {
		name string
		raw  string
	}{
		{"null array", `null`},
		{"wrapped object", `{"sas": []}`},
		{"missing one SA", `[{"spi": 287454020, "src": "192.0.2.1", "dst": "192.0.2.2", "if-id": 0, "proto": "esp", "mode": "tunnel", "direction": "out", "bytes": 1, "packets": 5, "bytes-hard": null, "packets-hard": null}]`},
		{"non-zero if-id", strings.Replace(validSA, `"if-id": 0`, `"if-id": 1`, 1)},
		{"non-null bytes-hard", strings.Replace(validSA, `"bytes-hard": null`, `"bytes-hard": 0`, 1)},
		{"omitted bytes-hard", strings.Replace(validSA, `"bytes-hard": null,`, "", 1)},
		{"non-null packets-hard", strings.Replace(validSA, `"packets-hard": null`, `"packets-hard": 0`, 1)},
		{"omitted packets-hard", strings.Replace(validSA, "\"bytes-hard\": null,\n\t\t\t\"packets-hard\": null", "\"bytes-hard\": null", 1)},
		{"packets below 5", strings.Replace(validSA, `"packets": 5`, `"packets": 4`, 1)},
		{"bytes zero", strings.Replace(validSA, `"bytes": 1`, `"bytes": 0`, 1)},
		{"wrong proto", strings.Replace(validSA, `"proto": "esp"`, `"proto": "ah"`, 1)},
		{"wrong mode", strings.Replace(validSA, `"mode": "tunnel"`, `"mode": "transport"`, 1)},
		{"wrong SPI", strings.Replace(validSA, `"spi": 287454020`, `"spi": 999`, 1)},
		{"wrong direction", strings.Replace(validSA, `"direction": "out"`, `"direction": "in"`, 1)},
	}
	for _, tc := range badSAs {
		t.Run("sa/"+tc.name, func(t *testing.T) {
			if _, err := parseIPsecTunnelDataplaneSAJSON([]byte(tc.raw), outSPI, inSPI, ipsecTunnelPingCount); err == nil {
				t.Fatalf("dataplane SA case %q succeeded, want error", tc.name)
			}
		})
	}
	if _, err := parseIPsecTunnelDataplaneSAJSON([]byte(validSA), 0, inSPI, ipsecTunnelPingCount); err == nil {
		t.Fatal("dataplane SA accepted zero outbound SPI")
	}

	validPolicy := ipsecTunnelTestPolicies
	if policies, err := parseIPsecTunnelDataplanePolicyJSON([]byte(validPolicy), ipsecTunnelWanVPPIf, 1); err != nil || len(policies) != 11 {
		t.Fatalf("parse valid dataplane policy JSON = (%d, %v), want (11, nil)", len(policies), err)
	}
	if _, err := parseIPsecTunnelDataplanePolicyJSON([]byte(validPolicy), ipsecTunnelWanVPPIf, 0); err == nil {
		t.Fatal("dataplane policy accepted wantIfIndex=0 (local0)")
	}
	const ipsecTunnelAltIface = "tap99"
	if _, err := parseIPsecTunnelDataplanePolicyJSON([]byte(validPolicy), ipsecTunnelAltIface, 1); err == nil {
		t.Fatal("dataplane policy accepted mismatched wantSPD \"tap99\"")
	}

	badPolicies := []struct {
		name string
		raw  string
	}{
		{"empty policies", `[]`},
		{"null policies", `null`},
		{"wrapped object", `{"policies": []}`},
		{"wrong spd", strings.Replace(validPolicy, `"spd": "tap52"`, `"spd": "node"`, 1)},
		{"wrong if-index", strings.Replace(validPolicy, `"if-index": 1`, `"if-index": 9`, 1)},
		{"non-zero if-id", strings.Replace(validPolicy, `"if-id": 0`, `"if-id": 2`, 1)},
		{"foreign role", strings.Replace(validPolicy, `"role": "ike-bypass"`, `"role": "unknown"`, 1)},
		{"changed outbound protect", strings.Replace(validPolicy, `"src": "10.151.1.0/24"`, `"src": "10.99.0.0/24"`, 1)},
		{"changed inbound protect", strings.Replace(validPolicy, `"src": "10.151.2.0/24"`, `"src": "10.99.0.0/24"`, 1)},
		{"changed UDP 500 bypass", strings.Replace(validPolicy, `"src-port": "500"`, `"src-port": "501"`, 1)},
		{"changed UDP 4500 bypass", strings.Replace(validPolicy, `"dst-port": "4500"`, `"dst-port": "4501"`, 1)},
		{"changed encap bypass", strings.Replace(validPolicy, `"dst": "192.0.2.2/32"`, `"dst": "192.0.2.9/32"`, 1)},
		{"inbound encap bypass rejected", changedOnce(t, validPolicy, `"role": "tunnel-encap-bypass", "action": "bypass", "priority": -2147483647, "direction": "out"`, `"role": "tunnel-encap-bypass", "action": "bypass", "priority": -2147483647, "direction": "in"`)},
	}
	for _, tc := range badPolicies {
		t.Run("policy/"+tc.name, func(t *testing.T) {
			if _, err := parseIPsecTunnelDataplanePolicyJSON([]byte(tc.raw), ipsecTunnelWanVPPIf, 1); err == nil {
				t.Fatalf("dataplane policy case %q succeeded, want error", tc.name)
			}
		})
	}

	// Each of these cases takes one whole row out of the complete list.
	var validRows []json.RawMessage
	if err := json.Unmarshal([]byte(validPolicy), &validRows); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ role, direction, port, want string }{
		{"child-sa", "out", "", "missing outbound child-sa PROTECT"},
		{"child-sa", "in", "", "missing inbound child-sa PROTECT"},
		{"ike-bypass", "out", "500", "missing outbound UDP 500"},
		{"ike-bypass", "in", "500", "missing inbound UDP 500"},
		{"ike-bypass", "out", "4500", "missing outbound UDP 4500"},
		{"ike-bypass", "in", "4500", "missing inbound UDP 4500"},
		{"tunnel-encap-bypass", "out", "", "missing outbound ESP tunnel-encap-bypass"},
	} {
		t.Run("policy/absent/"+tc.want, func(t *testing.T) {
			rest := slices.DeleteFunc(slices.Clone(validRows), func(raw json.RawMessage) bool {
				row := string(raw)
				return strings.Contains(row, `"role": "`+tc.role+`"`) && strings.Contains(row, `"direction": "`+tc.direction+`"`) &&
					(tc.port == "" || strings.Contains(row, `-port": "`+tc.port+`"`))
			})
			if len(rest) != len(validRows)-1 {
				t.Fatalf("%d rows taken out, want 1", len(validRows)-len(rest))
			}
			raw, err := json.Marshal(rest)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseIPsecTunnelDataplanePolicyJSON(raw, ipsecTunnelWanVPPIf, 1); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("answered %v, want an error that holds %q", err, tc.want)
			}
		})
	}

	// Each of these rows stands beside the complete list, so only its own refusal can fail.
	const rowHead = `{"spd": "tap52", "if-id": 0, "if-index": 1, `
	extraRows := []struct{ name, row string }{
		{"inbound ESP bypass", `"role": "tunnel-encap-bypass", "action": "bypass", "priority": -2147483647, "direction": "in", "src": "192.0.2.2/32", "dst": "192.0.2.1/32", "src-port": "any", "dst-port": "any", "upper-proto": 50}`},
		{"ESP bypass to another peer", `"role": "tunnel-encap-bypass", "action": "bypass", "priority": -2147483647, "direction": "out", "src": "192.0.2.1/32", "dst": "192.0.2.9/32", "src-port": "any", "dst-port": "any", "upper-proto": 50}`},
		{"UDP bypass of everything as IKE", `"role": "ike-bypass", "action": "bypass", "priority": -2147483647, "direction": "out", "src": "0.0.0.0/0", "dst": "0.0.0.0/0", "src-port": "any", "dst-port": "any", "upper-proto": 17}`},
		{"IKE bypass for every local address", `"role": "ike-bypass", "action": "bypass", "priority": -2147483647, "direction": "out", "src": "0.0.0.0/0", "dst": "0.0.0.0/0", "src-port": "500", "dst-port": "any", "upper-proto": 17}`},
		{"protect entry of another network", `"role": "child-sa", "action": "protect", "mode": "tunnel", "priority": 2000, "direction": "out", "src": "10.151.9.0/24", "dst": "10.151.2.0/24", "src-port": "any", "dst-port": "any", "upper-proto": 0, "tunnel-src": "192.0.2.1", "tunnel-dst": "192.0.2.2"}`},
	}
	for _, tc := range extraRows {
		t.Run("policy/extra/"+tc.name, func(t *testing.T) {
			raw := "[" + rowHead + tc.row + "," + strings.TrimPrefix(validPolicy, "[")
			_, err := parseIPsecTunnelDataplanePolicyJSON([]byte(raw), ipsecTunnelWanVPPIf, 1)
			if err == nil {
				t.Fatal("the extra row was accepted beside a complete list")
			}
			if !strings.Contains(err.Error(), "unexpected ") && !strings.Contains(err.Error(), "has direction=in") {
				t.Fatalf("refused for another reason: %v", err)
			}
		})
	}

	if err := parseIPsecTunnelDataplaneDriftJSON([]byte(`[]`)); err != nil {
		t.Fatalf("empty drift rejected: %v", err)
	}
	for _, raw := range []string{`{}`, `null`, `{"drift": []}`, `[{"peer": "branch-1"}]`, `{bad`} {
		if err := parseIPsecTunnelDataplaneDriftJSON([]byte(raw)); err == nil {
			t.Fatalf("parseIPsecTunnelDataplaneDriftJSON(%s) succeeded, want error", raw)
		}
	}
}

// TestParseIPsecTunnelVPPAndXFRMOutputs validates the VPP SPD presence check,
// VPP teardown cleanliness check, default-netns empty-XFRM check, and
// ipsec-peer `ip -s xfrm state` directional counter verification.
//
// VALIDATES: clean VPP/XFRM states pass and every residual SA, SPD binding,
// policy, non-empty default-netns XFRM line, missing peer SPI, or counter
// below threshold fails closed.
// PREVENTS: silent cleartext-bypass passes or overlooked residual VPP state.
func TestParseIPsecTunnelVPPAndXFRMOutputs(t *testing.T) {
	validAll := `spd 1
 ip4-outbound:
   [0] priority 2147483647 action bypass type ip4-outbound protocol UDP
   [1] priority -2000 action protect type ip4-outbound protocol any sa 1
 ip4-inbound-protect:
   [2] priority -2000 action protect type ip4-inbound-protect protocol any sa 2
SPD Bindings:
  1 -> tap52
`
	if fault := vppIPsecTunnelSPDFault(validAll, ipsecTunnelWanVPPIf); fault != "" {
		t.Fatalf("vppIPsecTunnelSPDFault rejected valid output: %s", fault)
	}
	// Ze chooses the number of its SPD, so no other number may fail.
	zesNumber := strings.NewReplacer("spd 1", "spd 1000000000", "1 -> ", "1000000000 -> ").Replace(validAll)
	if fault := vppIPsecTunnelSPDFault(zesNumber, ipsecTunnelWanVPPIf); fault != "" {
		t.Fatalf("vppIPsecTunnelSPDFault depends on the number of the SPD: %s", fault)
	}
	const ipsecTunnelAltIface = "tap99"
	if fault := vppIPsecTunnelSPDFault(validAll, ipsecTunnelAltIface); fault == "" {
		t.Fatal("vppIPsecTunnelSPDFault accepted output missing binding for tap99")
	}
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"missing binding", strings.Replace(validAll, "1 -> tap52", "1 -> tap42", 1)},
		{"missing ike bypass", strings.Replace(validAll, vppIKEBypassHead, "priority -10 action bypass", 1)},
		{"missing outbound protect", strings.Replace(validAll, "action protect type ip4-outbound", "action bypass type ip4-outbound", 1)},
		{"missing inbound protect", strings.Replace(validAll, "action protect type ip4-inbound-protect", "action discard type ip4-inbound-protect", 1)},
	} {
		t.Run("spd/"+tc.name, func(t *testing.T) {
			if fault := vppIPsecTunnelSPDFault(tc.raw, ipsecTunnelWanVPPIf); fault == "" {
				t.Fatalf("vppIPsecTunnelSPDFault accepted %s", tc.name)
			}
		})
	}

	cleanAll := "SPD Bindings:\nTunnel interfaces\nIPSec async mode: off\n"
	if fault := vppIPsecCleanFault("", cleanAll, ipsecTunnelWanVPPIf); fault != "" {
		t.Fatalf("vppIPsecCleanFault rejected clean VPP state: %s", fault)
	}
	if fault := vppIPsecCleanFault("[0] sa 1 (0x1) spi 1 (0x1) protocol:esp\n", cleanAll, ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual SA in show ipsec sa")
	}
	if fault := vppIPsecCleanFault("", "[0] sa 1 (0x1) spi 1 (0x1) protocol:esp\n"+cleanAll, ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual SA in show ipsec all")
	}
	if fault := vppIPsecCleanFault("", "SPD Bindings:\n  1 -> tap52\n", ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual tap52 SPD binding")
	}
	if fault := vppIPsecCleanFault("", "SPD Bindings:\n  1 -> tap99\n", ipsecTunnelAltIface); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual tap99 SPD binding")
	}
	if fault := vppIPsecCleanFault("", "spd 1000000000\n", ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual spd header with another number")
	}
	if fault := vppIPsecCleanFault("", "SPD Bindings:\n  1000000000 -> tap52\n", ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual tap52 binding of another number")
	}
	if fault := vppIPsecCleanFault("", "spd 1\n", ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual spd header")
	}
	if fault := vppIPsecCleanFault("", "priority -2000 action protect type ip4-outbound\n", ipsecTunnelWanVPPIf); fault == "" {
		t.Fatal("vppIPsecCleanFault accepted residual PROTECT policy")
	}

	if fault := defaultNetnsXFRMFault(" \n\t ", ""); fault != "" {
		t.Fatalf("defaultNetnsXFRMFault rejected empty XFRM: %s", fault)
	}
	socketOnlyPolicy := `src 0.0.0.0/0 dst 0.0.0.0/0 
	socket in priority 4294967292 
src 0.0.0.0/0 dst 0.0.0.0/0 
	socket out priority 4294967292 
src ::/0 dst ::/0 
	socket in priority 4294967292 
src ::/0 dst ::/0 
	socket out priority 4294967292 
`
	if fault := defaultNetnsXFRMFault("", socketOnlyPolicy); fault != "" {
		t.Fatalf("defaultNetnsXFRMFault rejected per-socket IKE bypass policies: %s", fault)
	}
	if fault := defaultNetnsXFRMFault("src 192.0.2.1 dst 192.0.2.2\n", ""); fault == "" {
		t.Fatal("defaultNetnsXFRMFault accepted non-empty XFRM state")
	}
	for _, tc := range []struct {
		name   string
		policy string
	}{
		{"non-wildcard selector", "src 10.151.1.0/24 dst 10.151.2.0/24\n\tdir out priority 1000\n"},
		{"wildcard SPD dir out", "src 0.0.0.0/0 dst 0.0.0.0/0\n\tdir out priority 1000\n"},
		{"wildcard SPD dir in", "src 0.0.0.0/0 dst 0.0.0.0/0\n\tdir in action block priority 4294967295\n"},
		{"socket with tmpl", "src 0.0.0.0/0 dst 0.0.0.0/0\n\tsocket out priority 4294967292\n\ttmpl src 192.0.2.1 dst 192.0.2.2 proto esp\n"},
		{"header without detail", "src 0.0.0.0/0 dst 0.0.0.0/0\n"},
	} {
		if fault := defaultNetnsXFRMFault("", tc.policy); fault == "" {
			t.Fatalf("defaultNetnsXFRMFault accepted %s", tc.name)
		}
	}

	const (
		gwOutSPI uint32 = 1
		gwInSPI  uint32 = 0xffffffff
	)
	peerXFRM := `src 192.0.2.1 dst 192.0.2.2
	proto esp spi 0x00000001 reqid 1 mode tunnel
	lifetime config:
	  limit: soft (INF)(bytes), hard (INF)(bytes)
	lifetime current:
	  1(bytes), 5(packets)
src 192.0.2.2 dst 192.0.2.1
	proto esp spi 0xffffffff reqid 1 mode tunnel
	lifetime current:
	  420(bytes), 5(packets)
`
	if err := verifyPeerXFRMCounters(peerXFRM, gwOutSPI, gwInSPI, ipsecTunnelPingCount); err != nil {
		t.Fatalf("verifyPeerXFRMCounters rejected valid state: %v", err)
	}
	if err := verifyPeerXFRMCounters(peerXFRM, gwOutSPI, gwInSPI, 1); err != nil {
		t.Fatalf("verifyPeerXFRMCounters rejected valid state with minPackets=1: %v", err)
	}
	badXFRM := []struct {
		name string
		raw  string
	}{
		{"empty output", ""},
		{"missing inbound SPI", strings.Replace(peerXFRM, "0x00000001", "0x00000002", 1)},
		{"missing outbound SPI", strings.Replace(peerXFRM, "0xffffffff", "0xfffffffe", 1)},
		{"inbound packets below 5", strings.Replace(peerXFRM, "1(bytes), 5(packets)", "1(bytes), 4(packets)", 1)},
		{"outbound packets below 5", strings.Replace(peerXFRM, "420(bytes), 5(packets)", "420(bytes), 4(packets)", 1)},
		{"inbound bytes zero", strings.Replace(peerXFRM, "1(bytes), 5(packets)", "0(bytes), 5(packets)", 1)},
		{"spi without src/dst", "\tproto esp spi 0x00000001 reqid 1\n\tlifetime current:\n\t  420(bytes), 5(packets)\n"},
		{"zero spi", strings.Replace(peerXFRM, "0x00000001", "0x00000000", 1)},
	}
	for _, tc := range badXFRM {
		t.Run("xfrm/"+tc.name, func(t *testing.T) {
			if err := verifyPeerXFRMCounters(tc.raw, gwOutSPI, gwInSPI, ipsecTunnelPingCount); err == nil {
				t.Fatalf("verifyPeerXFRMCounters accepted %s", tc.name)
			}
		})
	}
}

// TestParsePingReceivedCount validates Linux ping summary parsing.
//
// VALIDATES: iputils ping summary lines yield the exact received count (5) and
// partial loss or missing summary lines are rejected rather than defaulted.
// PREVENTS: treating an unreadable or partial ping run as 5/5 delivery.
func TestParsePingReceivedCount(t *testing.T) {
	iputilsOut := `PING 10.151.2.2 (10.151.2.2) 56(84) bytes of data.
64 bytes from 10.151.2.2: icmp_seq=1 ttl=63 time=0.45 ms

--- 10.151.2.2 ping statistics ---
5 packets transmitted, 5 received, 0% packet loss, time 4005ms
`
	got, err := parsePingReceivedCount(iputilsOut)
	if err != nil || got != 5 {
		t.Fatalf("parsePingReceivedCount(iputils) = (%d, %v), want (5, nil)", got, err)
	}

	busyboxOut := "5 packets transmitted, 5 packets received, 0% packet loss\n"
	got, err = parsePingReceivedCount(busyboxOut)
	if err != nil || got != 5 {
		t.Fatalf("parsePingReceivedCount(busybox) = (%d, %v), want (5, nil)", got, err)
	}

	partialOut := "5 packets transmitted, 4 received, 20% packet loss, time 4010ms\n"
	got, err = parsePingReceivedCount(partialOut)
	if err != nil || got != 4 {
		t.Fatalf("parsePingReceivedCount(partial) = (%d, %v), want (4, nil)", got, err)
	}

	for _, bad := range []string{"", "PING 10.151.2.2: Network is unreachable\n", "no summary here"} {
		if _, err := parsePingReceivedCount(bad); err == nil {
			t.Fatalf("parsePingReceivedCount(%q) succeeded, want error", bad)
		}
	}
}

// TestOutboundSPDFault validates that outboundSPDFault requires the two IKE
// UDP 500/4500 bypasses plus the outbound ESP encap bypass leading the probe's
// bypass and protect entries.
//
// PREVENTS: missing outbound ESP encap bypass or wrong priority ordering on
// real VPP ip4-outbound chains.
func TestOutboundSPDFault(t *testing.T) {
	valid := `spd 1
 ip4-outbound:
   [3] priority 2147483647 action bypass type ip4-outbound protocol IPSEC_ESP
     local addr range 192.0.2.1 - 192.0.2.1 port range 0 - 65535
   [1] priority 2147483647 action bypass type ip4-outbound protocol UDP
     local addr range 192.0.2.1 - 192.0.2.1 port range 4500 - 4500
   [9] priority 2147483647 action bypass type ip4-outbound protocol UDP
     local addr range 192.0.2.1 - 192.0.2.1 port range 500 - 500
   [6] priority -100 action bypass type ip4-outbound protocol UDP
     local addr range 203.0.113.0 - 203.0.113.255 port range 0 - 65535
   [8] priority -2000 action protect type ip4-outbound protocol any sa 1
     local addr range 192.0.2.0 - 192.0.2.255 port range 0 - 65535
`
	if fault := outboundSPDFault(outboundSPDEntries(valid)); fault != "" {
		t.Fatalf("outboundSPDFault rejected valid 5-entry outbound chain: %s", fault)
	}
	missingEncap := strings.Replace(valid, "protocol IPSEC_ESP", "protocol TCP", 1)
	if fault := outboundSPDFault(outboundSPDEntries(missingEncap)); fault == "" {
		t.Fatal("outboundSPDFault accepted outbound chain missing ESP encap bypass")
	}
}
