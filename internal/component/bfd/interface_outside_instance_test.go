// Design: docs/architecture/cli/command-namespacing.md -- a leaf that names a network instance

package bfd

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: AC-24: the config check compares the interface of a single-hop session with
// the members of its instance, in both directions. A session of red on an interface of the
// default instance or of blue is refused, and so is one of the default instance on a member
// of red. The refusal says which interface and instance, and how to correct it.
// PREVENTS: a session that is accepted at commit and never comes up, because its socket is
// bound to a device the interface is not in.
// MUTATION: drop InInstance from the registration (the two cases of red), or Values (the
// case of the default instance).
func TestBFDInterfaceIsInTheInstanceOfItsSession(t *testing.T) {
	const network = "interface { ethernet eth0 { } ethernet eth1 { } ethernet eth2 { } } network { " +
		"instance red { table 1001; interface [ eth1 ]; } instance blue { table 1002; interface [ eth2 ]; } } "
	for name, tc := range map[string]struct {
		session string
		problem string
		fix     string
	}{
		"member":                {session: "interface eth1; network-instance red;"},
		"default on default":    {session: "interface eth0;"},
		"red with no interface": {session: "network-instance red;"},
		"red on default": {session: "interface eth0; network-instance red;",
			problem: `interface "eth0" is not in network instance red`, fix: "fix: set network instance red interface eth0"},
		"red on blue": {session: "interface eth2; network-instance red;",
			problem: `interface "eth2" belongs to network instance blue, not to network instance red`,
			fix:     "fix: delete network instance blue interface eth2, then set network instance red interface eth2"},
		"default on red": {session: "interface eth1;",
			problem: `interface "eth1" belongs to network instance red`, fix: "fix: delete network instance red interface eth1"},
	} {
		t.Run(name, func(t *testing.T) {
			tree, err := config.ParseTreeForValidation(network +
				"bfd { single-hop-session 192.0.2.7 { local 192.0.2.1; " + tc.session + " } }")
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			root := tree.ToPluginMap()
			instances, err := ni.ParseMap(root)
			if err != nil {
				t.Fatalf("ParseMap: %v", err)
			}
			err = ni.ValidateInterfaceUses(instances, root, []string{"ethernet"})
			if tc.problem == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("accepted")
			}
			for _, want := range []string{"bfd single-hop-session 192.0.2.7", tc.problem, tc.fix} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal does not hold %q: %v", want, err)
				}
			}
		})
	}
}
