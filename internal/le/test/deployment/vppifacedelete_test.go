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
