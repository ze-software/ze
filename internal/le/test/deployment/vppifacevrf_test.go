// Design: docs/architecture/testing/interop.md -- unit checks for VPP v26.06 VRF deployment configs and parsers

package testdeployment

import (
	"strings"
	"testing"
)

// VALIDATES: VPP VRF deployment config builders emit valid VRF blocks, cross-connect
// pipe units, conditional LCP settings, and custom underlay table IDs without
// mutating shared bgpVPPBlock defaults.
// PREVENTS: broken generated configs failing the live VPP deployment run or
// mutating bgpVPPBlock("") expectations checked by TestBGPScenariosUseTheDefaults.
func TestVPPVRFDeploymentConfigs(t *testing.T) {
	split := vrfSplitPortsConfig(true)
	for _, want := range []string{
		"kernel { }",
		"vpp { }",
		"network-instance blue;",
		"table 1001;",
		"table 1002;",
		"interface [ port0 ];",
		"interface [ side0 ];",
	} {
		if !strings.Contains(split, want) {
			t.Errorf("vrfSplitPortsConfig missing %q:\n%s", want, split)
		}
	}

	pipeCfg := vrfPipeAcrossVRFsConfig()
	for _, want := range []string{
		"cross-connect xc0 {",
		"port xc-a {",
		"port xc-b {",
		"interface [ port0 xc-a ];",
		"interface [ side0 xc-b ];",
		"route 198.18.78.0/24 { next { hop 10.254.0.2 { } } }",
		"route 198.18.77.0/24 { next { hop 10.254.0.1 { } } }",
	} {
		if !strings.Contains(pipeCfg, want) {
			t.Errorf("vrfPipeAcrossVRFsConfig missing %q:\n%s", want, pipeCfg)
		}
	}

	underlayCfg := vrfUnderlaySeparationConfig(bgpKeys{private: "privR", public: "pubR"}, bgpKeys{private: "privN", public: "pubN"})
	for _, want := range []string{
		"table-id 7;",
		"tunnel gretun0 {",
		"wireguard wgtun0 {",
		"interface [ gretun0 wgtun0 ];",
	} {
		if !strings.Contains(underlayCfg, want) {
			t.Errorf("vrfUnderlaySeparationConfig missing %q:\n%s", want, underlayCfg)
		}
	}
}

// VALIDATES: VPP VRF FIB table parser and Linux VRF master link parser detect
// active source precedence (ze-fib-vpp over lcp-rt-dynamic), prefix isolation,
// and enslaved TAP link names accurately.
// PREVENTS: false-positive VRF isolation or priority checks in proveVPPVRF.
func TestVPPVRFParsers(t *testing.T) {
	const vrf1001FIB = `ipv4-VRF:1001, fib_index:1, flow hash:[src dst sport dport proto ] epoch:0
198.18.91.0/24 fib:1 index:42 locks:4
  ze-fib-vpp refs:1 src-flags:added,contributing,active,
    path-list:[31] locks:2 flags:shared, uPRF-list:28 len:1 itfs:[1, ]
  lcp-rt-dynamic refs:1 src-flags:added,
    path-list:[30] locks:2 flags:shared, uPRF-list:27 len:1 itfs:[1, ]
`
	if !vppFIBLineHasPrefix(vrf1001FIB, "198.18.91.0/24") {
		t.Fatal("expected 198.18.91.0/24 in table 1001 output")
	}
	if vppFIBLineHasPrefix(vrf1001FIB, "198.18.78.0/24") {
		t.Fatal("unexpected 198.18.78.0/24 matched in table 1001 output")
	}
	if got := vppFIBWinner(vrf1001FIB, "198.18.91.0/24"); got != fibSourceVPP {
		t.Fatalf("winner=%q, want %q", got, fibSourceVPP)
	}

	const masterOut = `7: port0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc fq_codel master red state UNKNOWN mode DEFAULT group default qlen 1000\    link/ether 02:fe:00:00:00:01 brd ff:ff:ff:ff:ff:ff
`
	if !linuxMasterHasDevice(masterOut, "port0") {
		t.Fatal("expected linuxMasterHasDevice to find port0")
	}
	if linuxMasterHasDevice(masterOut, "port1") {
		t.Fatal("unexpected port1 match in masterOut")
	}
}
