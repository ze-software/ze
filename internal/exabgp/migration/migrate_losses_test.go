package migration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// migrateResult parses and migrates one ExaBGP config, and answers the result
// of the migration: its tree and its warnings.
func migrateResult(t *testing.T, input string) *MigrateResult {
	t.Helper()
	_, result := migrateText(t, input)
	return result
}

// migratedRoutes answers the routes of the peer migrated from the neighbor at
// addr, one per nlri entry of its update blocks, in the order written: the
// family, a space, and the nlri content.
func migratedRoutes(t *testing.T, result *MigrateResult, addr string) []string {
	t.Helper()
	peer := findPeerByRemoteIP(t, result.Tree, addr)
	require.NotNil(t, peer, "no migrated peer for neighbor %s", addr)
	var routes []string
	for _, update := range peer.GetListOrdered("update") {
		for _, nlri := range update.Value.GetListOrdered("nlri") {
			content := migratedRow(t, update.Value.ListEntryKey("nlri", nlri.Key), nlri.Value)
			routes = append(routes, update.Value.ListEntryKey("nlri", nlri.Key)+" "+content)
		}
	}
	return routes
}

// requireRoutesContain requires routes to hold exactly one route per wanted
// fragment, in that order, each route holding its fragment.
func requireRoutesContain(t *testing.T, routes, fragments []string) {
	t.Helper()
	require.Len(t, routes, len(fragments), "migrated routes: %q", routes)
	for i, fragment := range fragments {
		assert.Contains(t, routes[i], fragment, "route %d of %q", i, routes)
	}
}

// vplsNeighbor is a neighbor whose l2vpn block holds the given statements.
func vplsNeighbor(l2vpn string) string {
	return "neighbor 10.0.0.1 {\n\tlocal-as 65001;\n\tpeer-as 65002;\n\tl2vpn {\n" + l2vpn + "\t}\n}\n"
}

// vplsBlock is one `vpls [name] { ... }` block announcing the endpoint.
func vplsBlock(name, endpoint string) string {
	return "\t\tvpls " + name + "{\n" +
		"\t\t\tendpoint " + endpoint + ";\n" +
		"\t\t\tbase 10702;\n" +
		"\t\t\toffset 1;\n" +
		"\t\t\tsize 8;\n" +
		"\t\t\tnext-hop 192.0.2.1;\n" +
		"\t\t}\n"
}

// TestMigrateNamelessVPLSBlocks migrates `vpls { ... }` blocks written with no
// name under a neighbor's l2vpn block.
//
// VALIDATES: AC-12. One nameless block gives the migrated config a named
// block with the same body gives, and two nameless blocks give two VPLS
// updates, each with its own endpoint (ExaBGP appends one route per vpls
// block, named or not).
// PREVENTS: a nameless block leaving the migrated config with no word, and
// two nameless blocks merging into one route that holds the second endpoint.
func TestMigrateNamelessVPLSBlocks(t *testing.T) {
	t.Run("one block equals the named block", func(t *testing.T) {
		nameless := migrateResult(t, vplsNeighbor(vplsBlock("", "5")))
		named := migrateResult(t, vplsNeighbor(vplsBlock("site5 ", "5")))

		requireRoutesContain(t, migratedRoutes(t, nameless, "10.0.0.1"),
			[]string{"l2vpn/vpls add ve-id 5 label-base 10702 ve-block-offset 1 ve-block-size 8"})
		assert.Equal(t, SerializeTree(named.Tree), SerializeTree(nameless.Tree),
			"a nameless block migrates as the named block with the same body")
	})

	t.Run("two blocks are two routes", func(t *testing.T) {
		result := migrateResult(t, vplsNeighbor(vplsBlock("", "5")+vplsBlock("", "6")))

		requireRoutesContain(t, migratedRoutes(t, result, "10.0.0.1"),
			[]string{"add ve-id 5 label-base", "add ve-id 6 label-base"})
	})

	t.Run("two l2vpn blocks are two routes", func(t *testing.T) {
		input := "neighbor 10.0.0.1 {\n\tlocal-as 65001;\n\tpeer-as 65002;\n" +
			"\tl2vpn {\n" + vplsBlock("", "5") + "\t}\n" +
			"\tl2vpn {\n" + vplsBlock("", "6") + "\t}\n}\n"
		result := migrateResult(t, input)

		requireRoutesContain(t, migratedRoutes(t, result, "10.0.0.1"),
			[]string{"add ve-id 5 label-base", "add ve-id 6 label-base"})
	})
}

// flowNeighbor is a neighbor whose flow block holds the given routes.
func flowNeighbor(routes string) string {
	return "neighbor 127.0.0.1 {\n\tlocal-as 65500;\n\tpeer-as 65500;\n\tflow {\n" + routes + "\t}\n}\n"
}

// flowRoute is one `route r1 { match { ... } [scope { ... }] then { discard; } }`
// block; match and scope are the statements of those sections, scope empty
// for none.
func flowRoute(match, scope string) string {
	route := "\t\troute r1 {\n\t\t\tmatch {\n" + match + "\t\t\t}\n"
	if scope != "" {
		route += "\t\t\tscope {\n" + scope + "\t\t\t}\n"
	}
	return route + "\t\t\tthen {\n\t\t\t\tdiscard;\n\t\t\t}\n\t\t}\n"
}

// requireNoStorageKey fails when a message names the storage key the tree
// generated for the second route written as r1.
func requireNoStorageKey(t *testing.T, messages ...string) {
	t.Helper()
	for _, message := range messages {
		assert.NotContains(t, message, "r1#", "a message names the storage key, not the route as written")
	}
}

// TestMigrateFlowRouteRepeatedName migrates a flow block that names two
// routes r1.
//
// VALIDATES: AC-13. Both routes migrate, in the order written, and the note,
// the warning and the error about the SECOND route name it `flow route r1`
// (ExaBGP appends a route per `route` block, a repeated name included).
// PREVENTS: the config refused as "duplicate list key", and a message naming
// the storage key `r1#1`, which the operator never wrote.
func TestMigrateFlowRouteRepeatedName(t *testing.T) {
	first := flowRoute("\t\t\t\tdestination 192.0.2.1/32;\n", "")

	t.Run("both migrate in order", func(t *testing.T) {
		second := flowRoute("\t\t\t\tdestination 192.0.2.2/32;\n", "")
		result := migrateResult(t, flowNeighbor(first+second))

		requireRoutesContain(t, migratedRoutes(t, result, "127.0.0.1"),
			[]string{"192.0.2.1/32", "192.0.2.2/32"})
		requireNoStorageKey(t, result.Warnings...)
	})

	t.Run("two flow blocks keep both", func(t *testing.T) {
		second := flowRoute("\t\t\t\tdestination 192.0.2.2/32;\n", "")
		input := "neighbor 127.0.0.1 {\n\tlocal-as 65500;\n\tpeer-as 65500;\n" +
			"\tflow {\n" + first + "\t}\n\tflow {\n" + second + "\t}\n}\n"
		result := migrateResult(t, input)

		requireRoutesContain(t, migratedRoutes(t, result, "127.0.0.1"),
			[]string{"192.0.2.1/32", "192.0.2.2/32"})
	})

	t.Run("note names the route", func(t *testing.T) {
		// traffic-class is the IPv6 name of the DSCP match, so the route is IPv6.
		second := flowRoute("\t\t\t\tdestination 2001:db8::2/128;\n\t\t\t\ttraffic-class 101;\n", "")
		result := migrateResult(t, flowNeighbor(first+second))

		var notes []string
		for _, warning := range result.Warnings {
			if strings.Contains(warning, "traffic-class") {
				notes = append(notes, warning)
			}
		}
		require.Len(t, notes, 1, "warnings: %q", result.Warnings)
		assert.True(t, strings.HasPrefix(notes[0], "flow route r1: "), notes[0])
		requireNoStorageKey(t, result.Warnings...)
	})

	t.Run("warning names the route", func(t *testing.T) {
		// RFC 8955 Section 4.2: no packet matches an ICMP type and a port.
		second := flowRoute(
			"\t\t\t\tdestination 192.0.2.2/32;\n\t\t\t\tdestination-port =80;\n\t\t\t\ticmp-type [ echo-request ];\n", "")
		result := migrateResult(t, flowNeighbor(first+second))

		var dropped []string
		for _, warning := range result.Warnings {
			if strings.Contains(warning, "is not migrated") {
				dropped = append(dropped, warning)
			}
		}
		require.Len(t, dropped, 1, "warnings: %q", result.Warnings)
		assert.True(t, strings.HasPrefix(dropped[0], "flow route r1 is not migrated: "), dropped[0])
		requireNoStorageKey(t, result.Warnings...)
		requireRoutesContain(t, migratedRoutes(t, result, "127.0.0.1"), []string{"192.0.2.1/32"})
	})

	t.Run("error names the route", func(t *testing.T) {
		second := flowRoute("\t\t\t\tdestination 192.0.2.2/32;\n", "\t\t\t\tinterface-group 12;\n")
		tree, err := ParseExaBGPConfig(flowNeighbor(first + second))
		require.NoError(t, err, "parse")

		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "flow route r1: ")
		requireNoStorageKey(t, err.Error())
	})
}

// TestCollectTemplatesReadsWrittenKey collects the templates of a tree that
// holds two entries written under one template name.
//
// VALIDATES: AC-13. A template is filed under the name the operator wrote.
// PREVENTS: a template filed under a storage key (`base#1`) no `inherit`
// statement can name.
func TestCollectTemplatesReadsWrittenKey(t *testing.T) {
	first := config.NewTree()
	first.Set("hold-time", "30")
	second := config.NewTree()
	second.Set("hold-time", "60")
	template := config.NewTree()
	template.AddListEntry("neighbor", "base", first)
	template.AddListEntry("neighbor", "base", second)
	tree := config.NewTree()
	tree.SetContainer("template", template)

	templates := collectTemplates(tree)

	require.Len(t, templates, 1, "one name was written: %v", templates)
	require.Contains(t, templates, "base")
	holdTime, _ := templates["base"].Get("hold-time")
	assert.Equal(t, "60", holdTime, "the template written last under the name is the one kept")
}

// TestMigrateNeighborRepeatedAddressKeepsWrittenAddress migrates a tree that
// holds two neighbors written under one address.
//
// VALIDATES: AC-13. Each migrated peer connects to the address as written.
// PREVENTS: `remote ip 10.0.0.1#1`, a storage key written as an address.
func TestMigrateNeighborRepeatedAddressKeepsWrittenAddress(t *testing.T) {
	tree := config.NewTree()
	for _, description := range []string{"first", "second"} {
		neighbor := config.NewTree()
		neighbor.Set("description", description)
		neighbor.Set("local-as", "65001")
		neighbor.Set("peer-as", "65002")
		tree.AddListEntry("neighbor", "10.0.0.1", neighbor)
	}

	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err, "migrate")

	var remotes []string
	for _, group := range result.Tree.GetListOrdered("group") {
		for _, peer := range group.Value.GetListOrdered("peer") {
			remote := peer.Value.GetContainer("connection").GetContainer("remote")
			ip, _ := remote.Get("ip")
			remotes = append(remotes, ip)
		}
	}
	assert.Equal(t, []string{"10.0.0.1", "10.0.0.1"}, remotes)
}

// inheritingConfig is a template `base` and a neighbor that inherits it, each
// holding the given statements beside the mandatory leaves of the template.
func inheritingConfig(template, neighbor string) string {
	return "template {\n\tneighbor base {\n\t\tlocal-as 65001;\n\t\tpeer-as 65002;\n" + template + "\t}\n}\n" +
		"neighbor 10.0.0.1 {\n\tinherit base;\n" + neighbor + "}\n"
}

// TestMigrateInheritKeepsNeighborL2VPNAndFlow migrates a neighbor that
// inherits a template, where both hold an l2vpn and a flow block. The two
// flow routes share one name and the two vpls blocks have none, so a merge by
// key would keep one of each.
//
// VALIDATES: AC-14. The migrated peer carries the template's routes and the
// neighbor's own (ExaBGP extends the route list of the neighbor with the
// template's: Scope.transfer in 4.2 and 5.0, transfer in 6.0 resolve.py).
// PREVENTS: the neighbor's own l2vpn and flow blocks lost in expandInheritance,
// which copied back only the blocks it listed.
func TestMigrateInheritKeepsNeighborL2VPNAndFlow(t *testing.T) {
	template := "\t\tl2vpn {\n" + vplsBlock("", "1") + "\t\t}\n" +
		"\t\tflow {\n" + flowRoute("\t\t\t\tdestination 198.51.100.1/32;\n", "") + "\t\t}\n"
	neighbor := "\tl2vpn {\n" + vplsBlock("", "2") + "\t}\n" +
		"\tflow {\n" + flowRoute("\t\t\t\tdestination 198.51.100.2/32;\n", "") + "\t}\n"

	result := migrateResult(t, inheritingConfig(template, neighbor))

	routes := strings.Join(migratedRoutes(t, result, "10.0.0.1"), "\n")
	for _, want := range []string{"198.51.100.1/32", "198.51.100.2/32", "add ve-id 1 label-base", "add ve-id 2 label-base"} {
		assert.Contains(t, routes, want, "the migrated peer lacks a route")
	}
	assert.Len(t, migratedRoutes(t, result, "10.0.0.1"), 4, "routes:\n%s", routes)
	requireNoStorageKey(t, result.Warnings...)
}

// TestMigrateInheritKeepsNeighborLeaves migrates a neighbor that inherits a
// template and writes leaves the template does not hold.
//
// VALIDATES: AC-14. Every leaf the neighbor writes reaches the migrated peer.
// PREVENTS: a leaf lost because expandInheritance did not list it, or listed
// it under another name (`local-link-local` was copied as `link-local`, which
// nothing read).
func TestMigrateInheritKeepsNeighborLeaves(t *testing.T) {
	result := migrateResult(t, inheritingConfig("", "\tlocal-link-local fe80::1;\n"))

	peer := findPeerByRemoteIP(t, result.Tree, "10.0.0.1")
	require.NotNil(t, peer)
	session := peer.GetContainer("session")
	require.NotNil(t, session)
	linkLocal, _ := session.Get("link-local")
	assert.Equal(t, "fe80::1", linkLocal)
}

// scalarWarnings answers the warnings that say a neighbor and its template
// set one leaf to different values.
func scalarWarnings(result *MigrateResult) []string {
	var said []string
	for _, warning := range result.Warnings {
		if strings.Contains(warning, "ExaBGP 4.2 and 5.0") && strings.Contains(warning, "template") {
			said = append(said, warning)
		}
	}
	return said
}

// TestMigrateInheritNeighborScalarWins migrates a neighbor that sets a leaf
// its template sets to another value.
//
// VALIDATES: AC-14. The neighbor's value is the one migrated, as ExaBGP 6.0
// reads it (resolve.py transfer: "what the neighbor already has wins"), and
// one warning names the neighbor, the template and the leaf, because ExaBGP
// 4.2 and 5.0 ran the neighbor with the template's value (Scope.transfer).
// PREVENTS: a 4.2 or 5.0 operator's session changing a value with no word.
func TestMigrateInheritNeighborScalarWins(t *testing.T) {
	result := migrateResult(t, inheritingConfig("\t\thold-time 60;\n", "\thold-time 30;\n"))

	requireLine(t, SerializeTree(result.Tree), "receive-hold-time", "30")
	said := scalarWarnings(result)
	require.Len(t, said, 1, "warnings: %q", result.Warnings)
	for _, word := range []string{"neighbor 10.0.0.1", "(base)", "hold-time"} {
		assert.Contains(t, said[0], word)
	}
}

// TestMigrateInheritSameScalarIsSilent migrates a neighbor that repeats the
// value its template sets, and one that sets a leaf the template lacks.
//
// VALIDATES: the scalar warning is said only when the two values differ.
// PREVENTS: a warning on every inherited neighbor.
func TestMigrateInheritSameScalarIsSilent(t *testing.T) {
	same := migrateResult(t, inheritingConfig("\t\thold-time 60;\n", "\thold-time 60;\n"))
	assert.Empty(t, scalarWarnings(same))

	alone := migrateResult(t, inheritingConfig("", "\thold-time 30;\n"))
	assert.Empty(t, scalarWarnings(alone))
}

// TestMigrateInheritList migrates a neighbor that inherits two templates,
// written as a list and as two statements.
//
// VALIDATES: AC-14. `inherit [ a b ]` and `inherit a; inherit b;` each merge
// both templates: the routes of both and of the neighbor reach the peer, and
// a leaf both templates set takes the value of the template listed first
// (ExaBGP 6.0 resolve.py inherit: "What is set first wins"), with one warning
// because ExaBGP 4.2 and 5.0 kept the value of the template listed last.
// PREVENTS: the list form refused at parse, or read as one template name.
func TestMigrateInheritList(t *testing.T) {
	templates := "template {\n" +
		"\tneighbor a {\n\t\tlocal-as 65001;\n\t\thold-time 45;\n" +
		"\t\tstatic {\n\t\t\troute 192.0.2.0/24 next-hop 10.0.0.2;\n\t\t}\n\t}\n" +
		"\tneighbor b {\n\t\tpeer-as 65002;\n\t\thold-time 90;\n" +
		"\t\tstatic {\n\t\t\troute 198.51.100.0/24 next-hop 10.0.0.2;\n\t\t}\n\t}\n" +
		"}\n"
	own := "\tstatic {\n\t\troute 203.0.113.0/24 next-hop 10.0.0.2;\n\t}\n}\n"

	for name, inherit := range map[string]string{
		"list":           "\tinherit [ a b ];\n",
		"two statements": "\tinherit a;\n\tinherit b;\n",
	} {
		t.Run(name, func(t *testing.T) {
			result := migrateResult(t, templates+"neighbor 10.0.0.1 {\n"+inherit+own)

			routes := strings.Join(migratedRoutes(t, result, "10.0.0.1"), "\n")
			for _, want := range []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"} {
				assert.Contains(t, routes, want, "the migrated peer lacks a route")
			}
			output := SerializeTree(result.Tree)
			requireLine(t, output, "receive-hold-time", "45")
			assert.Contains(t, output, "local 65001", "local-as of template a")
			assert.Contains(t, output, "remote 65002", "peer-as of template b")

			// ExaBGP 4.2 and 5.0 kept the 90 of template b, listed last.
			said := scalarWarnings(result)
			require.Len(t, said, 1, "warnings: %q", result.Warnings)
			for _, word := range []string{"neighbor 10.0.0.1", "(a b)", "hold-time"} {
				assert.Contains(t, said[0], word)
			}
		})
	}
}

// TestMigrateInheritMergesCapabilityFamilyNexthop migrates a neighbor with
// `inherit` whose own `capability`, `family`, and `nexthop` blocks coexist with
// the template's blocks of the same name.
//
// VALIDATES: AC-15. Keywords present only in the template or only in the
// neighbor both survive in the migrated peer, and on keyword conflicts the
// neighbor's statement wins (matching ExaBGP 6.0 resolve.py).
// PREVENTS: overlayNeighbor replacing a template's capability, family, or
// nexthop block whole when the inheriting neighbor defines its own.
func TestMigrateInheritMergesCapabilityFamilyNexthop(t *testing.T) {
	t.Run("capability-family-nexthop-merged-neighbor-wins", func(t *testing.T) {
		tmpl := "\t\tcapability {\n" +
			"\t\t\troute-refresh;\n" +
			"\t\t\tgraceful-restart 120;\n" +
			"\t\t}\n" +
			"\t\tfamily {\n" +
			"\t\t\tipv4 unicast;\n" +
			"\t\t}\n" +
			"\t\tnexthop {\n" +
			"\t\t\tipv4 unicast ipv6;\n" +
			"\t\t}\n"
		neighbor := "\tcapability {\n" +
			"\t\tgraceful-restart 60;\n" +
			"\t\tadd-path send;\n" +
			"\t}\n" +
			"\tfamily {\n" +
			"\t\tipv6 unicast;\n" +
			"\t}\n" +
			"\tnexthop {\n" +
			"\t\tipv4 multicast ipv6;\n" +
			"\t}\n"

		result := migrateResult(t, inheritingConfig(tmpl, neighbor))
		output := SerializeTree(result.Tree)

		// Capability: template's route-refresh + neighbor's add-path + neighbor's GR 60.
		assert.Contains(t, output, "route-refresh enable")
		assert.Contains(t, output, "direction send")
		assert.Contains(t, output, "restart-time 60")
		assert.NotContains(t, output, "restart-time 120")

		// Family: both ipv4/unicast and ipv6/unicast survive.
		assert.Contains(t, output, "ipv4/unicast {")
		assert.Contains(t, output, "ipv6/unicast {")

		// Nexthop: both template's ipv4/unicast ipv6 and neighbor's ipv4/multicast ipv6 survive.
		assert.Contains(t, output, "ipv4/unicast ipv6")
		assert.Contains(t, output, "ipv4/multicast ipv6")

		// Scalar conflict warning emitted for graceful-restart.
		said := scalarWarnings(result)
		require.Len(t, said, 1, "warnings: %q", result.Warnings)
		assert.Contains(t, said[0], "capability graceful-restart")
	})

	t.Run("capability-cross-form-and-subcontainer-merge", func(t *testing.T) {
		tmpl := "\t\tcapability {\n" +
			"\t\t\tgraceful-restart { restart-time 120; }\n" +
			"\t\t\tadd-path { send true; }\n" +
			"\t\t}\n" +
			"\t\tfamily {\n" +
			"\t\t\tminimal;\n" +
			"\t\t}\n" +
			"\t\tnexthop {\n" +
			"\t\t\tipv4 unicast ipv6;\n" +
			"\t\t}\n"
		neighbor := "\tcapability {\n" +
			"\t\tgraceful-restart 45;\n" +
			"\t\tadd-path { receive true; }\n" +
			"\t}\n" +
			"\tfamily {\n" +
			"\t\tipv6 unicast;\n" +
			"\t}\n" +
			"\tnexthop {\n" +
			"\t\tipv4 unicast ipv4;\n" +
			"\t}\n"

		result := migrateResult(t, inheritingConfig(tmpl, neighbor))
		output := SerializeTree(result.Tree)

		assert.Contains(t, output, "restart-time 45")
		assert.NotContains(t, output, "restart-time 120")
		assert.Contains(t, output, "direction send/receive")
		assert.Contains(t, output, "ipv4/unicast {")
		assert.Contains(t, output, "ipv6/unicast {")
		assert.Contains(t, output, "ipv4/unicast ipv4")
		assert.NotContains(t, output, "ipv4/unicast ipv6")
	})
}

// TestMigrateWarnsOnInputCapabilitiesAndOperational verifies that `ze exabgp
// migrate` reads `capability multi-session`, `capability operational`, and a
// neighbor-level `operational { ... }` block from the input tree and emits
// documented-difference notices naming docs/exabgp/exabgp-differences.md
// without aborting migration of the rest of the neighbor.
//
// VALIDATES: AC-4. Warnings fire from the input tree and point operators to
// docs/exabgp/exabgp-differences.md; supported capabilities emit no notice.
// PREVENTS: silent loss of operational/multi-session declarations or warnings
// that omit the documented-differences reference.
func TestMigrateWarnsOnInputCapabilitiesAndOperational(t *testing.T) {
	t.Run("capability-multi-session-and-operational", func(t *testing.T) {
		input := `
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
	capability {
		route-refresh;
		multi-session enable;
		operational enable;
	}
}
`
		result := migrateResult(t, input)
		said := strings.Join(result.Warnings, "\n")
		assert.Contains(t, said, "multi-session")
		assert.Contains(t, said, "operational")
		assert.Contains(t, said, exabgpDiffDocPath)

		output := SerializeTree(result.Tree)
		assert.Contains(t, output, "route-refresh enable")
		assert.NotContains(t, output, "multi-session")
		assert.NotContains(t, output, "operational")
	})

	t.Run("neighbor-operational-block-warns-and-migrates", func(t *testing.T) {
		tree := config.NewTree()
		neighbor := config.NewTree()
		neighbor.Set("local-as", "65001")
		neighbor.Set("peer-as", "65002")
		opBlock := config.NewTree()
		opBlock.Set("advisory ipv4 unicast hello", configTrue)
		neighbor.SetContainer("operational", opBlock)
		tree.AddListEntry("neighbor", "10.0.0.1", neighbor)

		result, err := MigrateFromExaBGP(tree)
		require.NoError(t, err)

		said := strings.Join(result.Warnings, "\n")
		assert.Contains(t, said, "operational")
		assert.Contains(t, said, exabgpDiffDocPath)
		assert.NotContains(t, SerializeTree(result.Tree), "operational")
	})

	t.Run("parsed-neighbor-operational-block", func(t *testing.T) {
		input := `
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
	operational {
		advisory ipv4 unicast "hello";
	}
}
`
		result := migrateResult(t, input)
		said := strings.Join(result.Warnings, "\n")
		assert.Contains(t, said, "operational")
		assert.Contains(t, said, exabgpDiffDocPath)
		assert.NotContains(t, SerializeTree(result.Tree), "operational")
	})
}
