// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SA/SP installation
// Related: child.go -- childPolicies, the producer of every IKE-installed SPD entry
// RFC: standards/rfc/short/rfc4301.md -- Security Policy Database ordering (Section 4.4.1)
package engine

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: RFC4301-4.4.1-4. The operator's policy-priority reaches every SPD entry the
// peer installs, in both directions, so two peers whose selectors overlap are ordered by
// what the operator wrote rather than by installation order.
// PREVENTS: an overlapping pair of peers being resolved by whichever established last.
// Every IKE-installed policy took the single constant dataplane.PriorityChildSA, so the
// kernel saw two entries of equal rank and fell back to insertion order.
// RFC requirement: RFC4301-4.4.1-4 positive -- the operator orders the SPD entries.
func TestSpdOperatorOrdersOverlappingPeers(t *testing.T) {
	// Two peers whose selectors are both 0.0.0.0/0, which is the overlap Section 4.4.1
	// says ordering exists for: "The ordering requirement arises because entries often
	// will overlap due to the presence of (non-trivial) ranges as values for selectors."
	const (
		firstPriority  = 500
		secondPriority = 1500
	)

	first := wideSA("site-a", "10.0.0.2")
	first.PeerCfg.PolicyPriority = firstPriority
	second := wideSA("site-b", "10.0.0.3")
	second.PeerCfg.PolicyPriority = secondPriority

	childA, err := createFirstChildSA(first, testESPGroup(), "10.0.0.1", "10.0.0.2", testChildIfID, nil, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA for the first peer: %v", err)
	}
	childB, err := createFirstChildSA(second, testESPGroup(), "10.0.0.1", "10.0.0.3", testChildIfID, nil, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA for the second peer: %v", err)
	}

	for _, dir := range bothDirections {
		if got := childPolicies(childA, dir)[0].Priority; got != firstPriority {
			t.Errorf("the %s entry of the first peer ranks %d, and the operator wrote %d",
				dirName(dir), got, firstPriority)
		}
		if got := childPolicies(childB, dir)[0].Priority; got != secondPriority {
			t.Errorf("the %s entry of the second peer ranks %d, and the operator wrote %d",
				dirName(dir), got, secondPriority)
		}
		// Lower value means higher precedence, in the kernel and in ze (dataplane.go).
		if childPolicies(childA, dir)[0].Priority >= childPolicies(childB, dir)[0].Priority {
			t.Errorf("the %s entries of the two peers are not in the order the operator wrote",
				dirName(dir))
		}
	}
}

// VALIDATES: RFC4301-4.4.1-4. A peer that states no order takes the documented default
// rank, so an unordered configuration installs exactly what it installed before the leaf
// existed, and a rekey inherits the operator's rank rather than falling back.
// PREVENTS: a zero reading as a valid rank. The kernel resolves equal priorities by
// insertion order and 0 is the rank of every policy installed without one, so a peer
// whose priority went unset would be ordered against those by whichever was installed
// last, never by what the operator wrote.
// RFC requirement: RFC4301-4.4.1-4 negative -- an unstated order never reaches the SPD as 0.
func TestSpdUnstatedOrderTakesTheDefaultRank(t *testing.T) {
	sa := wideSA("site-a", "10.0.0.2")
	if sa.PeerCfg.PolicyPriority != 0 {
		t.Fatal("this test needs a peer with no stated priority; the fixture already sets one")
	}

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", testChildIfID, nil, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}

	for _, dir := range bothDirections {
		got := childPolicies(child, dir)[0].Priority
		if got == 0 {
			t.Fatalf("the %s entry reached the SPD at rank 0, which ties with every policy "+
				"installed without a rank", dirName(dir))
		}
		if got != dataplane.PriorityChildSA {
			t.Errorf("the %s entry ranks %d, and an unordered peer takes %d",
				dirName(dir), got, dataplane.PriorityChildSA)
		}
	}

	// A rekey replaces the states and keeps the entry, so the rank travels with it.
	replacement := newRekeyedChild(child, child.InboundSPI+1, child.OutboundSPI+1, nil, child.LocalIsInitiator, child.Selectors, child.Mode)
	for _, dir := range bothDirections {
		if got := childPolicies(replacement, dir)[0].Priority; got != dataplane.PriorityChildSA {
			t.Errorf("the rekeyed %s entry ranks %d, and the retired one ranked %d",
				dirName(dir), got, dataplane.PriorityChildSA)
		}
	}
}

// VALIDATES: a peer's policy-priority takes every rank from 1 to 2147483647, and a rank
// outside that range is refused at commit with the command that fixes it.
// PREVENTS: a rank the engine would misread. childPairPolicy (child.go) reads a zero
// PolicyPriority as "no rank stated" and installs dataplane.PriorityChildSA, so a
// committed 0 would install at 2000 rather than where the operator ranked it; a rank
// above 2147483647 is one no dataplane carries. No rank is reserved for IKE: the IKE
// exchange is exempt on Ze's own IKE sockets, so the lowest rank 1 is accepted.
func TestSpdPolicyPriorityOutsideTheRankRangeRefused(t *testing.T) {
	for _, priority := range []uint32{0, 2147483648, 4294967295} {
		cfg := &ipsec.IPsecConfig{
			Peers: map[string]ipsec.SiteToSitePeer{
				"branch": {Name: "branch", PolicyPriority: priority},
			},
		}
		err := cfg.ValidatePolicyOrder()
		if err == nil {
			t.Errorf("policy-priority %d committed, and it is outside the ranks 1 to 2147483647", priority)
			continue
		}
		if !strings.Contains(err.Error(), "set vpn ipsec site-to-site peer branch policy-priority <rank>") {
			t.Errorf("the refusal of policy-priority %d does not name the command that fixes it: %v", priority, err)
		}
	}

	for _, priority := range []uint32{1, 2147483647} {
		ok := &ipsec.IPsecConfig{
			Peers: map[string]ipsec.SiteToSitePeer{
				"branch": {Name: "branch", PolicyPriority: priority},
			},
		}
		if err := ok.ValidatePolicyOrder(); err != nil {
			t.Errorf("policy-priority %d was refused, and it is inside the ranks 1 to 2147483647: %v", priority, err)
		}
	}
}
