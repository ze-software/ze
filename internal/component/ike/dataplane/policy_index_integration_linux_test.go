//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Facts: the index of an XFRM policy
// Related: policy_index_linux.go -- the range that Ze takes its indexes from
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart A-1: the kernel keeps the index that the
// writer chose, also through a replacement, and a list and a delete find the policy by it.
// PREVENTS: a mark on Ze's IPsec policies that the kernel changes or drops, so that the command
// which removes them misses one, or takes the policy of another program.
// METHOD: raw netlink requests, so that the answers are those of the kernel and not of Ze's
// backend. The last part goes through the backend.
// The integration tag is there because the proof is about the kernel that Ze ships, which the
// guest boots, and not about that of the machine that builds.

package dataplane

import (
	"errors"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// indexProbePolicy answers an outbound policy to dst that asks for index.
func indexProbePolicy(t *testing.T, dst string, index uint32) *netlink.XfrmPolicy {
	t.Helper()
	return &netlink.XfrmPolicy{
		Src: mustCIDR(t, "198.18.10.0/24"), Dst: mustCIDR(t, dst), Dir: netlink.XFRM_DIR_OUT,
		Action: netlink.XFRM_POLICY_BLOCK, Priority: 100, Index: int(index),
	}
}

func putIndexProbe(t *testing.T, step string, p *netlink.XfrmPolicy) {
	t.Helper()
	if err := netlink.XfrmPolicyUpdate(p); err != nil {
		t.Fatalf("%s: the kernel refused the policy: %v", step, err)
	}
}

// indexProbesByDst lists the kernel and answers the index that each destination has.
func indexProbesByDst(t *testing.T) map[string]uint32 {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("list the policies: %v", err)
	}
	got := make(map[string]uint32, len(policies))
	for i := range policies {
		got[policies[i].Dst.String()] = uint32(policies[i].Index)
	}
	return got
}

func TestPolicyIndexSurvivesInTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const first, second, foreign = "198.18.20.0/24", "198.18.21.0/24", "198.18.22.0/24"
	chosen := PolicyIndexFirst + 8*41 + uint32(netlink.XFRM_DIR_OUT)
	other := chosen + 8

	putIndexProbe(t, "a chosen index", indexProbePolicy(t, first, chosen))
	if got := indexProbesByDst(t)[first]; got != chosen {
		t.Fatalf("the kernel gave index %d to a policy that asked for %d", got, chosen)
	}

	putIndexProbe(t, "an index in use", indexProbePolicy(t, second, chosen))
	indexes := indexProbesByDst(t)
	if indexes[first] != chosen {
		t.Errorf("the first policy has index %d now, want %d", indexes[first], chosen)
	}
	if indexes[second] == chosen || indexes[second] == 0 {
		t.Errorf("a second policy with an index in use got %d, want another one", indexes[second])
	}

	putIndexProbe(t, "a replacement", indexProbePolicy(t, first, other))
	if got := indexProbesByDst(t)[first]; got != chosen {
		t.Errorf("a replacement that asked for %d has index %d, want that of the first, %d", other, got, chosen)
	}

	putIndexProbe(t, "the policy of another program", indexProbePolicy(t, foreign, 0))
	kernels := indexProbesByDst(t)[foreign]
	if PolicyIndexIsZes(kernels) {
		t.Errorf("the kernel gave index %d by itself, which is in the range of Ze", kernels)
	}
	putIndexProbe(t, "a replacement of it", indexProbePolicy(t, foreign, other))
	if got := indexProbesByDst(t)[foreign]; got != kernels {
		t.Errorf("a replacement of another program's policy has index %d, want %d as before", got, kernels)
	}

	wrongWay := indexProbePolicy(t, "198.18.23.0/24", PolicyIndexFirst+8*50+uint32(netlink.XFRM_DIR_IN))
	if err := netlink.XfrmPolicyUpdate(wrongWay); !errors.Is(err, unix.EINVAL) {
		t.Errorf("an index whose low bits name another direction answers %v, want EINVAL", err)
	}

	byIndex := &netlink.XfrmPolicy{Dir: netlink.XFRM_DIR_OUT, Index: int(chosen)}
	if err := netlink.XfrmPolicyDel(byIndex); err != nil {
		t.Fatalf("delete by the index: %v", err)
	}
	indexes = indexProbesByDst(t)
	if _, there := indexes[first]; there {
		t.Error("the policy is still there after a delete by its index")
	}
	if len(indexes) != 2 {
		t.Errorf("the delete by one index left %v, want the two others", indexes)
	}
	putIndexProbe(t, "the index again", indexProbePolicy(t, first, chosen))
	if got := indexProbesByDst(t)[first]; got != chosen {
		t.Errorf("a free index that had an owner before came back as %d, want %d", got, chosen)
	}
}

// TestBackendMarksItsIPsecPoliciesAlone installs through the backend, as the IPsec engine and
// OSPFv3 do, beside what an earlier Ze left.
func TestBackendMarksItsIPsecPoliciesAlone(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	earlier := PolicyIndexFirst + 8*41 + uint32(netlink.XFRM_DIR_OUT)
	putIndexProbe(t, "what an earlier Ze left", indexProbePolicy(t, "198.18.20.0/24", earlier))

	b := &xfrmBackend{}
	install := func(dst string, role PolicyRole) {
		t.Helper()
		if err := b.InstallPolicy(SPParams{
			Src: mustCIDR(t, "198.18.10.0/24"), Dst: mustCIDR(t, dst), Dir: SADirOut,
			Action: SPActionDiscard, Priority: 200, Role: role,
		}); err != nil {
			t.Fatalf("install %s: %v", dst, err)
		}
	}
	install("198.18.30.0/24", PolicyRoleOperator)
	install("198.18.31.0/24", PolicyRoleCatchAll)
	install("198.18.32.0/24", PolicyRoleOSPFCatchAll)

	got := indexProbesByDst(t)
	if want := earlier + 8; got["198.18.30.0/24"] != want {
		t.Errorf("the first policy of this Ze has index %d, want %d, above the highest in the range", got["198.18.30.0/24"], want)
	}
	if want := earlier + 16; got["198.18.31.0/24"] != want {
		t.Errorf("the second policy of this Ze has index %d, want %d", got["198.18.31.0/24"], want)
	}
	if PolicyIndexIsZes(got["198.18.32.0/24"]) {
		t.Errorf("the policy of OSPFv3 has index %d, which says that it is one of IPsec", got["198.18.32.0/24"])
	}
}
