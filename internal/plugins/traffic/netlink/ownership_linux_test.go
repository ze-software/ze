// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- what Ze put on a device, and what somebody else did
// Related: backend_linux.go -- keepSnapshot, refuseClasses, writeOriginal and Close
// Related: policer_linux.go -- refuseIngressFilter, recordPolicer and removeIngressPolicer
// Related: restore_linux_test.go -- restoreOps and the helpers

//go:build linux

package trafficnetlink

import (
	"errors"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/traffic"
)

const (
	rootFixEth0    = "tc qdisc del dev eth0 root"
	policerFixEth0 = "tc filter del dev eth0 ingress protocol all prio 200"
	foreignFixEth1 = "tc filter del dev eth1 ingress prio 200"
)

// desiredBoth limits both directions of a device.
func desiredBoth(name string) map[string]traffic.InterfaceQoS {
	desired := desiredTBF(name)
	qos := desired[name]
	qos.Ingress = traffic.NewPolicer(5_000_000)
	desired[name] = qos
	return desired
}

func mustApplyBoth(t *testing.T, b *backend, name string) {
	t.Helper()
	if err := b.Apply(t.Context(), desiredBoth(name)); err != nil {
		t.Fatalf("Apply(%s): %v", name, err)
	}
}

func mustRelease(t *testing.T, b *backend, name string) {
	t.Helper()
	if err := b.RestoreOriginal(t.Context(), name); err != nil {
		t.Fatalf("RestoreOriginal(%s): %v", name, err)
	}
}

// attrsWithHandle is rootAttrs of the device with index 5 and a handle.
func attrsWithHandle(major uint16) netlink.QdiscAttrs {
	attrs := rootAttrs(5)
	attrs.Handle = netlink.MakeHandle(major, 0)
	return attrs
}

// operatorRoot is a root that somebody installed on the device with index 5 in place
// of Ze's, as `tc qdisc replace dev eth0 root handle 5: fq quantum 4242` does.
func operatorRoot() []netlink.Qdisc {
	return []netlink.Qdisc{&netlink.Fq{QdiscAttrs: attrsWithHandle(5), Pacing: 1, Quantum: 4242}}
}

// VALIDATES: a root that somebody installed after Ze shaped the device is the one that
// the release after the next Apply gives back, also when Ze restarted in between, and
// when the device got another name and address. Ze's upload limit goes too.
// PREVENTS: a commit that replaces that root and loses it.
func TestRootInstalledAfterZeIsGivenBack(t *testing.T) {
	mustGiveBack := func(t *testing.T, b *backend, ops *restoreOps, device string) {
		t.Helper()
		mustApplyBoth(t, b, device)
		ops.mustRoot(t, device, "tbf", 0)
		mustSnapshots(t, b, device)
		mustRelease(t, b, device)
		ops.mustRoot(t, device, "fq", 4242)
		if got, want := mustRootOf(t, ops, device).Attrs().Handle, netlink.MakeHandle(5, 0); got != want {
			t.Errorf("the released root has handle %#x, want %#x, the one of the operator's", got, want)
		}
		if ops.ingress[5] != nil {
			t.Error("the release left Ze's ingress policer")
		}
		mustSnapshots(t, b)
	}
	for name, restarted := range map[string]bool{"same process": false, "after a restart": true} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			mustApplyBoth(t, b, "eth0")
			ops.qdiscs["eth0"] = operatorRoot()
			if restarted {
				stored, err := loadTCSnapshots()
				if err != nil {
					t.Fatalf("load the stored snapshots: %v", err)
				}
				b = newBackendWithOps(ops, nil, "boot-1", stored)
			}
			mustGiveBack(t, b, ops, "eth0")
		})
	}
	t.Run("under a new name and address", func(t *testing.T) {
		b, ops := newRestoreBackend(t)
		ops.addDevice("eth0", 5, 1514)
		mustApplyBoth(t, b, "eth0")
		ops.changeDevice(t, "uplink0", operatorRoot()[0])
		mustGiveBack(t, b, ops, "uplink0")
	})
}

// VALIDATES: an Apply refuses such a root when Ze could not give it back, and leaves it.
// PREVENTS: a commit that replaces a root nobody can make again.
func TestUnrestorableRootInstalledAfterZeIsRefused(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyTBF(t, b, "eth0")
	ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.GenericQdisc{QdiscAttrs: attrsWithHandle(5), QdiscType: "cake"}}

	err := b.Apply(t.Context(), desiredTBF("eth0"))
	if _, ok := errors.AsType[*traffic.RefusedInterfaceError](err); !ok {
		t.Fatalf("Apply = %v, want a traffic.RefusedInterfaceError", err)
	}
	ops.mustRoot(t, "eth0", "cake", 0)
}

// VALIDATES: an Apply that recorded a root and failed before it replaced it is repeated,
// and the release gives that root back.
// PREVENTS: a snapshot of a root that is still live being taken for a lost one.
func TestRecordedRootThatWasNotReplacedIsShapedLater(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.replaceErr = map[int]error{5: errRestoreKernel}
	if err := b.Apply(t.Context(), desiredTBF("eth0")); !errors.Is(err, errRestoreKernel) {
		t.Fatalf("Apply = %v, want the kernel's error", err)
	}
	mustSnapshots(t, b, "eth0")

	ops.replaceErr = nil
	mustApplyTBF(t, b, "eth0")
	mustRelease(t, b, "eth0")
	ops.mustRoot(t, "eth0", "fq", 1514)
	mustSnapshots(t, b)
}

// VALIDATES: a backend that Close closed answers an error to every call that writes, and
// touches neither the kernel nor the stored snapshots of the backend after it.
// PREVENTS: a caller that still holds the old backend and shapes a device that no
// backend releases.
func TestClosedBackendChangesNothing(t *testing.T) {
	closed, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.addDevice("eth1", 6, 1600)
	mustApplyTBF(t, closed, "eth0")
	if err := closed.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	next := newBackendWithOps(ops, nil, "boot-1", nil)
	mustApplyTBF(t, next, "eth0")

	for name, write := range map[string]func() error{
		"Apply":            func() error { return closed.Apply(t.Context(), desiredTBF("eth1")) },
		"RestoreOriginal":  func() error { return closed.RestoreOriginal(t.Context(), "eth0") },
		"RestoreLeftovers": func() error { return closed.RestoreLeftovers(t.Context()) },
		"Close":            closed.Close,
	} {
		ops.calls = nil
		if err := write(); !errors.Is(err, errBackendClosed) {
			t.Errorf("%s of a closed backend = %v, want errBackendClosed", name, err)
		}
		if len(ops.calls) != 0 {
			t.Errorf("%s of a closed backend asked the kernel for %v", name, ops.calls)
		}
		mustSnapshots(t, next, "eth0")
	}
	ops.mustRoot(t, "eth0", "tbf", 0)
	ops.mustRoot(t, "eth1", "fq", 1600)
}

// VALIDATES: a tbf root that somebody installed is shaped and given back, although Linux
// lists a class of it.
// PREVENTS: a refusal of a root that Ze can restore in full.
func TestInstalledTBFIsShapedAndGivenBack(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.Tbf{QdiscAttrs: attrsWithHandle(5), Rate: 125_000, Limit: 3000, Buffer: 1600}}
	listed, err := ops.classList(ops.links["eth0"], netlink.MakeHandle(5, 0))
	if err != nil {
		t.Fatalf("classList: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("the test kernel lists %d classes for a tbf root, want 1 as Linux does", len(listed))
	}

	mustApplyHTB(t, b, "eth0")
	mustRelease(t, b, "eth0")
	root, ok := mustRootOf(t, ops, "eth0").(*netlink.Tbf)
	if !ok {
		t.Fatalf("the released root is %q, want tbf", mustRootOf(t, ops, "eth0").Type())
	}
	if want := netlink.MakeHandle(5, 0); root.Handle != want {
		t.Errorf("the released root has handle %#x, want its own %#x", root.Handle, want)
	}
	if root.Rate != 125_000 {
		t.Errorf("the released root has rate %d, want 125000", root.Rate)
	}
}

// VALIDATES: a tbf root with a qdisc that somebody put below it is refused with a
// command that works, and stays.
// PREVENTS: a release that gives the tbf back without that qdisc.
func TestInstalledTBFWithAQdiscBelowItIsRefused(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.links["eth0"] = testLink("eth0", 5)
	below := attrsWithHandle(6)
	below.Parent = netlink.MakeHandle(5, 1)
	ops.qdiscs["eth0"] = []netlink.Qdisc{
		&netlink.Tbf{QdiscAttrs: attrsWithHandle(5), Rate: 125_000, Limit: 3000, Buffer: 1600},
		&netlink.Fq{QdiscAttrs: below, Pacing: 1},
	}

	err := b.Apply(t.Context(), desiredTBF("eth0"))
	refused, ok := errors.AsType[*traffic.RefusedInterfaceError](err)
	if !ok {
		t.Fatalf("Apply = %v, want a traffic.RefusedInterfaceError", err)
	}
	if want := "tc qdisc replace dev eth0 root handle 2: fq"; refused.Fix != want {
		t.Errorf("the fix is %q, want %q", refused.Fix, want)
	}
	if want := `a qdisc "fq" below it`; !strings.Contains(err.Error(), want) {
		t.Errorf("Apply = %v, want one that names %q", err, want)
	}
	if len(ops.replaced) != 0 {
		t.Errorf("Apply replaced %v before it refused", ops.replaced)
	}
}

// VALIDATES: a release tries the root and the ingress policer both, its error holds the
// commands for what is left and no other, and the next release finishes the work.
// PREVENTS: an egress limit that stays because the upload limit could not be removed,
// and a command that removes something else than what is left.
func TestFailedReleaseNamesWhatIsLeft(t *testing.T) {
	for name, tt := range map[string]struct {
		policerErr error
		rootErr    error
		root       string
		fix        string
	}{
		"the policer": {policerErr: errRestoreKernel, root: "fq", fix: policerFixEth0},
		"the root":    {rootErr: errRestoreKernel, root: "tbf", fix: rootFixEth0},
		"both":        {policerErr: errRestoreKernel, rootErr: errRestoreKernel, root: "tbf", fix: policerFixEth0 + "; " + rootFixEth0},
	} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			mustApplyBoth(t, b, "eth0")
			ops.filterDelErr = tt.policerErr
			ops.replaceErr = map[int]error{5: tt.rootErr}

			err := b.RestoreOriginal(t.Context(), "eth0")
			if !errors.Is(err, errRestoreKernel) {
				t.Fatalf("RestoreOriginal = %v, want the kernel's error", err)
			}
			shaped, ok := errors.AsType[*traffic.ShapedInterfaceError](err)
			if !ok {
				t.Fatalf("RestoreOriginal = %v, want a traffic.ShapedInterfaceError", err)
			}
			if shaped.Fix != tt.fix {
				t.Errorf("the fix is %q, want %q", shaped.Fix, tt.fix)
			}
			ops.mustRoot(t, "eth0", tt.root, 1514)
			policerLeft := tt.policerErr != nil
			if got := ops.ingress[5] != nil; got != policerLeft {
				t.Errorf("the policer is left = %v, want %v", got, policerLeft)
			}
			mustSnapshots(t, b, "eth0")
			stored, err := loadTCSnapshots()
			if err != nil {
				t.Fatalf("load the stored snapshots: %v", err)
			}
			if got := stored["eth0"].Policer; got != policerLeft {
				t.Errorf("the stored snapshot says that the policer is left = %v, want %v", got, policerLeft)
			}

			ops.filterDelErr, ops.replaceErr = nil, nil
			mustRelease(t, b, "eth0")
			ops.mustRoot(t, "eth0", "fq", 1514)
			if ops.ingress[5] != nil {
				t.Error("the second release left the policer")
			}
			mustSnapshots(t, b)
		})
	}
}

// foreignFilters answers a filter of each sort that somebody else can have in the place
// of the ingress policer of the device with that index.
func foreignFilters(index int) map[string]netlink.Filter {
	attrs := *policerAt(index).Attrs()
	ip := attrs
	ip.Protocol = unix.ETH_P_IP
	return map[string]netlink.Filter{
		"a u32 of protocol ip":        &netlink.GenericFilter{FilterAttrs: ip, FilterType: "u32"},
		"a matchall of protocol ip":   &netlink.MatchAll{FilterAttrs: ip},
		"a matchall of all protocols": &netlink.MatchAll{FilterAttrs: attrs},
	}
}

// VALIDATES: a filter that somebody else has in the place of Ze's ingress policer stays,
// through a release and through the undo of an Apply that did not reach the device.
// PREVENTS: an undo of a failed commit that deletes a filter of the operator.
func TestIngressFilterOfSomebodyElseStays(t *testing.T) {
	for name, filter := range foreignFilters(6) {
		t.Run("undo of a device that was only recorded, "+name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			ops.addDevice("eth1", 6, 1600)
			ops.ingress = map[int]netlink.Filter{6: filter}
			ops.replaceErr = map[int]error{5: errRestoreKernel}
			if err := b.Apply(t.Context(), desiredTBF("eth0", "eth1")); !errors.Is(err, errRestoreKernel) {
				t.Fatalf("Apply = %v, want the kernel's error for the first device", err)
			}
			mustRelease(t, b, "eth1")
			if ops.ingress[6] != filter {
				t.Error("the undo deleted the filter of somebody else")
			}
		})
		t.Run("release of an entry with no upload limit, "+name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth1", 6, 1600)
			ops.ingress = map[int]netlink.Filter{6: filter}
			mustApplyTBF(t, b, "eth1")
			mustRelease(t, b, "eth1")
			if ops.ingress[6] != filter {
				t.Error("the release deleted the filter of somebody else")
			}
		})
	}
}

// VALIDATES: an Apply that wants an upload limit where somebody else has a filter, of any
// kind and protocol, is refused with the command that makes room. It changes no device,
// and the undo leaves the filter.
// PREVENTS: a raw error of the kernel with no command, after Ze replaced the root of the
// device and shaped the ones before it.
func TestIngressFilterOfSomebodyElseRefusesTheUploadLimit(t *testing.T) {
	for name, filter := range foreignFilters(6) {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			ops.addDevice("eth1", 6, 1600)
			ops.ingress = map[int]netlink.Filter{6: filter}
			desired := desiredBoth("eth0")
			desired["eth1"] = desiredBoth("eth1")["eth1"]

			err := b.Apply(t.Context(), desired)
			refused, ok := errors.AsType[*traffic.RefusedInterfaceError](err)
			if !ok {
				t.Fatalf("Apply = %v, want a traffic.RefusedInterfaceError", err)
			}
			if refused.Interface != "eth1" {
				t.Errorf("the refused interface is %q, want eth1", refused.Interface)
			}
			if refused.Fix != foreignFixEth1 {
				t.Errorf("the fix is %q, want %q", refused.Fix, foreignFixEth1)
			}
			if len(ops.replaced) != 0 {
				t.Errorf("Apply replaced %v before it refused", ops.replaced)
			}
			if len(ops.addedQdiscs) != 0 {
				t.Errorf("Apply added %v before it refused", ops.addedQdiscs)
			}

			mustRelease(t, b, "eth0")
			mustRelease(t, b, "eth1")
			if ops.ingress[6] != filter {
				t.Error("Ze deleted the filter of somebody else")
			}
			mustSnapshots(t, b)
		})
	}
}

// VALIDATES: a filter with the priority of the policer in another chain, which is not in
// its place, does not keep a device from its upload limit.
// PREVENTS: a refusal whose command, which is about chain 0, removes nothing.
func TestIngressFilterOfAnotherChainRefusesNothing(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	attrs := *policerAt(5).Attrs()
	chain := uint32(5)
	attrs.Chain = &chain
	ops.otherChain = &netlink.MatchAll{FilterAttrs: attrs}
	mustApplyBoth(t, b, "eth0")
	if ops.ingress[5] == nil {
		t.Error("Apply installed no policer")
	}
}

// VALIDATES: the next Ze removes the ingress policer that a crashed one left. The test
// kernel takes a policer only when the store has its record (restoreOps.filterAdd), so
// a crash at any time after the add leaves the record too.
// PREVENTS: an upload limit that no entry names and no release removes.
func TestPolicerOfACrashedZeIsRemoved(t *testing.T) {
	crashed, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyBoth(t, crashed, "eth0")
	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}

	next := newBackendWithOps(ops, nil, "boot-1", stored)
	if err := next.RestoreLeftovers(t.Context()); err != nil {
		t.Fatalf("RestoreLeftovers: %v", err)
	}
	if ops.ingress[5] != nil {
		t.Error("the policer of the crashed Ze is still there")
	}
	ops.mustRoot(t, "eth0", "fq", 1514)
}

// VALIDATES: a commit that takes the upload limit out of an entry removes the policer,
// and a filter that somebody puts there afterwards stays.
// PREVENTS: an upload limit that outlives its configuration.
func TestEntryThatLosesItsUploadLimitLosesThePolicer(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyBoth(t, b, "eth0")
	mustApplyTBF(t, b, "eth0")
	if ops.ingress[5] != nil {
		t.Fatal("the policer is still there after an Apply with no upload limit")
	}

	filter := policerAt(5)
	ops.ingress[5] = filter
	mustRelease(t, b, "eth0")
	if ops.ingress[5] != filter {
		t.Error("the release deleted a filter that Ze did not install")
	}
}
