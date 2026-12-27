// Design: docs/architecture/config/yang-config-design.md -- feature opt-in ownership and help preservation

package all

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

const (
	bgpConfModule    = "ze-bgp-conf"
	ospfConfModule   = "ze-ospf-conf"
	staticConfModule = "ze-static-conf"
)

var (
	bgpBFDPaths = []string{
		"bgp/peer/connection/bfd",
		"bgp/group/connection/bfd",
		"bgp/group/peer/connection/bfd",
		"network/instance/bgp/peer/connection/bfd",
		"network/instance/bgp/group/connection/bfd",
		"network/instance/bgp/group/peer/connection/bfd",
	}

	ospfInterfacePaths = []string{
		"ospf/interfaces/interface",
		"ospf/address-family/ipv6/interfaces/interface",
		"ospf/address-family/ipv6-unicast/interfaces/interface",
		"ospf/address-family/ipv6-multicast/interfaces/interface",
		"ospf/address-family/ipv4-unicast/interfaces/interface",
		"ospf/address-family/ipv4-multicast/interfaces/interface",
		"network/instance/ospf/interfaces/interface",
		"network/instance/ospf/address-family/ipv6/interfaces/interface",
		"network/instance/ospf/address-family/ipv6-unicast/interfaces/interface",
		"network/instance/ospf/address-family/ipv6-multicast/interfaces/interface",
		"network/instance/ospf/address-family/ipv4-unicast/interfaces/interface",
		"network/instance/ospf/address-family/ipv4-multicast/interfaces/interface",
	}

	staticBFDPaths = []string{
		"static/table/route/next/hop/bfd",
		"routing/table/static/route/next/hop/bfd",
		"network/instance/static/route/next/hop/bfd",
	}
)

// TestClientSettingsDeclaredByTheirOwner verifies AC-2: the full-tag compiled
// schema holds `bfd` at all 6 BGP connection paths, all 12 OSPF interface
// paths, and all 3 static next-hop paths, plus `ldp-sync` at all 12 OSPF
// interface paths, each owned by its feature module rather than the client
// module, and the BGP, OSPF, and static YANG sources declare no `bfd`,
// `bfd-profile`, or `ldp-sync` data nodes.
//
// VALIDATES: AC-2 -- every V-1..V-4 client setting exists at all expected
// compiled paths and is declared by BFD or LDP rather than by the client.
// PREVENTS: a client YANG module keeping or reintroducing BFD or LDP opt-in
// declarations, or an augment missing one of the instantiated paths.
func TestClientSettingsDeclaredByTheirOwner(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("DefaultLoader: %v", err)
	}

	for _, p := range bgpBFDPaths {
		node := mustLookupConfigNode(t, schema, p)
		if node.Module == bgpConfModule {
			t.Errorf("%s is still owned by %s; want BFD-owned module", p, node.Module)
		}
	}

	for _, base := range ospfInterfacePaths {
		bfdPath := base + "/bfd"
		bfdNode := mustLookupConfigNode(t, schema, bfdPath)
		if bfdNode.Module == ospfConfModule {
			t.Errorf("%s is still owned by %s; want BFD-owned module", bfdPath, bfdNode.Module)
		}

		ldpPath := base + "/ldp-sync"
		ldpNode := mustLookupConfigNode(t, schema, ldpPath)
		if ldpNode.Module == ospfConfModule {
			t.Errorf("%s is still owned by %s; want LDP-owned module", ldpPath, ldpNode.Module)
		}
	}

	for _, p := range staticBFDPaths {
		node := mustLookupConfigNode(t, schema, p)
		if node.Module == staticConfModule {
			t.Errorf("%s is still owned by %s; want BFD-owned module", p, node.Module)
		}
	}

	root := repoRoot(t)
	clientSources := []string{
		filepath.Join(root, "internal", "component", "bgp", "yang", "ze-bgp-conf.yang"),
		filepath.Join(root, "internal", "plugins", "ospf", "yang", "ze-ospf-conf.yang"),
		filepath.Join(root, "internal", "plugins", "static", "yang", "ze-static-conf.yang"),
	}
	forbiddenNames := []string{"bfd", "bfd-profile", "ldp-sync"}

	for _, sourcePath := range clientSources {
		assertYANGSourceDeclaresNoNodes(t, sourcePath, forbiddenNames)
	}
}

// TestBFDClientLeavesAgree verifies AC-17: BGP, OSPF, and static `bfd`
// containers are all presence containers declaring `enabled` (boolean, default
// true) and `profile` (string with `ze:reference "bfd-profile"`).
//
// VALIDATES: AC-17 -- uniform BFD client container grammar across BGP, OSPF,
// and static routes.
// PREVENTS: any BFD client diverging on container presence, `enabled` default,
// or `profile` reference binding.
func TestBFDClientLeavesAgree(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("DefaultLoader: %v", err)
	}

	allBFDPaths := make([]string, 0, len(bgpBFDPaths)+len(ospfInterfacePaths)+len(staticBFDPaths))
	allBFDPaths = append(allBFDPaths, bgpBFDPaths...)
	for _, base := range ospfInterfacePaths {
		allBFDPaths = append(allBFDPaths, base+"/bfd")
	}
	allBFDPaths = append(allBFDPaths, staticBFDPaths...)

	for _, p := range allBFDPaths {
		node := mustLookupConfigNode(t, schema, p)
		if node.Kind != model.NodeContainer {
			t.Errorf("%s kind = %v, want container", p, node.Kind)
		}
		if !node.Presence {
			t.Errorf("%s must be a presence container", p)
		}

		enabled := mustLookupConfigNode(t, schema, p+"/enabled")
		if enabled.Kind != model.NodeLeaf {
			t.Errorf("%s/enabled kind = %v, want leaf", p, enabled.Kind)
		}
		if enabled.Type == nil {
			t.Errorf("%s/enabled has nil type, want boolean", p)
		} else if enabled.Type.Kind != model.TypeBoolean {
			t.Errorf("%s/enabled type = %v, want boolean", p, enabled.Type.Kind)
		}
		if !slices.Equal(enabled.Defaults, []string{"true"}) {
			t.Errorf("%s/enabled default = %v, want [true]", p, enabled.Defaults)
		}

		profile := mustLookupConfigNode(t, schema, p+"/profile")
		if profile.Kind != model.NodeLeaf {
			t.Errorf("%s/profile kind = %v, want leaf", p, profile.Kind)
		}
		if profile.Type == nil {
			t.Errorf("%s/profile has nil type, want string", p)
		} else if profile.Type.Kind != model.TypeString {
			t.Errorf("%s/profile type = %v, want string", p, profile.Type.Kind)
		}
		if gotRef := configyang.GetReferenceExtension(profile); gotRef != "bfd-profile" {
			t.Errorf("%s/profile ze:reference = %q, want %q", p, gotRef, "bfd-profile")
		}
	}
}

// TestMovedNodesKeepHelp verifies AC-10: BGP `connection bfd` and all its
// leaves, plus OSPF `ldp-sync` and all its leaves, preserve their exact
// `ze:help` summaries and `description` prose after moving to their owning
// modules.
//
// VALIDATES: AC-10 -- moving BGP `connection bfd` and OSPF `ldp-sync` changes
// neither their `ze:help` nor their `description` text.
// PREVENTS: accidental prose or help-text drift when extracting moved nodes
// into BFD-owned and LDP-owned YANG modules.
func TestMovedNodesKeepHelp(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("DefaultLoader: %v", err)
	}

	type nodeText struct {
		path string
		help string
		desc string
	}

	expected := []nodeText{
		{
			path: "bgp/peer/connection/bfd",
			help: "Bidirectional Forwarding Detection options for this peer (RFC 5880).",
			desc: "When the container is present, the BGP reactor calls the Service interface of the BFD plugin at session establishment. The reactor stops the BGP session when BFD reports Down. The BFD plugin must be loaded through a top-level bfd { ... } block. A config that opts a peer in while that block is absent or sets enabled false is refused, naming the peer.",
		},
		{
			path: "bgp/peer/connection/bfd/enabled",
			help: "Master switch for the BFD session of this peer.",
			desc: "Set the leaf false to keep the config in place and suspend the BFD client. This is useful during maintenance.",
		},
		{
			path: "bgp/peer/connection/bfd/mode",
			help: "BFD hop mode for this peer: single-hop or multi-hop.",
			desc: "Single-hop is the common case for an eBGP peer on a direct link. Multi-hop is for iBGP over an IGP, and for any peering that crosses more than one IP hop.",
		},
		{
			path: "bgp/peer/connection/bfd/profile",
			help: "Name of a profile defined under the top-level bfd { profile ... } block.",
			desc: "The referenced profile supplies the session's detect-multiplier, desired-min-tx, required-min-rx, passive role, authentication and echo interval, and replaces whatever the peer would otherwise use. Commit, ze config validate and a SIGHUP reload refuse a name no bfd profile defines, naming the profiles that exist; the editor completes those names. The leaf names a list of another module that a build without BFD leaves out, so it is a ze:reference, not a leafref. The running daemon also refuses to start, and refuses a commit or a SIGHUP reload, when the profile sets passive on a single-hop peer (RFC 5881 Section 3), or when it enables echo on a multi-hop peer (RFC 5883 Section 3); ze config validate does not run that check. Without this leaf the session takes the BFD plugin defaults.",
		},
		{
			path: "bgp/peer/connection/bfd/min-ttl",
			help: "Multi-hop minimum acceptable TTL (RFC 5883 Section 5).",
			desc: "Ze ignores the leaf for single-hop. Zero selects the plugin default, which is 254.",
		},
		{
			path: "bgp/peer/connection/bfd/interface",
			help: "Single-hop egress interface for the BFD session.",
			desc: "The leaf is optional. When the leaf is absent, the BFD plugin derives the interface from the local address of the peer. Ze ignores the leaf for multi-hop.",
		},
		{
			path: "bgp/peer/connection/bfd/strict",
			help: "BFD strict mode (draft-ietf-idr-bgp-bfd-strict-mode).",
			desc: "Ze advertises BGP capability 74 in its OPEN and does not let the BGP session go past OpenSent until the BFD session is Up. Both speakers must advertise the capability: against a peer that does not, Ze establishes the session on the normal path and BFD stays a failure detector. Ze opens the BFD session before it starts the BGP FSM, and keeps it open while the BGP session is down.",
		},
		{
			path: "bgp/peer/connection/bfd/hold-down",
			help: "BFD hold-down interval for strict mode (draft-ietf-idr-bgp-bfd-strict-mode Section 10).",
			desc: "How long the BFD session must stay Up before Ze lets the BGP session establish. It acts only when both ends use strict mode. Zero, the default, establishes on the first Up. A non-zero value keeps BGP off a link that goes up and down: when the link fails inside the interval, Ze closes the BGP session and the next attempt waits again. Keep the value shorter than the negotiated BGP hold time. Ze sends KEEPALIVEs while it waits, but it leaves an UPDATE from the peer unread, and the KEEPALIVEs behind it too, so Ze's own hold timer can end the session. Ze refuses a value that is not shorter than receive-hold-time, unless receive-hold-time is 0.",
		},
		{
			path: "bgp/peer/connection/bfd/hold-time",
			help: "BfdHoldTime for strict mode (draft-ietf-idr-bgp-bfd-strict-mode Section 3).",
			desc: "The maximum time Ze waits for BFD to come Up after the peer's OPEN, and only when the negotiated BGP hold time is zero. A non-zero BGP hold time bounds the wait already, so this timer does not run. On expiry Ze sends a NOTIFICATION with Cease and subcode BFD Down, and the peer returns to Idle.",
		},
		{
			path: "ospf/interfaces/interface/ldp-sync",
			help: "LDP-IGP synchronization of this interface.",
			desc: "RFC 5443 and RFC 6138 define LDP-IGP synchronization. Ze holds a point-to-point link at maximum cost, and withholds the transit link of a broadcast link that is not a cut edge, until LDP is synchronized. Transit traffic is then not black-holed before the label bindings exist.",
		},
		{
			path: "ospf/interfaces/interface/ldp-sync/enabled",
			help: "Enable LDP-IGP synchronization on this interface.",
			desc: "RFC 5443 section 1 states that a blackhole exists when one link on the shortest path carries no LDP session. A false value leaves the cost of the link unchanged while LDP converges. Traffic can then be lost on a link whose label bindings do not exist yet.",
		},
		{
			path: "ospf/interfaces/interface/ldp-sync/holddown",
			help: "Seconds Ze waits before it declares the link synchronized.",
			desc: "The wait starts when the LDP session is established. RFC 5443 section 2 estimates that every label binding is exchanged by then, and it defines no universal default. The value 0 restores the cost as soon as the session is up, which is permitted and not advised.",
		},
	}

	for _, want := range expected {
		node := mustLookupConfigNode(t, schema, want.path)
		if gotHelp := configyang.GetHelpExtension(node.Extensions); gotHelp != want.help {
			t.Errorf("%s ze:help = %q, want %q", want.path, gotHelp, want.help)
		}
		if gotDesc := normalizeProse(node.Description); gotDesc != want.desc {
			t.Errorf("%s description = %q, want %q", want.path, gotDesc, want.desc)
		}
	}

	modeNode := mustLookupConfigNode(t, schema, "bgp/peer/connection/bfd/mode")
	if modeNode.Type == nil {
		t.Fatal("bgp/peer/connection/bfd/mode has nil type")
	}
	wantEnumHelp := map[string]string{
		"single-hop": "RFC 5881 single-hop BFD on UDP 3784 with GTSM.",
		"multi-hop":  "RFC 5883 multi-hop BFD on UDP 4784 with min-TTL.",
	}
	seenEnums := 0
	for _, enumVal := range modeNode.Type.Enums {
		want, ok := wantEnumHelp[enumVal.Name]
		if !ok {
			continue
		}
		seenEnums++
		if enumVal.Help != want {
			t.Errorf("bgp/peer/connection/bfd/mode enum %s ze:help = %q, want %q", enumVal.Name, enumVal.Help, want)
		}
	}
	if seenEnums != len(wantEnumHelp) {
		t.Errorf("bgp/peer/connection/bfd/mode checked %d enums, want %d", seenEnums, len(wantEnumHelp))
	}
}

func mustLookupConfigNode(t *testing.T, schema *configyang.Resolved, configPath string) *model.Node {
	t.Helper()

	segments := strings.Split(configPath, "/")
	var cur configyang.Cursor
	for _, modName := range schema.ConfModuleNames() {
		if candidate := schema.ModuleRoot(modName).DataChild(segments[0]); candidate.Valid() {
			cur = candidate
			break
		}
	}
	if !cur.Valid() {
		t.Fatalf("config root %q (for path %q) not found in resolved schema", segments[0], configPath)
	}
	for _, seg := range segments[1:] {
		cur = cur.DataChild(seg)
		if !cur.Valid() {
			t.Fatalf("config node %q missing at segment %q in resolved schema", configPath, seg)
		}
	}
	return cur.Node()
}

func assertYANGSourceDeclaresNoNodes(t *testing.T, sourcePath string, forbiddenNames []string) {
	t.Helper()

	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", sourcePath, err)
	}
	stmts, err := goyang.Parse(string(raw), sourcePath)
	if err != nil {
		t.Fatalf("parse %s: %v", sourcePath, err)
	}

	dataKeywords := []string{"container", "list", "leaf", "leaf-list"}
	stack := make([]*goyang.Statement, 0, len(stmts))
	stack = append(stack, stmts...)
	for len(stack) > 0 {
		stmt := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if slices.Contains(dataKeywords, stmt.Keyword) {
			if slices.Contains(forbiddenNames, stmt.Argument) {
				t.Errorf("%s declares forbidden %s %q", stmt.Location(), stmt.Keyword, stmt.Argument)
			}
		}
		stack = append(stack, stmt.SubStatements()...)
	}
}

func normalizeProse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
