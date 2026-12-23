// Design: docs/architecture/config/apply-ordering.md -- phase 2, stop the binder whose address moves
// Related: operation_disturbed_test.go -- the same for an address that moves between two interfaces

package plugin

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	twoCards = `{"interface":{"backend":"kernel","dummy":{` +
		`"zdiag0":{"unit":{"0":{"ipv4":{"address":["10.90.0.1/24"]}}}},` +
		`"zdiag1":{"unit":{"0":{"ipv4":{"address":["10.91.0.1/24"]}}}}}}}`
	noInstance   = `{}`
	card0InRed   = `{"network":{"instance":{"red":{"table":"1001","interface":["zdiag0"]}}}}`
	card1InRed   = `{"network":{"instance":{"red":{"table":"1001","interface":["zdiag1"]}}}}`
	stopTheEdge  = "bgp-remove-peer-edge"
	startTheEdge = "bgp-add-peer-edge"
)

// peerOn answers the bgp root whose one peer has this local address.
func peerOn(t *testing.T, address string) string {
	t.Helper()
	root := strings.Replace(bgpRootPeerOn109001, `"ip":"10.90.0.1"`, `"ip":"`+address+`"`, 1)
	require.Contains(t, root, `"ip":"`+address+`"`)
	return root
}

// VALIDATES: spec-vrf-3-linux-instances AC-28 -- a commit in which an interface joins or
// leaves an instance stops the session of a peer once and starts it once: a peer that moves
// its local address in that commit from the interface that joins to one that stays, the same
// the other way round, and a peer whose local address is `auto`. The stop comes before the
// first address goes, and the start after the last one is there. A peer on another address
// keeps its session, and so does each peer when no address of the default instance moves.
// Method: the two decomposers of the running code answer the operations, and the planner
// sorts them.
// PREVENTS: a session that restarts twice in one commit, once for its own change and once for
// the address, and one that comes up on an address which is about to leave.
//
// MUTATION: drop the `continue` behind the pair that peerBindingDisturbed gives, and the
// session of "the peer moves off it" is stopped twice. Make peerBindingDisturbed answer false
// for an address that is not configured, and `auto` keeps its session. Drop the Consumes of
// bgpPeerOperation, and the start is not behind the addresses.
func TestBGPRestartsAPeerOnceForAnInstance(t *testing.T) {
	for _, tc := range []struct {
		name             string
		from, to         string // The network root.
		active, wanted   string // The local address of the peer.
		restarts         bool
		goes, comesFirst string // The address operations that the restart is around.
	}{
		{
			name: "an interface joins and the peer moves off it", from: noInstance, to: card0InRed,
			active: "10.90.0.1", wanted: "10.91.0.1", restarts: true,
			goes: "interface-remove-address-zdiag0-10.90.0.1_24",
		},
		{
			name: "an interface leaves and the peer moves onto it", from: card0InRed, to: noInstance,
			active: "10.91.0.1", wanted: "10.90.0.1", restarts: true,
			comesFirst: "interface-add-address-zdiag0-10.90.0.1_24",
		},
		{
			name: "an interface joins and the peer is auto", from: noInstance, to: card0InRed,
			active: "auto", wanted: "auto", restarts: true,
			goes: "interface-remove-address-zdiag0-10.90.0.1_24",
		},
		{
			name: "an interface leaves and the peer is auto", from: card0InRed, to: noInstance,
			active: "auto", wanted: "auto", restarts: true,
			comesFirst: "interface-add-address-zdiag0-10.90.0.1_24",
		},
		{
			name: "two interfaces change places and the peer is auto", from: card0InRed, to: card1InRed,
			active: "auto", wanted: "auto", restarts: true,
			goes: "interface-remove-address-zdiag1-10.91.0.1_24", comesFirst: "interface-add-address-zdiag0-10.90.0.1_24",
		},
		{
			name: "an interface joins and the peer is on the other", from: noInstance, to: card0InRed,
			active: "10.91.0.1", wanted: "10.91.0.1",
		},
		{
			name: "nothing moves", from: card0InRed, to: card0InRed,
			active: "auto", wanted: "auto",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decompose, ok := tx.OperationDecomposerFor("interface")
			require.True(t, ok, "the interface root registers its decomposer in init()")
			ops, err := decompose(t.Context(), tx.DecomposeRequest{
				TransactionID: "tx-instance", Root: "interface", ActiveRoot: twoCards, CandidateRoot: twoCards,
				Further: map[string]tx.RootSides{networkinstance.ConfigRoot: {Active: tc.from, Candidate: tc.to}},
			})
			require.NoError(t, err)

			request := tx.DecomposeRequest{
				TransactionID: "tx-instance", Root: configRootBGP,
				ActiveRoot: peerOn(t, tc.active), CandidateRoot: peerOn(t, tc.wanted),
				DisturbedAddresses: tx.DisturbedAddresses(ops),
			}
			if tc.active != tc.wanted {
				request.Diff = tx.DiffSection{
					Root:    configRootBGP,
					Changed: `{"bgp/peer/edge/connection/local/ip":{"old":"` + tc.active + `","new":"` + tc.wanted + `"}}`,
				}
			}
			ofPeer, err := decomposeBGPOperations(t.Context(), request)
			require.NoError(t, err)

			order := sortOperations(t, append(slices.Clone(ops), ofPeer...))
			count := func(id string) (n int) {
				for _, held := range order {
					if held == id {
						n++
					}
				}
				return n
			}
			if !tc.restarts {
				assert.Zero(t, count(stopTheEdge)+count(startTheEdge), "the session stays up; the plan is %v", order)
				return
			}
			require.Equal(t, 1, count(stopTheEdge), "one stop in %v", order)
			require.Equal(t, 1, count(startTheEdge), "one start in %v", order)
			stop, start := slices.Index(order, stopTheEdge), slices.Index(order, startTheEdge)
			assert.Less(t, stop, start)
			for _, address := range []string{tc.goes, tc.comesFirst} {
				if address == "" {
					continue
				}
				at := slices.Index(order, address)
				require.GreaterOrEqual(t, at, 0, "%s is not in the plan %v", address, order)
				assert.Greater(t, at, stop, "the session stops before %s; the plan is %v", address, order)
				assert.Less(t, at, start, "the session starts after %s; the plan is %v", address, order)
			}
		})
	}
}
