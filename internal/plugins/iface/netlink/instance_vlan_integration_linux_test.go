//go:build integration && linux

package ifacenetlink

import (
	"errors"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestNetlinkLooseVLANStaysDown changes the binding of a VLAN that is down, and takes its
// parent down and up.
//
// VALIDATES: spec-vrf-3 step 5 -- a loose VLAN stays down when its parent goes up, the backend
// reports the binding, no other flag changes, and a tight one follows its parent again.
// PREVENTS: a VLAN of a removed instance that comes up in the default one.
// MUTATION: send LooseBinding false from SetVLANLoose, and the VLAN is up. Drop LooseBinding
// from linkToInfo, and the report is wrong.
func TestNetlinkLooseVLANStaysDown(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withVLANQoSNetNS(t, func() {
		addVLANQoSDummy(t, "zer0")
		b := &netlinkBackend{}
		t.Cleanup(func() {
			if err := b.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := b.SetAdminUp("zer0"); err != nil {
			t.Fatal(err)
		}
		vlan := &netlink.Vlan{LinkAttrs: netlink.LinkAttrs{Name: "cust7", ParentIndex: readLink(t, "zer0").Attrs().Index}, VlanId: 7}
		if err := netlink.LinkAdd(vlan); err != nil {
			t.Fatal(err)
		}
		reorder := *kernelVLAN(t, "cust7").ReorderHdr
		bounce := func(loose bool) {
			t.Helper()
			if err := b.SetVLANLoose("cust7", loose); err != nil {
				t.Fatal(err)
			}
			info, err := b.GetLink("cust7")
			if err != nil {
				t.Fatal(err)
			}
			if info.LooseBinding != loose {
				t.Errorf("the backend reports loose = %v, want %v", info.LooseBinding, loose)
			}
			if got := *kernelVLAN(t, "cust7").ReorderHdr; got != reorder {
				t.Errorf("reorder_hdr = %v, want %v as before", got, reorder)
			}
			for _, change := range []func(string) error{b.SetAdminDown, b.SetAdminUp} {
				if err := change("zer0"); err != nil {
					t.Fatal(err)
				}
			}
		}

		bounce(true)
		// Since Linux 7.3 a VLAN follows its parent in a work item, so look for a while.
		for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if isUp(readLink(t, "cust7")) {
				t.Fatal("the loose VLAN went up with its parent")
			}
		}
		bounce(false)
		for end := time.Now().Add(10 * time.Second); !isUp(readLink(t, "cust7")); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the VLAN does not follow its parent again")
			}
		}

		if err := b.SetVLANLoose("zer0", true); err == nil {
			t.Error("a dummy was made loose")
		}
		if err := b.SetVLANLoose("absent0", true); !errors.Is(err, iface.ErrInterfaceNotFound) {
			t.Errorf("an absent VLAN answers %v", err)
		}
	})
}
