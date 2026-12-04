// Design: docs/architecture/core-design.md -- BGP policy statement config validation and doctor check tests
// Related: statement_checks.go -- checkImportStatementNextHop, checkExportStatementMEDDelete, validateStatementImportASPathPrepend, doctorCheckBGPStatementMEDExport
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 MED deletion import-only
// RFC: standards/rfc/short/rfc7705.md -- Section 3.3 No Prepend Inbound conflicts with active import as-path-prepend
// RFC: standards/rfc/short/rfc7947.md -- Section 2.2.2.1 RS client import as-path-prepend refusal

package bgpconfig

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestStatementAttachmentAndDirectionChecks proves PeersFromConfigTree enforces
// direction-specific and peer-specific statement restrictions at config load.
//
// VALIDATES: AC-10 import refusal of set next-hop self|unchanged|auto, export
// refusal of del med (RFC 4271 §5.1.4), and import refusal of as-path-prepend
// for no-prepend and rs-client peers (RFC 7947 §2.2.2.1).
// PREVENTS: Mis-attached BGP statements reaching the reactor at runtime.
func TestStatementAttachmentAndDirectionChecks(t *testing.T) {
	t.Run("import_refuses_egress_only_next_hop_modes", func(t *testing.T) {
		for _, mode := range []string{"self", "unchanged", "auto"} {
			t.Run(mode, func(t *testing.T) {
				cfg := `
policy {
	statement BAD-NH {
		rule r1 {
			set { next-hop ` + mode + `; }
			action continue;
		}
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer p1 {
		connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
		session { asn { remote 65001; } }
		filter {
			import { filters [ BAD-NH ]; final accept; }
			export { final accept; }
		}
	}
}
`
				tree := parsedTree(t, cfg)
				_, err := PeersFromConfigTree(tree)
				require.Error(t, err)
				require.Contains(t, err.Error(), "egress-only")
				require.Contains(t, err.Error(), mode)
			})
		}
	})

	t.Run("import_allows_explicit_next_hop", func(t *testing.T) {
		cfg := `
policy {
	statement RTBH-IN {
		rule v4 {
			set { next-hop 192.0.2.1; }
			action accept;
		}
		rule v6 {
			set { next-hop 2001:db8::1; }
			action accept;
		}
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer p1 {
		connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
		session { asn { remote 65001; } }
		filter {
			import { filters [ RTBH-IN ]; final accept; }
			export { final accept; }
		}
	}
}
`
		tree := parsedTree(t, cfg)
		peers, err := PeersFromConfigTree(tree)
		require.NoError(t, err)
		require.Len(t, peers, 1)
	})

	t.Run("export_refuses_del_med_import_allows_it", func(t *testing.T) {
		exportCfg := `
policy {
	statement STRIP-MED {
		rule r1 {
			del { med; }
			action continue;
		}
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer p1 {
		connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
		session { asn { remote 65001; } }
		filter {
			import { final accept; }
			export { filters [ STRIP-MED ]; final accept; }
		}
	}
}
`
		_, err := PeersFromConfigTree(parsedTree(t, exportCfg))
		require.Error(t, err)
		require.Contains(t, err.Error(), "RFC 4271 Section 5.1.4")

		importCfg := strings.Replace(exportCfg,
			"import { final accept; }\n\t\t\texport { filters [ STRIP-MED ]; final accept; }",
			"import { filters [ STRIP-MED ]; final accept; }\n\t\t\texport { final accept; }", 1)
		peers, err := PeersFromConfigTree(parsedTree(t, importCfg))
		require.NoError(t, err)
		require.Len(t, peers, 1)
	})

	t.Run("import_refuses_as_path_prepend_on_no_prepend_peer", func(t *testing.T) {
		cfg := `
policy {
	statement PREPEND-IN {
		rule r1 {
			set { as-path-prepend 2; }
			action continue;
		}
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer p1 {
		connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
		session {
			asn { local 65010; remote 65001; local-options [ no-prepend ]; }
		}
		filter {
			import { filters [ PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}
`
		_, err := PeersFromConfigTree(parsedTree(t, cfg))
		require.Error(t, err)
		require.Contains(t, err.Error(), "no-prepend")
		require.Contains(t, err.Error(), "as-path-prepend")
		require.Contains(t, err.Error(), "PREPEND-IN")
	})

	t.Run("import_refuses_as_path_prepend_on_rs_client_peer", func(t *testing.T) {
		cfg := `
policy {
	statement PREPEND-IN {
		rule r1 {
			set { as-path-prepend 2; }
			action continue;
		}
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer p1 {
		connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
		session { asn { remote 65001; } }
		filter {
			import { filters [ PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}
`
		tree := parsedTree(t, cfg)
		peers, err := PeersFromConfigTree(tree.Clone())
		require.NoError(t, err)
		require.Len(t, peers, 1)

		// Simulate an rs-client peer (whose YANG leaf is added by bgp-rs plugin).
		peers[0].RSClient = true
		schema, err := config.YANGSchema()
		require.NoError(t, err)
		reg, err := policyRegistryOf(tree, schema)
		require.NoError(t, err)
		err = validateStatementImportASPathPrepend(peers, reg)
		require.Error(t, err)
		require.Contains(t, err.Error(), "RFC 7947 Section 2.2.2.1")
		require.Contains(t, err.Error(), "PREPEND-IN")
	})
}

// TestDoctorCheckBGPStatementMEDExport verifies that ze doctor reports
// doctor-bgp-modify-med-ignored when any BGP export chain (global, group, or
// peer) references a policy statement carrying del { med; }.
//
// VALIDATES: Statement export del { med; } coverage under
// doctor-bgp-modify-med-ignored with exact delete fix commands.
// PREVENTS: Losing doctor-bgp-modify-med-ignored coverage when migrating from
// policy modify to policy statement.
func TestDoctorCheckBGPStatementMEDExport(t *testing.T) {
	cfg := `
policy {
	statement STRIP-MED {
		rule strip {
			del { med; }
			action continue;
		}
	}
	statement SET-MED {
		rule setmed {
			set { med 100; }
			action continue;
		}
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	filter {
		export { filters [ statement:STRIP-MED SET-MED ]; final accept; }
	}
	group peers {
		filter {
			export { filters [ STRIP-MED ]; final accept; }
		}
		peer p1 {
			connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
			session { asn { remote 65001; } }
			filter {
				export { filters [ STRIP-MED ]; final accept; }
			}
		}
	}
	peer p2 {
		connection { remote { ip 10.0.0.3; } local { ip 10.0.0.2; } }
		session { asn { remote 65002; } }
		filter {
			import { filters [ STRIP-MED ]; final accept; }
			export { filters [ SET-MED ]; final accept; }
		}
	}
}
`
	tree := parsedTree(t, cfg)
	diags := doctorCheckBGPStatementMEDExport(diagnosticContext(tree))
	require.Len(t, diags, 3)

	wantChains := []string{"bgp export", "group peers export", "peer p1 (group peers) export"}
	for i, d := range diags {
		require.Equal(t, codeDoctorBGPModifyMEDIgnored, d.Code)
		require.Equal(t, diagnostic.SeverityWarning, d.Severity)
		require.Contains(t, d.Message, "STRIP-MED")
		require.Contains(t, d.Message, "strip")
		require.Contains(t, d.Message, wantChains[i])
		require.Contains(t, d.Message, "RFC 4271 Section 5.1.4")
		require.Equal(t, "delete policy statement STRIP-MED rule strip del med", d.Fix)
	}
}

// assertNoPrependStatementRefusal verifies that err is a structured opererr
// refusal naming the offending peer or dynamic group, statement name,
// as-path-prepend, local-options no-prepend, contradiction reason, and removal
// fix on the last line.
func assertNoPrependStatementRefusal(t *testing.T, err error, wantTarget, wantStmt string) {
	t.Helper()
	require.Error(t, err, "expected refusal for %s / %s", wantTarget, wantStmt)
	opErr, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not *opererr.Error: %T (%v)", err, err)

	msg := err.Error()
	for _, want := range []string{wantTarget, wantStmt, statementASPathPrependLeaf, "local-options no-prepend"} {
		require.Contains(t, msg, want)
	}
	lines := strings.Split(strings.TrimSpace(msg), "\n")
	lastLine := lines[len(lines)-1]
	require.True(t, strings.HasPrefix(lastLine, "fix: "), "last line must start with \"fix: \", got %q\nfull error:\n%s", lastLine, msg)
	require.Contains(t, opErr.Why(), "contradict")
	require.Contains(t, opErr.Fix(), "remove")
}

// TestNoPrependRefusesInboundStatementASPathPrepend proves RFC 7705 Section 3.3
// no-prepend refusal across standalone peers, group-inherited local-options and
// import chains, global import chains, qualified statement: refs, multi-option
// local-options, and dynamic-group templates, along with permitted counter-cases.
//
// VALIDATES: PeersFromConfigTree refuses any active import policy statement
// carrying set { as-path-prepend } on any peer or dynamic-group template whose
// effective session > asn > local-options contains no-prepend, returning a
// structured *opererr.Error naming peer/group, statement, as-path-prepend,
// local-options no-prepend, contradiction reason, and removal fix on the last
// line; and permits replace-as alone, absent local-options, peer override
// replacing group no-prepend with replace-as, export-only prepend on a
// no-prepend peer, inactive: import refs, and non-prepend statements.
// PREVENTS: Contradictory no-prepend and import as-path-prepend settings
// loading silently across static peers, inherited groups, or dynamic templates.
func TestNoPrependRefusesInboundStatementASPathPrepend(t *testing.T) {
	const (
		prependStmtName = "PREPEND-IN"
		policyBlock     = `
policy {
	statement PREPEND-IN {
		rule r1 {
			set { as-path-prepend 1; }
			action continue;
		}
	}
	statement LP-ONLY {
		rule r1 {
			set { local-preference 200; }
			action continue;
		}
	}
}
`
	)

	refusedCases := []struct {
		name       string
		cfg        string
		wantTarget string
	}{
		{
			name: "standalone_peer_bare_ref",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer cust-a {
		connection { remote { ip 192.0.2.1; } local { ip 10.0.0.2; } }
		session { asn { local 65010; remote 65001; local-options [ no-prepend ]; } }
		filter {
			import { filters [ PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}`,
			wantTarget: "peer cust-a",
		},
		{
			name: "standalone_peer_multi_option_statement_prefix",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer cust-b {
		connection { remote { ip 192.0.2.2; } local { ip 10.0.0.2; } }
		session { asn { local 65010; remote 65002; local-options [ no-prepend replace-as ]; } }
		filter {
			import { filters [ statement:PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}`,
			wantTarget: "peer cust-b",
		},
		{
			name: "grouped_peer_inherited_no_prepend_group_import",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group legacy-as {
		session { asn { local 65010; local-options [ no-prepend ]; } }
		filter {
			import { filters [ statement:PREPEND-IN ]; final accept; }
			export { final accept; }
		}
		peer member-a {
			connection { remote { ip 192.0.2.10; } local { ip 10.0.0.2; } }
			session { asn { remote 65011; } }
		}
	}
}`,
			wantTarget: "peer member-a",
		},
		{
			name: "grouped_peer_inherited_no_prepend_global_import",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	filter {
		import { filters [ PREPEND-IN ]; final accept; }
		export { final accept; }
	}
	group legacy-as {
		session { asn { local 65010; local-options [ no-prepend ]; } }
		peer member-b {
			connection { remote { ip 192.0.2.11; } local { ip 10.0.0.2; } }
			session { asn { remote 65012; } }
		}
	}
}`,
			wantTarget: "peer member-b",
		},
		{
			name: "dynamic_group_template",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group migrated {
		connection {
			remote { ip dynamic; connect false; range [ 198.51.100.0/24 ]; }
			local { ip 10.0.0.2; accept true; }
		}
		session { router-id 1.2.3.4; asn { local 65010; local-options [ no-prepend ]; } }
		filter {
			import { filters [ statement:PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}`,
			wantTarget: "group migrated",
		},
	}

	for _, tc := range refusedCases {
		t.Run("refuse_"+tc.name, func(t *testing.T) {
			_, err := PeersFromConfigTree(parsedTree(t, tc.cfg))
			assertNoPrependStatementRefusal(t, err, tc.wantTarget, prependStmtName)
		})
	}

	permittedCases := []struct {
		name string
		cfg  string
	}{
		{
			name: "replace_as_alone_with_import_prepend",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer cust-replace {
		connection { remote { ip 192.0.2.20; } local { ip 10.0.0.2; } }
		session { asn { local 65010; remote 65020; local-options [ replace-as ]; } }
		filter {
			import { filters [ statement:PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}`,
		},
		{
			name: "no_local_options_with_import_prepend",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer plain-peer {
		connection { remote { ip 192.0.2.21; } local { ip 10.0.0.2; } }
		session { asn { remote 65021; } }
		filter {
			import { filters [ statement:PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}`,
		},
		{
			name: "grouped_peer_overrides_group_no_prepend_with_replace_as",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group legacy-as {
		session { asn { local 65010; local-options [ no-prepend ]; } }
		peer override-peer {
			connection { remote { ip 192.0.2.22; } local { ip 10.0.0.2; } }
			session { asn { remote 65022; local-options [ replace-as ]; } }
			filter {
				import { filters [ statement:PREPEND-IN ]; final accept; }
				export { final accept; }
			}
		}
	}
}`,
		},
		{
			name: "no_prepend_peer_with_export_only_prepend",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer cust-export {
		connection { remote { ip 192.0.2.23; } local { ip 10.0.0.2; } }
		session { asn { local 65010; remote 65023; local-options [ no-prepend ]; } }
		filter {
			import { final accept; }
			export { filters [ statement:PREPEND-IN ]; final accept; }
		}
	}
}`,
		},
		{
			name: "no_prepend_peer_with_inactive_import_ref",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer cust-inactive {
		connection { remote { ip 192.0.2.24; } local { ip 10.0.0.2; } }
		session { asn { local 65010; remote 65024; local-options [ no-prepend ]; } }
		filter {
			import { filters [ inactive:PREPEND-IN ]; final accept; }
			export { final accept; }
		}
	}
}`,
		},
		{
			name: "no_prepend_peer_with_statement_without_as_path_prepend",
			cfg: policyBlock + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer cust-lp {
		connection { remote { ip 192.0.2.26; } local { ip 10.0.0.2; } }
		session { asn { local 65010; remote 65026; local-options [ no-prepend ]; } }
		filter {
			import { filters [ statement:LP-ONLY ]; final accept; }
			export { final accept; }
		}
	}
}`,
		},
	}

	for _, tc := range permittedCases {
		t.Run("permit_"+tc.name, func(t *testing.T) {
			peers, err := PeersFromConfigTree(parsedTree(t, tc.cfg))
			require.NoError(t, err)
			require.Len(t, peers, 1)
		})
	}
}
