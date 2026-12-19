// Design: docs/guide/bgp-policy.md -- a chain that names a plugin filter
// Related: external_filters.go -- defaultFilterRef, judgeKnownChainRef
// Related: filter_reference_doctor.go -- checkServedMember

package bgpconfig

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// pluginAlone runs on import only and serves `default` and a pattern.
	pluginAlone = "alone-import"
	// pluginNoDefault serves every name by a pattern and declares no `default`.
	pluginNoDefault = "alone-pattern"
	// pluginPerPeer has the name `alone-$remote_as` takes for AS 65010.
	pluginPerPeer = "alone-65010"
	// pluginBothWays serves `default` on import and `out` on export.
	pluginBothWays = "alone-both-ways"
)

// registerAlonePlugins registers the test plugins for one test.
func registerAlonePlugins(t *testing.T) {
	t.Helper()
	clearPending(t)
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	reads := []string{"prefix"}
	for name, filters := range map[string][]rpc.FilterDecl{
		pluginAlone: {
			{NamePattern: "SET-[A-Z0-9]+", Direction: rpc.FilterImport, Reads: reads},
			{Name: "default", Direction: rpc.FilterImport, Reads: reads},
		},
		pluginNoDefault: {{NamePattern: ".+", Direction: rpc.FilterImport, Reads: reads}},
		pluginPerPeer:   {{Name: "default", Direction: rpc.FilterImport, Reads: reads}},
		pluginBothWays: {
			{Name: "default", Direction: rpc.FilterImport, Reads: reads},
			{Name: "out", Direction: rpc.FilterExport, Reads: reads},
		},
	} {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        name,
			Description: "test filter plugin named in a chain",
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
			ConfigRoots: []string{"bgp"},
			Filters:     filters,
		}))
	}
}

// aloneConfig puts one import and one export chain on a static peer and one
// import chain on a dynamic group.
const aloneConfig = `
policy {
	prefix-list KEPT {
		entry rfc1918 { prefix 10.0.0.0/8; ge 16; le 24; }
	}
	statement %STATEMENT% {
		rule allow {
			when { prefix-list KEPT; }
			action accept;
		}
		default deny;
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.0.0.0/8; }
			local  { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { mode enable; prefix { maximum 100; } } } }
		filter {
			import { filters [ %GROUP% ]; final accept; }
		}
	}
	peer static1 {
		connection { remote { ip 192.0.2.1; } local { ip 192.0.2.2; } }
		session { asn { remote 65010; } family { ipv4/unicast { mode enable; prefix { maximum 100; } } } }
		filter {
			import { filters [ %IMPORT% ]; final accept; }
			export { filters [ %EXPORT% ]; final accept; }
		}
	}
}
`

// aloneChains fills aloneConfig. A chain left empty names the statement, which
// is itself named KEEP when left empty.
type aloneChains struct{ statement, group, imports, exports string }

func (c aloneChains) tree(t *testing.T) *config.Tree {
	t.Helper()
	statement := c.statement
	if statement == "" {
		statement = "KEEP"
	}
	text := strings.ReplaceAll(aloneConfig, "%STATEMENT%", statement)
	for hole, chain := range map[string]string{"%GROUP%": c.group, "%IMPORT%": c.imports, "%EXPORT%": c.exports} {
		if chain == "" {
			chain = statement
		}
		text = strings.ReplaceAll(text, hole, chain)
	}
	tree, err := config.ParseTreeWithYANG(text, nil)
	require.NoError(t, err)
	return tree
}

func (c aloneChains) load(t *testing.T) (*reactor.PeerSettings, *reactor.DynamicGroupConfig, error) {
	t.Helper()
	peers, groups, err := peersAndDynamicGroups(c.tree(t))
	if err != nil {
		return nil, nil, err
	}
	require.Len(t, peers, 1)
	require.Len(t, groups, 1)
	return peers[0], groups[0], nil
}

// TestPluginNamedAloneIsItsDefaultFilter proves that a chain entry naming a
// compiled-in plugin alone runs that plugin's filter named `default`, at every
// place that judges a chain.
//
// VALIDATES: AC-26, AC-27, AC-29 -- load and the dynamic template dispatch to
// <plugin>:default and leave the written name in the config, completion and the
// commit check accept the name on import only, a policy statement of the same
// name wins, and a plugin declaring no exact `default` is refused with its fix.
// PREVENTS: one door accepting a name another refuses, and a pattern that
// happens to cover the word `default` being run as the plugin's default filter.
func TestPluginNamedAloneIsItsDefaultFilter(t *testing.T) {
	registerAlonePlugins(t)
	dispatched := policy.Ref{Name: pluginAlone + ":default"}

	t.Run("load", func(t *testing.T) {
		tree := aloneChains{imports: pluginAlone, group: pluginAlone}.tree(t)
		peers, groups, err := peersAndDynamicGroups(tree)
		require.NoError(t, err)
		require.Len(t, peers, 1)
		require.Len(t, groups, 1)
		assert.Contains(t, peers[0].ImportPolicy.Filters(), dispatched)
		assert.Contains(t, groups[0].Settings.ImportPolicy.Filters(), dispatched)

		// Load reads this tree in place, so a rewrite would show here.
		written := tree.GetContainer("bgp").GetListOrdered("peer")[0].Value.
			GetContainer("filter").GetContainer(directionImport).GetSlice("filters")
		assert.Equal(t, []string{pluginAlone}, written, "the config keeps the name the operator wrote")
	})

	t.Run("export_of_an_import_filter_is_refused", func(t *testing.T) {
		_, _, err := aloneChains{exports: pluginAlone}.load(t)
		requireRefusal(t, err, "peer static1 export filters", `"`+pluginAlone+`"`, "runs on import only")
		assert.NotContains(t, err.Error(), dispatched.Name, "the refusal names what the operator wrote")
	})

	t.Run("no_default_filter_is_refused", func(t *testing.T) {
		_, _, err := aloneChains{imports: pluginNoDefault}.load(t)
		requireRefusal(t, err, "peer static1 import filters", pluginNoDefault, `no filter named "default"`, "pattern .+")
		assert.True(t, strings.HasSuffix(err.Error(), "\nfix: ze config edit"), "the fix ends the refusal: %v", err)
	})

	t.Run("a_statement_of_that_name_wins", func(t *testing.T) {
		peer, group, err := aloneChains{
			statement: pluginAlone, imports: pluginAlone, exports: pluginAlone, group: pluginAlone,
		}.load(t)
		require.NoError(t, err)
		for _, chain := range [][]policy.Ref{
			peer.ImportPolicy.Filters(), peer.ExportPolicy.Filters(), group.Settings.ImportPolicy.Filters(),
		} {
			assert.Contains(t, chain, policy.Ref{Name: pluginAlone})
			assert.NotContains(t, chain, dispatched)
		}
	})

	t.Run("dynamic_template", func(t *testing.T) {
		_, group, err := aloneChains{statement: "alone-65011", group: "alone-$remote_as"}.load(t)
		require.NoError(t, err)
		names, err := resolvedImport(t, group, "65010")
		require.NoError(t, err)
		assert.Contains(t, strings.Fields(names), pluginPerPeer+":default")
		names, err = resolvedImport(t, group, "65011")
		require.NoError(t, err)
		assert.Contains(t, strings.Fields(names), "alone-65011", "the statement of that name runs")
	})

	t.Run("completion_and_commit_check", func(t *testing.T) {
		resolved, err := configyang.DefaultLoader()
		require.NoError(t, err)
		v := configyang.NewValidator(resolved)
		root := aloneChains{imports: pluginAlone}.tree(t).ToPluginMap()
		at := func(direction string) []string {
			return []string{"bgp", "peer", "static1", "filter", direction, "filters"}
		}

		offered := v.ReferenceInstances(root, at(directionImport))
		assert.Contains(t, offered, "KEEP", "a statement offered before is still offered")
		assert.Contains(t, offered, pluginAlone)
		assert.NotContains(t, offered, pluginNoDefault)

		exported := v.ReferenceInstances(root, at(directionExport))
		assert.Contains(t, exported, "KEEP")
		assert.Contains(t, exported, "next-hop:self", "a built-in offered before is still offered")
		assert.NotContains(t, exported, pluginAlone, "an import filter is not offered on export")

		assert.Empty(t, v.ValidateReferences(root), "commit accepts the name completion offered")
		for _, refused := range []aloneChains{{exports: pluginAlone}, {imports: pluginNoDefault}} {
			assert.NotEmpty(t, v.ValidateReferences(refused.tree(t).ToPluginMap()), "commit refuses %+v", refused)
		}
	})
}

// TestCompiledInFilterReferenceJudgedAtLoad proves that config load judges a
// <plugin>:<filter> reference against the compiled-in plugin's registration,
// with no process running, so an offline validation refuses what Stage 1 would.
//
// VALIDATES: AC-13, AC-29 -- a name the plugin does not declare is refused
// naming what it does declare, and a declared pattern is accepted on import and
// refused on export.
// PREVENTS: `ze config validate` accepting a reference the daemon then refuses
// to start with.
func TestCompiledInFilterReferenceJudgedAtLoad(t *testing.T) {
	registerAlonePlugins(t)

	_, _, err := aloneChains{imports: pluginAlone + ":SET-ONE"}.load(t)
	require.NoError(t, err)

	_, _, err = aloneChains{imports: pluginAlone + ":65001"}.load(t)
	requireRefusal(t, err, "peer static1 import filters", pluginAlone+":65001",
		"declares no filter of that name", "pattern SET-[A-Z0-9]+", "default")

	_, _, err = aloneChains{exports: pluginAlone + ":SET-ONE"}.load(t)
	requireRefusal(t, err, pluginAlone+":SET-ONE", "runs on import only")
}

// TestUndeclaredFilterRefusalNamesTheFix proves what the operator reads when a
// chain names a filter its compiled-in plugin does not declare.
//
// VALIDATES: AC-13 -- the commit check names the peer, the value, the forms a
// chain may write and the set and delete commands of that chain; load, which
// does not know which level holds the entry, opens the config instead; and a
// plugin that cannot be named alone is never offered alone.
// PREVENTS: a refusal with no command, or one whose fix only deletes the entry
// and leaves the session with one filter less.
func TestUndeclaredFilterRefusalNamesTheFix(t *testing.T) {
	registerAlonePlugins(t)
	const path = "bgp peer static1 filter import filters"
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	chains := aloneChains{imports: pluginAlone + ":65001"}

	refused := configyang.NewValidator(resolved).ValidateReferences(chains.tree(t).ToPluginMap())
	require.Len(t, refused, 1)
	for _, want := range []string{
		path + `: chain names "` + pluginAlone + `:65001"`,
		pluginAlone + " alone", pluginAlone + ":<name>",
		"`delete " + path + " " + pluginAlone + ":65001`",
		"\nfix: set " + path + " " + pluginAlone,
	} {
		assert.Contains(t, refused[0].Error(), want)
	}

	_, _, err = chains.load(t)
	require.Error(t, err)
	assert.True(t, strings.HasSuffix(err.Error(), "\nfix: ze config edit"), "the fix ends the refusal: %v", err)

	undeclared := &undeclaredFilterError{
		plugin:   "not-compiled-in",
		declared: []registry.DeclaredFilter{{Name: "default"}},
		ref:      externalChainRef{context: path, reference: "not-compiled-in:65001"},
	}
	worded := undeclared.operatorError(path).Error()
	assert.Contains(t, worded, "not-compiled-in:default")
	assert.NotContains(t, worded, "not-compiled-in alone")
	assert.True(t, strings.HasSuffix(worded, "\nfix: ze config edit"), worded)
}

// VALIDATES: AC-13 and AC-27. Apply the suggested replacement and check which
// filter the chain dispatches to, with and without a statement of that name.
// PREVENTS: a fix that silently runs a policy statement in place of the plugin.
func TestUndeclaredFilterRefusalAvoidsShadowedName(t *testing.T) {
	registerAlonePlugins(t)
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	const fix = "\nfix: set bgp peer static1 filter import filters "
	for _, tc := range []struct{ plugin, invalid, statement, want string }{
		{pluginAlone, ":65001", "KEEP", pluginAlone},
		{pluginAlone, ":65001", pluginAlone, pluginAlone + ":default"},
		{"bgp-filter-irr", ":$remote_as", "bgp-filter-irr", "bgp-filter-irr:default"},
	} {
		t.Run(tc.plugin+"_"+tc.statement, func(t *testing.T) {
			chains := aloneChains{statement: tc.statement, imports: tc.plugin + tc.invalid}
			refused := configyang.NewValidator(resolved).ValidateReferences(chains.tree(t).ToPluginMap())
			require.Len(t, refused, 1)
			message := refused[0].Error()
			_, replacement, found := strings.Cut(message, fix)
			require.True(t, found, message)
			assert.Equal(t, tc.want, replacement)
			if tc.statement == tc.plugin {
				assert.NotContains(t, message, tc.plugin+" alone")
				_, _, err := chains.load(t)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.want)
				assert.NotContains(t, err.Error(), tc.plugin+" alone")
			}
			chains.imports = replacement
			peer, _, err := chains.load(t)
			require.NoError(t, err)
			assert.Contains(t, peer.ImportPolicy.Filters(), policy.Ref{Name: tc.plugin + ":default"})
		})
	}
}

// TestUndeclaredFilterRefusalOffersTheDirection proves that the refusal of an
// undeclared name offers the filters that run in that chain and no other. Method:
// one plugin serves `default` on import and `out` on export, and each chain names
// a filter it does not declare.
//
// VALIDATES: AC-13 -- the forms and the fix are ones the chain accepts, in the
// commit check and in the line a plugin's Stage 1 answers.
// PREVENTS: an export chain told to name the plugin alone when its `default` runs
// on import.
func TestUndeclaredFilterRefusalOffersTheDirection(t *testing.T) {
	registerAlonePlugins(t)
	const typo = pluginBothWays + ":typo"
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	committed := func(chains aloneChains) string {
		refused := configyang.NewValidator(resolved).ValidateReferences(chains.tree(t).ToPluginMap())
		require.Len(t, refused, 1)
		return refused[0].Error()
	}

	exported := committed(aloneChains{exports: typo})
	assert.Contains(t, exported, "replace it with "+pluginBothWays+":out")
	assert.NotContains(t, exported, pluginBothWays+" alone")
	assert.Contains(t, exported, "\nfix: ze config edit")

	imported := committed(aloneChains{imports: typo})
	assert.Contains(t, imported, "replace it with "+pluginBothWays+" alone")
	assert.NotContains(t, imported, pluginBothWays+":out")
	assert.Contains(t, imported, "\nfix: set bgp peer static1 filter import filters "+pluginBothWays)

	declared, err := registry.CompileFilterDeclarations(pluginBothWays, registry.LookupWithoutYANG(pluginBothWays).Filters)
	require.NoError(t, err)
	line := judgeExternalChainRef(pluginBothWays, declared,
		externalChainRef{attachment: attachmentExport, context: "peer static1 export filters", reference: typo, filter: "typo"})
	require.Error(t, line)
	assert.True(t, strings.HasSuffix(line.Error(), "; it declares out for bgp export"), "the line is: %v", line)
	assert.NotContains(t, line.Error(), "\n", "a Stage 1 refusal gets its fix added behind one line")
}

// TestFilterReferenceDoctorAcceptsPluginFilters proves that the doctor check
// reports the references nothing serves and no others.
//
// VALIDATES: AC-25 -- a reference a compiled-in plugin serves by exact name, by
// pattern or named alone is accepted on the bgp root, one to a plugin that
// is not compiled in is left to that plugin's start, and an undefined name, a
// name the plugin does not declare and a wrong direction are each reported
// (dynamic-group variable resolution is validated in TestFilterReferenceDoctorExactFixesAndDynamicFlag).
// PREVENTS: the doctor reporting every plugin filter as undefined, and the
// doctor queuing a reference for the Stage 1 of a plugin whose config nobody
// loaded.
func TestFilterReferenceDoctorAcceptsPluginFilters(t *testing.T) {
	registerAlonePlugins(t)
	const thirdParty = "third-party-not-compiled-in"
	check := func(direction string, members ...string) []string {
		tree := config.NewTree()
		chain := tree.GetOrCreateContainer("bgp").GetOrCreateContainer("filter").GetOrCreateContainer(direction)
		chain.SetSlice("filters", members)
		messages := make([]string, 0, len(members))
		for _, diag := range filterReferenceDiags(tree) {
			assert.Equal(t, codeFilterReferenceUndefined, diag.Code)
			messages = append(messages, diag.Message)
		}
		return messages
	}

	messages := check(directionImport, pluginAlone, pluginAlone+":default", pluginAlone+":SET-ONE",
		thirdParty+":check", "NOTHING")
	require.Len(t, messages, 1)
	assert.Contains(t, messages[0], "bgp/filter/import/filters: references undefined filter 'NOTHING'")

	for _, tc := range []struct{ direction, member, want string }{
		{directionImport, pluginAlone + ":65001", "declares no filter of that name"},
		{directionImport, pluginNoDefault, `no filter named "default"`},
		{directionImport, "statement:NOTHING", "undefined filter 'statement:NOTHING'"},
		{directionExport, pluginAlone, "runs on import only"},
	} {
		t.Run(tc.direction+" "+tc.member, func(t *testing.T) {
			messages := check(tc.direction, tc.member)
			require.Len(t, messages, 1)
			assert.Contains(t, messages[0], tc.member)
			assert.Contains(t, messages[0], tc.want)
		})
	}

	pendingExternal.mu.Lock()
	defer pendingExternal.mu.Unlock()
	for _, plugin := range []string{pluginAlone, thirdParty} {
		assert.Empty(t, pendingExternal.refs[plugin], "the doctor queued a reference for the start of %s", plugin)
	}
}

// VALIDATES: filter_reference_doctor passes dynamic=true only for dynamic
// groups, preserves exact chain-scoped opererr fixes (set .../delete ...) without
// appending undefined-filter text, and refuses compiled-in plugins without a
// default filter via refusePluginAlone.
// PREVENTS: doctor hardcoding dynamic=true on static peers/bgp root, overwriting
// opererr fixes with `ze config edit <file>`, or reporting a no-default plugin
// as a generic undefined filter.
func TestFilterReferenceDoctorExactFixesAndDynamicFlag(t *testing.T) {
	registerAlonePlugins(t)
	const undefinedSuffix = "Correct the reference or define the intended filter in the policy configuration."

	t.Run("export_refusal_preserves_delete_fix", func(t *testing.T) {
		tree := aloneChains{exports: pluginAlone}.tree(t)
		diags := filterReferenceDiags(tree)
		require.Len(t, diags, 1)
		assert.Equal(t, "delete bgp peer static1 filter export filters "+pluginAlone, diags[0].Fix)
		assert.Contains(t, diags[0].Message, "runs on import only")
		assert.NotContains(t, diags[0].Message, undefinedSuffix)
	})

	t.Run("dynamic_group_accepts_templated_member_while_static_and_root_refuse", func(t *testing.T) {
		dynTree := aloneChains{group: pluginAlone + ":SET-$remote_as"}.tree(t)
		assert.Empty(t, filterReferenceDiags(dynTree))

		staticTree := aloneChains{imports: pluginAlone + ":SET-$remote_as"}.tree(t)
		staticDiags := filterReferenceDiags(staticTree)
		require.Len(t, staticDiags, 1)
		assert.Contains(t, staticDiags[0].Message, "only a dynamic group resolves")

		rootTree := config.NewTree()
		rootTree.GetOrCreateContainer("bgp").GetOrCreateContainer("filter").GetOrCreateContainer(directionImport).
			SetSlice("filters", []string{pluginAlone + ":SET-$remote_as"})
		rootDiags := filterReferenceDiags(rootTree)
		require.Len(t, rootDiags, 1)
		assert.Contains(t, rootDiags[0].Message, "only a dynamic group resolves")
	})

	t.Run("no_variable_plugin_refusal_preserves_set_fix_on_dynamic_and_static", func(t *testing.T) {
		dynTree := aloneChains{group: "bgp-filter-irr:$remote_as"}.tree(t)
		dynDiags := filterReferenceDiags(dynTree)
		require.Len(t, dynDiags, 1)
		assert.Equal(t, "set bgp group ix filter import filters bgp-filter-irr", dynDiags[0].Fix)
		assert.Contains(t, dynDiags[0].Message, "takes no configuration variable")
		assert.NotContains(t, dynDiags[0].Message, undefinedSuffix)

		staticTree := aloneChains{imports: "bgp-filter-irr:$remote_as"}.tree(t)
		staticDiags := filterReferenceDiags(staticTree)
		require.Len(t, staticDiags, 1)
		assert.Equal(t, "set bgp peer static1 filter import filters bgp-filter-irr", staticDiags[0].Fix)
		assert.Contains(t, staticDiags[0].Message, "takes no configuration variable")
		assert.NotContains(t, staticDiags[0].Message, undefinedSuffix)
	})

	t.Run("grouped_peer_export_refusal_uses_group_peer_path", func(t *testing.T) {
		tree := config.NewTree()
		bgp := tree.GetOrCreateContainer("bgp")
		groupTree := config.NewTree()
		peerTree := config.NewTree()
		peerTree.GetOrCreateContainer("filter").GetOrCreateContainer(directionExport).SetSlice("filters", []string{pluginAlone})
		groupTree.AddListEntry("peer", "p1", peerTree)
		bgp.AddListEntry("group", "edge", groupTree)

		diags := filterReferenceDiags(tree)
		require.Len(t, diags, 1)
		assert.Equal(t, "delete bgp group edge peer p1 filter export filters "+pluginAlone, diags[0].Fix)
		assert.NotContains(t, diags[0].Message, undefinedSuffix)
	})

	t.Run("compiled_in_plugin_without_default_uses_refusePluginAlone", func(t *testing.T) {
		tree := aloneChains{imports: pluginNoDefault}.tree(t)
		diags := filterReferenceDiags(tree)
		require.Len(t, diags, 1)
		assert.Contains(t, diags[0].Message, `no filter named "default"`)
		assert.Equal(t, fixEditConfig, diags[0].Fix)
		assert.NotContains(t, diags[0].Message, undefinedSuffix)
	})
}
