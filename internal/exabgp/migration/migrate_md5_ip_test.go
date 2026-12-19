package migration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// md5IPNeighbor is an ExaBGP neighbor with a TCP MD5 key that holds the given
// statements besides.
func md5IPNeighbor(statements string) string {
	return "neighbor 10.0.0.1 {\n\tlocal-as 65001;\n\tpeer-as 65002;\n\tmd5-password secret;\n" + statements + "}\n"
}

// peerLeaf answers the leaf at path under the one migrated peer, and whether
// the migration wrote it.
func peerLeaf(t *testing.T, result *MigrateResult, path ...string) (string, bool) {
	t.Helper()
	node := findPeerByRemoteIP(t, result.Tree, "10.0.0.1")
	require.NotNil(t, node, "no migrated peer for neighbor 10.0.0.1")
	for _, name := range path[:len(path)-1] {
		if node = node.GetContainer(name); node == nil {
			return "", false
		}
	}
	return node.Get(path[len(path)-1])
}

// md5IPWarnings answers the warnings of the migration that name md5-ip.
func md5IPWarnings(result *MigrateResult) []string {
	var said []string
	for _, warning := range result.Warnings {
		if strings.Contains(warning, md5IPLeaf) {
			said = append(said, warning)
		}
	}
	return said
}

// TestMigrateMD5IPIsTheLocalAddress migrates every combination of md5-ip and
// local-address that ExaBGP runs.
//
// VALIDATES: the migrated peer's `connection local ip` is the address ExaBGP
// opens or accepts the session on (Protocol.connect and Listener, 4.2, 5.0 and
// 6.0), the key is kept, and a warning names md5-ip each time one of the two
// addresses is not carried whole.
// PREVENTS: md5-ip written beside the key under `connection md5`, where ze sets
// the key for the address of the neighbor; a peer that connects from an
// address the remote router does not know; and a peer with no router-id where
// ExaBGP sent its local-address.
func TestMigrateMD5IPIsTheLocalAddress(t *testing.T) {
	cases := []struct {
		name       string
		statements string
		localIP    string
		routerID   string
		warning    string // a fragment of the one warning, empty when none is owed
	}{
		{"the same address twice", "\tlocal-address 10.0.0.2;\n\tmd5-ip 10.0.0.2;\n", "10.0.0.2", "10.0.0.2", ""},
		{"quoted, as ExaBGP prints it", "\trouter-id 1.1.1.1;\n\tlocal-address 10.0.0.2;\n\tmd5-ip \"10.0.0.2\";\n", "10.0.0.2", "1.1.1.1", ""},
		{"another address", "\tlocal-address 10.0.0.2;\n\tmd5-ip 10.0.0.3;\n", "10.0.0.3", "10.0.0.2", "no longer accepts a connection to 10.0.0.2"},
		{"another address, passive", "\tpassive true;\n\tlocal-address 10.0.0.2;\n\tmd5-ip 10.0.0.3;\n", "10.0.0.2", "10.0.0.2", "this neighbor is passive"},
		{"the other address family, passive", "\tpassive true;\n\tlocal-address 10.0.0.2;\n\tmd5-ip 2001:db8::3;\n", "10.0.0.2", "10.0.0.2", "this neighbor is passive"},
		{"local-address auto", "\trouter-id 1.1.1.1;\n\tlocal-address auto;\n\tmd5-ip 10.0.0.3;\n", "auto", "1.1.1.1", "set local-address to 10.0.0.3, remove md5-ip and migrate again"},
		{"no local-address", "\trouter-id 1.1.1.1;\n\tmd5-ip 10.0.0.3;\n", "auto", "1.1.1.1", "set local-address to 10.0.0.3, remove md5-ip and migrate again"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			output, result := migrateText(t, md5IPNeighbor(tc.statements))

			localIP, _ := peerLeaf(t, result, "connection", "local", "ip")
			assert.Equal(t, tc.localIP, localIP)
			routerID, _ := peerLeaf(t, result, "session", "router-id")
			assert.Equal(t, tc.routerID, routerID)
			password, _ := peerLeaf(t, result, "connection", "md5", "password")
			assert.Equal(t, "secret", password)
			_, written := peerLeaf(t, result, "connection", "md5", "ip")
			assert.False(t, written, "md5-ip is no part of the key:\n%s", output)

			warnings := md5IPWarnings(result)
			if tc.warning == "" {
				assert.Empty(t, warnings)
			} else {
				require.Len(t, warnings, 1)
				assert.Contains(t, warnings[0], "peer peer-1: ")
				assert.Contains(t, warnings[0], tc.warning)
			}
			require.NoError(t, parseZeConfig(t, output), "ze refuses the migrated config:\n%s", output)
		})
	}
}

// TestMigrateMD5IPKeepsLocalAddressInMessages migrates a neighbor whose md5-ip
// differs from its local-address, and reads what the peer is told about the
// second one.
//
// VALIDATES: the router-id ExaBGP takes from local-address and the next hop it
// gives a `next-hop self` route (ip_self) are written with that address, a
// router-id the config states is kept, and a route of the other family and a
// route with a next hop of its own are left alone. On an IPv6 neighbor the IPv6
// self route gets local-address and the IPv4 one the router-id.
// PREVENTS: the BGP Identifier and the next hop of every self route changing
// because the peer took md5-ip as its one local address.
func TestMigrateMD5IPKeepsLocalAddressInMessages(t *testing.T) {
	const routes = "\tstatic {\n" +
		"\t\troute 192.0.2.0/24 next-hop self;\n" +
		"\t\troute 198.51.100.0/24 next-hop 203.0.113.9;\n" +
		"\t\troute 2001:db8::/32 next-hop self;\n" +
		"\t}\n"

	result := migrateResult(t, md5IPNeighbor("\tlocal-address 10.0.0.2;\n\tmd5-ip 10.0.0.3;\n"+routes))
	routerID, _ := peerLeaf(t, result, "session", "router-id")
	assert.Equal(t, "10.0.0.2", routerID)
	assert.Equal(t, map[string]string{
		"add 192.0.2.0/24":    "10.0.0.2",
		"add 198.51.100.0/24": "203.0.113.9",
		"add 2001:db8::/32":   nextHopSelf,
	}, nextHopsByRoute(t, result, "10.0.0.1"))

	stated := migrateResult(t, md5IPNeighbor("\trouter-id 1.1.1.1;\n\tlocal-address 10.0.0.2;\n\tmd5-ip 10.0.0.3;\n"))
	routerID, _ = peerLeaf(t, stated, "session", "router-id")
	assert.Equal(t, "1.1.1.1", routerID)

	same := migrateResult(t, md5IPNeighbor("\trouter-id 1.1.1.1;\n\tlocal-address 10.0.0.2;\n\tmd5-ip 10.0.0.2;\n"+routes))
	assert.Equal(t, nextHopSelf, nextHopsByRoute(t, same, "10.0.0.1")["add 192.0.2.0/24"])

	ipv6 := migrateResult(t, "neighbor 2001:db8::1 {\n\tlocal-as 65001;\n\tpeer-as 65002;\n\trouter-id 1.1.1.1;\n"+
		"\tlocal-address 2001:db8::2;\n\tmd5-ip 2001:db8::3;\n"+routes+"}\n")
	peer := findPeerByRemoteIP(t, ipv6.Tree, "2001:db8::1")
	require.NotNil(t, peer, "no migrated peer for neighbor 2001:db8::1")
	localIP, _ := peerLocalEndpoint(peer).Get("ip")
	assert.Equal(t, "2001:db8::3", localIP)
	assert.Equal(t, map[string]string{
		"add 192.0.2.0/24":    "1.1.1.1",
		"add 198.51.100.0/24": "203.0.113.9",
		"add 2001:db8::/32":   "2001:db8::2",
	}, nextHopsByRoute(t, ipv6, "2001:db8::1"))
}

// nextHopsByRoute answers the next hop of each route of the peer migrated from
// the neighbor at addr, keyed by the content of its nlri entry.
func nextHopsByRoute(t *testing.T, result *MigrateResult, addr string) map[string]string {
	t.Helper()
	peer := findPeerByRemoteIP(t, result.Tree, addr)
	require.NotNil(t, peer, "no migrated peer for neighbor %s", addr)
	nextHops := make(map[string]string)
	for _, update := range peer.GetListOrdered("update") {
		attribute := update.Value.GetContainer("attribute")
		require.NotNil(t, attribute)
		nextHop, _ := attribute.Get(routeAttributeNextHop)
		for _, nlri := range update.Value.GetListOrdered("nlri") {
			content := migratedRow(t, update.Value.ListEntryKey("nlri", nlri.Key), nlri.Value)
			nextHops[content] = nextHop
		}
	}
	return nextHops
}

// TestMigrateMD5IPFromTemplate migrates a neighbor that inherits md5-ip.
//
// VALIDATES: a template's md5-ip gives the inheriting peer its local address.
// PREVENTS: the statement lost in expandInheritance, with no refusal because a
// template is audited only through its neighbors.
func TestMigrateMD5IPFromTemplate(t *testing.T) {
	result := migrateResult(t, inheritingConfig("\t\tmd5-ip 10.0.0.3;\n", "\trouter-id 1.1.1.1;\n\tlocal-address 10.0.0.2;\n"))
	localIP, _ := peerLeaf(t, result, "connection", "local", "ip")
	assert.Equal(t, "10.0.0.3", localIP)
}

// TestMigrateMD5IPRefused proves a md5-ip that can run no session stops the
// migration.
//
// VALIDATES: an address of the other family than local-address is refused with
// the problem, the reason and the fix, and a word that is no address is
// refused when the ExaBGP config is parsed.
// PREVENTS: a migrated peer that binds an address it cannot reach its neighbor
// from, with nothing that says so.
func TestMigrateMD5IPRefused(t *testing.T) {
	tree, err := ParseExaBGPConfig(md5IPNeighbor("\tlocal-address 10.0.0.2;\n\tmd5-ip 2001:db8::3;\n"))
	require.NoError(t, err)
	_, err = MigrateFromExaBGP(tree)
	require.Error(t, err)
	for _, want := range []string{
		"neighbor 10.0.0.1",
		"md5-ip 2001:db8::3 and local-address 10.0.0.2 are not of the same address family",
		"ExaBGP never opens this session, and it can only accept one on 10.0.0.2",
		"remove md5-ip to connect from 10.0.0.2",
	} {
		assert.Contains(t, err.Error(), want)
	}

	_, err = ParseExaBGPConfig(md5IPNeighbor("\tmd5-ip nowhere;\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nowhere")
}

// TestMD5IPSchemaLeaf proves the ExaBGP model declares md5-ip for a neighbor
// and for a template, which share one grouping.
//
// VALIDATES: both blocks parse the statement.
// PREVENTS: a config ExaBGP accepts refused as an unknown field.
func TestMD5IPSchemaLeaf(t *testing.T) {
	tree, err := ParseExaBGPConfig("template {\n\tneighbor base {\n\t\tmd5-ip 10.0.0.2;\n\t}\n}\n" + md5IPNeighbor("\tmd5-ip 2001:db8::2;\n"))
	require.NoError(t, err)
	template := tree.GetContainer("template").GetList("neighbor")["base"]
	neighbor := tree.GetList("neighbor")["10.0.0.1"]
	for want, block := range map[string]*config.Tree{"10.0.0.2": template, "2001:db8::2": neighbor} {
		require.NotNil(t, block)
		got, _ := block.Get(md5IPLeaf)
		assert.Equal(t, want, got)
	}
}
