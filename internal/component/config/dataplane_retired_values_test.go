// Design: docs/architecture/core-design.md -- N-1 selector value rename refusal proof
// Related: dataplane_verdict.go -- unknownBackendFinding and coveredByUnmetConfigNeed

package config

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	retiredInterfaceStatement = "backend netlink;"
	retiredFirewallStatement  = "backend nft;"
	retiredTrafficStatement   = "backend tc;"

	retiredInterfaceDiagnostic = `interface backend "netlink"`
	retiredFirewallDiagnostic  = `firewall backend "nft"`
	retiredTrafficDiagnostic   = `traffic control backend "tc"`
)

// TestDataPlaneVerdictRefusesOldSelectorValues proves AC-19 and U-4:
// interface backend netlink, firewall backend nft, and traffic control backend
// tc are each refused and joined in one answer, with each refusal naming its
// registered backends and ending with `set <selector> kernel` read from the
// schema default; a value covered by an unmet ConfigNeed (vpp in a build
// without ze_vpp) is left to refuseAbsentOptionalProviders instead.
//
// VALIDATES: AC-19 refusal of retired selector values from the generic
// unknown-backend rule, and U-4 preservation of ConfigNeed build-tag refusals.
// PREVENTS: retired selector names being accepted, losing their schema-derived
// fix line, or shadowing ConfigNeed build-tag refusals.
func TestDataPlaneVerdictRefusesOldSelectorValues(t *testing.T) {
	isolateRegistry(t)
	registerTestSelectors(t, []string{"kernel", "vpp"}, []string{"kernel", "vpp"}, []string{"kernel", "vpp"})

	schema := buildVerdictTestSchema("kernel", "kernel", "kernel")
	tree := mustParseWithSchema(t, schema, `
interface { `+retiredInterfaceStatement+` }
firewall { `+retiredFirewallStatement+` }
traffic { control { `+retiredTrafficStatement+` } }
`)

	refusal := refuseDataPlaneMismatches(tree, schema, nil)
	if refusal == nil {
		t.Fatal("refuseDataPlaneMismatches = nil, want joined refusal for all three selectors")
	}

	msg := refusal.Error()
	wantBlocks := []string{
		retiredInterfaceDiagnostic + " names no backend this build registers\nthe backends are kernel, vpp\nfix: set interface backend kernel",
		retiredFirewallDiagnostic + " names no backend this build registers\nthe backends are kernel, vpp\nfix: set firewall backend kernel",
		retiredTrafficDiagnostic + " names no backend this build registers\nthe backends are kernel, vpp\nfix: set traffic control backend kernel",
	}
	for _, want := range wantBlocks {
		if !strings.Contains(msg, want) {
			t.Errorf("joined refusal missing expected block:\nwant:\n%s\ngot:\n%s", want, msg)
		}
	}

	// U-4: in a build without ze_vpp, a ConfigNeed covers `interface backend vpp`
	// so the verdict leaves it to refuseAbsentOptionalProviders, while still
	// refusing an unknown retired value (`netlink`).
	isolateRegistry(t)
	if err := registry.Register(registry.Registration{
		Name:                 "interface",
		Description:          "test interface selector without vpp",
		ConfigRoots:          []string{"interface"},
		OptionalDependencies: []string{"vpp"},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{"interface", "backend"},
			Value:     "vpp",
			Providers: []string{"vpp"},
		}},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           "/interface/backend",
			Roots:              []string{"interface"},
			SelectsDataPlane:   true,
			RegisteredBackends: func() []string { return []string{"kernel"} },
		},
		RunEngine:  func(net.Conn) int { return 0 },
		CLIHandler: func([]string) int { return 0 },
	}); err != nil {
		t.Fatalf("register interface without vpp: %v", err)
	}

	vppTree := mustParseWithSchema(t, schema, `interface { backend vpp; }`)
	if findings := evaluateDataPlaneVerdict(vppTree, schema, nil); len(findings) != 0 {
		t.Errorf("value covered by unmet ConfigNeed produced verdict findings: %+v, want none", findings)
	}

	netlinkTree := mustParseWithSchema(t, schema, `interface { `+retiredInterfaceStatement+` }`)
	netlinkRefusal := refuseDataPlaneMismatches(netlinkTree, schema, nil)
	if netlinkRefusal == nil {
		t.Fatal("netlinkTree refused nothing in kernel-only build, want AC-19 refusal")
	}
	if !strings.Contains(netlinkRefusal.Error(), "fix: set interface backend kernel") {
		t.Errorf("netlinkTree refusal missing schema-derived fix:\n%s", netlinkRefusal)
	}
}

// TestUnknownBackendFixNamesOnlyARegisteredBackend proves the fix line of the
// unknown-backend refusal never suggests the value it refuses. The schema
// default of interface backend is kernel, and each build below omits it, so
// the config that never writes the selector is refused for the default
// itself.
//
// VALIDATES: unknownBackendFix suggests the first registered backend in name
// order when the schema default is not registered, and names
// `ze show plugin list` with no `set` when no backend is registered at all.
// PREVENTS: the circular `interface backend "kernel" names no backend this
// build registers ... fix: set interface backend kernel` in any build that
// omits the default backend.
func TestUnknownBackendFixNamesOnlyARegisteredBackend(t *testing.T) {
	const refused = `interface backend "kernel" names no backend this build registers`
	cases := []struct {
		name     string
		backends []string
		why      string
		fix      string
	}{
		{
			name: "no backend registered",
			why:  "no backend is registered for interface backend in this build",
			fix:  "ze show plugin list",
		},
		{
			name:     "only vpp registered",
			backends: []string{"vpp"},
			why:      "the backends are vpp",
			fix:      "set interface backend vpp",
		},
		{
			name:     "first registered backend in name order",
			backends: []string{"vpp", "dpdk"},
			why:      "the backends are dpdk, vpp",
			fix:      "set interface backend dpdk",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateRegistry(t)
			registerTestSelectors(t, tc.backends, nil, nil)
			schema := buildVerdictTestSchema("kernel", "kernel", "kernel")

			refusal := refuseDataPlaneMismatches(NewTree(), schema, nil)
			if refusal == nil {
				t.Fatal("refuseDataPlaneMismatches = nil, want the unknown-backend refusal for the kernel default")
			}
			want := refused + "\n" + tc.why + "\nfix: " + tc.fix
			if !strings.Contains(refusal.Error(), want) {
				t.Errorf("refusal block:\nwant:\n%s\ngot:\n%s", want, refusal)
			}
			opErr, isOperErr := errors.AsType[*opererr.Error](refusal)
			if !isOperErr {
				t.Fatalf("refusal type = %T, want *opererr.Error", refusal)
			}
			if opErr.Fix() != tc.fix {
				t.Errorf("Fix() = %q, want %q", opErr.Fix(), tc.fix)
			}
			if strings.Contains(opErr.Fix(), "kernel") {
				t.Errorf("Fix() = %q suggests the refused value kernel", opErr.Fix())
			}
		})
	}
}
