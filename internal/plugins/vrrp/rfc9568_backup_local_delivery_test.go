// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md

package vrrp

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
)

// RFC requirement: RFC9568-6.4.2-5 positive -- a Backup cannot receive local
// traffic addressed to the virtual IP, even when Accept_Mode is configured.
// Promotion on the same address enables local delivery through that setting.
func TestBackupWithAcceptModeCannotReceiveLocalVIPTraffic(t *testing.T) {
	spec := testSpec()
	spec.AcceptMode = true
	in, _, clk := newTestInstance(t, spec)
	vip := spec.VIPs[0]
	cidr := vip.String() + "/32"

	// Record the currently installed address and destination-IP filter. Each
	// publish replaces the registration for this owner. IP traffic can reach
	// the parent independently of the Backup's virtual-MAC discard filter.
	var installed, suppressed bool
	in.deps.installVIPs = func(dev, owner string, cidrs []string) error {
		if owner == in.own {
			installed = dev == in.dev && slices.Contains(cidrs, cidr)
		}
		return nil
	}
	in.deps.removeVIPs = func(owner string) {
		if owner == in.own {
			installed = false
		}
	}
	in.deps.setAcceptFilter = func(owner string, vips []netip.Addr, accept bool) error {
		if owner == in.own {
			suppressed = !accept && slices.Contains(vips, vip)
		}
		return nil
	}
	in.deps.clearAcceptFilter = func(owner string) error {
		if owner == in.own {
			suppressed = false
		}
		return nil
	}

	in.dispatch(fsm.Startup{Config: in.fsmConfig()})
	if state := in.machine.State(); state != fsm.StateBackup {
		t.Fatalf("startup state = %v, want Backup", state)
	}
	if installed && !suppressed {
		t.Fatalf("Backup made %v locally deliverable while Accept_Mode was enabled", vip)
	}

	promoteToActive(t, in, clk)
	if !installed || suppressed {
		t.Fatalf("Active with Accept_Mode enabled failed to make %v locally deliverable", vip)
	}
}
