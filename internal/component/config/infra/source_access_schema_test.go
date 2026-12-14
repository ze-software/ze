// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: ../listener.go -- DiscoverListenerServices inventories every ze:listener service
// Related: ../service_blocks.go -- ServiceBlockRemoves checks startup exclusion coverage

package infra_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and service blocks.
	"github.com/ze-software/ze/internal/test/yangtest"
)

const (
	sourceAccessAllowLeaf = "allow-from"
	sourceAccessDenyLeaf  = "deny-from"
	wireguardListPath     = "interface/wireguard[*]"
)

var (
	addressMemberTypeName = model.QualifiedName{Module: "ze-policy-conf", Local: "address-member"}
	listenerExtensionName = model.QualifiedName{Module: "ze-extensions", Local: "listener"}
)

type sourceAccessContainer struct {
	path      string
	hasAllow  bool
	hasDeny   bool
	listeners []string
}

func derivesFromAddressMember(typ *model.Type) bool {
	if typ == nil {
		return false
	}
	for _, source := range typ.TypedefChain {
		if source.Name == addressMemberTypeName {
			return true
		}
	}
	return slices.ContainsFunc(typ.Union, derivesFromAddressMember)
}

func isSourceAccessLeafList(node *model.Node) bool {
	if node == nil {
		return false
	}
	if !node.IsLeafList() {
		return false
	}
	return derivesFromAddressMember(node.Type)
}

func lookupConfNode(resolved *yang.Resolved, path []string) *model.Node {
	if len(path) == 0 {
		return nil
	}
	for _, name := range resolved.ConfModuleNames() {
		cur := resolved.ModuleRoot(name).DataChild(path[0])
		if !cur.Valid() {
			continue
		}
		for _, seg := range path[1:] {
			cur = cur.DataChild(seg)
			if !cur.Valid() {
				break
			}
		}
		if cur.Valid() {
			return cur.Node()
		}
	}
	return nil
}

func missingSourceAccessListenerServices(resolved *yang.Resolved, schema *config.Schema) (checked, skippedFlat int, missing []string) {
	for _, svc := range config.DiscoverListenerServices(schema) {
		if !svc.ServerList {
			skippedFlat++
			continue
		}
		checked++
		parent := lookupConfNode(resolved, svc.Containers)
		if parent == nil {
			missing = append(missing, svc.Name+": parent container not found in linked schema")
			continue
		}
		if !isSourceAccessLeafList(parent.DataChild(sourceAccessAllowLeaf)) {
			missing = append(missing, svc.Name+": missing allow-from leaf-list of policy:address-member")
		}
		if !isSourceAccessLeafList(parent.DataChild(sourceAccessDenyLeaf)) {
			missing = append(missing, svc.Name+": missing deny-from leaf-list of policy:address-member")
		}
	}
	return checked, skippedFlat, missing
}

// collectSourceAccessContainers walks the linked config schema and returns
// every container or list that declares an allow-from or deny-from leaf-list
// of policy:address-member, together with any direct ze:listener lists it holds.
func collectSourceAccessContainers(resolved *yang.Resolved) []sourceAccessContainer {
	var found []sourceAccessContainer
	for _, name := range resolved.ConfModuleNames() {
		walkSourceAccessContainers(resolved.ModuleRoot(name), "", &found)
	}
	slices.SortFunc(found, func(a, b sourceAccessContainer) int {
		if a.path < b.path {
			return -1
		}
		if a.path > b.path {
			return 1
		}
		return 0
	})
	return found
}

// walkSourceAccessContainers is bounded by the finite linked YANG schema tree.
func walkSourceAccessContainers(parent yang.Cursor, prefix string, found *[]sourceAccessContainer) {
	var entry sourceAccessContainer
	entry.path = prefix

	for child := range parent.DataChildren() {
		node := child.Node()
		if isSourceAccessLeafList(node) {
			if node.Name == sourceAccessAllowLeaf {
				entry.hasAllow = true
			}
			if node.Name == sourceAccessDenyLeaf {
				entry.hasDeny = true
			}
		}
		if node.IsList() {
			if node.HasExtension(listenerExtensionName) {
				entry.listeners = append(entry.listeners, node.Name)
			}
		}

		childPath := config.AppendPath(prefix, node.Name)
		if node.IsList() {
			childPath += "[*]"
		}
		walkSourceAccessContainers(child, childPath, found)
	}

	if entry.hasAllow || entry.hasDeny {
		*found = append(*found, entry)
	}
}

// VALIDATES: AC-22 -- every ze:listener service with endpoint leaves carries
// both allow-from and deny-from leaf-lists of policy:address-member on its
// parent container, while WireGuard's flat listen-port list is excluded.
// PREVENTS: a new network listener service shipping without source access lists.
func TestEveryListenerServiceCarriesSourceAccess(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	checked, skippedFlat, missing := missingSourceAccessListenerServices(resolved, schema)
	require.Positive(t, checked, "expected at least one ze:listener server-list service in linked schema")
	require.Positive(t, skippedFlat, "expected WireGuard's flat listen-port list to be skipped")
	require.Empty(t, missing)

	// Prove discrimination: a synthetic ze:listener list with ip and port
	// whose parent container omits source-access must be reported missing.
	probeModule := yangtest.CompilePluginModule(t, "ze-probe-listener-conf.yang", `module ze-probe-listener-conf {
		namespace "urn:ze:probe:listener:conf";
		prefix probelistener;
		import ze-extensions { prefix ze; }
		import ze-types { prefix zt; }
		container probe-service {
			list server {
				key "name";
				ze:listener;
				leaf name { type string; }
				uses zt:listener;
			}
		}
	}`)
	modules := append(yang.RegisteredCompiledModules(), probeModule)
	probeResolved, err := yang.LinkWithBusParticipants(modules, yang.BusParticipantTargets())
	require.NoError(t, err)
	probeSchema, err := config.SchemaOf(probeResolved)
	require.NoError(t, err)

	_, _, probeMissing := missingSourceAccessListenerServices(probeResolved, probeSchema)
	require.Contains(t, probeMissing, "probe-service: missing allow-from leaf-list of policy:address-member")
	require.Contains(t, probeMissing, "probe-service: missing deny-from leaf-list of policy:address-member")
}

// VALIDATES: AC-32 and R-22 -- every service allow-from and deny-from leaf-list
// (outside WireGuard's firewall augment, which holds boot) sits under a
// registered service block that removes the list itself and any ze:listener
// list in the same container at startup.
// PREVENTS: a startup failure on a source access list either stopping the whole
// daemon or dropping only the access list while leaving the listener open.
func TestEveryServiceListSitsUnderABlockHoldingItsListener(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	containers := collectSourceAccessContainers(resolved)
	require.NotEmpty(t, containers, "expected service source-access containers in linked schema")

	checkedServices := 0
	checkedListeners := 0
	sawWireguard := false

	for _, c := range containers {
		if c.path == wireguardListPath {
			sawWireguard = true
			// WireGuard lists are firewall config protected by HoldsBoot and
			// must never be dropped by a startup service block.
			allowPath := config.AppendPath(c.path, sourceAccessAllowLeaf)
			require.False(t, config.ServiceBlockRemoves(allowPath, allowPath),
				"WireGuard source access list %s must not register a startup service block", allowPath)
			continue
		}

		checkedServices++
		require.True(t, c.hasAllow, "%s must declare %s", c.path, sourceAccessAllowLeaf)
		require.True(t, c.hasDeny, "%s must declare %s", c.path, sourceAccessDenyLeaf)

		allowPath := config.AppendPath(c.path, sourceAccessAllowLeaf)
		denyPath := config.AppendPath(c.path, sourceAccessDenyLeaf)

		require.True(t, config.ServiceBlockRemoves(allowPath, allowPath),
			"startup refusal on %s must remove %s", allowPath, allowPath)
		require.True(t, config.ServiceBlockRemoves(denyPath, denyPath),
			"startup refusal on %s must remove %s", denyPath, denyPath)

		for _, listener := range c.listeners {
			checkedListeners++
			listenerPath := config.AppendPath(c.path, listener)
			require.True(t, config.ServiceBlockRemoves(allowPath, listenerPath),
				"startup refusal on %s must also remove listener %s", allowPath, listenerPath)
			require.True(t, config.ServiceBlockRemoves(denyPath, listenerPath),
				"startup refusal on %s must also remove listener %s", denyPath, listenerPath)
		}
	}

	require.Positive(t, checkedServices, "expected at least one non-WireGuard service container")
	require.Positive(t, checkedListeners, "expected at least one container holding a ze:listener list")
	require.True(t, sawWireguard, "expected WireGuard augment in linked schema")

	// Shared-container blocks must remove only the guarded listener children,
	// leaving sibling services in the same container intact (R-22, AC-35).
	require.False(t, config.ServiceBlockRemoves("bus/hub/allow-from", "bus/hub/client"),
		"bus/hub source access refusal must leave bus/hub/client intact")
}
