// Design: docs/architecture/doctor-and-health-checks.md -- bgp-gr-forwarding-state-always
// Related: doctor_forwarding_always.go -- checkForwardingAlways

package gr

import (
	"maps"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
)

// registerTestPlanes replaces the registered plugins by a FIB writer that declares
// ipv4/unicast, one that declares no family, one that declares ipv4/unicast and
// keeps nothing over a restart (test-lossy-writer), a route producer that owns no
// writer, and the selector of the data plane.
func registerTestPlanes(t *testing.T) {
	t.Helper()
	// The schema is read from the real plugins, before the test ones replace them.
	_, err := config.YANGSchema()
	require.NoError(t, err)
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	planes := []registry.Registration{
		{
			Name: "test-writer", ConfigRoots: []string{"plane"}, ProgramsFIB: true, DataPlane: "kernel",
			ForwardingStateFamilies: []family.Family{family.IPv4Unicast},
			PreservesForwardingState: func(tree map[string]any) bool {
				plane, _ := tree["plane"].(map[string]any)
				return plane["flush"] != "true"
			},
		},
		{Name: "test-silent-writer", ConfigRoots: []string{"silent-plane"}, ProgramsFIB: true},
		{
			Name: "test-lossy-writer", ConfigRoots: []string{"lossy-plane"}, ProgramsFIB: true,
			ForwardingStateFamilies: []family.Family{family.IPv4Unicast},
		},
		{Name: "test-producer", ConfigRoots: []string{"producer"}, NeedsDataPlane: true},
		{
			Name: "test-interface", ConfigRoots: []string{"interface"},
			DataPlaneSelector: &registry.DataPlaneSelector{
				LeafPath: "/interface/backend", Roots: []string{"interface"}, SelectsDataPlane: true,
				RegisteredBackends: func() []string { return []string{"kernel"} },
			},
		},
	}
	for i := range planes {
		planes[i].Description = "test plugin"
		planes[i].RunEngine = func(net.Conn) int { return 0 }
		planes[i].CLIHandler = func([]string) int { return 0 }
		require.NoError(t, registry.Register(planes[i]))
	}
}

// reflectorTree is a route reflector whose group has forwarding-state-always for
// one family, beside the named blocks.
func reflectorTree(t *testing.T, always string, blocks map[string]any) *config.Tree {
	t.Helper()
	both := map[string]any{"ipv4/unicast": map[string]any{}, "ipv6/unicast": map[string]any{}}
	peer := func(address string) map[string]any {
		return map[string]any{
			"connection": map[string]any{"remote": map[string]any{"ip": address}, "local": map[string]any{"ip": "192.0.2.1"}},
			"session":    map[string]any{"asn": map[string]any{"remote": "65000"}},
		}
	}
	tree := map[string]any{
		"interface": map[string]any{"backend": "kernel"},
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
			"group": map[string]any{"clients": map[string]any{
				"session": map[string]any{
					"family": both,
					"capability": map[string]any{"graceful-restart": map[string]any{
						"short-lived": map[string]any{"restart-time": "120"}, "forwarding-state-always": always,
					}},
				},
				"peer": map[string]any{"one": peer("192.0.2.10"), "two": peer("192.0.2.11")},
			}},
		},
	}
	maps.Copy(tree, blocks)
	built, err := config.TreeFromPluginMap(tree)
	require.NoError(t, err)
	return built
}

// Goal: `ze doctor` warns about the setting exactly on a router that forwards for
// the family, and says what to do on each kind of router.
// Method: one configuration for each way a FIB writer runs or does not, over a test
// writer and a test producer.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (e). RFC 9494 Section 5
// wants the bit set "scrupulously" where lost state can cause a loop.
// PREVENTS: a silent doctor on a router whose writer Ze loaded by itself, or that
// flushes at the stop, and a warning on a route reflector that forwards nothing.
func TestDoctorForwardingStateAlwaysOnForwardingRouter(t *testing.T) {
	registerTestPlanes(t)
	block := map[string]any{}
	withhold := func(protocols any) map[string]any { return map[string]any{"fib-withhold": protocols} }
	for _, tc := range []struct {
		name   string
		always string
		blocks map[string]any
		warns  bool
	}{
		{"e1 writer chosen", "ipv4/unicast", map[string]any{"plane": block}, true},
		{"e1 writer that flushes", "ipv4/unicast", map[string]any{"plane": map[string]any{"flush": "true"}}, true},
		{"e2 writer added for a producer", "ipv4/unicast", map[string]any{"producer": block}, true},
		{"e3 another writer chosen", "ipv4/unicast", map[string]any{"producer": block, "silent-plane": block}, false},
		{"e4 bgp withheld", "ipv4/unicast", map[string]any{"producer": block, "rib": withhold("bgp")}, false},
		{"e4 bgp withheld among others", "ipv4/unicast", map[string]any{"plane": block, "rib": withhold([]string{"static", "bgp"})}, false},
		{"another protocol withheld", "ipv4/unicast", map[string]any{"plane": block, "rib": withhold("static")}, true},
		{"e5 BGP alone", "ipv4/unicast", nil, false},
		{"the writer declares another family", "ipv6/unicast", map[string]any{"plane": block}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			findings := checkForwardingAlways(registry.DoctorCheckContext{Tree: reflectorTree(t, tc.always, tc.blocks)})
			if !tc.warns {
				assert.Empty(t, findings)
				return
			}
			require.Len(t, findings, 1)
			assert.Equal(t, codeDoctorBGPGRForwardingAlways, findings[0].Code)
			assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
			assert.Equal(t, "ze show diagnostic "+codeDoctorBGPGRForwardingAlways, findings[0].Fix)
			for _, part := range []string{
				"peer one ipv4/unicast; peer two ipv4/unicast",
				"test-writer",
				"\ndelete bgp group clients session capability graceful-restart forwarding-state-always ipv4/unicast\n",
				"write fib { dummy { } }",
				"write rib { fib-withhold [ bgp ] }",
			} {
				assert.Contains(t, findings[0].Message, part)
			}
		})
	}
}

// Goal: the warning follows where the routes go, and not what a writer does at a stop.
// Method: a writer that programs the family and keeps nothing, as fib-vpp, and a
// family that shares the forwarding table of unicast. The same family without a
// writer for its table is the control.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (e), for a VPP router and
// for labeled unicast (RFC 8277).
// PREVENTS: a silent doctor on a router that forwards through VPP, or that forwards
// labeled routes, and a command that cannot be pasted.
func TestDoctorForwardingStateAlwaysFollowsTheForwardingTable(t *testing.T) {
	registerTestPlanes(t)
	block := map[string]any{}
	require.False(t, registry.ForwardingStatePreserved(map[string]any{"lossy-plane": block}, []string{"test-lossy-writer"}),
		"the writer keeps nothing, so ze never sets the bit for it")
	for _, tc := range []struct {
		name, always, plane, writer string
	}{
		{"a writer that keeps nothing over a restart", "ipv4/unicast", "lossy-plane", "test-lossy-writer"},
		{"labeled unicast", "ipv4/mpls-label", "plane", "test-writer"},
		{"labeled unicast of the other family", "ipv6/mpls-label", "plane", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, known := family.LookupFamily(tc.always)
			require.True(t, known, "the check skips a family that this process does not know")
			tree := reflectorTree(t, tc.always, map[string]any{tc.plane: block})
			findings := checkForwardingAlways(registry.DoctorCheckContext{Tree: tree})
			if tc.writer == "" {
				assert.Empty(t, findings)
				return
			}
			require.Len(t, findings, 1)
			assert.Equal(t, codeDoctorBGPGRForwardingAlways, findings[0].Code)
			assert.Contains(t, findings[0].Message, "peer one "+tc.always+"; peer two "+tc.always)
			assert.Contains(t, findings[0].Message, tc.writer+" writes routes of that address family to a forwarding table")
			assert.Contains(t, strings.Split(findings[0].Message, "\n"),
				"delete bgp group clients session capability graceful-restart forwarding-state-always "+tc.always,
				"the command stands alone on its line")
		})
	}
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (e), the wiring of the check.
// PREVENTS: a check that no doctor runs, or a code `ze show diagnostic` cannot explain.
func TestDoctorForwardingStateAlwaysIsRegistered(t *testing.T) {
	require.NotNil(t, diagnostic.Lookup(codeDoctorBGPGRForwardingAlways))
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != "bgp-gr-forwarding-state-always" {
			continue
		}
		assert.Equal(t, grPluginName, check.PluginName)
		assert.Equal(t, []string{codeDoctorBGPGRForwardingAlways}, check.Codes)
		return
	}
	t.Fatal("bgp-gr registers no bgp-gr-forwarding-state-always check")
}
