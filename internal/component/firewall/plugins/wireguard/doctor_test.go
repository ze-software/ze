// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- WireGuard source-access doctor check tests
// Design: docs/architecture/doctor-and-health-checks.md -- diagnostic codes and readiness checks
// Related: doctor.go -- checkWireguardAccessTable

package wireguard

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: AC-30 -- wireguard-source-access-table reports
// doctor-wireguard-access-missing with a concrete Fix when a configured list's
// table, chain, term, or set is missing from the kernel (or unreadable), is
// silent when the kernel holds all expected pieces, and is silent when no
// WireGuard source list is configured.
// PREVENTS: silent loss of WireGuard filtering rules in the kernel or false
// alarms when no list is configured.
func TestWireguardDoctorCheck(t *testing.T) {
	origRead := readKernelTables
	t.Cleanup(func() { readKernelTables = origRead })

	configuredTree := testTreeWithWireguard(
		map[string]map[string]any{
			"wg0": {
				leafListenPort: "51820",
				leafAllowFrom:  []string{"192.0.2.0/24"},
				leafDenyFrom:   []string{"192.0.2.66"},
			},
		},
		nil,
	)
	expectedTables, err := buildTablesFromTree(configuredTree)
	if err != nil || len(expectedTables) != 1 {
		t.Fatalf("buildTablesFromTree: tables=%d err=%v", len(expectedTables), err)
	}

	t.Run("no list configured reports nothing", func(t *testing.T) {
		noListTree := testTreeWithWireguard(map[string]map[string]any{"wg0": {}}, nil)
		readKernelTables = func() ([]firewall.Table, error) {
			return nil, errors.New("should not read kernel without lists")
		}
		diags := checkWireguardAccessTable(registry.DoctorCheckContext{Tree: noListTree})
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics without lists, got %+v", diags)
		}
	})

	t.Run("present table reports nothing", func(t *testing.T) {
		readKernelTables = func() ([]firewall.Table, error) {
			return expectedTables, nil
		}
		diags := checkWireguardAccessTable(registry.DoctorCheckContext{Tree: configuredTree})
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics when table present, got %+v", diags)
		}
	})

	t.Run("missing table raises doctor-wireguard-access-missing with Fix", func(t *testing.T) {
		readKernelTables = func() ([]firewall.Table, error) {
			return nil, nil
		}
		diags := checkWireguardAccessTable(registry.DoctorCheckContext{Tree: configuredTree})
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic, got %+v", diags)
		}
		if diags[0].Code != doctorWireguardAccessMissingCode {
			t.Errorf("code = %q, want %q", diags[0].Code, doctorWireguardAccessMissingCode)
		}
		if !strings.Contains(diags[0].Message, tableName) {
			t.Errorf("message %q does not name %q", diags[0].Message, tableName)
		}
		if diags[0].Fix == "" {
			t.Errorf("diagnostic missing concrete Fix")
		}
	})

	t.Run("missing term and set named in diagnostic", func(t *testing.T) {
		partial := expectedTables[0]
		partial.Chains = []firewall.Chain{{
			Name:  inputChainName,
			Terms: partial.Chains[0].Terms[:1], // drops allow + default_drop terms
		}}
		partial.Sets = partial.Sets[:1] // drops allow_v4 set

		readKernelTables = func() ([]firewall.Table, error) {
			return []firewall.Table{partial}, nil
		}
		diags := checkWireguardAccessTable(registry.DoctorCheckContext{Tree: configuredTree})
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic, got %+v", diags)
		}
		if diags[0].Code != doctorWireguardAccessMissingCode {
			t.Errorf("code = %q, want %q", diags[0].Code, doctorWireguardAccessMissingCode)
		}
		if !strings.Contains(diags[0].Message, "wg_wg0_default_drop") {
			t.Errorf("message %q does not name missing term", diags[0].Message)
		}
		if !strings.Contains(diags[0].Message, "wg_wg0_allow_v4") {
			t.Errorf("message %q does not name missing set", diags[0].Message)
		}
		if diags[0].Fix == "" {
			t.Errorf("diagnostic missing concrete Fix")
		}
	})

	t.Run("unreadable kernel backend raises doctor-wireguard-access-missing with Fix", func(t *testing.T) {
		readKernelTables = func() ([]firewall.Table, error) {
			return nil, errNoFirewallBackend
		}
		diags := checkWireguardAccessTable(registry.DoctorCheckContext{Tree: configuredTree})
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic, got %+v", diags)
		}
		if diags[0].Code != doctorWireguardAccessMissingCode {
			t.Errorf("code = %q, want %q", diags[0].Code, doctorWireguardAccessMissingCode)
		}
		if diags[0].Fix == "" {
			t.Errorf("diagnostic missing concrete Fix")
		}
	})
}
