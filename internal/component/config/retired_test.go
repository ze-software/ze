package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: both retired flat BGP roots tell the operator where the block moved.
func TestParseRefusesRetiredBGPFeatureRoots(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	for _, name := range []string{"epe", "ls-export"} {
		_, err := NewParser(schema).Parse("bgp-" + name + " { }")
		require.ErrorContains(t, err, "write bgp { "+name+" { ... } } instead")
		require.NotContains(t, err.Error(), "compiled without")
	}
}

// VALIDATES: AC-12. Each retired way of attaching a process names its bus replacement,
// and that replacement retains the endpoint, peer and state message in the tree.
func TestParseRefusesRetiredProcessKeyword(t *testing.T) {
	schema, err := YANGSchema()
	if err != nil {
		t.Fatalf("YANG schema: %v", err)
	}

	retired := `bgp {
	peer peer1 {
		process looking-glass {
			receive [ state ]
		}
	}
}
`
	_, err = NewParser(schema).Parse(retired)
	require.ErrorContains(t, err, "unknown field in peer: process")
	require.ErrorContains(t, err, "bus { endpoint <name> { ... } }")
	require.ErrorContains(t, err, "bus { send { ... } receive { ... } }")

	_, err = NewParser(schema).Parse(strings.Replace(retired, "process looking-glass", "attach process looking-glass", 1))
	require.ErrorContains(t, err, "unknown field in peer: attach")
	require.ErrorContains(t, err, "bus { send { to [ ... ]; } receive { from [ ... ]; } }")
	require.ErrorContains(t, err, "bus { participant <path>")

	current := `bgp {
	peer peer1 {}
}
bus {
	endpoint looking-glass {
		external { run "./looking-glass"; }
		receive {
			allow [ bgp:state ];
			from [ /bgp/peer/peer1 ];
		}
	}
	participant /bgp/peer/peer1 {
		send { to [ /bus/endpoint/looking-glass ]; }
	}
}
`
	tree, err := NewParser(schema).Parse(current)
	require.NoError(t, err)
	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	require.Contains(t, bgp.GetList("peer"), "peer1")
	bus := tree.GetContainer("bus")
	require.NotNil(t, bus)
	endpoint := bus.GetList("endpoint")["looking-glass"]
	require.NotNil(t, endpoint)
	receive := endpoint.GetContainer("receive")
	require.NotNil(t, receive)
	require.Equal(t, []string{"bgp:state"}, receive.GetSlice("allow"))
	require.Equal(t, []string{"/bgp/peer/peer1"}, receive.GetSlice("from"))
	peer := bus.GetList("participant")["/bgp/peer/peer1"]
	require.NotNil(t, peer)
	send := peer.GetContainer("send")
	require.NotNil(t, send)
	require.Equal(t, []string{"/bus/endpoint/looking-glass"}, send.GetSlice("to"))
}

// VALIDATES: the flat spelling an operator writes is the one ze prints back,
// so a load-and-show round trip produces no diff (ze:flatten, flatten.go).
func TestFlattenedContainerRoundTrips(t *testing.T) {
	// An external module can still declare ze:flatten although no shipped
	// container currently uses it. Load the extension through the YANG converter.
	schema := nativeLeafListSchema(t, "flatten-test", `module flatten-test {
		yang-version 1.1; namespace "urn:ze:test:flatten"; prefix ft;
		import ze-extensions { prefix ze; }
		container routing {
			list peer {
				key "name";
				leaf name { type string; }
				container bind {
					ze:flatten;
					list target {
						key "name";
						leaf name { type string; }
						leaf-list receive { type string; }
						leaf-list send { type string; }
					}
				}
			}
		}
	}`, "routing")

	input := `routing {
	peer edge {
		bind target alpha {
			receive [ state ];
		}
		bind target beta {
			send [ update ];
		}
	}
}
`
	tree, err := NewParser(schema).Parse(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out := Serialize(tree, schema)
	if !strings.Contains(out, "bind target alpha {") {
		t.Errorf("serialized output does not carry the flat spelling:\n%s", out)
	}
	if !strings.Contains(out, "bind target beta {") {
		t.Errorf("serialized output lost the second target:\n%s", out)
	}
	if strings.Contains(out, "bind {") {
		t.Errorf("serialized output nested the ze:flatten container:\n%s", out)
	}

	again, err := NewParser(schema).Parse(out)
	if err != nil {
		t.Fatalf("reparse of serialized output: %v", err)
	}
	if Serialize(again, schema) != out {
		t.Error("serialize is not stable across a reparse")
	}
	routing := again.GetContainer("routing")
	require.NotNil(t, routing)
	peer := routing.GetList("peer")["edge"]
	require.NotNil(t, peer)
	bind := peer.GetContainer("bind")
	require.NotNil(t, bind)
	targets := bind.GetList("target")
	require.Contains(t, targets, "alpha")
	require.Contains(t, targets, "beta")
	require.Equal(t, []string{"state"}, targets["alpha"].GetSlice("receive"))
	require.Equal(t, []string{"update"}, targets["beta"].GetSlice("send"))
}

// TestAdminDistanceIsRetiredNotSilent covers AC-4 and AC-4b of
// spec-fixit-bgp-distance-declaration, and it exists because the obvious guard
// does not work.
//
// A-5 of that spec assumed the YANG validator would refuse the deleted
// container. It does not: walkTree (internal/component/config/yang/validator.go)
// iterates the SCHEMA's children and checks each against the data, and never
// iterates the data, so it emits nothing for a key it does not know. Its own
// comment says "unknown fields from other modules are silently skipped", and
// validators.go states outright that nothing in the config walk emits
// ErrTypeUnknown.
//
// So the retired-keyword table is the ONLY thing standing between an operator's
// existing `admin-distance` block and its distances silently reverting to the
// declared defaults.
//
// PREVENTS: deleting or renaming a config container without leaving the old
// spelling able to say what replaced it.
func TestAdminDistanceIsRetiredNotSilent(t *testing.T) {
	hint := RetiredKeywordHint("admin-distance")
	if hint == "" {
		t.Fatal("admin-distance produces no hint; an operator's old config loses its distances in silence")
	}
	if !strings.Contains(hint, "distance") {
		t.Errorf("hint does not name the replacement spelling: %q", hint)
	}
	if !strings.Contains(hint, "rib {") {
		t.Errorf("hint does not tell the operator WHERE the container moved to: %q", hint)
	}

	// A name that was never a keyword must stay silent, or every typo would be
	// reported as a retirement.
	if got := RetiredKeywordHint("admin-distances"); got != "" {
		t.Errorf("a name that was never a keyword produced a hint: %q", got)
	}
}

// VALIDATES: spec-firewall-remote-group AC-11 -- the retired domain-group
// keywords produce parse errors pointing the operator to policy address-group
// <name> dns and source-address/destination-address @<name>.
// PREVENTS: removing firewall domain-group without leaving clear migration
// guidance when an operator parses a config carrying the old keywords.
func TestDomainGroupKeywordsAreRetiredNotSilent(t *testing.T) {
	cases := []struct {
		keyword string
		wants   []string
	}{
		{
			keyword: "domain-group",
			wants:   []string{"policy address-group <name> dns", "source-address @<name>", "destination-address @<name>"},
		},
		{
			keyword: "source-domain-group",
			wants:   []string{"source-address @<name>", "policy address-group <name> dns"},
		},
		{
			keyword: "destination-domain-group",
			wants:   []string{"destination-address @<name>", "policy address-group <name> dns"},
		},
	}
	for _, tc := range cases {
		hint := RetiredKeywordHint(tc.keyword)
		require.NotEmpty(t, hint, "%s must produce a retired-keyword hint", tc.keyword)
		for _, want := range tc.wants {
			require.Contains(t, hint, want, "%s hint missing %q", tc.keyword, want)
		}
	}

	t.Cleanup(ResetDeclaredSchemasForTest())
	registerRealYANGModuleForTest(t, "ze-firewall-conf.yang", "../firewall/yang/ze-firewall-conf.yang")
	schema, err := YANGSchema()
	require.NoError(t, err)

	_, err = NewParser(schema).Parse(`firewall { domain-group cdn { domain-names [ example.net ]; } }`)
	require.ErrorContains(t, err, "domain-group is retired")
	require.ErrorContains(t, err, "policy address-group <name> dns")
	require.ErrorContains(t, err, "source-address @<name>")

	_, err = NewParser(schema).Parse(`firewall { table t { family inet; chain c { term allow { when { source-domain-group cdn; } then { accept; } } } } }`)
	require.ErrorContains(t, err, "source-domain-group is retired")
	require.ErrorContains(t, err, "source-address @<name>")
	require.ErrorContains(t, err, "policy address-group <name> dns")

	_, err = NewParser(schema).Parse(`firewall { table t { family inet; chain c { term allow { when { destination-domain-group cdn; } then { accept; } } } } }`)
	require.ErrorContains(t, err, "destination-domain-group is retired")
	require.ErrorContains(t, err, "destination-address @<name>")
	require.ErrorContains(t, err, "policy address-group <name> dns")
}
