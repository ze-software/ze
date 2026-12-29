// Design: docs/architecture/doctor-and-health-checks.md -- the listener probe of an address no interface has
// Related: checks_listener.go -- extractBGPListeners, dedupeListeners, listenerProbeFinding

package doctor

import (
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpPeerTree is a peer with one local and one remote address, as the config
// tree holds it. An empty local leaves the leaf unset.
func bgpPeerTree(local, remote string) *config.Tree {
	peer := config.NewTree()
	connection := peer.GetOrCreateContainer("connection")
	if local != "" {
		connection.GetOrCreateContainer("local").Set("ip", local)
	}
	connection.GetOrCreateContainer("remote").Set("ip", remote)
	return peer
}

// TestBGPListenerFindingNamesTheSetting checks which setting the probe's finding
// corrects when no interface has the configured address.
//
// Method: trees whose peers ask for 192.0.2.10:179, judged as the runner does
// (extract, merge, finding) with a bind refused with EADDRNOTAVAIL. No interface
// of a test host is in 192.0.2.0/24, so the value of the setting stays open.
//
// VALIDATES: doctor names the `connection local ip` of the peer, inside its group,
// and names no setting when two peers ask for the address.
// PREVENTS: "fix: ip -brief address show" for a wrong Ze configuration.
func TestBGPListenerFindingNamesTheSetting(t *testing.T) {
	alone := config.NewTree()
	alone.GetOrCreateContainer("bgp").AddListEntry("peer", "paris", bgpPeerTree("192.0.2.10", "192.0.2.3"))

	grouped := config.NewTree()
	group := config.NewTree()
	group.GetOrCreateContainer("connection").GetOrCreateContainer("local").Set("ip", "192.0.2.10")
	group.AddListEntry("peer", "paris", bgpPeerTree("", "192.0.2.3"))
	grouped.GetOrCreateContainer("bgp").AddListEntry("group", "transit", group)

	shared := config.NewTree()
	shared.GetOrCreateContainer("bgp").AddListEntry("peer", "paris", bgpPeerTree("192.0.2.10", "192.0.2.3"))
	shared.GetOrCreateContainer("bgp").AddListEntry("peer", "rome", bgpPeerTree("192.0.2.10", "192.0.2.4"))

	cases := []struct {
		name   string
		tree   *config.Tree
		remote string
		fix    string
	}{
		{"one peer", alone, "192.0.2.3", "set bgp peer paris connection local ip <address>"},
		{"one peer of a group", grouped, "192.0.2.3", "set bgp group transit peer paris connection local ip <address>"},
		{"two peers", shared, "192.0.2.3", "add 192.0.2.10 to an interface, or configure an address that an interface has"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			listeners := dedupeListeners(extractBGPListeners(tc.tree))
			require.Len(t, listeners, 1)
			assert.Equal(t, tc.remote, listeners[0].remote)
			finding := listenerProbeFinding(&textbuf.Buffer{}, listeners[0], bgpProbeRefusal(syscall.EADDRNOTAVAIL))
			assert.Equal(t, tc.fix, finding.Fix)
			assert.Contains(t, finding.Message, "Check with `show interface`")
		})
	}
}

// TestBGPListenerFindingLeavesAConfiguredAddressAlone checks a configuration whose
// interface block has the address, on a host that does not have it yet.
//
// VALIDATES: doctor proposes no change of the peer. The same tree without the
// interface block does get the set command.
// PREVENTS: a fix that breaks a right configuration, given to every operator who
// runs doctor before the first start.
func TestBGPListenerFindingLeavesAConfiguredAddressAlone(t *testing.T) {
	old := listenerProbe
	listenerProbe = func(serviceListener) error { return bgpProbeRefusal(syscall.EADDRNOTAVAIL) }
	t.Cleanup(func() { listenerProbe = old })
	tree := config.NewTree()
	tree.GetOrCreateContainer("bgp").AddListEntry("peer", "paris", bgpPeerTree("192.0.2.10", "192.0.2.3"))
	finding := func() diagnostic.Diagnostic {
		t.Helper()
		for _, found := range checkListeners(tree, false) {
			if found.Code == diagnostic.CodeDoctorBGPListen {
				return found
			}
		}
		t.Fatal("doctor has no finding about the BGP listener")
		return diagnostic.Diagnostic{}
	}
	assert.Equal(t, "set bgp peer paris connection local ip <address>", finding().Fix)

	unit := config.NewTree()
	unit.GetOrCreateContainer("ipv4").AppendValue("address", "192.0.2.10/24")
	port := config.NewTree()
	port.AddListEntry("unit", "0", unit)
	tree.GetOrCreateContainer("interface").AddListEntry("ethernet", "eth0", port)
	found := finding()
	assert.Equal(t, "ze show interface", found.Fix)
	assert.Contains(t, found.Message, "The interface configuration has it")
}
