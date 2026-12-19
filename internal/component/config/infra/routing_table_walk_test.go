package infra_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"

	// plugin/all links the routing-table and static modules, which hold the
	// list and the rules under test.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// TestRoutingTableEntriesAreWalked proves LoadConfig checks the entries of a
// top-level list. `routing-table` and `routing-rule` are lists, so a walk that
// looks a section up as a container finds nothing to check in them.
//
// VALIDATES: a value a ze:validate rule refuses inside a routing-table entry,
// and a mandatory leaf missing from a routing-table or a routing-rule entry,
// each refuse the load and are named by path. A refused value is named once by
// path, then by the whole reason: what it is not, what Ze reads, and the fix.
// PREVENTS: the two sections counting as walked while no entry is read.
//
// LoadConfig runs no plugin verifier, so the walk alone can refuse these.
func TestRoutingTableEntriesAreWalked(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "route key is no prefix",
			src:  "routing-table lns { id 100; static { route 10.0.0.999/8 { blackhole { } } } }\n",
			want: "\nrouting-table: routing-table[lns]/static/route[10.0.0.999/8]: " +
				"\"10.0.0.999/8\" is not an IPv4 or IPv6 prefix\n" +
				"Ze reads this value as an address and a prefix length\n" +
				"fix: write it as <address>/<length>, such as 10.0.0.0/8 or 2001:db8::/32",
		},
		{
			name: "next hop is no address",
			src:  "routing-table lns { id 100; static { route 10.0.0.0/8 { next { hop 192.0.2.999 { } } } } }\n",
			want: "\nrouting-table: routing-table[lns]/static/route[10.0.0.0/8]/next/hop[192.0.2.999]: " +
				"\"192.0.2.999\" is not an IPv4 or IPv6 address\n" +
				"Ze reads this value as one address, not as a host name or a prefix\n" +
				"fix: write one address, such as 192.0.2.1 or 2001:db8::1",
		},
		{
			name: "table has no id",
			src:  "routing-table lns { description spare; }\n",
			want: "routing-table[lns]/id",
		},
		{
			name: "rule has no priority",
			src:  "routing-table lns { id 100; }\nrouting-rule one { family ipv4; mark 0x1; table lns; }\n",
			want: "routing-rule[one]/priority",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.LoadConfig(tc.src, "test.conf", nil)
			if err == nil {
				t.Fatal("LoadConfig accepted the config")
			}
			if !errors.Is(err, config.ErrCustomValidation) {
				t.Fatalf("the refusal is not the section walk's: %v", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the refusal does not hold:\n%s\ngot:\n%v", tc.want, err)
			}
		})
	}
}

// TestRoutingTableValidEntriesPassTheWalk is the other half: the walk refuses
// no value the static parser accepts.
//
// VALIDATES: IPv4 and IPv6 prefixes, a prefix with host bits set, a scoped
// link-local next hop and every route action pass.
// PREVENTS: a form rule stricter than the parser behind it.
func TestRoutingTableValidEntriesPassTheWalk(t *testing.T) {
	const src = `routing-table lns {
	id 100;
	static {
		route 10.0.0.1/8 { next { hop 192.0.2.1 { } } }
		route 2001:db8::/32 { next { hop fe80::1%eth0 { } } }
		route 198.51.100.0/24 { blackhole { } }
		route 203.0.113.0/24 { reject { } }
		route 0.0.0.0/0 { local { interface lo; } }
	}
}
routing-rule one { priority 100; family ipv4; mark 0x1; table lns; }
`
	tree, err := config.ParseTreeForValidation(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	failures, err := config.ValidateCustomSections(tree)
	if err != nil {
		t.Fatalf("the walk could not run: %v", err)
	}
	for _, failure := range failures {
		t.Errorf("a valid entry was refused: %s", failure.Message())
	}
}
