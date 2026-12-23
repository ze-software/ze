// Design: docs/architecture/provisioning/tftp-server.md -- a selector that names no single device binds nothing

package tftpserver

import (
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
)

const selectorMAC = "02:00:5e:00:53:01"

// selectorBackend is a host that holds only these kernel devices. Every other
// Backend method is left to the embedded nil interface: the resolver calls none
// of them here.
type selectorBackend struct {
	iface.Backend
	devices []iface.InterfaceInfo
}

func (b *selectorBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return slices.Clone(b.devices), nil
}

func (b *selectorBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	for i := range b.devices {
		if b.devices[i].Name == name {
			device := b.devices[i]
			return &device, nil
		}
	}
	return nil, iface.ErrInterfaceNotFound
}

func (b *selectorBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	return b.GetLink(name)
}

func (b *selectorBackend) Close() error { return nil }

var (
	selectorBackendOnce sync.Once
	errSelectorBackend  error
	selectorHost        *selectorBackend
)

// useSelectorHost loads a backend that holds devices, as name to MAC address.
func useSelectorHost(t *testing.T, devices map[string]string) {
	t.Helper()
	const name = "tftpserver-selector-test"
	selectorBackendOnce.Do(func() {
		errSelectorBackend = iface.RegisterBackend(name, func() (iface.Backend, error) { return selectorHost, nil })
	})
	if errSelectorBackend != nil {
		t.Fatalf("register the selector backend: %v", errSelectorBackend)
	}
	selectorHost = &selectorBackend{}
	for device, mac := range devices {
		selectorHost.devices = append(selectorHost.devices, iface.InterfaceInfo{
			Name: device, OsName: device, Index: len(selectorHost.devices) + 1, MAC: mac, State: iface.LinkStateUp,
		})
	}
	if err := iface.LoadBackend(name); err != nil {
		t.Fatalf("load the selector backend: %v", err)
	}
	t.Cleanup(func() { _ = iface.CloseBackend() })
}

// recordBinds wraps the bind the test transaction stubs, and records the device
// each bind was asked for, in order.
func recordBinds(t *testing.T) *[]string {
	t.Helper()
	stub := tftpListen
	bound := &[]string{}
	tftpListen = func(device string) (*net.UDPConn, error) {
		*bound = append(*bound, device)
		return stub(device)
	}
	return bound
}

// TestSelectorThatNamesNoSingleDeviceBindsNothing gives listen-interface eth0 a
// mac match selector, on a host whose kernel has another card called eth0.
//
// VALIDATES: when no device carries the MAC, or two do, the boot leaves the
// interface unbound and reports it, and a reload is refused with the fix while
// the running listener serves again.
// PREVENTS: TFTP, which has no login, served on the card that only wears the
// name.
// MUTATION: answer (name, nil) from bindDeviceFor on an error, and the kernel's
// eth0 is bound.
func TestSelectorThatNamesNoSingleDeviceBindsNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		devices map[string]string
		cause   string
	}{
		{"no device", map[string]string{"eth0": "02:00:5e:00:53:99"}, "no device with MAC " + selectorMAC},
		{"several devices", map[string]string{
			"eth0": "02:00:5e:00:53:99", "enp1s0": selectorMAC, "enp2s0": selectorMAC,
		}, "carried by 2 devices (enp1s0, enp2s0)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useSelectorHost(t, tc.devices)
			t.Cleanup(iface.SetMACSelectorsForConsumerTest(map[string]string{"eth0": selectorMAC}))

			tx, srv, buf := newTestTFTPConfigTx(t)
			bound := recordBinds(t)
			pub := &tftpStubPublisher{}
			q := issuequeue.Start(pub)
			t.Cleanup(q.Stop)
			srv.issues = q
			if err := srv.configureAtBoot(tx, tftpSectionsOnAll("/srv/a", "eth0", "eth5")); err != nil {
				t.Fatalf("boot: %v", err)
			}
			q.Flush()
			if !slices.Equal(*bound, []string{"eth5"}) {
				t.Fatalf("boot bound %q, want only eth5", *bound)
			}
			if got := len(pub.raisedByCode(codeDoctorTFTPInterfaceUnresolved)); got != 1 {
				t.Errorf("boot raised %d warnings, want 1", got)
			}
			for _, want := range []string{tc.cause, "set interface ethernet eth0 mac match", "restart ze"} {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("boot log does not say %q:\n%s", want, buf)
				}
			}

			*bound = nil
			if err := tx.Verify(tftpSectionsOnAll("/srv/b", "eth0", "eth5")); err != nil {
				t.Fatalf("verify: %v", err)
			}
			err := tx.Apply()
			if err == nil {
				t.Fatal("a reload onto an interface whose selector names no single device succeeded")
			}
			for _, want := range []string{
				`service tftp-server cannot listen on interface "eth0"`, tc.cause,
				"\nfix: set interface ethernet eth0 mac match <mac-address>",
				"delete service tftp-server listen-interface eth0",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("reload refusal %q does not say %q", err, want)
				}
			}
			if slices.Contains(*bound, "eth0") {
				t.Errorf("reload bound %q, which holds the card that only wears the name", *bound)
			}
			if len(srv.listeners) != 1 || srv.listeners[0].iface != "eth5" {
				t.Errorf("after the refused reload %+v serve, want eth5 again", srv.listeners)
			}
		})
	}
}

// TestRestoreBindsTheDeviceThatServed moves the selector away between the boot
// and a refused reload.
//
// VALIDATES: a listener is bound on the device its selector names, and a
// refused reload binds that same device again without a new resolve.
// PREVENTS: a rollback that cannot serve, or serves another device, because the
// selector changed in the same reload.
func TestRestoreBindsTheDeviceThatServed(t *testing.T) {
	useSelectorHost(t, map[string]string{"lan": "02:00:5e:00:53:99", "enp1s0": selectorMAC})
	t.Cleanup(iface.SetMACSelectorsForConsumerTest(map[string]string{"lan": selectorMAC}))
	tx, srv, _, refused := newTestTFTPConfigTxRefusing(t)
	bound := recordBinds(t)
	if err := tx.Configure(tftpSectionsOn("lan", "/srv/a")); err != nil {
		t.Fatalf("configure: %v", err)
	}

	iface.SetMACSelectorsForConsumerTest(map[string]string{"lan": "02:00:5e:00:53:42"})
	refused["eth9"] = true
	if err := tx.Verify(tftpSectionsOn("eth9", "/srv/a")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	err := tx.Apply()
	if err == nil {
		t.Fatal("a reload onto an interface that cannot be bound succeeded")
	}
	if strings.Contains(err.Error(), `"lan"`) {
		t.Errorf("the refusal %q names lan, which serves again", err)
	}
	if want := []string{"enp1s0", "eth9", "enp1s0"}; !slices.Equal(*bound, want) {
		t.Errorf("binds = %q, want %q", *bound, want)
	}
	if len(srv.listeners) != 1 {
		t.Errorf("%d listeners serve after the refused reload, want lan's 1", len(srv.listeners))
	}
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		t.Errorf("the restore resolved lan again: %v", err)
	}
}
