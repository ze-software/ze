//go:build ze_bgp && ze_ssh && ze_telemetry

// Design: docs/contributing/terminal-demos.md -- topics start from baseline plumbing
// Related: validate_showcase.go -- the guard used before every live topic

// The constraint names the gate of each block demos/terminal/showcase-lab/ze.conf
// configures: bgp and its RIB plugins (ze_bgp), environment ssh (ze_ssh) and
// telemetry (ze_telemetry). The recorder binary carries every gate (demoTags),
// so the baseline is validated against the schema those gates register; a build
// without one of them has no schema for its block and cannot judge the file.

package siteterminaldemo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Load the same schema registrations as the recorder binary.
)

// PREVENTS: rejecting the real lab's transit RIB while admitting a topic that
// was already enabled before its recording's live commit.
func TestShowcaseBaseTreeAcceptsActualBaseline(t *testing.T) {
	tree := readShowcaseBaseTree(t)
	if err := requireShowcaseBaseTree(tree); err != nil {
		t.Fatalf("actual showcase base rejected: %v", err)
	}
	// The legacy attachment guard accepts transit subscriptions in any order.
	rib := addShowcaseLegacyRIB(tree, "transit")
	rib.SetSlice("receive", []string{"refresh", "update", "state"})
	if err := requireShowcaseBaseTree(tree); err != nil {
		t.Fatalf("reordered legacy subscriptions rejected: %v", err)
	}
}

// PREVENTS: broadening the RIB exception to other peers, subscriptions or
// endpoint owners, and losing the topic/BFD/VRRP/XFRM absence guards.
func TestShowcaseBaseTreeRejectsPreconfiguredTopics(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*config.Tree)
		want   string
	}{
		{"VPN", func(tree *config.Tree) { tree.GetOrCreateContainer("vpn") }, "topic vpn"},
		{"BFD", func(tree *config.Tree) { tree.GetOrCreateContainer("bfd") }, "topic bfd"},
		{"OSPF", func(tree *config.Tree) { tree.GetOrCreateContainer("ospf") }, "topic ospf"},
		{"traffic", func(tree *config.Tree) { tree.GetOrCreateContainer("traffic") }, "topic traffic"},
		{"RPKI", func(tree *config.Tree) { tree.GetContainer("bgp").GetOrCreateContainer("rpki") }, "topic bgp/rpki"},
		{"IRR", func(tree *config.Tree) { tree.GetContainer("bgp").GetOrCreateContainer("irr") }, "topic bgp/irr"},
		{"missing BGP", func(tree *config.Tree) { tree.RemoveContainer("bgp") }, "no BGP"},
		{"peer BFD", func(tree *config.Tree) {
			tree.GetContainer("bgp").GetList("peer")["frr"].GetContainer("connection").Set("bfd", "showcase")
		}, "peer frr already configures BFD"},
		{"topic binding", func(tree *config.Tree) {
			peer := tree.GetContainer("bgp").GetList("peer")["transit"]
			peer.GetOrCreateContainer("attach").AddListEntry("process", "bgp-rpki", config.NewTree())
		}, "peer transit pre-binds bgp-rpki"},
		{"customer RIB", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "customer")
		}, "peer customer pre-binds bgp-rib"},
		{"FRR RIB", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "frr")
		}, "peer frr pre-binds bgp-rib"},
		{"RIB missing refresh", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "transit").SetSlice("receive", []string{"update", "state"})
		}, "non-baseline bgp-rib subscriptions"},
		{"RIB extra receive", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "transit").SetSlice("receive", []string{"update", "state", "refresh", "update-received"})
		}, "non-baseline bgp-rib subscriptions"},
		{"RIB wrong receive", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "transit").SetSlice("receive", []string{"update", "state", "update-received"})
		}, "non-baseline bgp-rib subscriptions"},
		{"RIB no send", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "transit").SetSlice("send", nil)
		}, "non-baseline bgp-rib subscriptions"},
		{"RIB extra send", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "transit").SetSlice("send", []string{"update", "refresh"})
		}, "non-baseline bgp-rib subscriptions"},
		{"RIB wrong send", func(tree *config.Tree) {
			addShowcaseLegacyRIB(tree, "transit").SetSlice("send", []string{"refresh"})
		}, "non-baseline bgp-rib subscriptions"},
		{"non-baseline endpoint", func(tree *config.Tree) {
			endpoint := config.NewTree()
			endpoint.Set("internal", "bgp-rpki")
			tree.GetContainer("bus").AddListEntry("endpoint", "bgp-rpki", endpoint)
		}, "preconfigures endpoint bgp-rpki"},
		{"wrong RIB endpoint owner", func(tree *config.Tree) {
			tree.GetContainer("bus").GetList("endpoint")["bgp-rib"].Set("internal", "bgp-rpki")
		}, `endpoint bgp-rib uses "bgp-rpki", not bgp-rib`},
		{"XFRM", func(tree *config.Tree) {
			tree.GetContainer("interface").AddListEntry("xfrm", "vpn-xfrm", config.NewTree())
		}, "XFRM interface"},
		{"IPv4 VRRP", func(tree *config.Tree) {
			tree.GetContainer("interface").GetList("ethernet")["zeptrk0"].GetList("unit")["0"].GetContainer("ipv4").GetOrCreateContainer("vrrp")
		}, "interface zeptrk0 already configures VRRP"},
		{"IPv6 VRRP", func(tree *config.Tree) {
			tree.GetContainer("interface").GetList("ethernet")["zeptrk0"].GetList("unit")["0"].GetOrCreateContainer("ipv6").GetOrCreateContainer("vrrp")
		}, "interface zeptrk0 already configures VRRP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := readShowcaseBaseTree(t)
			tc.mutate(tree)
			err := requireShowcaseBaseTree(tree)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("base guard error = %v, want %q", err, tc.want)
			}
		})
	}
}

// PREVENTS: a base whose hostname the confirmed-commit topic already changed
// being accepted. That topic adds no container, so its declaration reads the
// hostname the recording starts from.
// Method: the actual baseline with the trial hostname, then with no hostname.
func TestShowcaseBaseTreeRejectsChangedHostname(t *testing.T) {
	tree := readShowcaseBaseTree(t)
	tree.GetContainer("system").Set("host", commitConfirmedTrialHost)
	err := requireShowcaseBaseTree(tree)
	if err == nil || !strings.Contains(err.Error(), "the confirmed-commit topic already changed it") {
		t.Fatalf("base guard error = %v, want the changed hostname refused", err)
	}
	tree = readShowcaseBaseTree(t)
	tree.RemoveContainer("system")
	err = requireShowcaseBaseTree(tree)
	if err == nil || !strings.Contains(err.Error(), "no system section") {
		t.Fatalf("base guard error = %v, want the missing system section refused", err)
	}
}

func readShowcaseBaseTree(t *testing.T) *config.Tree {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoDemoRoot, showcaseLabID, "ze.conf"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := config.ParseTreeForValidation(string(data))
	if err != nil {
		t.Fatalf("parse actual showcase base: %v", err)
	}
	return tree
}

// addShowcaseLegacyRIB supplies the attachment inputs the bus fixture no longer carries.
func addShowcaseLegacyRIB(tree *config.Tree, peerName string) *config.Tree {
	rib := config.NewTree()
	rib.SetSlice("receive", []string{"update", "state", "refresh"})
	rib.SetSlice("send", []string{"update"})
	peer := tree.GetContainer("bgp").GetList("peer")[peerName]
	peer.GetOrCreateContainer("attach").AddListEntry("process", "bgp-rib", rib)
	return rib
}
