// Design: docs/architecture/firewall/README.md -- Correlated pair and external set parsing and validation tests

package firewall

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestParseAndValidateExternalGroups validates parsing, lowering into
// firewall.Table/Set/Match, validation refusals, and kernel set prefix
// isolation for external unary policy address-group sources.
//
// VALIDATES: spec-tproxy-intercept-3-composite-and-external-sets AC-1, AC-3, AC-4.
// PREVENTS: prefix collision with pgp_ port groups, SetFlagConstant or
// SetFlagDynamic on external sets, invert yes on external sets, and cross-table
// external set references.
func TestParseAndValidatePairAndExternalGroups(t *testing.T) {
	t.Run("AC-1_external_address_groups_interval_defaults_and_flags", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"bypass-default": map[string]any{
					"external": map[string]any{
						"family": "ipv4",
						"size":   "65536",
					},
				},
				"bypass-exact": map[string]any{
					"external": map[string]any{
						"family":   "ipv6",
						"interval": "false",
						"timeout":  "300",
					},
				},
			},
		})

		// Omitted interval defaults to true (SetFlagInterval).
		tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@bypass-default"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(@bypass-default): %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables(@bypass-default): %v", err)
		}
		s := tables[0].Sets[0]
		if s.Name != "pg4_bypass-default" || s.Type != SetTypeIPv4 {
			t.Fatalf("set = {%q %v}", s.Name, s.Type)
		}
		if s.Flags != SetFlagExternal|SetFlagInterval {
			t.Fatalf("Flags = %v, want SetFlagExternal|SetFlagInterval", s.Flags)
		}
		if s.Size != 65536 || s.Timeout != 0 {
			t.Fatalf("Size=%d Timeout=%d, want 65536, 0", s.Size, s.Timeout)
		}

		// Explicit interval=false omits SetFlagInterval; timeout sets SetFlagTimeout.
		tables, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"destination-address":"@bypass-exact"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(@bypass-exact): %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables(@bypass-exact): %v", err)
		}
		s = tables[0].Sets[0]
		if s.Name != "pg6_bypass-exact" || s.Type != SetTypeIPv6 {
			t.Fatalf("set = {%q %v}", s.Name, s.Type)
		}
		if s.Flags != SetFlagExternal|SetFlagTimeout {
			t.Fatalf("Flags = %v, want SetFlagExternal|SetFlagTimeout", s.Flags)
		}
		if s.Timeout != 300 {
			t.Fatalf("Timeout = %d, want 300", s.Timeout)
		}
	})

	t.Run("AC-3_refusals", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"ext-inv": map[string]any{
					"invert":   "yes",
					"external": map[string]any{"family": "ipv4"},
				},
				"ext-ok": map[string]any{
					"external": map[string]any{"family": "ipv4"},
				},
			},
		})

		// 1. external address-group + invert yes
		_, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@ext-inv"`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "NFT_LOOKUP_F_INV") {
			t.Fatalf("external address-group + invert yes err = %v, want NFT_LOOKUP_F_INV refusal", err)
		}

		// 2. add-to-group targeting external address-group
		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"protocol":"tcp"`, `"add-to-group":{"group":"@ext-ok","field":"source"},"accept":""`), groups)
		if err == nil || !strings.Contains(err.Error(), "instead of dynamic") {
			t.Fatalf("add-to-group targeting external group err = %v", err)
		}

		// 3. external address-group referenced by two firewall tables
		twoTablesAddr := `{"firewall":{"table":{
			"t1":{"family":"inet","chain":{"c1":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"r1":{"when":{"source-address":"@ext-ok"},"then":{"accept":""}}}}}},
			"t2":{"family":"inet","chain":{"c2":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"r2":{"when":{"source-address":"@ext-ok"},"then":{"accept":""}}}}}}
		}}}`
		parsedTwo, err := ParseFirewallConfig(twoTablesAddr, groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(two tables addr): %v", err)
		}
		err = ValidateTables(parsedTwo)
		opErr := requireOperErr(t, err)
		if !strings.Contains(opErr.Error(), "ext-ok") || !strings.Contains(opErr.Error(), "t1") || !strings.Contains(opErr.Error(), "t2") {
			t.Fatalf("two-table external address-group err = %v", err)
		}

		// 4. Set.Validate refuses SetFlagConstant or SetFlagDynamic combined with SetFlagExternal
		badExtConst := Set{
			Name:  "pg4_bad",
			Type:  SetTypeIPv4,
			Flags: SetFlagExternal | SetFlagConstant,
		}
		if err := badExtConst.Validate(); err == nil {
			t.Fatal("SetFlagConstant on SetFlagExternal must fail Validate")
		}
		badDynExt := Set{
			Name:  "pg4_bad",
			Type:  SetTypeIPv4,
			Flags: SetFlagDynamic | SetFlagExternal,
		}
		if err := badDynExt.Validate(); err == nil {
			t.Fatal("SetFlagDynamic | SetFlagExternal must fail Validate")
		}
	})

	t.Run("AC-4_prefix_isolation_vs_pgp_port_groups", func(t *testing.T) {
		portName := GroupSetName(policygroup.KindPort, "", "web")
		v4AddrName := GroupSetName(policygroup.KindAddress, "ipv4", "web")
		v6AddrName := GroupSetName(policygroup.KindAddress, "ipv6", "web")

		if portName != "pgp_web" {
			t.Fatalf("port set name = %q, want pgp_web", portName)
		}
		allNames := map[string]bool{
			portName:   true,
			v4AddrName: true,
			v6AddrName: true,
		}
		if len(allNames) != 3 {
			t.Fatalf("set name collision among %v", allNames)
		}

		// Long group name (> 255 bytes) hashes distinctly per kind and family.
		longName := strings.Repeat("a", 260)
		longPort := GroupSetName(policygroup.KindPort, "", longName)
		longV4Addr := GroupSetName(policygroup.KindAddress, "ipv4", longName)
		longV6Addr := GroupSetName(policygroup.KindAddress, "ipv6", longName)
		if !strings.HasPrefix(longV4Addr, GroupSetPrefixHash) || !strings.HasPrefix(longV6Addr, GroupSetPrefixHash) {
			t.Fatalf("long address names did not hash: %q, %q", longV4Addr, longV6Addr)
		}
		if longPort == longV4Addr || longV4Addr == longV6Addr || longPort == longV6Addr {
			t.Fatalf("long hashed names collided: port=%q v4=%q v6=%q", longPort, longV4Addr, longV6Addr)
		}
	})

	t.Run("external_address_group_error_names_address_group", func(t *testing.T) {
		_, _, err := policygroup.ParsePacketSet("bad-unary-ext", map[string]any{
			"external": map[string]any{"family": "inet"},
		})
		opErr := requireOperErr(t, err)
		if !strings.Contains(opErr.Problem(), "policy address-group bad-unary-ext") {
			t.Errorf("unary Problem = %q, want policy address-group bad-unary-ext", opErr.Problem())
		}
		if !strings.Contains(opErr.Fix(), "policy address-group bad-unary-ext") {
			t.Errorf("unary Fix = %q, want policy address-group bad-unary-ext", opErr.Fix())
		}
	})
}
