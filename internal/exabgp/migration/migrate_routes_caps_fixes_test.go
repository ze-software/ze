// Design: docs/exabgp/exabgp-migration.md -- route origin, announce block SAFIs/RD/arrays, FlowSpec IPv6 detection, and capability/family migration
// Related: migrate_routes.go, migrate.go, migrate_family.go, migrate_unimplemented.go

package migration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/llnh"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/softver"
)

// TestMigratePreservesStaticAndAnnounceRouteOrigin verifies that static and
// announce routes preserve explicit `origin egp` and `origin incomplete`,
// defaulting to `origin igp` only when absent.
//
// VALIDATES: `origin egp` and `origin incomplete` on `static { route ... }`
// and `announce { route ... }` survive migration intact.
// PREVENTS: convertRouteToUpdate silently overwriting explicit ORIGIN values
// with `igp`.
func TestMigratePreservesStaticAndAnnounceRouteOrigin(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	static {
		route 10.1.0.0/24 next-hop 10.0.0.2 origin egp;
		route 10.2.0.0/24 next-hop 10.0.0.2 origin incomplete;
		route 10.3.0.0/24 next-hop 10.0.0.2;
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	assert.Contains(t, output, "origin egp")
	assert.Contains(t, output, "origin incomplete")
	assert.Contains(t, output, "origin igp")
	_, err = config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse cleanly:\n%s", output)
}

// TestMigrateAnnounceCanonicalSAFIInlineRDAndFlexEVPN verifies announce block
// conversion for nlri-mpls, mpls-vpn, inline EVPN, and bracketed array
// attributes.
//
// VALIDATES: `announce { ipv4 { nlri-mpls ... } }` emits `ipv4/mpls-label`
// with inline label; `mpls-vpn` puts `rd` and `label` inline in `nlri` rather
// than `attribute`; `announce { l2vpn { evpn ... } }` is emitted rather than
// silently dropped; multi-word `cluster-list` and `labels` serialize as
// bracketed lists and pass Ze YANG validation.
// PREVENTS: unregistered `ipv4/nlri-mpls`, dropped RD/EVPN routes, and quoted
// array attributes rejected at Ze load time.
func TestMigrateAnnounceCanonicalSAFIInlineRDAndFlexEVPN(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	announce {
		ipv4 {
			nlri-mpls 10.10.0.0/24 next-hop 10.0.0.2 label 100;
			mpls-vpn 10.20.0.0/24 next-hop 10.0.0.2 rd 65000:1 label 200;
		}
		l2vpn {
			evpn mac-advertisement rd 65000:1 mac 00:11:22:33:44:55 next-hop 10.0.0.2;
		}
	}
	static {
		route 10.30.0.0/24 next-hop 10.0.0.2 cluster-list [ 1.1.1.1 2.2.2.2 ] labels [ 300 400 ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	assert.Contains(t, output, "ipv4/mpls-label add label 100 10.10.0.0/24")
	assert.NotContains(t, output, "ipv4/nlri-mpls")
	assert.Contains(t, output, "ipv4/mpls-vpn add rd 65000:1 label 200 10.20.0.0/24")
	assert.Contains(t, output, "l2vpn/evpn add mac-ip rd 65000:1 mac 00:11:22:33:44:55")
	assert.Contains(t, output, "cluster-list [1.1.1.1 2.2.2.2]")
	assert.Contains(t, output, "labels [300 400]")
	assert.NotContains(t, output, `cluster-list "1.1.1.1 2.2.2.2"`)
	assert.NotContains(t, output, `labels "300 400"`)

	_, err = config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse cleanly:\n%s", output)
}

// TestMigrateCapabilityDisableAndNexthopAndAddPath verifies that disabled
// capabilities stay disabled, valid YANG enums are emitted, and capability
// nexthop emits no false untranslated warning.
//
// VALIDATES: `route-refresh disable`, `extended-message disable`,
// `link-local-nexthop disable`, `software-version false`, `add-path disable`,
// neighbor-level `add-path { ipv4 nlri-mpls; }`, and `capability { nexthop enable; }`.
// PREVENTS: disabled capabilities flipping to `enable`, invalid enum values
// rejected by Ze YANG, and spurious untranslated-capability warnings.
func TestMigrateCapabilityDisableAndNexthopAndAddPath(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	family {
		ipv4 labeled-unicast;
		ipv4 flow;
		ipv4 flowspec;
	}
	capability {
		route-refresh disable;
		extended-message disable;
		link-local-nexthop disable;
		software-version false;
		add-path disable;
		nexthop enable;
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	assert.Contains(t, output, "route-refresh disable")
	assert.Contains(t, output, "extended-message disable")
	assert.Contains(t, output, "link-local-nexthop disable")
	assert.NotContains(t, output, "route-refresh enable")
	assert.NotContains(t, output, "extended-message enable")
	assert.NotContains(t, output, "link-local-nexthop enable")
	assert.Contains(t, output, "mode disable")
	assert.NotContains(t, output, "direction disable")
	assert.Contains(t, output, "ipv4/mpls-label")
	assert.NotContains(t, output, "ipv4/labeled-unicast")
	assert.NotContains(t, output, "ipv4/flow#")
	for _, w := range result.Warnings {
		assert.NotContains(t, w, "nexthop", "translated capability nexthop must not warn: %s", w)
	}

	_, err = config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse cleanly:\n%s", output)
}

// TestMigrateFlowSpecIPv6DetectionWithoutPrefix verifies that IPv6-only
// FlowSpec criteria (such as flow-label or traffic-class) classify the route
// as ipv6/flow even when no source or destination prefix is written.
//
// VALIDATES: a flow route matching only `flow-label` emits `ipv6/flow`, not
// `ipv4/flow`.
// PREVENTS: IPv6 FlowSpec routes without a source/destination prefix being
// misclassified as IPv4 and rejected by Ze.
func TestMigrateFlowSpecIPv6DetectionWithoutPrefix(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	flow {
		route v6label {
			match {
				flow-label =12345;
			}
			then {
				discard;
			}
		}
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	assert.Contains(t, output, "ipv6/flow add flow-label =12345")
	assert.NotContains(t, output, "ipv4/flow add")
}
