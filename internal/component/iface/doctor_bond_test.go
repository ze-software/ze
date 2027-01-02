// Design: docs/architecture/doctor-and-health-checks.md -- runtime health check for configured bond interfaces
// Related: doctor_bond.go -- checkBondInterfaces and bondDoctorCheck under test
// Related: doctor_codes.go -- codeDoctorIfaceBondDegraded metadata

package iface

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func bondTree(leaves map[string]string, members []string, backend string) *config.Tree {
	tree := config.NewTree()
	ifaceBlock := tree.GetOrCreateContainer(configRootInterface)
	if backend != "" {
		ifaceBlock.Set("backend", backend)
	}
	entry := config.NewTree()
	for k, v := range leaves {
		entry.Set(k, v)
	}
	if len(members) > 0 {
		entry.SetSlice("member", members)
	}
	ifaceBlock.AddListEntry(TypeBond, "bond0", entry)
	return tree
}

func withNilBackend(t *testing.T) {
	t.Helper()
	backendsMu.Lock()
	prev := loadActiveBackend()
	storeActiveBackendLocked(nil, "")
	backendsMu.Unlock()
	t.Cleanup(func() {
		backendsMu.Lock()
		storeExactActiveBackendLocked(prev)
		backendsMu.Unlock()
	})
}

// TestBondDoctorDegraded checks registration and runtime diagnostics for
// doctor-iface-bond-degraded across healthy 802.3ad, min-links breach,
// carrier-up non-collecting member (AC-14), missing bond, static active-backup,
// disabled bond, and missing/VPP backend skips.
//
// VALIDATES: spec-iface-bond-lacp Phase 4 doctor check and AC-14 observability.
// PREVENTS: silent degraded bonds or false warnings on healthy bonds/standby links.
func TestBondDoctorDegraded(t *testing.T) {
	t.Run("registered check and code metadata", func(t *testing.T) {
		foundCheck := false
		for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
			if check.Name == "iface-bond" {
				foundCheck = true
				if check.Order != 135 {
					t.Errorf("Order = %d, want 135", check.Order)
				}
				if !slices.Contains(check.Codes, codeDoctorIfaceBondDegraded) {
					t.Errorf("Codes = %v, want %s", check.Codes, codeDoctorIfaceBondDegraded)
				}
			}
		}
		if !foundCheck {
			t.Fatal("runtime doctor check iface-bond is not registered")
		}
		meta := diagnostic.Lookup(codeDoctorIfaceBondDegraded)
		if meta == nil {
			t.Fatalf("diagnostic code %s is not registered", codeDoctorIfaceBondDegraded)
		}
		if meta.Title == "" || meta.Description == "" || len(meta.Examples) == 0 {
			t.Fatalf("incomplete metadata for %s: %+v", codeDoctorIfaceBondDegraded, meta)
		}
	})

	t.Run("healthy 802.3ad bond emits no diagnostics", func(t *testing.T) {
		_, cleanup := withStubBackend(t, []InterfaceInfo{
			{
				Name:  "bond0",
				Type:  TypeBond,
				State: LinkStateUp,
				Bond: &BondInfo{
					Mode: "802.3ad",
					Members: []BondMemberInfo{
						{Name: "eth0", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,timeout,aggregation,sync,collecting,distributing"},
						{Name: "eth1", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,timeout,aggregation,sync,collecting,distributing"},
					},
				},
			},
		})
		defer cleanup()

		tree := bondTree(map[string]string{"mode": "802.3ad", "min-links": "2"}, []string{"eth0", "eth1"}, "kernel")
		diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 0 {
			t.Fatalf("expected 0 diagnostics, got %+v", diags)
		}
	})

	t.Run("members that could not be read are not counted as inactive", func(t *testing.T) {
		_, cleanup := withStubBackend(t, []InterfaceInfo{{
			Name: "bond0", Type: TypeBond, State: LinkStateUp,
			Bond: &BondInfo{Mode: "802.3ad", MembersUnread: true},
		}})
		defer cleanup()

		tree := bondTree(map[string]string{"mode": "802.3ad"}, []string{"eth0", "eth1"}, "kernel")
		diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 0 {
			t.Fatalf("expected 0 diagnostics, got %+v", diags)
		}
	})

	t.Run("min-links breach and non-collecting carrier-up member emit warning", func(t *testing.T) {
		_, cleanup := withStubBackend(t, []InterfaceInfo{
			{
				Name:  "bond0",
				Type:  TypeBond,
				State: LinkStateDown,
				Bond: &BondInfo{
					Mode: "802.3ad",
					Members: []BondMemberInfo{
						{Name: "eth0", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,aggregation,sync,collecting,distributing"},
						{Name: "eth1", State: "backup", MIIStatus: LinkStateUp, ActorState: "activity,aggregation,defaulted"},
					},
				},
			},
		})
		defer cleanup()

		tree := bondTree(map[string]string{"mode": "802.3ad", "min-links": "2"}, []string{"eth0", "eth1"}, "kernel")
		diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic, got %+v", diags)
		}
		d := diags[0]
		if d.Code != codeDoctorIfaceBondDegraded || d.Severity != diagnostic.SeverityWarning {
			t.Fatalf("unexpected diag code/severity: %+v", d)
		}
		for _, want := range []string{"bond0", "min-links 2", "eth1", "1/2", "ze show interface bond0"} {
			if !strings.Contains(d.Message, want) {
				t.Errorf("message %q missing %q", d.Message, want)
			}
		}
	})

	t.Run("missing bond emits warning", func(t *testing.T) {
		_, cleanup := withStubBackend(t, []InterfaceInfo{{Name: "eth0", State: LinkStateUp}})
		defer cleanup()

		tree := bondTree(map[string]string{"mode": "802.3ad"}, []string{"eth0", "eth1"}, "kernel")
		diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic, got %+v", diags)
		}
		if !strings.Contains(diags[0].Message, "missing") || !strings.Contains(diags[0].Message, "0/2") {
			t.Errorf("unexpected missing bond message: %q", diags[0].Message)
		}
	})

	t.Run("static active-backup healthy pair vs both down", func(t *testing.T) {
		stub, cleanup := withStubBackend(t, []InterfaceInfo{
			{
				Name:  "bond0",
				Type:  TypeBond,
				State: LinkStateUp,
				Bond: &BondInfo{
					Mode: "active-backup",
					Members: []BondMemberInfo{
						{Name: "eth0", State: "active", MIIStatus: LinkStateUp},
						{Name: "eth1", State: "backup", MIIStatus: LinkStateUp},
					},
				},
			},
		})
		defer cleanup()

		tree := bondTree(map[string]string{"mode": "active-backup"}, []string{"eth0", "eth1"}, "kernel")
		if diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("healthy active-backup pair produced diagnostics: %+v", diags)
		}

		backendsMu.Lock()
		stub.interfaces = []InterfaceInfo{
			{
				Name:  "bond0",
				Type:  TypeBond,
				State: LinkStateDown,
				Bond: &BondInfo{
					Mode: "active-backup",
					Members: []BondMemberInfo{
						{Name: "eth0", State: "backup", MIIStatus: LinkStateDown},
						{Name: "eth1", State: "backup", MIIStatus: LinkStateDown},
					},
				},
			},
		}
		backendsMu.Unlock()

		diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic when both links down, got %+v", diags)
		}
		if !strings.Contains(diags[0].Message, "0/2") || !strings.Contains(diags[0].Message, "operstate down") {
			t.Errorf("unexpected active-backup down message: %q", diags[0].Message)
		}
	})

	t.Run("disabled bond is skipped", func(t *testing.T) {
		_, cleanup := withStubBackend(t, nil)
		defer cleanup()

		tree := bondTree(map[string]string{"disable": "true"}, []string{"eth0"}, "kernel")
		if diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("disabled bond produced diagnostics: %+v", diags)
		}
	})

	t.Run("missing backend or VPP without backend skips cleanly", func(t *testing.T) {
		withNilBackend(t)

		kernelTree := bondTree(map[string]string{"mode": "802.3ad"}, []string{"eth0"}, "kernel")
		if diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: kernelTree}); len(diags) != 0 {
			t.Fatalf("missing backend produced diagnostics: %+v", diags)
		}
		vppTree := bondTree(map[string]string{"mode": "802.3ad"}, []string{"eth0"}, vppBackendName)
		if diags := checkBondInterfaces(diagnostic.DoctorCheckContext{Tree: vppTree}); len(diags) != 0 {
			t.Fatalf("VPP without backend produced diagnostics: %+v", diags)
		}
	})
}
