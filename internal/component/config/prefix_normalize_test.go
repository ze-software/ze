// Design: docs/architecture/config/syntax.md -- bare host IP normalization on prefix leaves
// Related: setparser.go -- NormalizeLeafValue and NormalizeLeafNodeValue

package config_test

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// TestNormalizeLeafValuePrefix checks scalar TypePrefix normalization directly.
//
// VALIDATES: NormalizeLeafValue(TypePrefix, ...) adds /32 or /128 to bare IPs
// and leaves prefixes, zones, and non-IPs unchanged.
func TestNormalizeLeafValuePrefix(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"10.44.0.15", "10.44.0.15/32"},
		{"2001:db8::1", "2001:db8::1/128"},
		{"10.44.0.15/32", "10.44.0.15/32"},
		{"192.0.2.0/24", "192.0.2.0/24"},
		{"fe80::1%eth0", "fe80::1%eth0"},
		{"@TRUSTED", "@TRUSTED"},
	}
	for _, tc := range cases {
		if got := config.NormalizeLeafValue(config.TypePrefix, tc.in); got != tc.want {
			t.Errorf("NormalizeLeafValue(TypePrefix, %q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestNormalizeLeafNodeValueUnionPrefix checks that a union leaf declaring both
// a prefix member and an IP-address member normalizes bare hosts to /32 or /128,
// while leaving non-prefix leaves unchanged.
//
// VALIDATES: NormalizeLeafNodeValue on union prefix+address leaves and plain address leaves.
// PREVENTS: bare host addresses staying unnormalized, or plain IP leaves gaining /32.
func TestNormalizeLeafNodeValueUnionPrefix(t *testing.T) {
	prefixUnion := config.Leaf(config.TypeString)
	prefixUnion.Union = []config.UnionMember{
		{TypeName: "zt:ip-prefix", Leaf: config.Leaf(config.TypeString)},
		{TypeName: "zt:ip-address", Leaf: config.Leaf(config.TypeIP)},
		{TypeName: "string", Leaf: config.Leaf(config.TypeString)},
	}

	if got := config.NormalizeLeafNodeValue(prefixUnion, "10.44.0.15"); got != "10.44.0.15/32" {
		t.Errorf("bare IPv4 = %q, want 10.44.0.15/32", got)
	}
	if got := config.NormalizeLeafNodeValue(prefixUnion, "2001:db8::1"); got != "2001:db8::1/128" {
		t.Errorf("bare IPv6 = %q, want 2001:db8::1/128", got)
	}
	if got := config.NormalizeLeafNodeValue(prefixUnion, "192.0.2.0/24"); got != "192.0.2.0/24" {
		t.Errorf("cidr = %q, want 192.0.2.0/24", got)
	}
	if got := config.NormalizeLeafNodeValue(prefixUnion, "@TRUSTED"); got != "@TRUSTED" {
		t.Errorf("set ref = %q, want @TRUSTED", got)
	}

	plainIP := config.Leaf(config.TypeIP)
	if got := config.NormalizeLeafNodeValue(plainIP, "10.44.0.15"); got != "10.44.0.15" {
		t.Errorf("plain IP leaf = %q, want 10.44.0.15 unchanged", got)
	}
}

// TestNormalizeLeafListMemberUnionPrefix checks that a member of a leaf-list
// whose type is a prefix+address union stores a bare host as /32 or /128, on
// a plain and on a bracket leaf-list, and that every other member, every
// other member type and a node that is no leaf-list keep the value as typed.
//
// VALIDATES: config.NormalizeLeafListMember.
// PREVENTS: a bare host member of an address leaf-list stored without /32 or
// /128, so a delete naming it misses, or a member of another type rewritten.
func TestNormalizeLeafListMemberUnionPrefix(t *testing.T) {
	prefixUnion := []config.UnionMember{
		{TypeName: "zt:ip-prefix", Leaf: config.Leaf(config.TypeString)},
		{TypeName: "zt:ip-address", Leaf: config.Leaf(config.TypeIP)},
		{TypeName: "string", Leaf: config.Leaf(config.TypeString)},
	}
	plain := &config.ValueOrArrayNode{Type: config.TypeString, Union: prefixUnion}
	bracket := &config.BracketLeafListNode{Type: config.TypeString, Union: prefixUnion}
	cases := []struct {
		in   string
		want string
	}{
		{"10.0.0.1", "10.0.0.1/32"},
		{"2001:db8::1", "2001:db8::1/128"},
		{"82.219.212.0/24", "82.219.212.0/24"},
		{"@TRUSTED", "@TRUSTED"},
		{"fe80::1%eth0", "fe80::1%eth0"},
	}
	for _, node := range []config.Node{plain, bracket} {
		for _, tc := range cases {
			if got := config.NormalizeLeafListMember(node, tc.in); got != tc.want {
				t.Errorf("%T: NormalizeLeafListMember(%q) = %q, want %q", node, tc.in, got, tc.want)
			}
		}
	}

	addressOnly := &config.ValueOrArrayNode{Type: config.TypeIP}
	if got := config.NormalizeLeafListMember(addressOnly, "10.0.0.1"); got != "10.0.0.1" {
		t.Errorf("address leaf-list member = %q, want 10.0.0.1 unchanged", got)
	}
	leaf := config.Leaf(config.TypeString)
	leaf.Union = prefixUnion
	if got := config.NormalizeLeafListMember(leaf, "10.0.0.1"); got != "10.0.0.1" {
		t.Errorf("leaf that is no leaf-list = %q, want 10.0.0.1 unchanged", got)
	}
}
