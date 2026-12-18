package ospf

import (
	"net/netip"
	"testing"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
)

type srCaptureBus struct {
	entries []mplsfibevents.Entry
}

func (c *srCaptureBus) Emit(namespace, eventType string, payload any) (int, error) {
	if batch, ok := payload.(*mplsfibevents.EntryBatch); ok {
		c.entries = append(c.entries, batch.Entries...)
		// Accept, as a running label writer does, so mplsfib.Apply succeeds.
		if batch.Acknowledge != nil {
			batch.Acknowledge(nil)
		}
	}
	return 0, nil
}

func (c *srCaptureBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

func (c *srCaptureBus) last() mplsfibevents.Entry {
	return c.entries[len(c.entries)-1]
}

func TestSRFIBInstallPrefixSIDPush(t *testing.T) {
	bus := &srCaptureBus{}
	f := newSRFIB(bus, mplsSourceOSPFSR)
	nh := netip.MustParseAddr("10.0.0.2")
	// ActionKeep (NP=1, E=0 penultimate, or a transit swap): transit swap only;
	// primary ingress pushes ride locrib.Path.Labels rather than mpls-fib.
	f.installTransitPrefixSID(sr.ActionKeep, 16509, 16009, sr.ExplicitNullV4, nh)
	var swap *mplsfibevents.Entry
	for i := range bus.entries {
		if bus.entries[i].Op == mplsfibevents.OpPush {
			t.Fatalf("srFIB must emit zero OpPush, got %+v", bus.entries[i])
		}
		if bus.entries[i].Op == mplsfibevents.OpSwap {
			swap = &bus.entries[i]
		}
	}
	if swap == nil || swap.InLabel != 16509 || len(swap.OutLabels) != 1 || swap.OutLabels[0] != 16009 || swap.NextHop != nh {
		t.Fatalf("expected transit swap 16509->16009 toward %v, got %+v", nh, swap)
	}
}

func TestSRFIBPHPBehavior(t *testing.T) {
	bus := &srCaptureBus{}
	f := newSRFIB(bus, mplsSourceOSPFSR)
	nh := netip.MustParseAddr("10.0.0.2")
	// ActionPHP (NP=0 at the penultimate hop): transit pop, zero OpPush.
	f.installTransitPrefixSID(sr.ActionPHP, 16509, 16009, sr.ExplicitNullV4, nh)
	var sawPop bool
	for _, e := range bus.entries {
		if e.Op == mplsfibevents.OpPush {
			t.Fatalf("PHP must not install an OpPush, got %+v", e)
		}
		if e.Op == mplsfibevents.OpPop {
			sawPop = true
			if e.InLabel != 16509 || e.NextHop != nh {
				t.Fatalf("PHP pop = %+v want InLabel 16509 toward %v", e, nh)
			}
		}
	}
	if !sawPop {
		t.Fatalf("PHP must install a transit pop")
	}
}

func TestSRFIBExplicitNull(t *testing.T) {
	bus := &srCaptureBus{}
	f := newSRFIB(bus, mplsSourceOSPFv3SR)
	nh := netip.MustParseAddr("10.0.0.2")
	// ActionExplicitNull (NP=1,E=1 at the penultimate hop): transit swap to Explicit NULL (IPv6 = 2), zero OpPush.
	f.installTransitPrefixSID(sr.ActionExplicitNull, 16509, 16009, sr.ExplicitNullV6, nh)
	var swap *mplsfibevents.Entry
	for i := range bus.entries {
		if bus.entries[i].Op == mplsfibevents.OpPush {
			t.Fatalf("srFIB must emit zero OpPush, got %+v", bus.entries[i])
		}
		if bus.entries[i].Op == mplsfibevents.OpSwap {
			swap = &bus.entries[i]
		}
	}
	if swap == nil || swap.InLabel != 16509 || len(swap.OutLabels) != 1 || swap.OutLabels[0] != 2 || swap.NextHop != nh {
		t.Fatalf("expected transit swap 16509->2 toward %v, got %+v", nh, swap)
	}
}

func TestSRFIBInstallAdjSIDPop(t *testing.T) {
	bus := &srCaptureBus{}
	f := newSRFIB(bus, mplsSourceOSPFSR)
	nh := netip.MustParseAddr("10.0.0.2")
	f.installAdjSID(40001, nh)
	e := bus.last()
	if e.Op != mplsfibevents.OpPop || e.InLabel != 40001 || e.NextHop != nh {
		t.Fatalf("adj-SID pop entry = %+v", e)
	}
}

func TestSRFIBWithdrawSwapAndAdjSID(t *testing.T) {
	bus := &srCaptureBus{}
	f := newSRFIB(bus, mplsSourceOSPFSR)
	nh := netip.MustParseAddr("10.0.0.2")
	// withdrawPrefixSID of an uninstalled label is a no-op; after a swap it emits once.
	f.withdrawPrefixSID(16509)
	if len(bus.entries) != 0 {
		t.Fatalf("withdrawPrefixSID of uninstalled label must be a no-op")
	}
	f.programSwap(16509, 16009, nh)
	f.withdrawPrefixSID(16509)
	if e := bus.last(); e.Action != mplsfibevents.ActionRemove || e.Op != mplsfibevents.OpSwap || e.InLabel != 16509 {
		t.Fatalf("withdrawPrefixSID entry = %+v", e)
	}
	// Adj-SID lifecycle: install pop then withdraw it (RFC 8665 §7.4.1).
	f.installAdjSID(40001, nh)
	f.withdrawAdjSID(40001)
	if e := bus.last(); e.Action != mplsfibevents.ActionRemove || e.Op != mplsfibevents.OpPop || e.InLabel != 40001 {
		t.Fatalf("withdrawAdjSID entry = %+v", e)
	}
}
