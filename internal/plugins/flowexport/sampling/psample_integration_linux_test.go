// VALIDATES: the live psample genetlink path — NewPsampleReader resolves the
// "psample" family and its multicast group and Close tears the socket down —
// constructs against the real kernel without panicking. Auto-enrolled in the
// QEMU integration run via the derived `integration && linux` package list.
// PREVENTS: a regression in the genetlink family/group resolution going
// unnoticed until a live appliance enables flow sampling.

//go:build integration && linux

package sampling

import (
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

func TestPsampleReaderSmoke(t *testing.T) {
	r, err := NewPsampleReader()
	if err != nil {
		// psample module not loaded / insufficient privileges: the resolution
		// path has still been exercised up to the failure point.
		t.Skipf("psample reader unavailable in this environment: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// VALIDATES: a filter is removed by the index of its interface after the interface
// was renamed, and an interface with no filter, or that is gone, is no error.
// PREVENTS: a filter that stays on a renamed interface, and a warning about a stale
// filter each time a PPP interface disconnects.
func TestRemoveSampleFilterByIndex(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := &netlink.Dummy{}
	link.Name = "zerm0"
	if err := netlink.LinkAdd(link); err != nil {
		t.Fatal(err)
	}
	if err := netlink.QdiscAdd(&netlink.Clsact{
		LinkIndex: link.Index, Handle: netlink.MakeHandle(0xffff, 0), Parent: netlink.HANDLE_CLSACT,
	}); err != nil {
		t.Fatal(err)
	}
	if err := netlink.FilterAdd(buildSampleFilter(link.Index, 64, 7, DefaultTruncSize)); err != nil {
		t.Fatalf("install the sample filter (requires cls_matchall and act_sample): %v", err)
	}
	if err := netlink.LinkSetName(link, "zerm1"); err != nil {
		t.Fatal(err)
	}
	index := uint32(link.Index) //nolint:gosec // ifindex is a positive kernel value
	for _, when := range []string{"with a filter", "without one"} {
		if err := RemoveSampleFilter(index); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		filters, err := netlink.FilterList(link, netlink.HANDLE_MIN_INGRESS)
		if err != nil {
			t.Fatal(err)
		}
		if len(filters) != 0 {
			t.Fatalf("%s: the renamed interface still has %d filters", when, len(filters))
		}
	}
	if err := netlink.LinkDel(link); err != nil {
		t.Fatal(err)
	}
	if err := RemoveSampleFilter(index); err != nil {
		t.Errorf("the interface is gone: %v", err)
	}
}

func TestSetupSamplingUnknownIface(t *testing.T) {
	// A non-existent interface must fail interface resolution rather than
	// panicking or silently succeeding.
	if err := SetupSampling("ze-nope-xyz0", 1, DefaultGroup, DefaultTruncSize); err == nil {
		t.Error("SetupSampling on a non-existent interface should return an error")
	}
}
