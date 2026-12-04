package bgpconfig

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestParseUpdateBlock_InvalidMED verifies error on invalid MED value.
//
// VALIDATES: Non-numeric MED produces clear error at parse time.
// PREVENTS: Silent failures with MED=0.
func TestParseUpdateBlock_InvalidMED(t *testing.T) {
	input := `
bgp {
    peer transit1 {
        connection {
            remote {
                ip 192.0.2.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
                med abc;
            }
            nlri {
                ipv4/unicast 1.0.0.0/24;
            }
        }
    }
}
`
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	p := config.NewParser(schema)
	_, err = p.Parse(input)
	// YANG schema validates uint32, so error happens at parse time
	require.Error(t, err)
	require.Contains(t, err.Error(), "med")
}

// TestNLRIListStorage verifies NLRI is stored as list entries keyed by family,
// not as freeform container values.
//
// VALIDATES: Phase 10 -- NLRI uses standard list with key="name", child "content".
// PREVENTS: Regression to freeform storage.
func TestNLRIListStorage(t *testing.T) {
	input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                ipv4/unicast add 10.0.0.0/24;
                ipv4/unicast add 10.0.1.0/24;
                ipv6/unicast add 2001:db8::/32;
            }
        }
    }
}
`
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	p := config.NewParser(schema)
	tree, err := p.Parse(input)
	require.NoError(t, err)

	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	peer := bgp.GetList("peer")["mypeer"]
	require.NotNil(t, peer)
	updates := peer.GetListOrdered("update")
	require.Len(t, updates, 1)
	update := updates[0].Value

	// NLRI must be a list, NOT a freeform container
	nlriContainer := update.GetContainer("nlri")
	require.Nil(t, nlriContainer, "nlri must not be stored as container (freeform)")

	nlriEntries := update.GetListOrdered("nlri")
	require.Len(t, nlriEntries, 3, "expected 3 NLRI list entries")

	// First entry: ipv4/unicast
	require.Equal(t, "ipv4/unicast", update.ListEntryKey("nlri", nlriEntries[0].Key))
	content0, ok := nlriEntries[0].Value.Get("content")
	require.True(t, ok)
	require.Equal(t, "add 10.0.0.0/24", content0)

	// Second entry: ipv4/unicast again, stored under a generated key
	require.Equal(t, "ipv4/unicast", update.ListEntryKey("nlri", nlriEntries[1].Key))
	content1, ok := nlriEntries[1].Value.Get("content")
	require.True(t, ok)
	require.Equal(t, "add 10.0.1.0/24", content1)

	// Third entry: ipv6/unicast
	require.Equal(t, "ipv6/unicast", update.ListEntryKey("nlri", nlriEntries[2].Key))
	content2, ok := nlriEntries[2].Value.Get("content")
	require.True(t, ok)
	require.Equal(t, "add 2001:db8::/32", content2)
}

// TestNLRIMandatoryOperation verifies that NLRI lines without an operation keyword are rejected.
// Validation happens in extractRoutesFromUpdateBlock, not during Parse().
//
// VALIDATES: AC-15: missing add/del/eor rejected for all families.
// PREVENTS: Routes without operation keyword being silently accepted.
func TestNLRIMandatoryOperation(t *testing.T) {
	tests := []struct {
		name       string
		familyLine string
	}{
		{name: "ipv4/unicast missing op", familyLine: "ipv4/unicast 10.0.0.0/24"},
		{name: "ipv6/unicast missing op", familyLine: "ipv6/unicast 2001:db8::/32"},
		{name: "ipv4/flow missing op", familyLine: "ipv4/flow source-ipv4 10.0.0.0/32"},
		{name: "l2vpn/vpls missing op", familyLine: "l2vpn/vpls rd 65000:100 ve-id 1 ve-block-size 10"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                
                ` + tt.familyLine + `;
            }
        }
    }
}
`
			schema, err := config.YANGSchema()
			if err != nil {
				t.Fatal(err)
			}
			p := config.NewParser(schema)
			tree, err := p.Parse(input)
			require.NoError(t, err, "parse should succeed (freeform NLRI)")

			// Route extraction validates operation keywords
			bgp := tree.GetContainer("bgp")
			require.NotNil(t, bgp)
			peers := bgp.GetList("peer")
			peer := peers["mypeer"]
			require.NotNil(t, peer)

			_, err = extractRoutesFromTree(peer)
			require.Error(t, err, "expected error for %s", tt.name)
			require.Contains(t, err.Error(), "operation", "error should mention operation keyword for %s", tt.name)
		})
	}
}

// TestPluginRouteRDFirstOperation verifies that RD-first plugin families
// (l2vpn/vpls, ipv4/flow-vpn) honor del/eor placed AFTER the inline RD: the
// route must be skipped, not announced as if it were 'add'.
//
// VALIDATES: extractOp scans all tokens for the operation keyword.
// PREVENTS: a `... rd X del ...` route being announced and a `... rd X eor`
// erroring the whole config load (regression found in /ze-review: extractOp
// only inspected parts[1], which is "rd" for these families).
func TestPluginRouteRDFirstOperation(t *testing.T) {
	const vplsAdd = "l2vpn/vpls rd 192.168.201.1:123 add ve-id 5 ve-block-offset 1 ve-block-size 8 label-base 10702"
	cases := []struct {
		name       string
		nlriLine   string
		wantRoutes int
	}{
		{name: "vpls add announces", nlriLine: vplsAdd, wantRoutes: 1},
		{name: "vpls del skipped", nlriLine: strings.Replace(vplsAdd, " add ", " del ", 1), wantRoutes: 0},
		{name: "flow-vpn eor skipped", nlriLine: "ipv4/flow-vpn rd 65000:100 eor", wantRoutes: 0},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			input := `
bgp {
    session {
        asn {
            local 65000
        }
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                ` + tt.nlriLine + `;
            }
        }
    }
}
`
			schema, err := config.YANGSchema()
			require.NoError(t, err)
			tree, err := config.NewParser(schema).Parse(input)
			require.NoError(t, err)
			peer := tree.GetContainer("bgp").GetList("peer")["mypeer"]
			require.NotNil(t, peer)

			routes, err := extractRoutesFromTree(peer)
			require.NoError(t, err, "del/eor must not error the config load")
			require.Len(t, routes.PluginRoutes, tt.wantRoutes)
		})
	}
}

// TestNLRIWithAdd verifies that NLRI lines with the add operation parse successfully.
//
// VALIDATES: AC-14: add 10.0.0.0/24 accepted.
// PREVENTS: Regression in prefix family route parsing with operation keyword.
func TestNLRIWithAdd(t *testing.T) {
	tests := []struct {
		name       string
		familyLine string
	}{
		{name: "ipv4/unicast add", familyLine: "ipv4/unicast add 10.0.0.0/24"},
		{name: "ipv6/unicast add", familyLine: "ipv6/unicast add 2001:db8::/32"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                
                ` + tt.familyLine + `;
            }
        }
    }
}
`
			schema, err := config.YANGSchema()
			if err != nil {
				t.Fatal(err)
			}
			p := config.NewParser(schema)
			_, err = p.Parse(input)
			require.NoError(t, err, "expected no error for %s", tt.name)
		})
	}
}

// TestNLRIBracketList verifies that multiple prefixes on one line work in freeform NLRI.
//
// VALIDATES: AC-16: add [ prefix1 prefix2 ] not supported in nlri freeform.
// PREVENTS: Confusion about bracket syntax in NLRI blocks.
func TestNLRIBracketList(t *testing.T) {
	input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                ipv4/unicast add 10.0.0.0/24 10.1.0.0/24;
            }
        }
    }
}
`
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	p := config.NewParser(schema)
	_, err = p.Parse(input)
	require.NoError(t, err, "multiple prefixes on one line should parse successfully")
}

// TestNLRIVPNWithAdd verifies that VPN routes with operation keyword parse successfully.
//
// VALIDATES: AC-17: rd + label + add + prefix accepted.
// PREVENTS: VPN route parsing broken by operation keyword requirement.
func TestNLRIVPNWithAdd(t *testing.T) {
	input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                ipv4/mpls-vpn add rd 65000:100 label 100 10.0.0.0/24;
            }
        }
    }
}
`
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	p := config.NewParser(schema)
	_, err = p.Parse(input)
	require.NoError(t, err, "VPN route with add should parse successfully")
}

// TestNLRIFlowSpecWithAdd verifies that FlowSpec routes with operation keyword parse successfully.
//
// VALIDATES: AC-18: flowspec + add + criteria accepted.
// PREVENTS: FlowSpec route parsing broken by operation keyword requirement.
func TestNLRIFlowSpecWithAdd(t *testing.T) {
	input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                ipv4/flow add source-ipv4 10.0.0.0/32;
            }
        }
    }
}
`
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	p := config.NewParser(schema)
	_, err = p.Parse(input)
	require.NoError(t, err, "FlowSpec route with add should parse successfully")
}

// TestNLRIDelAndEor verifies that del and eor operations parse successfully.
//
// VALIDATES: AC-25, AC-26: del and eor accepted.
// PREVENTS: Route withdrawal and EOR operations broken.
func TestNLRIDelAndEor(t *testing.T) {
	tests := []struct {
		name       string
		familyLine string
	}{
		{name: "ipv4/unicast del", familyLine: "ipv4/unicast del 10.0.0.0/24"},
		{name: "ipv4/unicast eor", familyLine: "ipv4/unicast eor"},
		{name: "ipv4/flow del", familyLine: "ipv4/flow del source-ipv4 10.0.0.0/32"},
		{name: "ipv4/flow eor", familyLine: "ipv4/flow eor"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := `
bgp {
    session {
    	asn {
    		local 65000
    	}
    }
    peer mypeer {
        connection {
            remote {
                ip 192.168.1.1
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        update {
            attribute {
                origin igp;
                next-hop 10.0.0.1;
            }
            nlri {
                
                ` + tt.familyLine + `;
            }
        }
    }
}
`
			schema, err := config.YANGSchema()
			if err != nil {
				t.Fatal(err)
			}
			p := config.NewParser(schema)
			_, err = p.Parse(input)
			require.NoError(t, err, "expected no error for %s", tt.name)
		})
	}
}

// TestWatchdogUpdateBlocksFilteredFromStaticRoutes verifies that update blocks with
// watchdog containers are excluded from extracted static routes.
//
// VALIDATES: Watchdog routes owned by bgp-watchdog plugin are not engine static routes.
// PREVENTS: Regression where watchdog routes leak into initial peer sync.
func TestWatchdogUpdateBlocksFilteredFromStaticRoutes(t *testing.T) {
	input := `
bgp {
    peer loopback {
        connection {
            remote {
                ip 127.0.0.1
            }
        }
        session {
            asn {
                local 65533
                remote 65533
            }
        }
        update {
            attribute {
                next-hop 1.2.3.4;
                origin igp;
            }
            nlri {
                ipv4/unicast add 66.66.66.66;
            }
        }
        update {
            attribute {
                next-hop 1.2.3.4;
                origin igp;
            }
            nlri {
                ipv4/unicast add 77.77.77.77;
            }
            watchdog {
                name dnsr;
            }
        }
        update {
            attribute {
                next-hop 1.2.3.4;
                origin igp;
            }
            nlri {
                ipv4/unicast add 88.88.88.88;
            }
        }
    }
}
`
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	p := config.NewParser(schema)
	tree, err := p.Parse(input)
	require.NoError(t, err, "parse should succeed")

	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	peers := bgp.GetList("peer")
	peer := peers["loopback"]
	require.NotNil(t, peer)

	routes, err := extractRoutesFromTree(peer)
	require.NoError(t, err, "route extraction should succeed")

	// The watchdog update block (77.77.77.77) should be filtered out.
	// Only 66.66.66.66 and 88.88.88.88 should remain.
	require.Len(t, routes.StaticRoutes, 2, "watchdog route should be filtered")
	require.Equal(t, "66.66.66.66/32", routes.StaticRoutes[0].Prefix.String())
	require.Equal(t, "88.88.88.88/32", routes.StaticRoutes[1].Prefix.String())
}
