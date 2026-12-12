//go:build ze_bgp && ze_ssh && ze_lg && ze_policyroute && ze_vpp

// Design: docs/architecture/config/yang-config-design.md -- references on shared types
// Related: register_reference.go -- ownership of named definitions at startup

package policy_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // The daemon's compiled-in registrations.
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// The fixture uses an augment and a nested union so a walk of the module's
// own top-level declarations alone cannot see the missing registration.
func addressPairingFixture(t *testing.T) (*model.Module, map[string][]string) {
	t.Helper()
	module := yangtest.CompilePluginModule(t, "ze-pairing-conf.yang", `module ze-pairing-conf {
		namespace "urn:ze:pairing";
		prefix pair;
		import ze-policy-conf { prefix policy; }
		typedef member { type policy:address-member; }
		container pairing {
			leaf ordinary { type string; }
		}
		augment "/pairing" {
			leaf allow { type union { type uint32; type member; } }
		}
	}`)
	modules := append(yang.RegisteredCompiledModules(), module)
	schema, err := yang.LinkWithBusParticipants(modules, yang.BusParticipantTargets())
	require.NoError(t, err)
	paths := make(map[string][]string)
	for _, name := range schema.ConfModuleNames() {
		collectAddressLeaves(schema.ModuleRoot(name), "", paths)
	}
	require.Contains(t, paths["ze-policy-conf"], "policy/address-group[*]/cidr")
	require.Equal(t, []string{"pairing/allow"}, paths[module.Name])
	return module, paths
}

// The linked schema bounds the walk. Use the instantiated node's namespace,
// since an augment can put its leaf beneath a different module's root.
func collectAddressLeaves(parent yang.Cursor, prefix string, paths map[string][]string) {
	for child := range parent.DataChildren() {
		node := child.Node()
		path := config.AppendPath(prefix, node.Name)
		if node.IsList() {
			path += "[*]"
		}
		if hasAddressMember(node.Type) {
			paths[node.Module] = append(paths[node.Module], path)
		}
		collectAddressLeaves(child, path, paths)
	}
}

// Union nesting is bounded by the compiled declaration.
func hasAddressMember(typ *model.Type) bool {
	if typ == nil {
		return false
	}
	for _, source := range typ.TypedefChain {
		if source.Name == (model.QualifiedName{Module: "ze-policy-conf", Local: "address-member"}) {
			return true
		}
	}
	return slices.ContainsFunc(typ.Union, hasAddressMember)
}

func missingPolicyReads(regs []*registry.Registration, paths map[string][]string) []string {
	var missing []string
	for _, reg := range regs {
		if reg.YANG == nil {
			continue
		}
		if slices.Contains(reg.ConfigSectionRoots(), policy.RootName) {
			continue
		}
		for _, path := range paths[reg.YANG.Name] {
			missing = append(missing, reg.Name+": "+path)
		}
	}
	return missing
}

// VALIDATES: every compiled-in address consumer receives the policy section.
// PREVENTS: a group-only edit leaving a reader with stale membership.
func TestAddressMemberLeavesReadPolicy(t *testing.T) {
	module, paths := addressPairingFixture(t)
	regs := registry.All()
	require.True(t, slices.ContainsFunc(regs, func(reg *registry.Registration) bool {
		return reg.Name == policy.PluginName && reg.YANG != nil && reg.YANG.Name == "ze-policy-conf"
	}))
	require.Empty(t, missingPolicyReads(regs, paths))
	probe := &registry.Registration{Name: "probe", YANG: module, ConfigRoots: []string{"pairing"}}
	regs = append(regs, probe)
	require.Equal(t, []string{"probe: pairing/allow"}, missingPolicyReads(regs, paths))
	probe.ConfigReads = []string{policy.RootName}
	require.Empty(t, missingPolicyReads(regs, paths))
}

func missingAddressBlocks(regs []*registry.Registration, paths map[string][]string) []string {
	var roots, missing []string
	for _, reg := range regs {
		if reg.HoldsBoot {
			roots = append(roots, reg.ConfigRoots...)
		}
	}
	for _, leaves := range paths {
		for _, path := range leaves {
			if _, _, matched := config.MatchServiceBlock(path); matched {
				continue
			}
			held := slices.ContainsFunc(roots, func(root string) bool {
				root = strings.TrimPrefix(root, config.PathSep)
				return path == root || strings.HasPrefix(path, root+"/") || strings.HasPrefix(path, root+"[")
			})
			if !held {
				missing = append(missing, path)
			}
		}
	}
	return missing
}

// VALIDATES: each linked leaf has a registered exclusion or a boot-holding owner.
// PREVENTS: a bad reference escaping both startup paths.
func TestEveryAddressMemberLeafHasBlock(t *testing.T) {
	_, paths := addressPairingFixture(t)
	regs := registry.AllWithoutYANG()
	require.Equal(t, []string{"pairing/allow"}, missingAddressBlocks(regs, paths))
	holder := &registry.Registration{Name: "holder", ConfigRoots: []string{"pairing"}, HoldsBoot: true}
	require.Empty(t, missingAddressBlocks(append(regs, holder), paths))
	_, _, matched := config.MatchServiceBlock("policy/address-group[example]/cidr")
	require.True(t, matched, "a bad definition must be isolated even when policy holds boot")
}

// VALIDATES: data-plane exclusion refuses to prune the whole policy root or a child.
// PREVENTS: a policy route disappearing while a different data plane forwards traffic.
func TestPolicyRegistrationHoldsBoot(t *testing.T) {
	const input = `interface { backend vpp; }
	firewall { backend vpp; }
	policy {
		route R {
			interface "eth*";
			rule block-quic {
				when { destination-port 443; protocol udp; }
				then { drop; }
			}
		}
	}`
	path := filepath.Join(t.TempDir(), "policy.conf")
	_, strict := config.ReadConfig(input, path, nil)
	require.ErrorContains(t, strict, "policy route")
	require.ErrorContains(t, strict, "set interface backend kernel")
	_, start := config.ReadConfigForStart(input, path, nil)
	require.EqualError(t, start, strict.Error())
	reg := registry.LookupWithoutYANG(policy.PluginName)
	require.NotNil(t, reg)
	require.True(t, reg.HoldsBoot)
	require.Contains(t, reg.ConfigRoots, policy.RootName)
}
