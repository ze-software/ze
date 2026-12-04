// Design: docs/architecture/core-design.md -- BGP policy statement config validation and doctor check tests
// Related: statement_checks.go -- checkImportStatementNextHop, checkExportStatementMEDDelete, validateStatementImportASPathPrepend, doctorCheckBGPStatementMEDExport
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 MED deletion import-only
// RFC: standards/rfc/short/rfc7947.md -- Section 2.2.2.1 RS client import as-path-prepend refusal

package bgpconfig

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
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
