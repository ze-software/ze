// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP

package testdeployment

import (
	"context"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: an empty setting selects the whole proof, and names select only
// the scenarios they name, in the order of the tables.
// PREVENTS: a run of one BGP scenario that also proves the shared table, or the
// reverse.
func TestVPPIfaceSelection(t *testing.T) {
	all, err := selectVPPIfaceScenarios("")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.shared) != len(vppScenarios) || len(all.standalone) != len(standaloneScenarios) || len(all.bgp) != len(bgpScenarios) {
		t.Fatalf("an empty setting selected %d, %d and %d scenarios", len(all.shared), len(all.standalone), len(all.bgp))
	}
	some, err := selectVPPIfaceScenarios(" bgp-bond-move, bgp-session,")
	if err != nil {
		t.Fatal(err)
	}
	if len(some.shared) != 0 || len(some.standalone) != 0 {
		t.Fatalf("two BGP names selected %d shared and %d standalone scenarios", len(some.shared), len(some.standalone))
	}
	var names []string
	for _, one := range some.bgp {
		names = append(names, one.feature)
	}
	if want := []string{"bgp-session", "bgp-bond-move"}; !slices.Equal(names, want) {
		t.Fatalf("selected %q, want %q", names, want)
	}
}

// VALIDATES: an unknown name is refused with the name in the message.
// PREVENTS: a misspelled name that runs nothing and passes.
func TestVPPIfaceSelectionRefusesAnUnknownName(t *testing.T) {
	_, err := selectVPPIfaceScenarios("bgp-session,bgp-sesion")
	if err == nil {
		t.Fatal("an unknown scenario was accepted")
	}
	if !strings.Contains(err.Error(), "bgp-sesion") {
		t.Fatalf("the refusal does not name the scenario: %v", err)
	}
}

// VALIDATES: every row can be selected, proven and reported.
func TestEveryBGPScenarioIsComplete(t *testing.T) {
	seen := map[string]bool{}
	for i := range vppScenarios {
		seen[vppScenarios[i].feature] = true
	}
	for i := range standaloneScenarios {
		seen[standaloneScenarios[i].feature] = true
	}
	for i := range bgpScenarios {
		one := &bgpScenarios[i]
		if seen[one.feature] {
			t.Errorf("two scenarios have the name %s", one.feature)
		}
		seen[one.feature] = true
		if one.prove == nil {
			t.Errorf("%s has no proof", one.feature)
		}
		if one.proven == "" || one.missing == "" {
			t.Errorf("%s lacks a verdict text", one.feature)
		}
	}
}

// VALIDATES: the source VPP forwards by is the active one of the exact prefix.
// PREVENTS: reading a source that is only present, or the route VPP falls back
// to when the prefix has none.
func TestVPPFIBWinner(t *testing.T) {
	const both = `ipv4-VRF:0, fib_index:0, flow hash:[src dst sport dport proto ] epoch:0
203.0.113.0/24 fib:0 index:21 locks:4
  lcp-rt-dynamic refs:1 src-flags:added,contributing,active,
    path-list:[30] locks:2 flags:shared, uPRF-list:27 len:1 itfs:[1, ]
  ze-fib-vpp refs:1 src-flags:added,
    path-list:[31] locks:2 flags:shared, uPRF-list:28 len:1 itfs:[1, ]
 forwarding:   unicast-ip4-chain
`
	for _, tc := range []struct{ name, output, prefix, want string }{
		{"the active source", both, "203.0.113.0/24", "lcp-rt-dynamic"},
		{"another prefix", both, "198.51.100.0/24", ""},
		{"the default route", strings.ReplaceAll(both, "203.0.113.0/24", "0.0.0.0/0"), "203.0.113.0/24", ""},
		{"no answer", "", "203.0.113.0/24", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := vppFIBWinner(tc.output, tc.prefix); got != tc.want {
				t.Fatalf("winner is %q, want %q", got, tc.want)
			}
		})
	}
}

// VALIDATES: the addresses and the index of a device are read, and an answer
// that is not a list of devices is an error.
func TestDecodeLinuxLinks(t *testing.T) {
	links, err := decodeLinuxLinks(`[{"ifindex":1,"ifname":"lo","addr_info":[]},
		{"ifindex":7,"ifname":"port0","addr_info":[{"local":"198.18.77.1","prefixlen":24,"scope":"global"},
		{"local":"fe80::1","prefixlen":64,"scope":"link"}]}]`)
	if err != nil {
		t.Fatal(err)
	}
	port := links["port0"]
	if port.Index != 7 {
		t.Fatalf("index %d, want 7", port.Index)
	}
	if !port.holds("198.18.77.1/24") {
		t.Fatal("the address of the device is not read")
	}
	if port.holds("198.18.77.1/32") {
		t.Fatal("an address matched with another length")
	}
	for _, bad := range []string{"", "[]", "Device does not exist"} {
		if _, err := decodeLinuxLinks(bad); err == nil {
			t.Errorf("%q was read as a list of devices", bad)
		}
	}
}

// VALIDATES: the state of each neighbor is read beside the facts of the
// instance, and an answer with no neighbor is an error.
func TestDecodeFRRStates(t *testing.T) {
	states, err := decodeFRRStates(`{"vrfId":0,"vrfName":"default",
		"198.18.77.1":{"remoteAs":65001,"bgpState":"Established"},"2001:db8:77::1":{"bgpState":"Active"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 2 || states["198.18.77.1"] != "Established" || states["2001:db8:77::1"] != "Active" {
		t.Fatalf("states are %v", states)
	}
	if _, err := decodeFRRStates(`{"vrfId":0}`); err == nil {
		t.Fatal("an answer with no neighbor was accepted")
	}
}

// VALIDATES: only the findings of the code are answered.
// PREVENTS: a failed question that reads as a router with no finding.
func TestDecodeFindings(t *testing.T) {
	found, err := decodeFindings(`{"diagnostics":[{"code":"a","severity":"warning","message":"one"},
		{"code":"b","severity":"error","message":"two"}]}`, "b")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Message != "two" {
		t.Fatalf("findings are %v", found)
	}
	if none, err := decodeFindings(`{"diagnostics":[]}`, "b"); err != nil || len(none) != 0 {
		t.Fatalf("an empty list answered %v, %v", none, err)
	}
	if _, err := decodeFindings(`{"error":"refused"}`, "b"); err == nil {
		t.Fatal("an answer with no list was read as no finding")
	}
}

// VALIDATES: each property of a finding is judged, on the one finding about the
// interface the first word names.
func TestFindingLacks(t *testing.T) {
	right := zeDiagnostic{Code: "c", Severity: "warning", Message: "port0 has no Linux side: core is absent", Fix: "do it"}
	other := zeDiagnostic{Code: "c", Severity: "warning", Message: "dummy0 has no Linux side", Fix: "do it"}
	want := zeDiagnostic{Code: "c", Severity: "warning", Fix: "do it"}
	if lacks := findingLacks([]zeDiagnostic{other, right}, &want, "port0", "core"); lacks != "" {
		t.Fatalf("a right finding lacks: %s", lacks)
	}
	severity, fix := right, right
	severity.Severity = "error"
	fix.Fix = "do something else"
	for name, found := range map[string][]zeDiagnostic{
		"none": nil, "only another interface": {other}, "twice": {right, right}, "severity": {severity}, "fix": {fix},
	} {
		if findingLacks(found, &want, "port0", "core") == "" {
			t.Errorf("%s: the finding was accepted", name)
		}
	}
	if findingLacks([]zeDiagnostic{right}, &want, "port0", "dataplane") == "" {
		t.Error("a finding that does not name the word was accepted")
	}
}

// VALIDATES: the external vpp block keeps /run/vpp defaults and no startup
// script, while the managed vpp block binds managed VPP sockets and loads ports.cli.
func TestBGPScenariosUseTheDefaults(t *testing.T) {
	extBlk := bgpVPPBlock("")
	if strings.Contains(extBlk, "lcp") {
		t.Fatal("the external vpp block of the BGP scenarios has an lcp setting")
	}
	if strings.Contains(extBlk, "startup-cli-file") {
		t.Fatalf("external bgpVPPBlock(\"\") unexpectedly sets startup-cli-file:\n%s", extBlk)
	}
	for _, want := range []string{
		"api-socket /run/vpp/api.sock;",
		"socket-path /run/vpp/stats.sock;",
	} {
		if !strings.Contains(extBlk, want) {
			t.Errorf("external bgpVPPBlock(\"\") missing %q:\n%s", want, extBlk)
		}
	}

	vppBlk := bgpManagedVPPBlock("")
	if strings.Contains(vppBlk, "lcp") {
		t.Fatal("the managed vpp block of the BGP scenarios has an lcp setting")
	}
	for _, want := range []string{
		"api-socket " + vppManagedAPISock + ";",
		"socket-path " + vppManagedStatsSock + ";",
		"hugepage-size default;",
		"dpdk false;",
		"startup-cli-file " + bgpPortsCLIPath + ";",
	} {
		if !strings.Contains(vppBlk, want) {
			t.Errorf("bgpManagedVPPBlock(\"\") missing %q:\n%s", want, vppBlk)
		}
	}
	for _, linuxCP := range []bool{true, false} {
		startup := bgpStartupConfig(linuxCP)
		if !strings.Contains(startup, "startup-config /run/vpp/ports.cli") {
			t.Errorf("linuxCP %t: VPP does not make the ports as it starts", linuxCP)
		}
		if strings.Contains(startup, "linux_cp_plugin.so") != linuxCP {
			t.Errorf("linuxCP %t: the startup file has it otherwise", linuxCP)
		}
	}
}

// VALIDATES: FRR has a neighbor for each session of Ze, and waits on the ones
// Ze opens.
// PREVENTS: a session that proves nothing about who opened it.
func TestFRRAgreesWithThePeersOfZe(t *testing.T) {
	for _, peer := range bgpPeers {
		if !strings.Contains(bgpFRRConfig, joined(" neighbor ", peer.local, " remote-as 65001\n")) {
			t.Errorf("%s: FRR has no neighbor %s", peer.name, peer.local)
		}
		if strings.Contains(bgpFRRConfig, joined(" neighbor ", peer.local, " passive\n")) != peer.dials {
			t.Errorf("%s: Ze dials is %t and FRR does not agree", peer.name, peer.dials)
		}
		if strings.Contains(bgpBlock(peer), "connect false") == peer.dials {
			t.Errorf("%s: Ze dials is %t and its configuration does not agree", peer.name, peer.dials)
		}
	}
}

// VALIDATES: the peers of a tunnel and of a far neighbor are in the FRR
// configuration of their scenario, on the side that waits for the other, and Ze
// has the TTL and the AS the peer asks for.
// PREVENTS: a session over a tunnel that would also work over more than one hop.
func TestFRRAgreesWithTheOtherPeers(t *testing.T) {
	for _, peer := range append(slices.Clone(bgpTunnelPeers), bgpFarPeer) {
		frr, ze := bgpFRRPeers(peer), bgpBlock(peer)
		neighbor := joined(" neighbor ", peer.local)
		for line, want := range map[string]bool{
			neighbor + " remote-as 65001\n":                   true,
			neighbor + " activate\n":                          true,
			neighbor + " prefix-list nothing out\n":           true,
			neighbor + " passive\n":                           peer.dials,
			neighbor + " ebgp-multihop\n":                     peer.far,
			neighbor + " update-source " + peer.remote + "\n": peer.far,
		} {
			if strings.Contains(frr, line) != want {
				t.Errorf("%s: FRR has %q %t, want %t", peer.name, line, !want, want)
			}
		}
		if strings.Contains(ze, "ttl { set 1; }") != peer.oneHop {
			t.Errorf("%s: a TTL of 1 is wanted %t and the configuration of Ze does not agree", peer.name, peer.oneHop)
		}
		if strings.Contains(ze, "connect false") == peer.dials {
			t.Errorf("%s: Ze dials is %t and its configuration does not agree", peer.name, peer.dials)
		}
	}
	if !strings.Contains(bgpBlock(bgpSenderPeer), joined("remote ", bgpSenderAS, ";")) {
		t.Error("the peer that sends SRv6 routes has another AS in the configuration of Ze")
	}
}

// VALIDATES: the counts and the slowest answer of ping are read.
// PREVENTS: a ping that did not run, or sent nothing, read as one that lost
// nothing.
func TestDecodePing(t *testing.T) {
	answer, err := decodePing(`--- 203.0.113.1 ping statistics ---
15000 packets transmitted, 14999 received, 0.00666667% packet loss, time 30012ms
rtt min/avg/max/mdev = 0.041/0.102/7.310/0.120 ms`)
	if err != nil {
		t.Fatal(err)
	}
	if want := (bgpAnswer{sent: 15000, received: 14999, slowest: "7.310"}); answer != want {
		t.Fatalf("read %+v, want %+v", answer, want)
	}
	lost, err := decodePing("5 packets transmitted, 0 received, 100% packet loss, time 4ms")
	if err != nil {
		t.Fatal(err)
	}
	if lost.sent != 5 || lost.received != 0 {
		t.Fatalf("read %+v, want 5 packets and no answer", lost)
	}
	busybox, err := decodePing("2 packets transmitted, 2 packets received, 0% packet loss")
	if err != nil {
		t.Fatal(err)
	}
	if busybox.sent != 2 || busybox.received != 2 {
		t.Fatalf("busybox read %+v, want 2 sent and 2 received", busybox)
	}
	for _, bad := range []string{"", "ping: connect: Network is unreachable", "0 packets transmitted, 0 received"} {
		if _, err := decodePing(bad); err == nil {
			t.Errorf("%q was read as a run of ping", bad)
		}
	}
}

// VALIDATES: the time of the handshake and the time now are read for one peer.
// PREVENTS: a peer with no handshake read as one whose keys are old.
func TestDecodeHandshake(t *testing.T) {
	at, now, err := decodeHandshake("a2V5\t1766534400\n1766534410\n")
	if err != nil {
		t.Fatal(err)
	}
	if at != 1766534400 || now != 1766534410 {
		t.Fatalf("read %d and %d", at, now)
	}
	for _, bad := range []string{"", "1766534410\n", "a2V5\t0\n1766534410\n", "a2V5\t1\nb2s=\t2\n1766534410\n"} {
		if _, _, err := decodeHandshake(bad); err == nil {
			t.Errorf("%q was read as the handshake of one peer", bad)
		}
	}
}

// VALIDATES: an early new handshake is a replaced peer, and a late one decides
// nothing.
// PREVENTS: a slow run that blames Ze for the keys WireGuard renews by itself.
func TestPeerFate(t *testing.T) {
	const before = 1766534400
	for _, tc := range []struct {
		at   uint64
		want bgpPeerFate
	}{
		{before, peerKept},
		{before + 1, peerReplaced},
		{before + bgpHandshakeOld - 1, peerReplaced},
		{before + bgpHandshakeOld, peerUndecided},
	} {
		if got := peerFate(before, tc.at); got != tc.want {
			t.Errorf("a handshake %d seconds later reads as %d, want %d", tc.at-before, got, tc.want)
		}
	}
}

// VALIDATES: Ze can write the network settings of its container unless the
// scenario refuses that, only a scenario with a named namespace may enter one,
// VPP has the devices it opens, and no container is privileged.
// PREVENTS: a port that loses its Linux side only because of the lab.
func TestBGPLabContainers(t *testing.T) {
	v := &vppIface{Tree: "/checkout", Image: "vpp:test", Platform: "linux/amd64", Goarch: "amd64"}
	for i := range bgpScenarios {
		one := &bgpScenarios[i]
		lab := newBGPLab(v, one, "/scratch")
		plan := lab.plan(func(context.Context, *interoplab.CheckContext) error { return nil })
		if (lab.ze != lab.vpp) != one.zeApart {
			t.Errorf("%s: Ze is in %s and VPP in %s", one.feature, lab.ze, lab.vpp)
		}
		for _, peer := range plan.Peers {
			arguments := strings.Join(peer.Arguments, " ")
			if strings.Contains(arguments, "--privileged") {
				t.Errorf("%s: %s is privileged", one.feature, peer.Name)
			}
			if peer.Container != lab.ze && peer.Container != lab.vpp {
				continue
			}
			profile := peer.AppArmorProfile == interoplab.NetSysctlAppArmorProfileName
			unmasked := strings.Contains(arguments, "systempaths=unconfined")
			if profile == one.readOnlySettings || unmasked == one.readOnlySettings {
				t.Errorf("%s: %s has the profile %t and /proc/sys unmasked %t, with readOnlySettings %t",
					one.feature, peer.Name, profile, unmasked, one.readOnlySettings)
			}
			if slices.Contains(peer.Capabilities, bgpCapabilitySysAdmin) != one.namedNetns {
				t.Errorf("%s: %s has the capabilities %q, with namedNetns %t", one.feature, peer.Name, peer.Capabilities, one.namedNetns)
			}
			if !strings.Contains(arguments, "--device /dev/net/tun") {
				t.Errorf("%s: %s has no TUN device", one.feature, peer.Name)
			}
		}
	}
}

// TestVPPShowLoginGeneratesValidBcryptBlock validates that vppShowLogin builds
// a bcrypt-hashed SSH admin block without invoking a container binary and caches
// the generated configuration across calls.
func TestVPPShowLoginGeneratesValidBcryptBlock(t *testing.T) {
	v := &VPP{vppIface: &vppIface{}}
	first, err := v.vppShowLogin("")
	if err != nil {
		t.Fatalf("vppShowLogin: %v", err)
	}
	for _, needle := range []string{"user " + vppShowUser, "profile [ admin ]"} {
		if !strings.Contains(first, needle) {
			t.Fatalf("vppShowLogin missing %q:\n%s", needle, first)
		}
	}
	const prefix = "password \""
	_, rest, ok := strings.Cut(first, prefix)
	if !ok {
		t.Fatalf("vppShowLogin missing password field:\n%s", first)
	}
	hash, _, ok := strings.Cut(rest, "\"")
	if !ok {
		t.Fatalf("vppShowLogin password field unterminated:\n%s", first)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(vppShowCredential)); err != nil {
		t.Fatalf("generated hash does not verify vppShowCredential: %v", err)
	}
	second, err := v.vppShowLogin("")
	if err != nil {
		t.Fatalf("cached vppShowLogin: %v", err)
	}
	if second != first {
		t.Fatalf("cached vppShowLogin differed from first call")
	}
}
