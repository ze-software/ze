// Design: docs/architecture/core-design.md -- Firewall literal-prefix input contract
// Related: config.go -- parseAddressMatch

package firewall_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/firewall/yang"
)

// TestFirewallBareHostNormalizedToPrefix proves that typing a bare IPv4 or IPv6
// host address in a firewall term's source-address or destination-address is
// accepted by both the file parser and the set-command parser, stored in the
// config tree as /32 or /128, and serialized back in that host-prefix form.
//
// VALIDATES: ze-firewall-conf.yang ip-prefix union + config.NormalizeLeafNodeValue.
// PREVENTS: bare host addresses failing validation or being presented back without /32 or /128.
func TestFirewallBareHostNormalizedToPrefix(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema failed: %v", err)
	}

	const fileInput = `firewall {
    table edge {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term allow-host {
                from {
                    source-address 2001:db8::1;
                    destination-address 10.44.0.15;
                }
                then {
                    accept;
                }
            }
            term allow-set {
                from {
                    source-address @TRUSTED;
                    destination-address 192.0.2.0/24;
                }
                then {
                    accept;
                }
            }
        }
    }
}
`
	tree, err := config.NewParser(schema).Parse(fileInput)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	assertFirewallTermAddr(t, tree, "allow-host", "source-address", "2001:db8::1/128")
	assertFirewallTermAddr(t, tree, "allow-host", "destination-address", "10.44.0.15/32")
	assertFirewallTermAddr(t, tree, "allow-set", "source-address", "@TRUSTED")
	assertFirewallTermAddr(t, tree, "allow-set", "destination-address", "192.0.2.0/24")

	rendered := config.Serialize(tree, schema)
	for _, want := range []string{
		"source-address 2001:db8::1/128",
		"destination-address 10.44.0.15/32",
		"source-address @TRUSTED",
		"destination-address 192.0.2.0/24",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("serialized config missing %q:\n%s", want, rendered)
		}
	}

	renderedSet := config.SerializeSet(tree, schema)
	for _, want := range []string{
		"set firewall table edge chain input term allow-host from source-address 2001:db8::1/128",
		"set firewall table edge chain input term allow-host from destination-address 10.44.0.15/32",
	} {
		if !strings.Contains(renderedSet, want) {
			t.Errorf("serialized set config missing %q:\n%s", want, renderedSet)
		}
	}

	const setInput = `set firewall table edge family inet
set firewall table edge chain input type filter
set firewall table edge chain input hook input
set firewall table edge chain input priority 0
set firewall table edge chain input policy drop
set firewall table edge chain input term allow-host from source-address 2001:db8::1
set firewall table edge chain input term allow-host from destination-address 10.44.0.15
set firewall table edge chain input term allow-host then accept
`
	setTree, err := config.NewSetParser(schema).Parse(setInput)
	if err != nil {
		t.Fatalf("SetParser.Parse failed: %v", err)
	}
	assertFirewallTermAddr(t, setTree, "allow-host", "source-address", "2001:db8::1/128")
	assertFirewallTermAddr(t, setTree, "allow-host", "destination-address", "10.44.0.15/32")
}

func assertFirewallTermAddr(t *testing.T, tree *config.Tree, term, leaf, want string) {
	t.Helper()
	from := tree.GetContainer("firewall").
		GetList("table")["edge"].
		GetList("chain")["input"].
		GetList("term")[term].
		GetContainer("from")
	got, ok := from.Get(leaf)
	if !ok {
		t.Fatalf("term %q missing leaf %q", term, leaf)
	}
	if got != want {
		t.Errorf("term %q %s = %q, want %q", term, leaf, got, want)
	}
}

// TestFirewallAddressListNormalizedToPrefix proves the address leaf-lists
// take several members in brackets on the file parser and one member per
// line on the set-command parser, store each bare host member as /32 or
// /128 in the operator's order, and serialize back as a bracket list that
// loads again.
//
// VALIDATES: the source-address and destination-address leaf-lists +
// config.NormalizeLeafListMember on each member.
// PREVENTS: a list refused by the schema, a bare host member stored
// unnormalized, or members reordered or lost on the way back to text.
func TestFirewallAddressListNormalizedToPrefix(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema failed: %v", err)
	}

	const fileInput = `firewall {
    table edge {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term trusted {
                from {
                    source-address [ 82.219.212.0/24 192.168.1.0/24 10.0.0.1 ];
                    destination-address [ 2001:db8::1 2001:db8:1::/48 ];
                }
                then {
                    accept;
                }
            }
        }
    }
}
`
	tree, err := config.NewParser(schema).Parse(fileInput)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	assertTrustedTermMembers(t, tree, "source-address", "82.219.212.0/24", "192.168.1.0/24", "10.0.0.1/32")
	assertTrustedTermMembers(t, tree, "destination-address", "2001:db8::1/128", "2001:db8:1::/48")

	rendered := config.Serialize(tree, schema)
	for _, want := range []string{
		"source-address [ 82.219.212.0/24 192.168.1.0/24 10.0.0.1/32 ]",
		"destination-address [ 2001:db8::1/128 2001:db8:1::/48 ]",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("serialized config missing %q:\n%s", want, rendered)
		}
	}
	reloaded, err := config.NewParser(schema).Parse(rendered)
	if err != nil {
		t.Fatalf("serialized config does not load again: %v\n%s", err, rendered)
	}
	assertTrustedTermMembers(t, reloaded, "source-address", "82.219.212.0/24", "192.168.1.0/24", "10.0.0.1/32")

	const setInput = `set firewall table edge family inet
set firewall table edge chain input type filter
set firewall table edge chain input hook input
set firewall table edge chain input priority 0
set firewall table edge chain input policy drop
set firewall table edge chain input term trusted from source-address 82.219.212.0/24
set firewall table edge chain input term trusted from source-address 10.0.0.1
set firewall table edge chain input term trusted then accept
`
	setTree, err := config.NewSetParser(schema).Parse(setInput)
	if err != nil {
		t.Fatalf("SetParser.Parse failed: %v", err)
	}
	assertTrustedTermMembers(t, setTree, "source-address", "82.219.212.0/24", "10.0.0.1/32")
}

// assertTrustedTermMembers checks the members of one address leaf-list in the
// `trusted` term of table `edge`, chain `input`, the term
// TestFirewallAddressListNormalizedToPrefix writes.
func assertTrustedTermMembers(t *testing.T, tree *config.Tree, leaf string, want ...string) {
	t.Helper()
	from := tree.GetContainer("firewall").
		GetList("table")["edge"].
		GetList("chain")["input"].
		GetList("term")["trusted"].
		GetContainer("from")
	if got := from.GetSlice(leaf); !slices.Equal(got, want) {
		t.Errorf("term trusted %s members = %q, want %q", leaf, got, want)
	}
}
