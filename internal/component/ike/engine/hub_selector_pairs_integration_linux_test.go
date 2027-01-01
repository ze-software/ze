//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Policy ownership, one selector and several entries
// Related: child.go -- createFirstChildSA, childInstalledPolicies and removeChildSA, the producers of the entries
// Related: ../dataplane/policy_final.go -- the order of the entries of one selector, whose effect this reads in the kernel
// Related: spd_peer_selector_integration_linux_test.go -- peerSelectorKernelPolicy and peerSelectorWantProtect, the kernel reads
// Related: rfc4301_espform_policy_integration_linux_test.go -- newEspPolLab and espPolSPD, the lab

package engine

import (
	"log/slog"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// hubSpoke is one spoke of a hub with one traffic selector for each pair of spokes: what
// the hub's tunnel to it carries, from the networks of the other spokes to its own.
type hubSpoke struct {
	name          string
	outer         string
	local, remote string
	// priority is the policy-priority of the peer. Zero is the default, PriorityChildSA.
	priority uint32
}

// up brings the tunnel to the spoke up, as an IKE_AUTH exchange that negotiated its
// selector does, and answers its IKE SA and its Child SA.
func (s *hubSpoke) up(t *testing.T, step string, registry *innerSelectorRegistry, log *slog.Logger) (*SA, *ChildSA) {
	t.Helper()
	sa := testSA()
	sa.PeerName = s.name
	sa.PeerCfg.RemoteAddress, sa.PeerCfg.PolicyPriority = s.outer, s.priority
	sa.IsInitiator = true
	sa.innerSelectors = registry
	sa.NegotiatedTSi, sa.NegotiatedTSr = mustCIDRNet(t, s.local), mustCIDRNet(t, s.remote)
	child, err := createFirstChildSA(sa, testESPGroup(), espPolZeOuter, s.outer, 0, dataplane.Get(), log)
	if err != nil {
		t.Fatalf("%s: the tunnel to %s does not come up: %v", step, s.name, err)
	}
	t.Cleanup(child.Clear)
	if !child.ESPInstalled {
		t.Fatalf("%s: the Child SA of %s was not installed into XFRM", step, s.name)
	}
	return sa, child
}

// hubWantTunnel fails the test unless the kernel holds the PROTECT policies of child on
// its inbound, forward and outbound selectors, each listed for its peer.
func hubWantTunnel(t *testing.T, step string, child *ChildSA) {
	t.Helper()
	for _, dir := range []dataplane.SADir{dataplane.SADirIn, dataplane.SADirFwd, dataplane.SADirOut} {
		protect := childPolicies(child, dir)[0]
		peerSelectorWantProtect(t, step+", "+child.Owner+", "+dirLabel(dir), &protect)
	}
}

// TestHubWithASelectorForEachPair proves that both tunnels of a hub that has one traffic
// selector for each pair of spokes come up and stay, whichever comes first, through a
// rekey of each and until each leaves.
//
// The tunnel to spoke-a carries 10.2.0.0/16 to 10.1.0.0/16, and the tunnel to spoke-b the
// reverse. Linux keeps one policy per selector, direction and if_id
// (xfrm_policy_insert_list). The entry that hands on what one tunnel brings
// (appendChildDeliveryPolicy) is then one kernel policy with the OUT PROTECT policy of
// the other, and its outbound forward entry one with the FWD PROTECT policy of the other.
//
// RFC 4301 Section 5.1, step 3a: "If there is a match, then process the packet as
// specified by the matching cache entry, i.e., BYPASS, DISCARD, or PROTECT using AH or
// ESP." What spoke-b sends to spoke-a must match the PROTECT policy of spoke-a's tunnel,
// so the PROTECT policy is the one the kernel must hold.
//
// Method: the netns lab with the real XFRM backend and the catch-all `unmatched discard`,
// so what replaces and what refuses is the kernel's own rule. Once for each order of
// arrival, reading the kernel through ListPolicies after each step: both tunnels come up,
// both are rekeyed through applyChildRekeyResponse and lose the retired pair, the first
// leaves, and the second leaves. After the first one left, the other tunnel still has its
// three PROTECT policies, and the kernel holds the hold of the gone tunnel on the selector
// that was shared, so a packet from one spoke to the other is dropped and not handed on. After
// both left and the peers left the configuration too, the kernel
// holds no policy between the two networks. The two orders run in one test body, because the lab's
// namespaces belong to the locked thread.
//
// MUTATION: making sharesSelector (dataplane/policy_final.go) answer false for
// policyPlacePassOn refuses the second tunnel with PolicyOwnedError, which is what it met
// before the ledger kept a list. Making takeOver answer (false, nil) before its install
// leaves the shared selector empty once the first tunnel left. Placing policyPlaceHold behind
// policyPlacePassOn leaves the delivery entry of the other tunnel there, a bypass.
//
//ze:guest-root
func TestHubWithASelectorForEachPair(t *testing.T) {
	newEspPolLab(t)
	espPolSPD(t)
	log := slogutil.DiscardLogger()
	spokeA := hubSpoke{name: "spoke-a", outer: espPolPeerOuter, local: "10.2.0.0/16", remote: "10.1.0.0/16"}
	spokeB := hubSpoke{name: "spoke-b", outer: "192.0.2.3", local: "10.1.0.0/16", remote: "10.2.0.0/16"}

	hub := &ipsec.IPsecConfig{Peers: map[string]ipsec.SiteToSitePeer{
		spokeA.name: holdPeer(t, spokeA.name, spokeA.outer, spokeA.local, spokeA.remote, dataplane.PriorityChildSA),
		spokeB.name: holdPeer(t, spokeB.name, spokeB.outer, spokeB.local, spokeB.remote, dataplane.PriorityChildSA),
	}}
	state := &ikeEngineState{log: log}

	for _, order := range [][2]*hubSpoke{{&spokeA, &spokeB}, {&spokeB, &spokeA}} {
		if _, refused := state.installHolds(dataplane.Get(), hub); len(refused) > 0 {
			t.Fatalf("%s first: the kernel refuses a hold: %v", order[0].name, refused)
		}
		registry := newInnerSelectorRegistry()
		arrival := order[0].name + " first"
		firstSA, first := order[0].up(t, arrival, registry, log)
		hubWantTunnel(t, arrival+": one tunnel up", first)
		secondSA, second := order[1].up(t, arrival, registry, log)
		hubWantTunnel(t, arrival+": both tunnels up", first)
		hubWantTunnel(t, arrival+": both tunnels up", second)

		first = hubRekey(t, arrival, firstSA, first, 0x55667788, log)
		hubWantTunnel(t, arrival+": the first rekeyed", first)
		hubWantTunnel(t, arrival+": the first rekeyed", second)
		second = hubRekey(t, arrival, secondSA, second, 0x66778899, log)
		hubWantTunnel(t, arrival+": the second rekeyed", first)
		hubWantTunnel(t, arrival+": the second rekeyed", second)

		shared := childPolicies(first, dataplane.SADirOut)[0]
		removeChildSA(first, dataplane.Get(), log)
		hubWantTunnel(t, arrival+": the first left", second)
		// The action and the rank come from the kernel. The role comes from the ledger.
		if got := peerSelectorKernelPolicy(t, &shared); got.Action != dataplane.SPActionDiscard || got.Priority != dataplane.PriorityTunnelHold {
			t.Fatalf("%s: the first left, and the kernel holds action %v at rank %d (role %v, listed for %q) on %v to %v, want its hold",
				arrival, got.Action, got.Priority, got.Role, got.Owner, shared.Src, shared.Dst)
		}

		removeChildSA(second, dataplane.Get(), log)
		state.pruneHolds(dataplane.Get(), nil)
		hubWantNoPolicyBetween(t, arrival+": both left", spokeA.local, spokeA.remote)
	}
}

// hubRekey rekeys old as the exchange initiator and removes the retired pair, which the
// peer's Delete does.
func hubRekey(t *testing.T, step string, sa *SA, old *ChildSA, inboundSPI uint32, log *slog.Logger) *ChildSA {
	t.Helper()
	pending := &pendingRekey{
		kind:          rekeyChild,
		localNonce:    make([]byte, nonceLen),
		newInboundSPI: inboundSPI,
		oldChild:      old,
	}
	inner := append([]wire.PayloadEntry{
		{Payload: espSAPayload(0x99AABBCC)},
		{Payload: &wire.PayloadNonce{NonceData: make([]byte, nonceLen)}},
	}, childRekeyAnswerTS(t, old)...)
	replacement, err := applyChildRekeyResponse(sa, pending, inner, dataplane.Get(), log)
	if err != nil {
		t.Fatalf("%s: the rekey of %s: %v", step, old.Owner, err)
	}
	t.Cleanup(replacement.Clear)
	removeChildSAExcept(old, replacement, dataplane.Get(), log)
	return replacement
}

// hubWantNoPolicyBetween fails the test when the kernel still holds a policy between the
// two networks, in either orientation. It reads the prefixes, which the kernel answers,
// and not the role or the owner, which the ledger answers: a policy the ledger forgot is
// listed with neither.
func hubWantNoPolicyBetween(t *testing.T, step, one, other string) {
	t.Helper()
	policies, err := dataplane.Get().ListPolicies()
	if err != nil {
		t.Fatalf("%s: read back the SPD: %v", step, err)
	}
	for i := range policies {
		got := &policies[i]
		if got.PerSocket {
			continue
		}
		pair := [2]string{got.Src.String(), got.Dst.String()}
		if pair == [2]string{one, other} || pair == [2]string{other, one} {
			t.Errorf("%s: the kernel still holds a %s policy %v to %v (action %v, role %v, listed for %q)",
				step, dirLabel(got.Dir), got.Src, got.Dst, got.Action, got.Role, got.Owner)
		}
	}
}
