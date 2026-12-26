// Design: docs/architecture/testing/interop.md -- real VPP loopback MAC and LCP pair proof

package testdeployment

import (
	"bytes"
	"crypto/sha256"
	"net"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: expectedVPPLoopbackMAC matches the SHA-256("ze:vpp:loopback-mac:v1\x00" +
// machineID + "\x00" + ifaceName)[:6] formula with the IEEE 802 locally-administered
// unicast mask, is deterministic, non-zero, outside VPP's de:ad:00:00:00:* default,
// and resists concatenation collisions across machineID and ifaceName.
// PREVENTS: a drift between the deployment verifier's derivation formula and
// internal/plugins/iface/vpp's CreateDummy derivation.
func TestExpectedVPPLoopbackMAC(t *testing.T) {
	sum := sha256.Sum256([]byte("ze:vpp:loopback-mac:v1\x00node-a\x00loop0"))
	want := make(net.HardwareAddr, 6)
	copy(want, sum[:6])
	want[0] = (want[0] | 0x02) &^ 0x01

	got := expectedVPPLoopbackMAC("node-a", "loop0")
	if !bytes.Equal(got, want) {
		t.Fatalf("expectedVPPLoopbackMAC(node-a, loop0) = %s, want %s", got, want)
	}
	if !bytes.Equal(got, expectedVPPLoopbackMAC("node-a", "loop0")) {
		t.Fatal("expectedVPPLoopbackMAC is not deterministic")
	}
	if got[0]&0x02 == 0 {
		t.Fatalf("derived MAC %s lacks locally-administered bit", got)
	}
	if got[0]&0x01 != 0 {
		t.Fatalf("derived MAC %s sets multicast bit", got)
	}
	if isAllZeroMAC(got) || isVPPDefaultLoopbackMAC(got) {
		t.Fatalf("derived MAC %s fell into zero or VPP default space", got)
	}

	otherNode := expectedVPPLoopbackMAC("node-b", "loop0")
	if bytes.Equal(got, otherNode) {
		t.Fatalf("distinct machine IDs produced identical MAC %s", got)
	}
	otherIface := expectedVPPLoopbackMAC("node-a", "loop1")
	if bytes.Equal(got, otherIface) {
		t.Fatalf("distinct interface names produced identical MAC %s", got)
	}
	splitA := expectedVPPLoopbackMAC("ab", "c")
	splitB := expectedVPPLoopbackMAC("a", "bc")
	if bytes.Equal(splitA, splitB) {
		t.Fatalf("NUL separator failed to distinguish (ab, c) from (a, bc): %s", splitA)
	}
}

// VALIDATES: parseVPPHardwareInterfaceMAC extracts the exact 6-byte Ethernet
// address for the requested interface from VPP's `show hardware-interfaces`
// output, ignores other interfaces in the same listing, and rejects missing or
// malformed entries.
// PREVENTS: reading another interface's MAC or accepting an error response from
// vppctl as a valid loopback MAC.
func TestParseVPPHardwareInterfaceMAC(t *testing.T) {
	const multiOutput = `              Name                Idx   Link  Hardware
local0                             0    down  local0
  Link speed: unknown
  local
loop0                              1     up   loop0
  Link speed: unknown
  Ethernet address de:ad:00:00:00:00
loop3                              4     up   loop3
  Link speed: unknown
  RX Queues:
    queue thread         mode
    0     main (0)       polling
  Ethernet address 02:4a:bc:10:20:30
`
	got, err := parseVPPHardwareInterfaceMAC(multiOutput, "loop3")
	if err != nil {
		t.Fatalf("parseVPPHardwareInterfaceMAC(loop3): %v", err)
	}
	if got.String() != "02:4a:bc:10:20:30" {
		t.Fatalf("loop3 MAC = %s, want 02:4a:bc:10:20:30", got)
	}

	for _, tc := range []struct {
		name   string
		output string
		iface  string
	}{
		{"missing interface", multiOutput, "loop9"},
		{"no ethernet address", multiOutput, "local0"},
		{"error output", "show hardware-interfaces: unknown interface `loop3'\n", "loop3"},
		{"empty output", "", "loop3"},
		{"malformed MAC", "loop3 4 up loop3\n  Ethernet address not-a-mac\n", "loop3"},
		{"non-EUI-48 MAC", "loop3 4 up loop3\n  Ethernet address 02:11:22:33:44:55:66:77\n", "loop3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if mac, err := parseVPPHardwareInterfaceMAC(tc.output, tc.iface); err == nil {
				t.Fatalf("unexpectedly parsed %s from %s", mac, tc.name)
			}
		})
	}
}

// VALIDATES: parseLinuxLinkMAC extracts the 6-byte Ethernet MAC for the named
// Linux TAP from `ip -j link show dev <name>` and rejects non-ether devices,
// missing devices, and invalid JSON or MAC strings.
// PREVENTS: accepting a loopback/TUN link or a failed ip command as a valid
// Linux LCP TAP MAC.
func TestParseLinuxLinkMAC(t *testing.T) {
	const sample = `[{"ifindex":4,"ifname":"loop0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"link_type":"ether","address":"02:4a:bc:10:20:30"}]`
	got, err := parseLinuxLinkMAC(sample, "loop0")
	if err != nil {
		t.Fatalf("parseLinuxLinkMAC(loop0): %v", err)
	}
	if got.String() != "02:4a:bc:10:20:30" {
		t.Fatalf("Linux TAP MAC = %s, want 02:4a:bc:10:20:30", got)
	}

	for _, tc := range []struct {
		name   string
		output string
		dev    string
	}{
		{"wrong device", sample, "loop1"},
		{"loopback link type", `[{"ifname":"lo","link_type":"loopback","address":"00:00:00:00:00:00"}]`, "lo"},
		{"empty address", `[{"ifname":"loop0","link_type":"ether","address":""}]`, "loop0"},
		{"malformed address", `[{"ifname":"loop0","link_type":"ether","address":"zz:zz"}]`, "loop0"},
		{"empty list", `[]`, "loop0"},
		{"non-json error", `Device "loop0" does not exist.`, "loop0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if mac, err := parseLinuxLinkMAC(tc.output, tc.dev); err == nil {
				t.Fatalf("unexpectedly parsed %s from %s", mac, tc.name)
			}
		})
	}
}

// VALIDATES: verifyLoopbackLCPMACs accepts matching derived LAA unicast MACs on
// both VPP and Linux TAP, and rejects VPP's de:ad:00:00:00:* default, all-zero,
// universally-administered, multicast, mismatched-derivation, and
// VPP-vs-TAP-divergent MACs.
// PREVENTS: a silent pass when VPP falls back to de:ad:00:00:00:<n> or when LCP
// fails to copy the derived MAC onto the Linux TAP.
func TestVerifyLoopbackLCPMACs(t *testing.T) {
	want := expectedVPPLoopbackMAC("container-1", lcpLoopbackHostName)
	otherDerived := expectedVPPLoopbackMAC("container-2", lcpLoopbackHostName)

	if problem := verifyLoopbackLCPMACs(want, want, want); problem != "" {
		t.Fatalf("matching derived MACs rejected: %s", problem)
	}

	mustMAC := func(s string) net.HardwareAddr {
		t.Helper()
		mac, err := net.ParseMAC(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return mac
	}

	for _, tc := range []struct {
		name     string
		vppMAC   net.HardwareAddr
		tapMAC   net.HardwareAddr
		wantText string
	}{
		{"vpp default loop0", mustMAC("de:ad:00:00:00:00"), mustMAC("de:ad:00:00:00:00"), "VPP default loopback MAC"},
		{"vpp default loop3", mustMAC("de:ad:00:00:00:03"), want, "VPP default loopback MAC"},
		{"tap default", want, mustMAC("de:ad:00:00:00:00"), "VPP default loopback MAC"},
		{"all-zero", mustMAC("00:00:00:00:00:00"), want, "all-zero MAC"},
		{"universally-administered", mustMAC("00:11:22:33:44:55"), want, "locally-administered"},
		{"multicast", mustMAC("03:11:22:33:44:55"), want, "multicast"},
		{"wrong machine derivation", otherDerived, otherDerived, "does not match derived MAC"},
		{"tap differs from vpp", want, otherDerived, "does not match derived MAC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problem := verifyLoopbackLCPMACs(tc.vppMAC, tc.tapMAC, want)
			if problem == "" {
				t.Fatalf("%s was accepted", tc.name)
			}
			if !strings.Contains(problem, tc.wantText) {
				t.Fatalf("%s reported %q, want substring %q", tc.name, problem, tc.wantText)
			}
		})
	}
}

// VALIDATES: the shared lcp-pair scenario wires proveLCPPair, enables LCP, and
// gates on both linux-cp and linux-nl plugins.
// PREVENTS: detaching the loopback MAC check from vpp-iface's lcp-pair proof.
func TestLCPPairScenarioWiresMACProof(t *testing.T) {
	var found *vppScenario
	for i := range vppScenarios {
		if vppScenarios[i].feature == "lcp-pair" {
			found = &vppScenarios[i]
			break
		}
	}
	if found == nil {
		t.Fatal("vppScenarios does not contain lcp-pair")
	}
	if found.prove == nil {
		t.Fatal("lcp-pair scenario does not wire proveLCPPair")
	}
	if !slices.Contains(found.needsPlugins, LinuxCPPlugin) || !slices.Contains(found.needsPlugins, LinuxNLPlugin) {
		t.Fatalf("lcp-pair needsPlugins = %v, want %s and %s", found.needsPlugins, LinuxCPPlugin, LinuxNLPlugin)
	}
}
