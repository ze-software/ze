// Design: docs/architecture/cli/command-namespacing.md -- a leaf that names a network instance

package bfd

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance"
)

// VALIDATES: AC-22 and AC-24: the `network-instance` of a BFD session, in both session
// lists, takes default, no leaf and a configured instance. A name with no
// instance is refused, on a router with an instance and on one without. The
// refusal names the session, the instance, and the block that configures it.
// PREVENTS: a session bound to a VRF device somebody made by hand, which Ze
// does not own and cannot follow.
// MUTATION: give the network-instance leaf of ze-bfd-conf.yang the type string, and no case
// is refused. The words "configure" and "instance green" of the fix come from
// checkInstanceName in internal/plugins/networkinstance/reference.go.
func TestBFDVRFNamesInstance(t *testing.T) {
	validator, err := config.YANGValidator()
	if err != nil {
		t.Fatalf("YANGValidator: %v", err)
	}
	const red = "network { instance red { table 1001; } } "
	cases := []struct {
		name    string
		network string
		vrf     string
		refused bool
	}{
		{name: "no leaf, no instance"},
		{name: "default, no instance", vrf: "network-instance default;"},
		{name: "default, with an instance", network: red, vrf: "network-instance default;"},
		{name: "configured instance", network: red, vrf: "network-instance red;"},
		{name: "unknown, no instance", vrf: "network-instance green;", refused: true},
		{name: "unknown, with an instance", network: red, vrf: "network-instance green;", refused: true},
	}
	for _, list := range []string{"single-hop-session", "multi-hop-session"} {
		for _, tc := range cases {
			t.Run(list+"/"+tc.name, func(t *testing.T) {
				tree, err := config.ParseTreeForValidation(tc.network +
					"bfd { " + list + " 192.0.2.7 { local 192.0.2.1; " + tc.vrf + " } }")
				if err != nil {
					t.Fatalf("parse: %v", err)
				}
				failures := validator.ValidateReferences(tree.ToPluginMap())
				if !tc.refused {
					if len(failures) != 0 {
						t.Fatalf("refused: %+v", failures)
					}
					return
				}
				if len(failures) != 1 {
					t.Fatalf("%d failures, want 1: %+v", len(failures), failures)
				}
				for _, want := range []string{list, "192.0.2.7", "network-instance"} {
					if !strings.Contains(failures[0].Path, want) {
						t.Errorf("path %q does not name %q", failures[0].Path, want)
					}
				}
				for _, want := range []string{`"green"`, "configure", "instance green"} {
					if !strings.Contains(failures[0].Message, want) {
						t.Errorf("message %q does not hold %q", failures[0].Message, want)
					}
				}
			})
		}
	}
}

// VALIDATES: the sessions of the default instance register the interface and
// the local addresses they name, each with the path an operator types. A
// session with `network-instance red` registers nothing: that is how one names a member.
// PREVENTS: a session of the default instance on an interface that left it,
// accepted at commit and down ever after.
// MUTATION: drop the instance comparison of defaultSessionValues, or one of the two
// registrations.
func TestDefaultBFDSessionsRegisterTheirInterfaces(t *testing.T) {
	tree, err := config.ParseTreeForValidation("bfd { " +
		"single-hop-session 192.0.2.7 { interface eth0; local 192.0.2.1; } " +
		"single-hop-session 192.0.2.8 { interface eth1; local 192.0.2.2; network-instance red; } " +
		"multi-hop-session 198.51.100.7 { local 10.0.0.1; } " +
		"multi-hop-session 198.51.100.8 { local 10.0.0.2; network-instance red; } }")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	root := tree.ToPluginMap()
	want := map[string][]ni.InterfaceUseValue{
		"bfd/single-hop-session/interface": {
			{Value: "eth0", Path: "bfd single-hop-session 192.0.2.7 interface eth0"},
		},
		"bfd/multi-hop-session/local": {
			{Value: "192.0.2.1", Path: "bfd single-hop-session 192.0.2.7 interface eth0 local"},
			{Value: "10.0.0.1", Path: "bfd multi-hop-session 198.51.100.7 local 10.0.0.1"},
		},
	}
	for path, values := range want {
		uses := slices.DeleteFunc(ni.InterfaceUses(), func(use ni.InterfaceUse) bool {
			return !slices.Contains(use.SchemaPaths, path)
		})
		if len(uses) != 1 {
			t.Fatalf("%s: %d registrations, want 1", path, len(uses))
		}
		if got := uses[0].Values(root); !slices.Equal(got, values) {
			t.Errorf("%s: values = %+v, want %+v", path, got, values)
		}
	}
}
