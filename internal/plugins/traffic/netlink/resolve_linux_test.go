// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- the device that a config name selects
// Related: backend_linux.go -- findLinks and RestoreOriginal
// Related: restore_linux_test.go -- restoreOps and the helpers

//go:build linux

package trafficnetlink

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/traffic"
)

// answeringIface is an interface backend that answers every listing with what its test
// sets. A hardware-address selector needs nothing else of it.
type answeringIface struct {
	iface.Backend
	list []iface.InterfaceInfo
	err  error
}

func (b *answeringIface) ListInterfaces() ([]iface.InterfaceInfo, error) { return b.list, b.err }

func (*answeringIface) Close() error { return nil }

// useIface loads an interface backend that answers as b does until the test ends.
func useIface(t *testing.T, name string, b *answeringIface) {
	t.Helper()
	if err := iface.RegisterBackend(name, func() (iface.Backend, error) { return b, nil }); err != nil {
		t.Fatalf("register the interface backend: %v", err)
	}
	if err := iface.LoadBackend(name); err != nil {
		t.Fatalf("load the interface backend: %v", err)
	}
	t.Cleanup(func() { iface.CloseBackend() }) //nolint:errcheck // its Close answers nil
}

// VALIDATES: Apply shapes the device that the hardware address of an entry selects. When
// it selects none or two, Apply reports the entry as missing, and when the host could not
// be read it answers that error. In each of these cases a card that has the name of the
// entry keeps its root.
// PREVENTS: limits on another card that has the name of the entry, and a read that
// failed once and makes a start report the interface as missing and release its device.
func TestResolveDeviceTellsMissingFromUnread(t *testing.T) {
	const (
		one  = "02:00:5e:00:53:01"
		two  = "02:00:5e:00:53:02"
		none = "02:00:5e:00:53:03"
	)
	host := &answeringIface{}
	useIface(t, "traffic-resolve-test", host)
	for name, tt := range map[string]struct {
		mac     string
		unread  error
		missing bool
		shaped  bool
	}{
		"one device":           {mac: one, shaped: true},
		"no device":            {mac: none, missing: true},
		"two devices":          {mac: two, missing: true},
		"the host is not read": {mac: one, unread: errRestoreKernel},
	} {
		t.Run(name, func(t *testing.T) {
			host.err = tt.unread
			host.list = []iface.InterfaceInfo{
				{Name: "eth7", OsName: "eth7", Index: 7, PermanentMAC: one},
				{Name: "eth8", OsName: "eth8", Index: 8, PermanentMAC: two},
				{Name: "eth9", OsName: "eth9", Index: 9, PermanentMAC: two},
			}
			t.Cleanup(iface.SetMACSelectorsForConsumerTest(map[string]string{"uplink": tt.mac}))
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth7", 7, 1700)
			ops.addDevice("uplink", 5, 1514) // another card, which has the name of the entry

			err := b.Apply(t.Context(), desiredTBF("uplink"))
			missing, isMissing := errors.AsType[*traffic.MissingInterfaceError](err)
			if isMissing != tt.missing {
				t.Errorf("Apply = %v, a missing interface = %v, want %v", err, isMissing, tt.missing)
			}
			if isMissing && missing.Interface != "uplink" {
				t.Errorf("the missing interface is %q, want uplink", missing.Interface)
			}
			if tt.unread != nil && !errors.Is(err, tt.unread) {
				t.Errorf("Apply = %v, want the error of the read", err)
			}
			ops.mustRoot(t, "uplink", "fq", 1514)
			if tt.shaped {
				if err != nil {
					t.Fatalf("Apply: %v", err)
				}
				ops.mustRoot(t, "eth7", "tbf", 0)
				return
			}
			ops.mustRoot(t, "eth7", "fq", 1700)
			if tt.unread != nil {
				return
			}
			// A start leaves the entry out and then releases it.
			if err := b.RestoreOriginal(t.Context(), "uplink"); err != nil {
				t.Errorf("RestoreOriginal of an entry that selects no single device = %v, want nil", err)
			}
		})
	}
}

// VALIDATES: a release whose name cannot be resolved fails, and keeps the snapshot,
// only when no device is held by that name.
func TestReleaseOfAnUnresolvedName(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyHTB(t, b, "eth0")
	b.kernelDevice = func(string) (string, error) { return "", errRestoreKernel }

	if err := b.RestoreOriginal(t.Context(), "wan"); !errors.Is(err, errRestoreKernel) {
		t.Errorf("RestoreOriginal(wan) = %v, want the error of the lookup", err)
	}
	mustSnapshots(t, b, "eth0")
	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal(eth0): %v", err)
	}
	ops.mustRoot(t, "eth0", "fq", 1514)
	mustSnapshots(t, b)
}
