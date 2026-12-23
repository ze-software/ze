// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- the root a release leaves, and the roots Ze refuses
// Related: backend_linux.go -- replaceRootQdisc, writeOriginal and ensureSnapshot
// Related: restore_linux_test.go -- restoreOps and the helpers

//go:build linux

package trafficnetlink

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/traffic"
)

// quantumOf answers the quantum of an fq or fq_codel qdisc, and 0 for any other.
func quantumOf(qdisc netlink.Qdisc) uint32 {
	switch q := qdisc.(type) {
	case *netlink.Fq:
		return q.Quantum
	case *netlink.FqCodel:
		return q.Quantum
	}
	return 0
}

func mustRootOf(t *testing.T, ops *restoreOps, device string) netlink.Qdisc {
	t.Helper()
	root, err := rootQdisc(ops.qdiscs[device])
	if err != nil {
		t.Fatalf("root of %s: %v", device, err)
	}
	return root
}

// VALIDATES: a device with an installed root of the kind the config sets gets that
// root back as a new qdisc, with its own handle and parameters, and the next Ze
// shapes it again.
// PREVENTS: a root that keeps Ze's handle 1:0, which every later start refuses as
// unrecorded.
func TestReleaseGivesAnInstalledRootOfTheSameKindBack(t *testing.T) {
	for kind, original := range map[traffic.QdiscType]netlink.Qdisc{
		traffic.QdiscFQ:      &netlink.Fq{QdiscAttrs: installedAttrs(5), Pacing: 1, Quantum: 9000},
		traffic.QdiscFQCodel: &netlink.FqCodel{QdiscAttrs: installedAttrs(5), Flows: 1024, Quantum: 9000},
	} {
		t.Run(original.Type(), func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.links["eth0"] = testLink("eth0", 5)
			ops.qdiscs["eth0"] = []netlink.Qdisc{original}
			desired := map[string]traffic.InterfaceQoS{"eth0": {Interface: "eth0", Qdisc: traffic.Qdisc{Type: kind}}}

			if err := b.Apply(t.Context(), desired); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
				t.Fatalf("RestoreOriginal: %v", err)
			}
			mustSnapshots(t, b)
			root := mustRootOf(t, ops, "eth0")
			if root.Type() != original.Type() {
				t.Errorf("the root is %q, want %q", root.Type(), original.Type())
			}
			if got, want := root.Attrs().Handle, installedAttrs(5).Handle; got != want {
				t.Errorf("the released root has handle %#x, want its own %#x", got, want)
			}
			if got := quantumOf(root); got != 9000 {
				t.Errorf("the released root has quantum %d, want the original 9000", got)
			}

			next := newBackendWithOps(ops, nil, "boot-1", nil)
			if err := next.Apply(t.Context(), desired); err != nil {
				t.Errorf("Apply of the next Ze: %v", err)
			}
		})
	}
}

// VALIDATES: a root the kernel made itself, of any kind and with the classes Linux
// lists for mq, is shaped, given back by deleting Ze's root, and shaped again.
// PREVENTS: a multi-queue card, whose root is mq, that Ze refuses until the
// operator replaces the root with a tool the appliance does not have.
func TestReleaseGivesTheKernelItsOwnRootBack(t *testing.T) {
	for _, own := range []netlink.Qdisc{
		&netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: "mq"},
		&netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: qdiscTypeNoqueue},
		&netlink.Fq{QdiscAttrs: rootAttrs(5), Pacing: 1, Quantum: 9000},
		&netlink.FqCodel{QdiscAttrs: rootAttrs(5), Flows: 1024, Quantum: 9000},
		&netlink.PfifoFast{QdiscAttrs: rootAttrs(5), Bands: 3},
	} {
		t.Run(own.Type(), func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.links["eth0"] = testLink("eth0", 5)
			ops.setDefault("eth0", own)

			mustApplyTBF(t, b, "eth0")
			ops.mustRoot(t, "eth0", "tbf", 0)
			if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
				t.Fatalf("RestoreOriginal: %v", err)
			}
			mustSnapshots(t, b)
			root := mustRootOf(t, ops, "eth0")
			if root.Type() != own.Type() {
				t.Errorf("the released root is %q, want the kernel's own %q", root.Type(), own.Type())
			}
			if got := root.Attrs().Handle; got != 0 {
				t.Errorf("the released root has handle %#x, want 0: a request installed it", got)
			}
			if len(ops.replaced) != 1 {
				t.Errorf("Ze installed %v, want its own root alone", ops.replaced)
			}
			mustApplyTBF(t, b, "eth0")
			ops.mustRoot(t, "eth0", "tbf", 0)
		})
	}
}

// VALIDATES: a snapshot of a default root that an earlier Ze stored with its
// parameters still loads, and is given back by deleting Ze's root.
// PREVENTS: an update of Ze that installs a root the kernel had made itself.
func TestStoredDefaultRootWithParametersIsReleased(t *testing.T) {
	before, ops := newRestoreBackend(t)
	ops.links["eth0"] = testLink("eth0", 5)
	own := &netlink.Fq{QdiscAttrs: rootAttrs(5), Pacing: 1, Quantum: 9000}
	ops.setDefault("eth0", own)
	mustApplyTBF(t, before, "eth0")

	data, err := json.Marshal(own)
	if err != nil {
		t.Fatal(err)
	}
	snap := before.snapshots["eth0"]
	snap.Qdisc = tcQdiscSnapshot{Type: "fq", Attrs: tcQdiscAttrs{Parent: netlink.HANDLE_ROOT}, Data: data}
	if err := before.storeSnapshot("eth0", snap); err != nil {
		t.Fatalf("store the snapshot: %v", err)
	}
	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}
	ops.replaced = nil

	next := newBackendWithOps(ops, nil, "boot-1", stored)
	if err := next.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	if len(ops.replaced) != 0 {
		t.Errorf("the release installed %v, want a delete alone", ops.replaced)
	}
	ops.mustRoot(t, "eth0", "fq", 9000)
	mustSnapshots(t, next)
}

// VALIDATES: a noqueue root that somebody installed on a card is given back with
// its handle.
// PREVENTS: a release that deletes the root there, which brings the kernel's mq.
func TestReleaseGivesAnInstalledNoqueueBack(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.links["eth0"] = testLink("eth0", 5)
	ops.setDefault("eth0", &netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: "mq"})
	ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.GenericQdisc{QdiscAttrs: installedAttrs(5), QdiscType: qdiscTypeNoqueue}}
	delete(ops.classes, "eth0")

	mustApplyTBF(t, b, "eth0")
	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	root := mustRootOf(t, ops, "eth0")
	if root.Type() != qdiscTypeNoqueue {
		t.Errorf("the released root is %q, want noqueue", root.Type())
	}
	if got, want := root.Attrs().Handle, installedAttrs(5).Handle; got != want {
		t.Errorf("the released root has handle %#x, want its own %#x", got, want)
	}
	mustSnapshots(t, b)
}

// VALIDATES: a device for which Linux lists no root, because it is down, is shaped
// and released.
// PREVENTS: an undo that fails with "no root qdisc found" after a release deleted
// the root.
func TestDeviceWithNoRootIsShapedAndReleased(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.links["eth0"] = testLink("eth0", 5)

	mustApplyTBF(t, b, "eth0")
	ops.mustRoot(t, "eth0", "tbf", 0)
	mustSnapshots(t, b, "eth0")
	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	if got := mustRootOf(t, ops, "eth0").Attrs().Handle; got != 0 {
		t.Errorf("the released root has handle %#x, want the kernel's own", got)
	}
	mustSnapshots(t, b)
}

// VALIDATES: a start gives back the device that a crashed Ze shaped and that the
// config names no more, and keeps the one it still names.
// PREVENTS: a device that stays shaped for as long as Ze runs, with no entry for it.
func TestRestoreLeftoversReleasesWhatNoEntryNames(t *testing.T) {
	crashed, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.addDevice("eth1", 6, 1600)
	mustApplyTBF(t, crashed, "eth0", "eth1")

	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}
	next := newBackendWithOps(ops, nil, "boot-1", stored)
	mustApplyTBF(t, next, "eth0")
	if err := next.RestoreLeftovers(t.Context()); err != nil {
		t.Fatalf("RestoreLeftovers: %v", err)
	}
	ops.mustRoot(t, "eth0", "tbf", 0)
	ops.mustRoot(t, "eth1", "fq", 1600)
	mustSnapshots(t, next, "eth0")
}

// VALIDATES: the release of a device with the kernel's own root before Ze succeeds
// when Ze's root is not there, and asks the kernel to delete nothing.
// PREVENTS: an entry that can never be removed after a failed root replace, or
// after the operator ran the tc command that Ze's own messages give.
func TestReleaseOfADefaultRootWithoutZesRoot(t *testing.T) {
	noqueue := func() netlink.Qdisc {
		return &netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: qdiscTypeNoqueue}
	}
	for name, live := range map[string][]netlink.Qdisc{
		"noqueue":                 {noqueue()},
		"no root":                 nil,
		"another default qdisc":   {&netlink.Fq{QdiscAttrs: rootAttrs(5), Pacing: 1}},
		"only a qdisc at ingress": {ingressClsactQdisc(5)},
	} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.links["eth0"] = testLink("eth0", 5)
			ops.qdiscs["eth0"] = []netlink.Qdisc{noqueue()}
			mustApplyHTB(t, b, "eth0")
			ops.qdiscs["eth0"] = live

			if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
				t.Fatalf("RestoreOriginal: %v", err)
			}
			if len(ops.deleted) != 0 {
				t.Errorf("the release deleted %v", ops.deleted)
			}
			mustSnapshots(t, b)
		})
	}
	t.Run("the kernel does not say", func(t *testing.T) {
		b, ops := newRestoreBackend(t)
		ops.links["eth0"] = testLink("eth0", 5)
		ops.qdiscs["eth0"] = []netlink.Qdisc{noqueue()}
		mustApplyHTB(t, b, "eth0")
		ops.qdiscListErr = errRestoreKernel

		if err := b.RestoreOriginal(t.Context(), "eth0"); !errors.Is(err, errRestoreKernel) {
			t.Errorf("RestoreOriginal = %v, want the kernel's error", err)
		}
		mustSnapshots(t, b, "eth0")
	})
}

// VALIDATES: an Apply fails for a device that does not exist, with the typed error
// that lets an undo go on, under the config name. A lookup that fails for another
// reason is not that error, and neither is a name the interface component could not
// resolve. Each of them changes nothing in the kernel.
// PREVENTS: an undo that skips a device the kernel only failed to look up, and a
// refused commit that already changed the interfaces before the missing one.
func TestApplyNamesAMissingDevice(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	var resolveErr error
	b.kernelDevice = func(name string) (string, error) {
		if name == "uplink" {
			return "eth9", resolveErr
		}
		return name, nil
	}
	desired := map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0"), "gone": desiredHTB("gone"), "uplink": desiredHTB("uplink")}
	mustChangeNothing := func(t *testing.T) {
		t.Helper()
		if len(ops.replaced) != 0 {
			t.Errorf("Apply replaced %v before it failed", ops.replaced)
		}
		ops.mustRoot(t, "eth0", "fq", 1514)
		mustSnapshots(t, b)
	}

	t.Run("every missing device is named", func(t *testing.T) {
		err := b.Apply(t.Context(), desired)
		joined, ok := err.(interface{ Unwrap() []error }) //nolint:errorlint // reads the joined errors themselves
		if !ok {
			t.Fatalf("Apply = %v, want the errors of the two missing devices joined", err)
		}
		var names []string
		for _, one := range joined.Unwrap() {
			if missing, ok := errors.AsType[*traffic.MissingInterfaceError](one); ok {
				names = append(names, missing.Interface)
			}
		}
		if want := []string{"gone", "uplink"}; !slices.Equal(names, want) {
			t.Errorf("the missing interfaces are %v, want %v", names, want)
		}
		mustChangeNothing(t)
	})
	mustNotBeMissing := func(t *testing.T) {
		t.Helper()
		err := b.Apply(t.Context(), desired)
		if !errors.Is(err, errRestoreKernel) {
			t.Fatalf("Apply = %v, want the error of the lookup", err)
		}
		if _, ok := errors.AsType[*traffic.MissingInterfaceError](err); ok {
			t.Errorf("Apply = %v, and nothing said that the device is missing", err)
		}
		mustChangeNothing(t)
	}
	t.Run("the name is not resolved", func(t *testing.T) {
		resolveErr = errRestoreKernel
		mustNotBeMissing(t)
	})
	t.Run("the kernel does not say", func(t *testing.T) {
		resolveErr = nil
		ops.linkErr = errRestoreKernel
		mustNotBeMissing(t)
	})
}

// VALIDATES: an Apply refuses every root it could not give back with an error that
// holds the config name and the command, before it changes the first device.
// PREVENTS: a start that limits no interface because of one of them, and a commit
// that changed the devices before the refused one.
func TestApplyNamesEveryRefusedDevice(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	for index, name := range map[int]string{6: "eth1", 7: "eth2"} {
		ops.links[name] = testLink(name, index)
		ops.qdiscs[name] = []netlink.Qdisc{&netlink.GenericQdisc{QdiscAttrs: installedAttrs(index), QdiscType: "cake"}}
	}

	err := b.Apply(t.Context(), desiredTBF("eth0", "eth1", "eth2"))
	joined, ok := err.(interface{ Unwrap() []error }) //nolint:errorlint // reads the joined errors themselves
	if !ok {
		t.Fatalf("Apply = %v, want the errors of the two refused devices joined", err)
	}
	fixes := map[string]string{}
	for _, one := range joined.Unwrap() {
		if refused, ok := errors.AsType[*traffic.RefusedInterfaceError](one); ok {
			fixes[refused.Interface] = refused.Fix
		}
	}
	want := map[string]string{
		"eth1": "tc qdisc replace dev eth1 root handle 2: fq",
		"eth2": "tc qdisc replace dev eth2 root handle 2: fq",
	}
	if !maps.Equal(fixes, want) {
		t.Errorf("the refused interfaces and their fixes are %v, want %v", fixes, want)
	}
	if len(ops.replaced) != 0 {
		t.Errorf("Apply replaced %v before it refused", ops.replaced)
	}

	// An undo forgets the device that Apply recorded and did not reach.
	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	ops.mustRoot(t, "eth0", "fq", 1514)
	mustSnapshots(t, b)
}

// VALIDATES: every release leaves a root that somebody installed in place of Ze's,
// removes Ze's policer alone, and forgets the snapshot.
// PREVENTS: an operator's qdisc that a commit, a stop or a start of Ze deletes or
// replaces with an older one.
func TestReleaseLeavesARootThatIsNotZes(t *testing.T) {
	for before, original := range map[string]netlink.Qdisc{
		"the kernel's own before Ze": &netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: qdiscTypeNoqueue},
		"an installed one before Ze": originalFQ(5),
	} {
		for how, release := range map[string]func(*testing.T, *backend) error{
			"RestoreOriginal": func(t *testing.T, b *backend) error { return b.RestoreOriginal(t.Context(), "eth0") },
			"Close":           func(_ *testing.T, b *backend) error { return b.Close() },
			"RestoreLeftovers": func(t *testing.T, b *backend) error {
				clear(b.holders) // as after a crash
				return b.RestoreLeftovers(t.Context())
			},
		} {
			t.Run(before+", "+how, func(t *testing.T) {
				b, ops := newRestoreBackend(t)
				ops.links["eth0"] = testLink("eth0", 5)
				ops.qdiscs["eth0"] = []netlink.Qdisc{original}
				mustApplyBoth(t, b, "eth0")

				attrs := rootAttrs(5)
				attrs.Handle = netlink.MakeHandle(5, 0)
				ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: attrs, Pacing: 1, Quantum: 4242}}
				ops.replaced, ops.deletedFilters = nil, nil

				if err := release(t, b); err != nil {
					t.Fatalf("%s: %v", how, err)
				}
				ops.mustRoot(t, "eth0", "fq", 4242)
				if got := mustRootOf(t, ops, "eth0").Attrs().Handle; got != attrs.Handle {
					t.Errorf("the root has handle %#x, want %#x, the one of the operator's", got, attrs.Handle)
				}
				if len(ops.deleted) != 0 {
					t.Errorf("the release deleted %v", ops.deleted)
				}
				if len(ops.replaced) != 0 {
					t.Errorf("the release installed %v", ops.replaced)
				}
				if len(ops.deletedFilters) != 1 {
					t.Errorf("the release removed the filters %v, want Ze's policer", ops.deletedFilters)
				}
				mustSnapshots(t, b)
			})
		}
	}
}

// VALIDATES: an installed root goes back when Ze's root is not there, because the
// kernel refused to install one after Ze deleted the other.
// PREVENTS: a release that takes the kernel's default for a root to keep.
func TestReleaseGivesAnInstalledRootBackOverTheKernelsOwn(t *testing.T) {
	for name, live := range map[string][]netlink.Qdisc{
		"the kernel's own": {&netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: qdiscTypeNoqueue}},
		"no root":          nil,
	} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			mustApplyTBF(t, b, "eth0")
			ops.qdiscs["eth0"] = live

			if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
				t.Fatalf("RestoreOriginal: %v", err)
			}
			ops.mustRoot(t, "eth0", "fq", 1514)
			mustSnapshots(t, b)
		})
	}
}

// VALIDATES: each refusal of a root names a command after which Ze accepts the
// device: a delete for a root with Ze's handle, and for any other a replace whose
// handle no qdisc of the device has. None names a plugin restart.
// PREVENTS: a refusal with no way out, a command that Linux refuses, and one that
// takes the limits of every subscriber away.
func TestRefusedRootNamesAFixThatWorks(t *testing.T) {
	const (
		remove   = "tc qdisc del dev eth0 root"
		replace  = "tc qdisc replace dev eth0 root handle 2: fq"
		replace3 = "tc qdisc replace dev eth0 root handle 3: fq"
		replace4 = "tc qdisc replace dev eth0 root handle 4: fq"
		commit   = "then commit again"
		restart  = "plugin restart"
	)
	withHandle := func(major uint16) netlink.QdiscAttrs {
		attrs := rootAttrs(5)
		attrs.Handle = netlink.MakeHandle(major, 0)
		return attrs
	}
	belowRoot := func(major uint16) netlink.Qdisc {
		attrs := withHandle(major)
		attrs.Parent = netlink.MakeHandle(0x8001, major)
		return &netlink.Fq{QdiscAttrs: attrs}
	}
	class := []netlink.Class{&netlink.GenericClass{LinkIndex: 5, ClassType: "htb"}}
	filter := []netlink.Filter{&netlink.GenericFilter{LinkIndex: 5, FilterType: "u32"}}
	for name, tt := range map[string]struct {
		root    netlink.Qdisc
		below   []netlink.Qdisc
		classes []netlink.Class
		filters []netlink.Filter
		want    []string
		not     string
	}{
		"handle 1:0": {root: &netlink.Tbf{QdiscAttrs: withHandle(1)}, want: []string{remove, commit}, not: "tc qdisc replace"},
		"an installed mq": {
			root: &netlink.GenericQdisc{QdiscAttrs: withHandle(0x8001), QdiscType: "mq"}, classes: class,
			want: []string{"cannot be snapshotted exactly", replace, commit}, not: remove,
		},
		"qdiscs below the root with handles 2: and 3:": {
			root:    &netlink.Htb{QdiscAttrs: withHandle(0x8001)},
			below:   []netlink.Qdisc{belowRoot(3), belowRoot(2)},
			classes: class,
			want:    []string{"class state", replace4}, not: replace,
		},
		"an installed mq with handle 2:": {
			root: &netlink.GenericQdisc{QdiscAttrs: withHandle(2), QdiscType: "mq"}, classes: class,
			want: []string{replace3}, not: replace,
		},
		"classes": {
			root: &netlink.Htb{QdiscAttrs: withHandle(0x8001)}, classes: class,
			want: []string{"class state", replace, commit}, not: remove,
		},
		"classes under handle 2:": {
			root: &netlink.Htb{QdiscAttrs: withHandle(2)}, classes: class,
			want: []string{"class state", replace3}, not: replace,
		},
		"filters": {
			root: &netlink.Prio{QdiscAttrs: withHandle(0x8001)}, filters: filter,
			want: []string{"filter state", replace, commit}, not: remove,
		},
		"filters on the kernel's own mq": {
			root: &netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: "mq"}, classes: class, filters: filter,
			want: []string{"filter state", replace, commit}, not: remove,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.links["eth0"] = testLink("eth0", 5)
			ops.qdiscs["eth0"] = append([]netlink.Qdisc{tt.root}, tt.below...)
			ops.classes["eth0"] = tt.classes
			ops.filters["eth0"] = tt.filters

			err := b.Apply(t.Context(), desiredTBF("eth0"))
			if err == nil {
				t.Fatal("Apply = nil, want a refusal of the root")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Apply = %v, want one that names %q", err, want)
				}
			}
			for _, not := range []string{tt.not, restart} {
				if strings.Contains(err.Error(), not) {
					t.Errorf("Apply = %v, want one without %q", err, not)
				}
			}
			if len(ops.replaced) != 0 {
				t.Errorf("Apply replaced %v before it refused", ops.replaced)
			}
		})
	}
}
