// Design: docs/architecture/exabgp-bridge.md -- migrated update rows.
package migration

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls"
	"github.com/ze-software/ze/internal/component/config"
)

// SerializeTree is the test assertion for cases expecting successful conversion.
func SerializeTree(tree *config.Tree) string {
	text, err := Render(tree)
	if err != nil {
		panic(err)
	}
	return text
}

func migratedRow(t *testing.T, family string, entry *config.Tree) string {
	t.Helper()
	_, opaque := entry.Get("content")
	require.False(t, opaque)
	words, err := nlriconfig.Format(family, entry)
	require.NoError(t, err)
	return strings.Join(words, " ")
}

// VALIDATES: A broken migrated route fails the export before any text escapes.
func TestRenderRefusesInvalidRoute(t *testing.T) {
	tree := config.NewTree()
	update := config.NewTree()
	update.AddListEntry("nlri", "ipv4/unicast", config.NewTree())
	tree.AddListEntry("update", "", update)
	output, err := Render(tree)
	require.ErrorContains(t, err, "operation")
	require.Empty(t, output)
}

// VALIDATES: Flex announce flow routes split bracketed match lists and qualify
// bare source and destination keywords by AFI so migrated output passes Ze YANG
// validation.
// PREVENTS: Bracketed tokens such as "[=80 =443]" or bare source/destination
// failing nlriconfig.Parse during migration of announce { ipv4/ipv6 { flow ... } }.
func TestMigrateFlexFlowSplitsBracketsAndQualifiesPrefixes(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	announce {
		ipv4 {
			flow destination 10.0.0.0/24 source 192.0.2.0/24 port [=80 =443] next-hop 10.0.0.2;
		}
		ipv6 {
			flow destination 2001:db8::/32 source 2001:db8:1::/48 port [=80 =443];
		}
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output, err := Render(result.Tree)
	require.NoError(t, err)
	assert.Contains(t, output, "ipv4/flow add destination-ipv4 10.0.0.0/24 source-ipv4 192.0.2.0/24 port [ =80 =443 ]")
	assert.Contains(t, output, "ipv6/flow add destination-ipv6 2001:db8::/32 source-ipv6 2001:db8:1::/48 port [ =80 =443 ]")

	_, err = config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated flex flow output must parse cleanly:\n%s", output)
}

// VALIDATES: ExaBGP EVPN route type spellings (multicast-etag,
// ethernet-auto-discovery, mac-ip-advertisement) translate to canonical Ze EVPN
// route types and pass Ze YANG validation.
// PREVENTS: Migrating ExaBGP EVPN routes failing with invalid route type.
func TestMigrateEVPNRouteTypeAliases(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	announce {
		l2vpn {
			evpn multicast-etag rd 65000:1 etag 100 ip 10.0.0.1 next-hop 10.0.0.2;
			evpn ethernet-auto-discovery rd 65000:1 esi 00:01:02:03:04:05:06:07:08:09 etag 100 label 200 next-hop 10.0.0.2;
			evpn mac-ip-advertisement rd 65000:1 mac 00:11:22:33:44:55 next-hop 10.0.0.2;
		}
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output, err := Render(result.Tree)
	require.NoError(t, err)
	assert.Contains(t, output, "l2vpn/evpn add multicast rd 65000:1 ethernet-tag 100 ip 10.0.0.1")
	assert.Contains(t, output, "l2vpn/evpn add ethernet-ad rd 65000:1 esi 00:01:02:03:04:05:06:07:08:09 ethernet-tag 100 label 200")
	assert.Contains(t, output, "l2vpn/evpn add mac-ip rd 65000:1 mac 00:11:22:33:44:55")

	_, err = config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated EVPN output must parse cleanly:\n%s", output)
}

// VALIDATES: addNLRI clones its input slice before translating VPLS/EVPN words,
// skips del and eor in VPLS rows, and rejects a trailing VPLS keyword without a
// value cleanly.
// PREVENTS: In-place mutation of caller word slices or mis-indexed VPLS del/eor
// translation.
func TestAddNLRIPreservesCallerWords(t *testing.T) {
	vplsDel := []string{"del", "rd", "65000:1", "endpoint", "5", "base", "100", "offset", "1", "size", "8"}
	vplsDelOrig := slices.Clone(vplsDel)
	update := config.NewTree()
	require.NoError(t, addNLRI(update, "l2vpn/vpls", vplsDel))
	assert.Equal(t, vplsDelOrig, vplsDel)

	rows := update.GetListOrdered("nlri")
	require.Len(t, rows, 1)
	assert.Equal(t, "rd 65000:1 del ve-id 5 label-base 100 ve-block-offset 1 ve-block-size 8", migratedRow(t, "l2vpn/vpls", rows[0].Value))

	vplsEOR := []string{"rd", "65000:1", "eor"}
	vplsEOROrig := slices.Clone(vplsEOR)
	eorUpdate := config.NewTree()
	require.NoError(t, addNLRI(eorUpdate, "l2vpn/vpls", vplsEOR))
	assert.Equal(t, vplsEOROrig, vplsEOR)
	eorRows := eorUpdate.GetListOrdered("nlri")
	require.Len(t, eorRows, 1)
	assert.Equal(t, "rd 65000:1 eor", migratedRow(t, "l2vpn/vpls", eorRows[0].Value))

	evpnWords := []string{"add", "multicast-etag", "rd", "65000:1", "ip", "10.0.0.1"}
	evpnOrig := slices.Clone(evpnWords)
	evpnUpdate := config.NewTree()
	require.NoError(t, addNLRI(evpnUpdate, "l2vpn/evpn", evpnWords))
	assert.Equal(t, evpnOrig, evpnWords)
	evpnRows := evpnUpdate.GetListOrdered("nlri")
	require.Len(t, evpnRows, 1)
	assert.Equal(t, "add multicast rd 65000:1 ip 10.0.0.1", migratedRow(t, "l2vpn/evpn", evpnRows[0].Value))

	trailing := []string{"add", "endpoint"}
	trailingOrig := slices.Clone(trailing)
	err := addNLRI(config.NewTree(), "l2vpn/vpls", trailing)
	require.ErrorContains(t, err, "missing value for ve-id")
	assert.Equal(t, trailingOrig, trailing)
}
