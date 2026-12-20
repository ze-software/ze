// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: address_group.go -- policy-address-group reference source

package policy

import (
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/test/yangtest"
)

func init() {
	err := policygroup.RegisterSource("fixture-src", func(string, map[string]any) ([]netip.Prefix, error) {
		return nil, errors.New("validation must never read a live address source")
	})
	if err != nil {
		panic("BUG: policy: fixture source registration failed: " + err.Error())
	}
	err = policygroup.RegisterPacketSetSource("fixture-dyn", func(name string, group map[string]any) (policygroup.PacketSetSpec, error) {
		cfg, ok := group["fixture-dyn"].(map[string]any)
		if !ok {
			return policygroup.PacketSetSpec{}, errors.New("fixture-dyn requires map")
		}
		fam, _ := cfg["family"].(string)
		if fam != "ipv4" && fam != "ipv6" {
			return policygroup.PacketSetSpec{}, errors.New("fixture-dyn requires ipv4 or ipv6")
		}
		return policygroup.PacketSetSpec{
			Name:    name,
			Source:  "fixture-dyn",
			Family:  fam,
			Size:    4096,
			Timeout: 60,
		}, nil
	})
	if err != nil {
		panic("BUG: policy: fixture packet-set source registration failed: " + err.Error())
	}
	err = policygroup.RegisterPacketSetSource("fixture-ext", func(name string, group map[string]any) (policygroup.PacketSetSpec, error) {
		cfg, ok := group["fixture-ext"].(map[string]any)
		if !ok {
			return policygroup.PacketSetSpec{}, errors.New("fixture-ext requires map")
		}
		fam, _ := cfg["family"].(string)
		if fam != "ipv4" && fam != "ipv6" {
			return policygroup.PacketSetSpec{}, errors.New("fixture-ext requires ipv4 or ipv6")
		}
		interval := true
		if raw, ok := cfg["interval"]; ok {
			if raw == false || raw == "false" {
				interval = false
			}
		}
		return policygroup.PacketSetSpec{
			Name:     name,
			Source:   "fixture-ext",
			Family:   fam,
			Interval: interval,
			External: true,
		}, nil
	})
	if err != nil {
		panic("BUG: policy: fixture external packet-set source registration failed: " + err.Error())
	}
}

// Use an external consumer so the walk cannot depend on a Go registration
// in the component that declares the leaf.
func groupValidator(t *testing.T) *yang.Validator {
	t.Helper()
	modules, err := yangtest.ExternalModules(map[string]string{
		"ze-address-test-conf.yang": `module ze-address-test-conf {
			namespace "urn:ze:address-test";
			prefix at;
			import ze-extensions { prefix ze; }
			import ze-policy-conf { prefix policy; }
			container fixture {
				leaf-list allow { type policy:address-member; }
				leaf-list deny { type policy:address-member; }
				leaf-list reader {
					type policy:address-member;
					ze:sourced-address-group-reader;
				}
				leaf-list choice {
					type union {
						type enumeration { enum any; }
						type policy:address-member;
					}
				}
				list entry {
					key "member";
					leaf member { type policy:address-member; }
					leaf label { type string; }
				}
				list paired {
					key "label member";
					leaf label { type string; }
					leaf member { type policy:address-member; }
				}
				list union-entry {
					key "member";
					leaf member {
						type union {
							type enumeration { enum any; }
							type policy:address-member;
						}
					}
					leaf label { type string; }
				}
			}
		}`,
	})
	require.NoError(t, err)
	resolved, err := config.JoinExternalModules(modules)
	require.NoError(t, err)
	return yang.NewValidator(resolved)
}

const groupConfig = `policy {
	address-group standby { }
	address-group spare { cidr [ ]; }
	address-group noc-1_a { cidr [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; }
	address-group quarantine { cidr [ none ]; }
}`

func groupRoot(t *testing.T, fixture map[string]any) map[string]any {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(groupConfig, nil)
	require.NoError(t, err)
	root := tree.ToPluginMap()
	root["fixture"] = fixture
	return root
}

func fixtureAddressGroups(t *testing.T, root map[string]any) map[string]any {
	t.Helper()
	section, ok := root[RootName].(map[string]any)
	require.True(t, ok, "missing policy section in fixture")
	groups, ok := section[addressGroupList].(map[string]any)
	require.True(t, ok, "missing address groups in fixture")
	return groups
}

// VALIDATES: The real registry and the delivered section preserve mixed families.
// PREVENTS: Treating an address group as an executable route filter.
func TestAddressGroupRegistry(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(groupConfig, nil)
	require.NoError(t, err)
	section := tree.GetContainer(RootName)
	registry, err := BuildRegistry(section, policySchema(t))
	require.NoError(t, err)
	require.False(t, registry.IsFilterType("address-group"))
	require.Equal(t, []string{"noc-1_a", "quarantine", "spare", "standby"}, registry.NamesOf("address-group"))
	for _, lookup := range []policygroup.Lookup{
		policygroup.FromLookupData(registry.LookupData), policygroup.FromSection(section.ToPluginMap()),
	} {
		group, ok := lookup.Group("address-group", "noc-1_a")
		require.True(t, ok)
		require.Contains(t, group["cidr"], "192.0.2.7/32")
		result, err := policygroup.ResolveStatic("fixture allow", []string{"@noc-1_a"}, lookup)
		require.NoError(t, err)
		require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("192.0.2.7/32")}, result.IPv4)
		require.Equal(t, []netip.Prefix{netip.MustParsePrefix("2001:db8:100::/48")}, result.IPv6)
	}
}

// VALIDATES: Both lists accept explicit nobody in the same positions.
// PREVENTS: Mistaking a group that holds none for an empty definition.
func TestNoneAcceptedAtEveryLeaf(t *testing.T) {
	v := groupValidator(t)
	for _, values := range [][]string{{"none"}, {"@quarantine"}, {"@quarantine", "10.0.0.0/8"}} {
		root := groupRoot(t, map[string]any{"allow": values, "deny": values})
		require.Empty(t, v.ValidateReferences(root))
	}
}

// VALIDATES: A literal none must stand alone wherever it appears.
// PREVENTS: Accepting a group with contradictory membership.
func TestNoneStandsAlone(t *testing.T) {
	v := groupValidator(t)
	for _, root := range []map[string]any{
		groupRoot(t, map[string]any{"deny": []string{"10.0.0.0/8", "none"}}),
		{RootName: map[string]any{"address-group": map[string]any{"bad": map[string]any{"cidr": []string{"none", "10.0.0.0/8"}}}}},
	} {
		errs := v.ValidateReferences(root)
		require.Len(t, errs, 1)
		require.Contains(t, errs[0].Message, "none stands alone")
	}
}

// VALIDATES: Completion knows both the current list and the definition path.
// PREVENTS: Offering a nested group or none beside a member.
func TestNoneOfferedOnlyInEmptyList(t *testing.T) {
	v := groupValidator(t)
	fixture := map[string]any{}
	root := groupRoot(t, fixture)
	at := []string{"fixture", "allow"}
	require.Equal(t, []string{"@noc-1_a", "@quarantine", "@spare", "@standby", "none"}, v.ReferenceInstances(root, at))
	require.Equal(t, []string{"none"}, v.ReferenceInstances(root, []string{RootName, "address-group", "standby", "cidr"}))
	fixture["allow"] = []string{"10.0.0.0/8"}
	require.NotContains(t, v.ReferenceInstances(root, at), "none")
}

// VALIDATES: none stands alone even beside a different union branch.
// PREVENTS: Completing none next to any or accepting both on commit.
func TestAddressGroupUnionCompletion(t *testing.T) {
	v := groupValidator(t)
	fixture := map[string]any{}
	root := groupRoot(t, fixture)
	at := []string{"fixture", "choice"}
	require.Equal(t, []string{"@noc-1_a", "@quarantine", "@spare", "@standby", "any", "none"}, v.ReferenceInstances(root, at))
	fixture["choice"] = []string{"any"}
	require.Empty(t, v.ValidateReferences(root))
	require.NotContains(t, v.ReferenceInstances(root, at), "none")
	fixture["choice"] = []string{"any", "none"}
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "none stands alone")
}

// VALIDATES: The walk preserves the refusal of a definition omitted at boot.
// PREVENTS: Replacing a bad group's repair with an unknown-name suggestion.
func TestAddressGroupLeftOut(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"allow": []string{"@lost"}})
	cause := errors.New("the address group lost has an invalid member")
	errs := v.ValidateReferencesWithLeftOut(root, func(path []string) error {
		require.Equal(t, []string{"policy", "address-group", "lost"}, path)
		return cause
	})
	require.Len(t, errs, 1)
	require.ErrorIs(t, &errs[0], cause)
}

// VALIDATES: A key must name an address or a group.
// PREVENTS: Creating an entry that cannot match.
func TestNoneRefusedAsKey(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"entry": map[string]any{"none": map[string]any{"label": "keep"}}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "delete fixture entry none")
	require.NotContains(t, v.ReferenceInstances(root, []string{"fixture", "entry", "none", "member"}), "none")
}

// VALIDATES: A covered key still needs a new key for its child settings.
// PREVENTS: Suggesting deletion alone, which loses the entry.
func TestAddressGroupCoveredKey(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"entry": map[string]any{
		"10.0.0.1/24": map[string]any{"label": "keep"}, "10.0.0.0/8": map[string]any{},
	}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "rename fixture entry 10.0.0.1/24")
	require.Contains(t, errs[0].Message, "10.0.0.0/24")
}

// VALIDATES: A placeholder adds nothing when another member exists.
// PREVENTS: Refusing a reserved name before it has members.
func TestEmptyGroupBesideMembers(t *testing.T) {
	v := groupValidator(t)
	for _, token := range []string{"10.0.0.0/8", "@noc-1_a", "@quarantine"} {
		root := groupRoot(t, map[string]any{"allow": []string{"@standby", token}})
		require.Empty(t, v.ValidateReferences(root))
	}
}

// VALIDATES: The list, not its definition, needs a member.
// PREVENTS: Treating a missing address restriction as explicit nobody.
func TestSoleEmptyReferenceRefused(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"allow": []string{"@standby"}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "fixture allow names only empty address groups: @standby")
}

// VALIDATES: Multiple empty groups produce one list refusal.
// PREVENTS: Repeating a list problem for every entry.
func TestEmptyGroupsOnlyRefusedOnce(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"deny": []string{"@standby", "@spare"}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "@standby, @spare")
}

// VALIDATES: Repeating the first empty group emits one refusal listing each group once.
// PREVENTS: Duplicate sole-empty diagnostics when the first token repeats.
func TestDuplicateEmptyGroupsRefusedOnce(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"deny": []string{"@standby", "@standby"}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "fixture deny names only empty address groups: @standby")
	require.NotContains(t, errs[0].Message, "@standby, @standby")

	root = groupRoot(t, map[string]any{"deny": []string{"@standby", "@spare", "@standby"}})
	errs = v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "fixture deny names only empty address groups: @standby, @spare")
	require.NotContains(t, errs[0].Message, "@spare, @standby")
}

// VALIDATES: An empty address group beside a non-address-member union branch is accepted.
// PREVENTS: Rejecting [ any @standby ] as naming only empty groups while still refusing lone @standby and unknown groups.
func TestEmptyGroupBesideOtherUnionBranch(t *testing.T) {
	v := groupValidator(t)
	for _, values := range [][]string{{"any", "@standby"}, {"@standby", "any"}} {
		root := groupRoot(t, map[string]any{"choice": values})
		require.Empty(t, v.ValidateReferences(root))
	}
	root := groupRoot(t, map[string]any{"choice": []string{"@standby"}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "fixture choice names only empty address groups: @standby")

	root = groupRoot(t, map[string]any{"choice": []string{"any", "@nco"}})
	errs = v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "no address group nco is defined")
}

// VALIDATES: A mixed-union keyed list holding a non-address-member key beside
// an empty address group is accepted, while lone empty keys and unknown keys fail.
// PREVENTS: Refusing a keyed list entry keyed by @standby beside an entry keyed by any.
func TestEmptyGroupKeyedListBesideOtherUnionBranch(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"union-entry": map[string]any{
		"any":      map[string]any{"label": "fallback"},
		"@standby": map[string]any{"label": "future"},
	}})
	require.Empty(t, v.ValidateReferences(root))

	root = groupRoot(t, map[string]any{"union-entry": map[string]any{
		"@standby": map[string]any{"label": "future"},
	}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "only empty address groups: @standby")

	root = groupRoot(t, map[string]any{"union-entry": map[string]any{
		"any":  map[string]any{"label": "fallback"},
		"@nco": map[string]any{"label": "bad"},
	}})
	errs = v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "no address group nco is defined")
}

// VALIDATES: The other entries' map keys are siblings.
// PREVENTS: Checking a keyed list as isolated references.
func TestEmptyGroupKeyedList(t *testing.T) {
	v := groupValidator(t)
	entries := map[string]any{"@standby": map[string]any{"label": "future"}}
	root := groupRoot(t, map[string]any{"entry": entries})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "only empty address groups: @standby")
	entries["10.0.0.0/8"] = map[string]any{"label": "now"}
	require.Empty(t, v.ValidateReferences(root))
}

// VALIDATES: One list refusal even if two composite keys reference the same group.
// PREVENTS: Checking a list once per entry that holds the first value.
func TestEmptyGroupCompositeKeys(t *testing.T) {
	v := groupValidator(t)
	entries := map[string]any{
		"a @standby": map[string]any{"label": "a", "member": "@standby"},
		"b @standby": map[string]any{"label": "b", "member": "@standby"},
	}
	root := groupRoot(t, map[string]any{"paired": entries})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "only empty address groups: @standby")
	entries["c 10.0.0.0/8"] = map[string]any{"label": "c", "member": "10.0.0.0/8"}
	require.Empty(t, v.ValidateReferences(root))
}

// VALIDATES: A definition can be empty even when cidr is present.
// PREVENTS: Giving an empty consumer the same exemption.
func TestGroupOwnEmptyListAccepted(t *testing.T) {
	v := groupValidator(t)
	fixture := map[string]any{}
	root := groupRoot(t, fixture)
	require.Empty(t, v.ValidateReferences(root))
	fixture["allow"] = []string{}
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "fixture allow is an empty list")
}

// VALIDATES: The same consumer is checked again after a definition edit.
// PREVENTS: Keeping a stale answer after emptying or deleting a group.
func TestEmptyingReferencedGroupRefusedAtLeaf(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"allow": []string{"@noc-1_a"}})
	groups := fixtureAddressGroups(t, root)
	delete(groups, "spare")
	require.Empty(t, v.ValidateReferences(root))
	groups["noc-1_a"] = map[string]any{}
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "fixture allow names only empty address groups: @noc-1_a")
	delete(groups, "noc-1_a")
	errs = v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "set policy address-group noc-1_a cidr <prefix>, or delete fixture allow @noc-1_a")
}

// VALIDATES: Reference errors name the exact leaf and the repair.
// PREVENTS: An unknown name passing next to a valid literal or placeholder.
func TestAddressGroupReferenceSource(t *testing.T) {
	v := groupValidator(t)
	root := groupRoot(t, map[string]any{"allow": []string{"@standby", "@nco", "10.0.0.0/8"}})
	errs := v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "no address group nco is defined")
	require.Contains(t, errs[0].Message, "set policy address-group nco cidr <prefix>, or delete fixture allow @nco")

	root = groupRoot(t, nil)
	group, ok := fixtureAddressGroups(t, root)["standby"].(map[string]any)
	require.True(t, ok, "missing standby group in fixture")
	group["cidr"] = "@quarantine"
	errs = v.ValidateReferences(root)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message, "copy the members of quarantine into policy address-group standby cidr")
}

// VALIDATES: The core rule judges definitions and consumers identically.
// PREVENTS: Losing the covered-prefix correction or accepting malformed tokens.
func TestAddressGroupMemberRule(t *testing.T) {
	v := groupValidator(t)
	for _, tc := range []struct {
		values []string
		want   string
	}{
		{[]string{"10.0.0.0/24"}, ""},
		{[]string{"192.0.2.7"}, ""},
		{[]string{"2001:db8::1"}, ""},
		{[]string{"10.0.0.1/24"}, "then set "},
		{[]string{"10.0.0.0/8", "10.0.0.1/24"}, "has host bits set"},
		{[]string{"fe80::1%eth0"}, "fe80::1/128"},
		{[]string{"not-an-address"}, "is not an IPv4 or IPv6 address or prefix"},
		{[]string{"@-invalid"}, "@group"},
		{[]string{""}, `member ""`},
	} {
		for _, root := range []map[string]any{
			groupRoot(t, map[string]any{"allow": tc.values}),
			{RootName: map[string]any{"address-group": map[string]any{"test": map[string]any{"cidr": tc.values}}}},
		} {
			errs := v.ValidateReferences(root)
			if tc.want == "" {
				require.Empty(t, errs)
				continue
			}
			require.Len(t, errs, 1)
			require.Contains(t, errs[0].Message, tc.want)
			if len(tc.values) == 2 {
				require.NotContains(t, errs[0].Message, "then set ")
			}
		}
	}
}

// VALIDATES: A malformed member survives parsing as one token in the repair.
// PREVENTS: Deleting a whole list when the offending member was blank.
func TestAddressGroupQuotedMember(t *testing.T) {
	for _, token := range []string{`""`, `"10.0.0.0 /8"`} {
		tree, err := config.ParseTreeWithYANG("policy { address-group bad { cidr [ "+token+" ]; } }", nil)
		require.NoError(t, err)
		errs, err := config.ValidateCustomSections(tree)
		require.NoError(t, err)
		require.Len(t, errs, 1)
		require.Contains(t, errs[0].Message(), "delete policy address-group bad cidr "+token)
	}
}

// VALIDATES: A name always needs to be usable after @.
// PREVENTS: Empty groups evading the name check because they have no leaves.
func TestAddressGroupNamePattern(t *testing.T) {
	for _, text := range []string{"-x { cidr [ none ]; }", "-y { }", "a.b { cidr [ 192.0.2.1 ]; }"} {
		tree, err := config.ParseTreeWithYANG("policy { address-group "+text+" }", nil)
		require.NoError(t, err)
		_, err = config.ValidateCustomSections(tree)
		require.ErrorContains(t, err, "@")
		require.ErrorContains(t, err, "rename policy address-group")
	}
	tree, err := config.ParseTreeWithYANG(groupConfig, nil)
	require.NoError(t, err)
	errs, err := config.ValidateCustomSections(tree)
	require.NoError(t, err)
	require.Empty(t, errs)
}

// VALIDATES: Inversion requires a source even for unreferenced groups.
// PREVENTS: Interpreting an empty group as permission to match everyone.
func TestAddressGroupInvertRequiresMembers(t *testing.T) {
	for _, members := range []string{"", "cidr [ ];", "cidr [ none ];"} {
		tree, err := config.ParseTreeWithYANG("policy { address-group outside { invert yes; "+members+" } }", nil)
		require.NoError(t, err)
		_, err = config.ValidateCustomSections(tree)
		require.ErrorContains(t, err, "delete policy address-group outside invert")
	}
	tree, err := config.ParseTreeWithYANG("policy { address-group outside { invert yes; cidr [ 0.0.0.0/0 ]; } }", nil)
	require.NoError(t, err)
	errs, err := config.ValidateCustomSections(tree)
	require.NoError(t, err)
	require.Empty(t, errs)
	registry, err := BuildRegistry(tree.GetContainer(RootName), policySchema(t))
	require.NoError(t, err)
	result, err := policygroup.ResolveStatic("fixture deny", []string{"@outside"}, policygroup.FromLookupData(registry.LookupData))
	require.NoError(t, err)
	require.Equal(t, []string{"outside"}, result.EmptyComplements)
}

// VALIDATES: A registered source provides members without a live read.
// PREVENTS: Refusing a sourced group as empty before its reader starts.
func TestAddressGroupSourcedMember(t *testing.T) {
	root := groupRoot(t, map[string]any{"reader": []string{"@remote"}})
	groups := fixtureAddressGroups(t, root)
	groups["remote"] = map[string]any{"fixture-src": "source"}
	require.Empty(t, groupValidator(t).ValidateReferences(root))
}

var registerSourcedFeedOnce sync.Once

// VALIDATES: Non-reader leaves refuse a sourced address group with problem,
// why, and fix naming the group, source, and leaf, and omit sourced groups from
// completion, while reader leaves accept and complete them.
// PREVENTS: Silently accepting a live-sourced address group on a commit-only
// consumer leaf (policy routes, service allow/deny lists, BGP prefix-lists).
func TestSourcedGroupRefusedOnNonReaderLeaf(t *testing.T) {
	const testSourceNode = "test-sourced-feed"
	registerSourcedFeedOnce.Do(func() {
		err := policygroup.RegisterSource(testSourceNode, func(string, map[string]any) ([]netip.Prefix, error) {
			return nil, errors.New("validation must never read a live address source")
		})
		if err != nil {
			panic("BUG: policy: test sourced feed registration failed: " + err.Error())
		}
	})

	v := groupValidator(t)

	// Non-reader leaves in the schema refuse @feed and omit it from completion.
	for _, tc := range []struct {
		name    string
		fixture map[string]any
		leaf    string
	}{
		{
			name:    "allow leaf-list",
			fixture: map[string]any{"allow": []string{"@feed"}},
			leaf:    "fixture allow",
		},
		{
			name:    "deny leaf-list beside cidr",
			fixture: map[string]any{"deny": []string{"10.0.0.0/8", "@feed"}},
			leaf:    "fixture deny",
		},
		{
			name:    "keyed list entry",
			fixture: map[string]any{"entry": map[string]any{"@feed": map[string]any{"label": "blocked"}}},
			leaf:    "fixture entry",
		},
	} {
		t.Run("schema/"+tc.name, func(t *testing.T) {
			root := groupRoot(t, tc.fixture)
			fixtureAddressGroups(t, root)["feed"] = map[string]any{testSourceNode: "https://lists.example.net/feed.txt"}

			errs := v.ValidateReferences(root)
			require.Len(t, errs, 1)
			require.Contains(t, errs[0].Message, "address group feed uses member source "+testSourceNode+", which "+tc.leaf+" does not read")
			require.Contains(t, errs[0].Message, "address group feed takes its members from "+testSourceNode+" and they change without a commit, and "+tc.leaf+" reads members only from the commit.")
			require.Contains(t, errs[0].Message, "name a group with cidr members, or remove @feed from "+tc.leaf)
		})
	}

	// Completion omits sourced groups on non-reader leaves and offers them on reader leaves.
	t.Run("completion", func(t *testing.T) {
		root := groupRoot(t, map[string]any{})
		fixtureAddressGroups(t, root)["feed"] = map[string]any{testSourceNode: "https://lists.example.net/feed.txt"}

		nonReaderChoices := v.ReferenceInstances(root, []string{"fixture", "allow"})
		require.NotContains(t, nonReaderChoices, "@feed")
		require.Contains(t, nonReaderChoices, "@noc-1_a")

		readerChoices := v.ReferenceInstances(root, []string{"fixture", "reader"})
		require.Contains(t, readerChoices, "@feed")
		require.Contains(t, readerChoices, "@noc-1_a")
	})

	// Reader leaf accepts @feed through the schema walk.
	t.Run("schema/reader leaf accepts", func(t *testing.T) {
		root := groupRoot(t, map[string]any{"reader": []string{"@feed"}})
		fixtureAddressGroups(t, root)["feed"] = map[string]any{testSourceNode: "https://lists.example.net/feed.txt"}
		require.Empty(t, v.ValidateReferences(root))
	})

	// Direct reference-source checks across concrete consumer leaf paths.
	root := groupRoot(t, map[string]any{})
	fixtureAddressGroups(t, root)["feed"] = map[string]any{testSourceNode: "https://lists.example.net/feed.txt"}

	for _, tc := range []struct {
		name string
		at   []string
		leaf string
	}{
		{
			name: "policy route source-address",
			at:   []string{"policy", "route", "pbr1", "source-address"},
			leaf: "policy route pbr1 source-address",
		},
		{
			name: "service allow-from",
			at:   []string{"environment", "ssh", "allow-from"},
			leaf: "environment ssh allow-from",
		},
		{
			name: "service deny-from",
			at:   []string{"environment", "ssh", "deny-from"},
			leaf: "environment ssh deny-from",
		},
		{
			name: "bgp prefix-list entry",
			at:   []string{"policy", "prefix-list", "pl1", "entry", "10", "prefix"},
			leaf: "policy prefix-list pl1 entry 10 prefix",
		},
	} {
		t.Run("direct/"+tc.name, func(t *testing.T) {
			nonReader := addressGroupReference(root, tc.at, yang.ReferenceContext{
				Values:                    []string{"@feed"},
				LeafListSize:              1,
				SiblingCount:              1,
				ReadsSourcedAddressGroups: false,
				Completion:                true,
			})
			require.NotContains(t, nonReader.Names, "@feed")
			require.Contains(t, nonReader.Names, "@noc-1_a")

			err := nonReader.Check("@feed")
			require.Error(t, err)
			opErr, isOperErr := errors.AsType[*opererr.Error](err)
			require.True(t, isOperErr, "refusal must be an *opererr.Error")
			require.Equal(t, "address group feed uses member source "+testSourceNode+", which "+tc.leaf+" does not read", opErr.Problem())
			require.Equal(t, "address group feed takes its members from "+testSourceNode+" and they change without a commit, and "+tc.leaf+" reads members only from the commit.", opErr.Why())
			require.Equal(t, "name a group with cidr members, or remove @feed from "+tc.leaf, opErr.Fix())

			reader := addressGroupReference(root, tc.at, yang.ReferenceContext{
				Values:                    []string{"@feed"},
				LeafListSize:              1,
				SiblingCount:              1,
				ReadsSourcedAddressGroups: true,
				Completion:                true,
			})
			require.Contains(t, reader.Names, "@feed")
			require.NoError(t, reader.Check("@feed"))
		})
	}
}

// VALIDATES: A linked source never bypasses name or source-count checks.
// PREVENTS: Deferring unused invalid groups until their first expansion.
func TestAddressGroupSourcedDefinition(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"-z", "rename policy address-group"},
		{"both", "has both cidr and fixture-src"},
	} {
		tree := config.NewTree()
		entry := config.NewTree()
		entry.Set("fixture-src", "source")
		if tc.name == "both" {
			entry.Set("cidr", "192.0.2.0/24")
		}
		tree.GetOrCreateContainer(RootName).AddListEntry("address-group", tc.name, entry)
		_, err := config.ValidateCustomSections(tree)
		require.ErrorContains(t, err, tc.want)
	}
}

// VALIDATES: Packet-set (dynamic) address groups are gated separately from
// stored-feed sources, refused on non-capable leaves and stored-only readers,
// and enforced exclusively on PacketSetTargetOnly leaves (including completion).
// PREVENTS: services, route-policy, BGP prefix-lists, or stored-only readers
// accepting dynamic groups, or add-to-group accepting literals/none/non-dynamic groups.
func TestAddressGroupPacketSetCapabilityAndTargetOnly(t *testing.T) {
	root := groupRoot(t, map[string]any{})
	groups := fixtureAddressGroups(t, root)
	groups["feed"] = map[string]any{"fixture-src": "https://lists.example.net/feed.txt"}
	groups["recent"] = map[string]any{"fixture-dyn": map[string]any{"family": "ipv4"}}
	groups["dyn_inv"] = map[string]any{
		"fixture-dyn": map[string]any{"family": "ipv4"},
		"invert":      "yes",
	}
	groups["empty"] = map[string]any{}
	groups["nobody"] = map[string]any{"cidr": "none"}

	// Stored-feed-only reader must NOT accept or complete @recent.
	storedOnly := addressGroupReference(root, []string{"environment", "ssh", "allow-from"}, yang.ReferenceContext{
		Values:                      []string{"@recent"},
		LeafListSize:                1,
		SiblingCount:                1,
		ReadsSourcedAddressGroups:   true,
		ReadsPacketSetAddressGroups: false,
		Completion:                  true,
	})
	require.NotContains(t, storedOnly.Names, "@recent")
	require.Contains(t, storedOnly.Names, "@feed")
	require.Contains(t, storedOnly.Names, "@noc-1_a")

	err := storedOnly.Check("@recent")
	require.Error(t, err)
	opErr, isOp := errors.AsType[*opererr.Error](err)
	require.True(t, isOp, "packet-set refusal must be an *opererr.Error")
	require.Contains(t, opErr.Problem(), "recent")
	require.Contains(t, opErr.Problem(), "environment ssh allow-from")
	require.Contains(t, opErr.Fix(), "literal")

	// Packet-set reader accepts and completes @recent.
	pktReader := addressGroupReference(root, []string{"firewall", "table", "edge", "chain", "in", "term", "t1", "when", "source-address"}, yang.ReferenceContext{
		Values:                      []string{"@recent"},
		LeafListSize:                1,
		SiblingCount:                1,
		ReadsSourcedAddressGroups:   true,
		ReadsPacketSetAddressGroups: true,
		Completion:                  true,
	})
	require.Contains(t, pktReader.Names, "@recent")
	require.Contains(t, pktReader.Names, "@feed")
	require.Contains(t, pktReader.Names, "@noc-1_a")
	require.NoError(t, pktReader.Check("@recent"))

	// PacketSetTargetOnly completes ONLY valid dynamic groups (no none, cidr, empty, feed, inverted).
	target := addressGroupReference(root, []string{"firewall", "table", "edge", "chain", "in", "term", "t1", "then", "add-to-group", "group"}, yang.ReferenceContext{
		Values:              []string{"@recent"},
		PacketSetTargetOnly: true,
		Completion:          true,
	})
	require.Equal(t, []string{"@recent"}, target.Names)
	require.NoError(t, target.Check("@recent"))

	for _, tc := range []struct {
		name  string
		value string
		want  string
	}{
		{"literal IP", "192.0.2.1", "dynamic"},
		{"literal none", "none", "dynamic"},
		{"unknown group", "@missing", "missing"},
		{"placeholder group", "@empty", "placeholder"},
		{"cidr group", "@noc-1_a", "cidr"},
		{"cidr none group", "@nobody", "cidr"},
		{"stored feed group", "@feed", "fixture-src"},
		{"inverted dynamic group", "@dyn_inv", "NFT_LOOKUP_F_INV"},
	} {
		t.Run("target/"+tc.name, func(t *testing.T) {
			err := target.Check(tc.value)
			require.Error(t, err)
			_, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "target refusal must be an *opererr.Error")
			require.Contains(t, err.Error(), tc.want)
		})
	}

	// validateAddressGroup refuses invert yes on an unused dynamic definition.
	tree := config.NewTree()
	entry := config.NewTree()
	dyn := entry.GetOrCreateContainer("fixture-dyn")
	dyn.Set("family", "ipv4")
	entry.Set("invert", "yes")
	tree.GetOrCreateContainer(RootName).AddListEntry("address-group", "unused_dyn", entry)
	_, err = config.ValidateCustomSections(tree)
	require.ErrorContains(t, err, "NFT_LOOKUP_F_INV")
}

// VALIDATES: spec-tproxy-intercept-3-composite-and-external-sets AC-3 --
// unary external policy address-group sources enforce mutual exclusivity with
// cidr and dynamic, refuse invert yes, refuse prefix-only readers (service ACL
// and BGP prefix-list), and restrict completion/validation via
// ReadsPacketSetAddressGroups and PacketSetTargetOnly.
// PREVENTS: external address-groups leaking into prefix-only readers or
// add-to-group targets, or bypassing invert yes / mutual-exclusivity refusals.
func TestExternalAddressGroupExclusivityInvertAndReaderRefusal(t *testing.T) {
	// Mutual exclusivity with cidr
	_, err := policygroup.Source("both", map[string]any{
		"cidr":        []any{"192.0.2.0/24"},
		"fixture-ext": map[string]any{"family": "ipv4"},
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "both cidr and fixture-ext")

	// Mutual exclusivity with dynamic
	_, err = policygroup.Source("dyn-ext", map[string]any{
		"fixture-dyn": map[string]any{"family": "ipv4"},
		"fixture-ext": map[string]any{"family": "ipv4"},
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "both fixture-dyn and fixture-ext")

	// invert yes refused on external address-group
	_, err = policygroup.Source("ext-inv", map[string]any{
		"invert":      "yes",
		"fixture-ext": map[string]any{"family": "ipv4"},
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "NFT_LOOKUP_F_INV")

	// Prefix-only readers (BGP prefix-list, service ACLs) refuse external address-groups
	lookup := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"ext-targets": map[string]any{
				"fixture-ext": map[string]any{"family": "ipv4"},
			},
			"dyn-targets": map[string]any{
				"fixture-dyn": map[string]any{"family": "ipv4"},
			},
		},
	})
	_, err = policygroup.Resolve("service ssh allow-from", []string{"@ext-targets"}, lookup)
	require.Error(t, err)
	require.ErrorContains(t, err, "packet-set source fixture-ext")

	_, err = policygroup.ResolveStatic("policy prefix-list p entry 10 prefix", []string{"@ext-targets"}, lookup)
	require.Error(t, err)
	require.ErrorContains(t, err, "packet-set source fixture-ext")

	root := map[string]any{
		"policy": map[string]any{
			"address-group": map[string]any{
				"ext-targets": map[string]any{
					"fixture-ext": map[string]any{"family": "ipv4"},
				},
				"dyn-targets": map[string]any{
					"fixture-dyn": map[string]any{"family": "ipv4"},
				},
			},
		},
	}

	// Non-packet-set reader refuses @ext-targets and omits it from completion
	nonReader := addressGroupReference(root, []string{"service", "ssh", "allow-from"}, yang.ReferenceContext{
		Completion:                  true,
		ReadsPacketSetAddressGroups: false,
	})
	require.False(t, slices.Contains(nonReader.Names, "@ext-targets"))
	require.ErrorContains(t, nonReader.Check("@ext-targets"), "packet-set source fixture-ext")

	// Packet-set reader accepts and completes @ext-targets
	reader := addressGroupReference(root, []string{"firewall", "table", "t", "source-address"}, yang.ReferenceContext{
		Completion:                  true,
		ReadsPacketSetAddressGroups: true,
		Values:                      []string{"@ext-targets"},
		SiblingCount:                1,
	})
	require.True(t, slices.Contains(reader.Names, "@ext-targets"))
	require.NoError(t, reader.Check("@ext-targets"))

	// PacketSetTargetOnly (add-to-group) completes ONLY dynamic, refusing external
	target := addressGroupReference(root, []string{"firewall", "table", "t", "add-to-group", "group"}, yang.ReferenceContext{
		Completion:          true,
		PacketSetTargetOnly: true,
	})
	require.True(t, slices.Contains(target.Names, "@dyn-targets"))
	require.False(t, slices.Contains(target.Names, "@ext-targets"))
	require.NoError(t, target.Check("@dyn-targets"))
	require.ErrorContains(t, target.Check("@ext-targets"), "fixture-ext")
}
