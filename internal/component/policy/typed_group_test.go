// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: typed_group.go -- port, interface, mark, and MAC reference sources and validators

package policy

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/test/yangtest"
)

func typedGroupValidator(t *testing.T) *yang.Validator {
	t.Helper()
	modules, err := yangtest.ExternalModules(map[string]string{
		"ze-typed-group-test-conf.yang": `module ze-typed-group-test-conf {
			namespace "urn:ze:typed-group-test";
			prefix tgt;
			import ze-policy-conf { prefix policy; }
			container fixture {
				leaf dst-port { type policy:port-member; }
				leaf in-iface { type policy:interface-member; }
				leaf pkt-mark { type policy:mark-member; }
				leaf src-mac { type policy:mac-member; }
				leaf-list ports { type policy:port-member; }
			}
		}`,
	})
	require.NoError(t, err)
	resolved, err := config.JoinExternalModules(modules)
	require.NoError(t, err)
	return yang.NewValidator(resolved)
}

const typedGroupsConfig = `policy {
	address-group shared { cidr [ 192.0.2.0/24 ]; }
	port-group shared { port [ 80 443 8080-8090 ]; }
	port-group web { port [ 80 443 ]; }
	port-group empty-ports { }
	interface-group shared { interface [ eth0 eth1 ]; }
	interface-group uplinks { interface [ eth0 eth1 ]; }
	interface-group empty-ifaces { }
	mark-group vpn { mark [ 0x10 17 ]; }
	mark-group empty-marks { }
	mac-group printers { mac [ aa:bb:cc:dd:ee:ff 00:11:22:33:44:55 ]; }
	mac-group empty-macs { }
}`

func typedGroupRoot(t *testing.T, fixture map[string]any) map[string]any {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(typedGroupsConfig, nil)
	require.NoError(t, err)
	root := tree.ToPluginMap()
	root["fixture"] = fixture
	return root
}

// VALIDATES: All four typed policy group lists validate names, literals, nested references,
// same-name coexistence across kinds, wrong-kind diagnostics, unused malformed definitions,
// and refusal when emptying or deleting a referenced scalar group (AC-19).
// PREVENTS: Cross-kind name collisions, unvalidated mark/MAC definitions, or dangling scalar references.
func TestTypedPolicyGroups(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(typedGroupsConfig, nil)
	require.NoError(t, err)
	errs, err := config.ValidateCustomSections(tree)
	require.NoError(t, err)
	require.Empty(t, errs)

	// BuildRegistry exposes all four typed lists as pure-data entries, never filters.
	section := tree.GetContainer(RootName)
	reg, err := BuildRegistry(section, policySchema(t))
	require.NoError(t, err)
	for _, kind := range []string{policygroup.KindPort, policygroup.KindInterface, policygroup.KindMark, policygroup.KindMAC} {
		require.False(t, reg.IsFilterType(kind))
	}
	require.Equal(t, []string{"empty-ports", "shared", "web"}, reg.NamesOf(policygroup.KindPort))
	require.Equal(t, []string{"empty-ifaces", "shared", "uplinks"}, reg.NamesOf(policygroup.KindInterface))
	require.Equal(t, []string{"empty-marks", "vpn"}, reg.NamesOf(policygroup.KindMark))
	require.Equal(t, []string{"empty-macs", "printers"}, reg.NamesOf(policygroup.KindMAC))

	v := typedGroupValidator(t)

	// Same name across different kinds resolves independently.
	root := typedGroupRoot(t, map[string]any{
		"dst-port": "@shared",
		"in-iface": "@shared",
		"pkt-mark": "@vpn",
		"src-mac":  "@printers",
	})
	require.Empty(t, v.ValidateReferences(root))

	// Wrong-kind reference names the expected kind, notes the other kind, and gives the creation fix.
	wrongKind := typedGroupRoot(t, map[string]any{"dst-port": "@uplinks"})
	valErrs := v.ValidateReferences(wrongKind)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "no port group uplinks is defined")
	require.Contains(t, valErrs[0].Message, "uplinks is defined as an interface-group, not a port-group")
	require.Contains(t, valErrs[0].Message, "set policy port-group uplinks port <port>, or delete fixture dst-port @uplinks")

	// Reference to a group defined only as address-group fails on a port leaf.
	addrOnly := typedGroupRoot(t, map[string]any{"dst-port": "@only-addr"})
	policySection, ok := addrOnly[RootName].(map[string]any)
	require.True(t, ok)
	addrGroups, ok := policySection[policygroup.KindAddress].(map[string]any)
	require.True(t, ok)
	addrGroups["only-addr"] = map[string]any{"cidr": []string{"192.0.2.1/32"}}
	valErrs = v.ValidateReferences(addrOnly)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "no port group only-addr is defined")
	require.Contains(t, valErrs[0].Message, "only-addr is defined as an address-group, not a port-group")

	// Nested @ref refused inside every typed group kind.
	for _, tc := range []struct {
		cfg  string
		want string
	}{
		{`policy { port-group a { port [ 80 ]; } port-group b { port [ @a ]; } }`, "Port groups cannot name other groups"},
		{`policy { interface-group a { interface [ eth0 ]; } interface-group b { interface [ @a ]; } }`, "Interface groups cannot name other groups"},
		{`policy { mark-group a { mark [ 0x10 ]; } mark-group b { mark [ @a ]; } }`, "Mark groups cannot name other groups"},
		{`policy { mac-group a { mac [ aa:bb:cc:dd:ee:ff ]; } mac-group b { mac [ @a ]; } }`, "MAC groups cannot name other groups"},
	} {
		parsed, parseErr := config.ParseTreeWithYANG(tc.cfg, nil)
		require.NoError(t, parseErr, tc.cfg)
		customErrs, validateErr := config.ValidateCustomSections(parsed)
		require.NoError(t, validateErr, tc.cfg)
		require.Len(t, customErrs, 1, tc.cfg)
		require.Contains(t, customErrs[0].Message(), tc.want, tc.cfg)
	}

	// Unused malformed definitions in mark-group and mac-group are refused at validate/commit.
	for _, tc := range []struct {
		cfg  string
		want string
	}{
		{`policy { mark-group bad { mark [ -1 ]; } }`, "not a valid 32-bit mark"},
		{`policy { mark-group bad { mark [ 0x100000000 ]; } }`, "not a valid 32-bit mark"},
		{`policy { mark-group bad { mark [ 0x10/0xff ]; } }`, "includes a mask"},
		{`policy { mac-group bad { mac [ aa:bb:cc:dd:ee ]; } }`, "not a valid MAC address"},
		{`policy { mac-group bad { mac [ aa:bb:cc:dd:ee:ff:00 ]; } }`, "not a valid MAC address"},
		{`policy { mac-group bad { mac [ aa-bb-cc-dd-ee-ff ]; } }`, "not a valid MAC address"},
		{`policy { mac-group bad { mac [ gg:bb:cc:dd:ee:ff ]; } }`, "not a valid MAC address"},
	} {
		parsed, parseErr := config.ParseTreeWithYANG(tc.cfg, nil)
		require.NoError(t, parseErr, tc.cfg)
		customErrs, validateErr := config.ValidateCustomSections(parsed)
		require.NoError(t, validateErr, tc.cfg)
		require.Len(t, customErrs, 1, tc.cfg)
		require.Contains(t, customErrs[0].Message(), tc.want, tc.cfg)
	}

	// Emptying or deleting a referenced scalar group fails validation.
	scalarRef := typedGroupRoot(t, map[string]any{"dst-port": "@web"})
	require.Empty(t, v.ValidateReferences(scalarRef))
	polMap, ok := scalarRef[RootName].(map[string]any)
	require.True(t, ok)
	portGroups, ok := polMap[policygroup.KindPort].(map[string]any)
	require.True(t, ok)
	portGroups["web"] = map[string]any{}
	valErrs = v.ValidateReferences(scalarRef)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "fixture dst-port names empty port group @web")
	delete(portGroups, "web")
	valErrs = v.ValidateReferences(scalarRef)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "no port group web is defined")

	// Empty consumer leaf-list is refused; none has no special meaning in non-address kinds.
	emptyList := typedGroupRoot(t, map[string]any{"ports": []string{}})
	valErrs = v.ValidateReferences(emptyList)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "fixture ports is an empty list")

	nonePort := typedGroupRoot(t, map[string]any{"dst-port": "none"})
	valErrs = v.ValidateReferences(nonePort)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "not a valid port")
}

// VALIDATES: Tab completion on typed group leaves offers only names of that kind and never none.
// PREVENTS: Offering address-group names, other kinds, or none on port/interface/mark/MAC leaves,
// or offering nested @references inside a group definition.
func TestTypedGroupCompletion(t *testing.T) {
	v := typedGroupValidator(t)
	root := typedGroupRoot(t, map[string]any{})

	require.Equal(t, []string{"@empty-ports", "@shared", "@web"}, v.ReferenceInstances(root, []string{"fixture", "dst-port"}))
	require.Equal(t, []string{"@empty-ifaces", "@shared", "@uplinks"}, v.ReferenceInstances(root, []string{"fixture", "in-iface"}))
	require.Equal(t, []string{"@empty-marks", "@vpn"}, v.ReferenceInstances(root, []string{"fixture", "pkt-mark"}))
	require.Equal(t, []string{"@empty-macs", "@printers"}, v.ReferenceInstances(root, []string{"fixture", "src-mac"}))

	// Group definitions never complete @references or none.
	require.Empty(t, v.ReferenceInstances(root, []string{RootName, policygroup.KindPort, "web", policygroup.LeafPort}))
	require.Empty(t, v.ReferenceInstances(root, []string{RootName, policygroup.KindInterface, "uplinks", policygroup.LeafInterface}))
	require.Empty(t, v.ReferenceInstances(root, []string{RootName, policygroup.KindMark, "vpn", policygroup.LeafMark}))
	require.Empty(t, v.ReferenceInstances(root, []string{RootName, policygroup.KindMAC, "printers", policygroup.LeafMAC}))
}

// VALIDATES: Malformed definitions in port-group, interface-group, mark-group, and mac-group
// reach the reference walk and are isolated per entry by ReadConfigForStart while valid siblings survive (AC-20).
// PREVENTS: YANG lexical parse aborting startup before excludeInvalidServiceBlocks can isolate a bad entry.
func TestGroupDefinitionScope(t *testing.T) {
	const input = `policy {
		port-group good-port { port [ 80 8080-8090 ]; }
		port-group bad-port { port [ 99999 ]; }
		interface-group good-iface { interface [ eth0 eth1 ]; }
		interface-group bad-iface { interface [ "eth*" ]; }
		interface-group bad-iface-long { interface [ "1234567890123456" ]; }
		mark-group good-mark { mark [ 0x10 17 ]; }
		mark-group bad-mark { mark [ 0x100000000 ]; }
		mac-group good-mac { mac [ aa:bb:cc:dd:ee:ff ]; }
		mac-group bad-mac { mac [ aa:bb:cc:dd:ee ]; }
		port-group "-bad-name" { port [ 80 ]; }
	}`
	path := filepath.Join(t.TempDir(), "typed-groups.conf")

	// Strict config read refuses the malformed definitions.
	_, strictErr := config.ReadConfig(input, path, nil)
	require.ErrorIs(t, strictErr, config.ErrCustomValidation)

	// Startup read isolates every bad entry individually and keeps every valid sibling.
	result, err := config.ReadConfigForStart(input, path, nil)
	require.NoError(t, err)
	require.Len(t, result.ExcludedBlocks, 6)

	excludedByPath := make(map[string]config.ExcludedBlock, len(result.ExcludedBlocks))
	for _, block := range result.ExcludedBlocks {
		require.True(t, block.Definition, "expected definition exclusion for %s", block.Path)
		var opErr *opererr.Error
		require.ErrorAs(t, block.Cause, &opErr, "expected opererr cause for %s", block.Path)
		excludedByPath[block.Path] = block
	}
	require.Contains(t, excludedByPath, "policy/port-group[bad-port]")
	require.Contains(t, excludedByPath, "policy/interface-group[bad-iface]")
	require.Contains(t, excludedByPath, "policy/interface-group[bad-iface-long]")
	require.Contains(t, excludedByPath, "policy/mark-group[bad-mark]")
	require.Contains(t, excludedByPath, "policy/mac-group[bad-mac]")
	require.Contains(t, excludedByPath, "policy/port-group[-bad-name]")

	pol := result.Tree.GetContainer(RootName)
	require.NotNil(t, pol)
	require.Equal(t, []string{"good-port"}, pol.ListKeys(policygroup.KindPort))
	require.Equal(t, []string{"good-iface"}, pol.ListKeys(policygroup.KindInterface))
	require.Equal(t, []string{"good-mark"}, pol.ListKeys(policygroup.KindMark))
	require.Equal(t, []string{"good-mac"}, pol.ListKeys(policygroup.KindMAC))
}

// VALIDATES: Comma-lists are allowed on literal port match leaves and refused in policy port-group;
// trailing '*' wildcards are allowed on literal interface match leaves and refused in policy interface-group.
// PREVENTS: Conflating definition member grammar with consumer match-leaf literal grammar.
func TestPortAndInterfaceGroupGrammarVsMatchLeaf(t *testing.T) {
	v := typedGroupValidator(t)

	// Literal match leaves accept comma-lists and trailing '*' wildcards.
	okMatch := typedGroupRoot(t, map[string]any{
		"dst-port": "80,443,8080-8090",
		"in-iface": "eth*",
	})
	require.Empty(t, v.ValidateReferences(okMatch))

	// Group definitions refuse comma-lists and '*' wildcards.
	badPortGroup, err := config.ParseTreeWithYANG(`policy { port-group web { port [ "80,443" ]; } }`, nil)
	require.NoError(t, err)
	errs, err := config.ValidateCustomSections(badPortGroup)
	require.NoError(t, err)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message(), "comma-separated")

	badIfaceGroup, err := config.ParseTreeWithYANG(`policy { interface-group uplinks { interface [ "eth*" ]; } }`, nil)
	require.NoError(t, err)
	errs, err = config.ValidateCustomSections(badIfaceGroup)
	require.NoError(t, err)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Message(), "'*' wildcard")

	// Literal match leaves still enforce their own rules (overlap, bare '*').
	badMatchPort := typedGroupRoot(t, map[string]any{"dst-port": "80,80"})
	valErrs := v.ValidateReferences(badMatchPort)
	require.Len(t, valErrs, 1)
	require.True(t, strings.Contains(valErrs[0].Message, "overlaps"))

	badMatchIface := typedGroupRoot(t, map[string]any{"in-iface": "*"})
	valErrs = v.ValidateReferences(badMatchIface)
	require.Len(t, valErrs, 1)
	require.Contains(t, valErrs[0].Message, "no interface prefix")
}
