// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Policy ownership, one selector and several entries
// Related: child.go -- removeChildSAKeeping and policiesNotIn, the removal under test
// Related: child_policy_survival_test.go -- spdDP, and the removals of Child SAs that share every policy
// Related: child_forward_policy_test.go -- forwardPolicyDP
// Related: mobike.go -- migrateMobikeChild, which moves the policies two Child SAs share once
// Related: inner_selectors.go -- installedOf, the Child SAs of one peer that are installed
// Related: rfc3948_inner_selector_test.go -- innerPeerSA and innerAuthChild, a handshake's Child SA

package engine

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"reflect"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// sharedPair is one negotiated pair of a Child SA whose local side is the hub's network.
func sharedPair(t *testing.T, remote string) tsPair {
	t.Helper()
	return tsPair{
		I: tsSelector{Net: mustNet(t, "10.2.0.0/16"), Port: ipsec.AnyPort()},
		R: tsSelector{Net: mustNet(t, remote), Port: ipsec.AnyPort()},
	}
}

// sharedChild builds and installs a policy-based tunnel's Child SA that carries one pair
// for each remote network, with every policy childInstalledPolicies names.
func sharedChild(t *testing.T, dp *forwardPolicyDP, spi uint32, remotes ...string) *ChildSA {
	t.Helper()
	child := testChildOnSelector(spi, spi+1)
	child.forwardPolicy = true
	child.SelectorsLocalIsTSi = true
	for _, remote := range remotes {
		child.Selectors = append(child.Selectors, sharedPair(t, remote))
	}
	policies := childInstalledPolicies(child)
	if len(policies) != 5*len(remotes) {
		t.Fatalf("%d pairs install %d policies, want five each: in, forward, out, outbound forward and delivery", len(remotes), len(policies))
	}
	for i := range policies {
		if err := dp.InstallPolicy(policies[i]); err != nil {
			t.Fatalf("install: %v", err)
		}
	}
	return child
}

// sharedWantOnly fails the test unless dp holds the policies of the Child SAs in want and
// no other.
func sharedWantOnly(t *testing.T, dp *forwardPolicyDP, want ...*ChildSA) {
	t.Helper()
	wanted := map[spdKey]bool{}
	for _, child := range want {
		policies := childInstalledPolicies(child)
		for i := range policies {
			p := &policies[i]
			wanted[spdKeyOf(*p)] = true
			held, ok := dp.policies[spdKeyOf(*p)]
			if !ok {
				t.Errorf("the surviving Child SA %#x lost its %s policy %v to %v", child.InboundSPI, dirLabel(p.Dir), p.Src, p.Dst)
				continue
			}
			if held.Action != p.Action {
				t.Errorf("the %s policy %v to %v has action %v, want %v", dirLabel(p.Dir), p.Src, p.Dst, held.Action, p.Action)
			}
		}
	}
	for key := range dp.policies {
		if !wanted[key] {
			t.Errorf("the dataplane still holds the %s policy %s to %s, which no Child SA needs", dirLabel(key.dir), key.src, key.dst)
		}
	}
}

// VALIDATES: a Child SA that goes takes exactly the policies no surviving Child SA
// installs, whatever part of them the two share.
// PREVENTS: a rekey that the peer answered with more pairs, {X} with {X, Y}, removing the
// policies of X from the live tunnel. On a hub another peer's delivery entry then takes
// their place, and the tunnel's traffic leaves in the clear until the next rekey.
//
// Method: both Child SAs installed in a dataplane that keeps one policy for each
// selector, the first one removed with the second as its survivor, and the policies left
// compared with those the survivor installs.
//
// MUTATION: making policiesNotIn return policies as they are when samePolicySelector
// answers false, which is the whole-or-nothing rule there was, fails every case but "the
// same pairs".
func TestRemovedChildKeepsEachPolicyASurvivorNeeds(t *testing.T) {
	const x, y, z = "10.1.0.0/16", "10.3.0.0/16", "10.4.0.0/16"
	for _, tc := range []struct {
		name      string
		old, next []string
	}{
		{"the same pairs", []string{x}, []string{x}},
		{"one more pair behind", []string{x}, []string{x, y}},
		{"one more pair in front", []string{x}, []string{y, x}},
		{"one pair less", []string{x, y}, []string{x}},
		{"the same pairs in another order", []string{x, y}, []string{y, x}},
		{"one pair exchanged", []string{x, y}, []string{x, z}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dp := &forwardPolicyDP{spdDP: newSPDDP()}
			old := sharedChild(t, dp, 0x1001, tc.old...)
			next := sharedChild(t, dp, 0x2001, tc.next...)
			removeChildSAExcept(old, next, dp, slogutil.DiscardLogger())
			sharedWantOnly(t, dp, next)
			removeChildSA(next, dp, slogutil.DiscardLogger())
			sharedWantOnly(t, dp)
		})
	}
}

// VALIDATES: a peer's Delete of the live Child SA keeps the policies that the superseded
// Child SA needs and those that the pending one needs, when neither needs all of them.
// PREVENTS: the removal asking one survivor alone, which takes the policy of the other.
//
// MUTATION: handing closeDesignatedChildSAs' removal firstSharingSelector's answer alone
// removes the policies of the pending Child SA.
func TestPeerDeleteKeepsThePoliciesOfBothSurvivors(t *testing.T) {
	const x, y, z = "10.1.0.0/16", "10.3.0.0/16", "10.4.0.0/16"
	dp := &forwardPolicyDP{spdDP: newSPDDP()}
	superseded := sharedChild(t, dp, 0x1001, x)
	live := sharedChild(t, dp, 0x2001, x, y, z)
	pending := sharedChild(t, dp, 0x3001, y)
	ps := &PeerSession{peerName: testPolicyOwner, supersededChild: superseded}
	ps.setChildSA(live)
	ps.setPendingChild(pending)

	if _, down := ps.closeDesignatedChildSAs(espDeletePayload([]uint32{live.OutboundSPI}), dp, slogutil.DiscardLogger()); !down {
		t.Fatal("the peer's Delete of the live Child SA did not report the session child down")
	}
	sharedWantOnly(t, dp, superseded, pending)
}

// VALIDATES: of two survivors that each share a part, firstSharingSelector answers the one
// that shares more, and none when nothing is shared.
//
// MUTATION: answering the first survivor that shares anything returns the one with X.
func TestFirstSharingSelectorAnswersTheSurvivorThatSharesMost(t *testing.T) {
	const x, y, z = "10.1.0.0/16", "10.3.0.0/16", "10.4.0.0/16"
	dp := &forwardPolicyDP{spdDP: newSPDDP()}
	child := sharedChild(t, dp, 0x1001, x, y)
	one := sharedChild(t, dp, 0x2001, x)
	both := sharedChild(t, dp, 0x3001, x, y, z)
	none := sharedChild(t, dp, 0x4001, z)
	if got := firstSharingSelector(child, nil, one, both); got != both {
		t.Errorf("the survivor is %+v, want the one that shares both pairs", got)
	}
	if got := firstSharingSelector(child, nil, none); got != nil {
		t.Errorf("a Child SA with another pair is answered as a survivor: %+v", got)
	}
}

// VALIDATES: a stranded PROTECT policy is not adopted by the install of a delivery entry
// on its selector, and is by the install of a PROTECT policy.
// PREVENTS: the retry of its removal being forgotten while the kernel still holds it.
//
// MUTATION: dropping the protects comparison in installsSelector fails the first check.
func TestInstallsSelectorTellsADeliveryEntryFromATunnelPolicy(t *testing.T) {
	protect := dataplane.SPParams{
		Src: mustNet(t, "10.2.0.0/16"), Dst: mustNet(t, "10.1.0.0/16"), Dir: dataplane.SADirOut, Owner: "spoke-a",
	}
	delivery := protect
	delivery.Action = dataplane.SPActionBypass
	if installsSelector([]dataplane.SPParams{delivery}, &protect) {
		t.Error("the install of a delivery entry counts as the install of the PROTECT policy on its selector")
	}
	if !installsSelector([]dataplane.SPParams{delivery, protect}, &protect) {
		t.Error("the install of the PROTECT policy itself does not count")
	}
}

// VALIDATES: a session that ends keeps the policies of the parallel handshake's pending
// Child SA, also one that the superseded Child SA has and the live one has not.
// PREVENTS: the promoted tunnel coming up without that policy, because the superseded
// Child SA was removed with the live one as its only survivor.
//
// MUTATION: removeChildSAExcept(old, firstSharingSelector(old, live, pending), dp, log) in
// cleanupChild answers the live Child SA and removes the policies of the pending one.
func TestCleanupChildKeepsThePoliciesOfEachSurvivor(t *testing.T) {
	const x, y = "10.1.0.0/16", "10.3.0.0/16"
	dp := &forwardPolicyDP{spdDP: newSPDDP()}
	superseded := sharedChild(t, dp, 0x1001, x, y)
	live := sharedChild(t, dp, 0x2001, x)
	pending := sharedChild(t, dp, 0x3001, y)
	ps := &PeerSession{peerName: testPolicyOwner, supersededChild: superseded}
	ps.setChildSA(live)
	ps.setPendingChild(pending)

	ps.cleanupChild(dp, nil, slogutil.DiscardLogger())

	sharedWantOnly(t, dp, pending)
}

// sharedMigrateDP moves a tunnel as xfrmMobikeBackend.MigrateTunnel does, over the
// policies of spdDP. It refuses what prepareMigration refuses: a policy that does not name
// the old endpoints, in the request or in the kernel, and a list that is not nil and
// lacks a direction.
type sharedMigrateDP struct {
	*forwardPolicyDP
	moved []dataplane.TunnelMigration
}

func (d *sharedMigrateDP) MigrateTunnel(m dataplane.TunnelMigration) error {
	var inbound, outbound bool
	for i := range m.Policies {
		p := &m.Policies[i]
		oldSrc, oldDst := m.OldRemote, m.OldLocal
		if p.Dir == dataplane.SADirOut {
			oldSrc, oldDst = m.OldLocal, m.OldRemote
			outbound = true
		}
		if p.Dir == dataplane.SADirIn {
			inbound = true
		}
		held, ok := d.policies[spdKeyOf(*p)]
		if !ok {
			return fmt.Errorf("the %s policy %v to %v does not exist", dirLabel(p.Dir), p.Src, p.Dst)
		}
		for _, named := range []*dataplane.SPParams{p, &held} {
			if !named.TunnelSrc.Equal(oldSrc) || !named.TunnelDst.Equal(oldDst) {
				return fmt.Errorf("the %s policy %v to %v names %v to %v, not the old endpoints",
					dirLabel(p.Dir), p.Src, p.Dst, named.TunnelSrc, named.TunnelDst)
			}
		}
	}
	if m.Policies != nil && (!inbound || !outbound) {
		return fmt.Errorf("the migration needs policies for both directions, and has %d", len(m.Policies))
	}
	for i := range m.Policies {
		held := d.policies[spdKeyOf(m.Policies[i])]
		held.TunnelSrc, held.TunnelDst = m.NewRemote, m.NewLocal
		if held.Dir == dataplane.SADirOut {
			held.TunnelSrc, held.TunnelDst = m.NewLocal, m.NewRemote
		}
		d.policies[spdKeyOf(held)] = held
	}
	d.moved = append(d.moved, m)
	return nil
}

// VALIDATES: a move of the tunnel between a rekey and the peer's Delete moves the states
// of both Child SAs and each policy once, when the replacement has more pairs than the
// retired pair, as many, or fewer.
// PREVENTS: the second move naming a policy the first one moved. The backend refuses it,
// and Ze closes the IKE SA.
//
// Method: the current and the superseded Child SA share their policies as a rekey leaves
// them, and the session's move runs over a migrator with the refusals of the XFRM one.
// Every template-carrying policy must then name the new endpoints.
//
// MUTATION: handing the superseded pair childMigratedPolicies(old) unless
// samePolicySelector answers true, as it was, fails the first and the third case. Leaving
// out the nil for an empty list fails the first two.
func TestMovedTunnelMovesEachSharedPolicyOnce(t *testing.T) {
	const x, y = "10.1.0.0/16", "10.3.0.0/16"
	for _, tc := range []struct {
		name         string
		old, current []string
		// own counts the policies the superseded pair moves itself: in, forward and out
		// for each pair the current one has not.
		own int
	}{
		{"one pair more", []string{x}, []string{x, y}, 0},
		{"the same pair", []string{x}, []string{x}, 0},
		{"one pair less", []string{x, y}, []string{x}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dp := &sharedMigrateDP{forwardPolicyDP: &forwardPolicyDP{spdDP: newSPDDP()}}
			superseded := sharedChild(t, dp.forwardPolicyDP, 0x1001, tc.old...)
			current := sharedChild(t, dp.forwardPolicyDP, 0x2001, tc.current...)
			ps := &PeerSession{peerName: testPolicyOwner, supersededChild: superseded}
			ps.setChildSA(current)
			sa := testSA()
			sa.peerEndpoint = &net.UDPAddr{IP: net.ParseIP("10.0.0.9"), Port: 4500}
			local := &net.UDPAddr{IP: net.ParseIP("10.0.0.8"), Port: 4500}

			moved, err := ps.migrateMobikeChild(sa, dp, local)
			if err != nil {
				t.Fatalf("the move failed after %d pairs: %v", moved, err)
			}
			if moved != 2 || len(dp.moved) != 2 {
				t.Fatalf("%d pairs moved with %d requests, want both pairs", moved, len(dp.moved))
			}
			if dp.moved[0].InboundSPI != current.InboundSPI || dp.moved[1].InboundSPI != superseded.InboundSPI {
				t.Fatalf("the requests move the states %#x and %#x, want %#x and %#x",
					dp.moved[0].InboundSPI, dp.moved[1].InboundSPI, current.InboundSPI, superseded.InboundSPI)
			}
			if own := dp.moved[1].Policies; len(own) != tc.own || (own == nil) != (tc.own == 0) {
				t.Fatalf("the superseded pair moves %d policies (nil %v), want %d, and nil for none", len(own), own == nil, tc.own)
			}
			if !superseded.LocalAddr.Equal(local.IP) || !superseded.RemoteAddr.Equal(sa.peerEndpoint.IP) {
				t.Fatalf("the superseded pair records %v to %v, want the new endpoints", superseded.LocalAddr, superseded.RemoteAddr)
			}
			for key := range dp.policies {
				p := dp.policies[key]
				if p.Action != dataplane.SPActionProtect {
					continue
				}
				if !p.TunnelSrc.Equal(local.IP) && !p.TunnelDst.Equal(local.IP) {
					t.Errorf("the %s policy %s to %s still names %v to %v", dirLabel(key.dir), key.src, key.dst, p.TunnelSrc, p.TunnelDst)
				}
			}
		})
	}
}

// sharedRefuseDP refuses the outbound policies of one remote network, as a kernel does
// that runs out of memory half way through an install.
type sharedRefuseDP struct {
	*forwardPolicyDP
	refused string
}

func (d *sharedRefuseDP) InstallPolicy(p dataplane.SPParams) error {
	if p.Dir == dataplane.SADirOut && p.Dst.String() == d.refused {
		return errForwardPolicyInstall
	}
	return d.forwardPolicyDP.InstallPolicy(p)
}

// VALIDATES: a parallel handshake whose Child SA the dataplane refuses half way leaves
// every policy and state of the live tunnel as it was, with the live tunnel's endpoints.
// PREVENTS: the rollback removing the policies that the live Child SA shares with the
// refused one. On a hub another peer's delivery entry then takes their place, and the
// traffic leaves in the clear while the tunnel reads as established.
//
// Method: the live Child SA has {X} and moved to another address since. The handshake
// comes from a third address and negotiates {X, Y}. The policies of X are written over the
// live ones before the outbound policy of Y is refused.
//
// MUTATION: leaving previous nil in installChildSA removes all five policies of X.
func TestRefusedParallelInstallGivesTheLivePoliciesBack(t *testing.T) {
	const x, y, local = "10.1.0.0/16", "10.3.0.0/16", "10.2.0.0/24"
	dp := &sharedRefuseDP{forwardPolicyDP: &forwardPolicyDP{spdDP: newSPDDP()}}
	reg := newInnerSelectorRegistry()
	live := mustInnerChild(t, innerPeerSA(t, reg, "spoke-a", "198.18.0.7"), dp, []string{x}, []string{local})
	t.Cleanup(live.Clear)
	live.RemoteAddr = net.ParseIP("198.18.0.8")
	moved := childInstalledPolicies(live)
	for i := range moved {
		if err := dp.InstallPolicy(moved[i]); err != nil {
			t.Fatalf("move the live tunnel: %v", err)
		}
	}
	policies, states := maps.Clone(dp.policies), maps.Clone(dp.states)

	dp.refused = y
	parallel := innerPeerSA(t, reg, "spoke-a", "198.18.0.9")
	// The stand-in tells states apart by SPI alone, so the peer allocates another one.
	parallel.ChildOutboundSPI = live.OutboundSPI + 1
	_, err := innerAuthChild(t, parallel, dp, []string{x, y}, []string{local})
	if !errors.Is(err, errForwardPolicyInstall) {
		t.Fatalf("the parallel install answered %v, want the dataplane's refusal", err)
	}
	if !reflect.DeepEqual(dp.policies, policies) {
		t.Errorf("the refused install changed the policies, from:\n%+v\nto:\n%+v", policies, dp.policies)
	}
	if !reflect.DeepEqual(dp.states, states) {
		t.Errorf("the refused install changed the states, from %v to %v", states, dp.states)
	}
	if got := reg.installedOf("spoke-a"); len(got) != 1 || got[0] != live {
		t.Errorf("the registry names %d installed Child SAs of the peer, want the live one", len(got))
	}
}

// VALIDATES: the peer's Delete of the superseded Child SA keeps the policies that only the
// pending Child SA of a parallel handshake needs, which the caller does not name.
// PREVENTS: the promoted tunnel having states and no policy.
//
// MUTATION: dropping the installedOf loop in removeChildSAKeeping removes the policies of X.
func TestPeerDeleteOfSupersededChildKeepsThePendingPolicies(t *testing.T) {
	const x, z, local = "10.1.0.0/16", "10.4.0.0/16", "10.2.0.0/24"
	dp := &forwardPolicyDP{spdDP: newSPDDP()}
	reg := newInnerSelectorRegistry()
	up := func(remote string) *ChildSA {
		child := mustInnerChild(t, innerPeerSA(t, reg, "spoke-a", "198.18.0.7"), dp, []string{remote}, []string{local})
		t.Cleanup(child.Clear)
		return child
	}
	superseded, live, pending := up(x), up(z), up(x)
	ps := &PeerSession{peerName: "spoke-a", supersededChild: superseded}
	ps.setChildSA(live)
	ps.setPendingChild(pending)

	_, down := ps.closeDesignatedChildSAs(espDeletePayload([]uint32{superseded.InboundSPI}), dp, slogutil.DiscardLogger())
	if down {
		t.Fatal("the Delete of the superseded Child SA took the session's tunnel down")
	}
	sharedWantOnly(t, dp, live, pending)

	ps.cleanupChild(dp, nil, slogutil.DiscardLogger())
	sharedWantOnly(t, dp, pending)
	removeChildSA(pending, dp, slogutil.DiscardLogger())
	sharedWantOnly(t, dp)
	if got := reg.holdings(); got != 0 {
		t.Errorf("the registry holds %d Child SAs after the last one left, want 0", got)
	}
}
