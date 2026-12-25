// Design: docs/architecture/testing/interop.md -- real VPP interface deletion proof

package testdeployment

import (
	"slices"
	"strings"
	"testing"
)

// VALIDATES: the three readers take VPP's own output, headers and counters
// included.
// PREVENTS: a reader that finds nothing, which would report a deletion as done.
func TestDeletionProofReadsVPPOutput(t *testing.T) {
	indexes := vppInterfaceIndexes("              Name               Idx    State  MTU (L3/IP4/IP6/MPLS)     Counter          Count     \n" +
		"local0                            0     down          0/0/0/0       \n" +
		"loop3                             7      up          9000/0/0/0     rx packets                     1\n" +
		"                                                                    rx bytes                      84\n" +
		"loop3.200                         9      up             0/0/0/0       \n")
	if len(indexes) != 3 || indexes["loop3"] != 7 || indexes["loop3.200"] != 9 {
		t.Errorf("interface table read as %v", indexes)
	}

	pairs := lcpPairs("lcp default netns '<unset>'\nlcp lcp-auto-subint off\nitf-pair: [2] loop3 tap4 gone0 12 type tap netns host\n")
	if len(pairs) != 1 || pairs["gone0"] != (lcpPair{phy: "loop3", tap: "tap4"}) {
		t.Errorf("LCP pairs read as %v", pairs)
	}

	nodes := vppFeatureNodes("Feature paths configured on loop3...\n\nmpls-input:\n  mpls-not-enabled\n\nip4-unicast:\n  ip4-rx-urpf-strict\n\nmpls-output:\n  none configured\n")
	if !slices.Contains(nodes, mplsRefusedNode) || !slices.Contains(nodes, urpfStrictNode) {
		t.Errorf("feature paths read as %v", nodes)
	}
	// An unknown name must not read as an interface with no features, which
	// is what an interface accepting labeled frames looks like.
	if nodes := vppFeatureNodes("show interface features: unknown interface `loop9'\n"); nodes != nil {
		t.Errorf("an error text read as feature paths %v", nodes)
	}
}

// VALIDATES: each stage of the deletion proof removes or adds exactly the
// interface it names.
// PREVENTS: a stage that asks for nothing and passes on the state before it.
func TestDeletionStagesChangeOneInterface(t *testing.T) {
	first := deleteConfig(deleteGoneHead, deleteGoneVLAN, deleteBlockEnd, deleteKept)
	noVLAN := deleteConfig(deleteGoneHead, deleteBlockEnd, deleteKept)
	noDummy := deleteConfig(deleteKept)
	added := deleteConfig(deleteKept, deleteAdded)
	for _, check := range []struct {
		config string
		needle string
		want   bool
	}{
		{first, "vlan-id " + deleteVLANID, true},
		{noVLAN, "vlan-id", false},
		{noVLAN, "dummy gone0", true},
		{noDummy, "dummy gone0", false},
		{noDummy, "dummy kept0", true},
		{added, "dummy added0", true},
		{added, "dummy gone0", false},
	} {
		if got := strings.Contains(check.config, check.needle); got != check.want {
			t.Errorf("config carries %q = %v, want %v:\n%s", check.needle, got, check.want, check.config)
		}
	}
}

// VALIDATES: interface-delete stages start with gone0 carrying 10.97.1.1/24
// plus two VLANs (v200 and v201), remove v200 alone in Stage 1 keeping gone0
// and v201, remove gone0 with v201 in Stage 2 (pruneOrder), and parse VPP's
// `show interface addr` accurately without accepting missing or wrong prefixes.
// PREVENTS: single-VLAN deletion proofs that never exercise sibling survival
// or parent-with-child pruning, or permissive address checks.
func TestDeletionStagesCoverTwoVLANsAndParentPrune(t *testing.T) {
	initial := deleteStageInitial()
	afterV200 := deleteStageAfterV200()
	afterGone0 := deleteStageAfterGone0()
	afterAdded0 := deleteStageAfterAdded0()

	for _, check := range []struct {
		name   string
		config string
		needle string
		want   bool
	}{
		{"initial has gone0", initial, "dummy gone0", true},
		{"initial has 10.97.1.1/24", initial, deleteGoneAddr, true},
		{"initial has v200", initial, "vlan-id " + deleteVLANID, true},
		{"initial has v201", initial, "vlan-id " + deleteVLAN2ID, true},
		{"stage 1 keeps gone0", afterV200, "dummy gone0", true},
		{"stage 1 keeps 10.97.1.1/24", afterV200, deleteGoneAddr, true},
		{"stage 1 drops v200", afterV200, "vlan-id " + deleteVLANID, false},
		{"stage 1 keeps v201", afterV200, "vlan-id " + deleteVLAN2ID, true},
		{"stage 2 drops gone0", afterGone0, "dummy gone0", false},
		{"stage 2 drops v201", afterGone0, "vlan-id " + deleteVLAN2ID, false},
		{"stage 2 keeps kept0", afterGone0, "dummy kept0", true},
		{"stage 3 adds added0", afterAdded0, "dummy added0", true},
		{"stage 3 keeps gone0 absent", afterAdded0, "dummy gone0", false},
	} {
		if got := strings.Contains(check.config, check.needle); got != check.want {
			t.Errorf("%s: contains(%q) = %v, want %v", check.name, check.needle, got, check.want)
		}
	}

	const sampleAddrs = `local0 (dn):
loop5 (up):
  L3 10.97.1.1/24
  L3 fe80::1/64
loop5.201 (up):
  L3 10.97.201.1/24
loop6 (up):
  L3 10.97.2.1/24
`
	if !vppInterfaceHasAddr(sampleAddrs, "loop5", "10.97.1.1/24") {
		t.Fatal("vppInterfaceHasAddr missed 10.97.1.1/24 on loop5")
	}
	if !vppInterfaceHasAddr(sampleAddrs, "loop5.201", "10.97.201.1/24") {
		t.Fatal("vppInterfaceHasAddr missed 10.97.201.1/24 on loop5.201")
	}
	for _, tc := range []struct{ iface, cidr string }{
		{"loop5", "10.97.1.1/32"},
		{"loop5", "10.97.1.2/24"},
		{"loop6", "10.97.1.1/24"},
		{"local0", "10.97.1.1/24"},
		{"missing0", "10.97.1.1/24"},
	} {
		if vppInterfaceHasAddr(sampleAddrs, tc.iface, tc.cidr) {
			t.Errorf("vppInterfaceHasAddr falsely matched %s -> %s", tc.iface, tc.cidr)
		}
	}
	for _, bad := range []string{"", "show interface addr: unknown input\n"} {
		if vppInterfaceHasAddr(bad, "loop5", "10.97.1.1/24") {
			t.Errorf("vppInterfaceHasAddr accepted malformed output %q", bad)
		}
	}
}
