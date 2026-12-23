// Design: docs/architecture/provisioning/image-server.md -- a selector that names no single device binds nothing

package imageserver

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	selectorMAC = "02:00:5e:00:53:01"
	otherMAC    = "02:00:5e:00:53:99"
)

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

// useSelectorHost loads a backend that holds one device for each MAC address,
// and binds the logical name to selectorMAC.
func useSelectorHost(t *testing.T, logical string, devices map[string]string) {
	t.Helper()
	const name = "imageserver-selector-test"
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
			Addresses: []iface.AddrInfo{{Address: "192.0.2.7", PrefixLength: 24, Family: "ipv4"}}, AddressesRead: true,
		})
	}
	if err := iface.LoadBackend(name); err != nil {
		t.Fatalf("load the selector backend: %v", err)
	}
	t.Cleanup(func() { _ = iface.CloseBackend() })
	t.Cleanup(iface.SetMACSelectorsForConsumerTest(map[string]string{logical: selectorMAC}))
}

// TestSelectorThatNamesNoSingleDeviceBindsNothing gives a mac match selector to
// a logical name that is also the name of a card this host really has, with an
// IPv4 address.
//
// VALIDATES: when no device carries the MAC, or two do, the boot skips the
// interface and logs the fix, and a reload is refused with the fix.
// PREVENTS: the image server, which has no login and can serve a password hash,
// answering on the card that only wears the name.
// MUTATION: call interfaceIPv4Direct(ifaceName) when ListenDevice refuses, and
// the real card's address is answered.
func TestSelectorThatNamesNoSingleDeviceBindsNothing(t *testing.T) {
	card, _ := firstIPv4Interface(t)
	for _, tc := range []struct {
		name    string
		devices map[string]string
		cause   string
	}{
		{"no device", map[string]string{card: otherMAC}, "no device with MAC " + selectorMAC},
		{"several devices", map[string]string{
			card: otherMAC, "zetest1": selectorMAC, "zetest2": selectorMAC,
		}, "carried by 2 devices (zetest1, zetest2)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useSelectorHost(t, card, tc.devices)

			log, buf := captureServerLog()
			targets, err := listenTargets([]string{card}, log, false)
			if err != nil {
				t.Fatalf("boot: %v", err)
			}
			if len(targets) != 0 {
				t.Fatalf("boot listens on %+v, want nothing", targets)
			}
			for _, want := range []string{
				"imageserver: resolve interface failed", "code=doctor-image-listen", tc.cause,
				"set interface ethernet " + card + " mac match", "restart ze",
			} {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("boot log does not say %q:\n%s", want, buf)
				}
			}

			targets, err = listenTargets([]string{card}, log, true)
			if err == nil {
				t.Fatalf("reload listens on %+v, want a refusal", targets)
			}
			for _, want := range []string{
				`service image-server cannot listen on interface "` + card + `"`, tc.cause,
				"\nfix: set interface ethernet " + card + " mac match <mac-address>",
				"delete service image-server listen-interface " + card,
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("reload refusal %q does not say %q", err, want)
				}
			}
		})
	}
}

// TestSelectorThatNamesOneDeviceGivesItsAddress is the accepted half: the
// address is the selected device's, not the one of the card that wears the name.
//
// VALIDATES: resolveInterfaceIPv4 reads the address through the selector.
// PREVENTS: a guard that refuses every interface with a selector.
func TestSelectorThatNamesOneDeviceGivesItsAddress(t *testing.T) {
	card, address := firstIPv4Interface(t)
	useSelectorHost(t, card, map[string]string{"zetest1": selectorMAC})
	got, err := resolveInterfaceIPv4(card)
	if err != nil {
		t.Fatalf("resolveInterfaceIPv4(%q): %v", card, err)
	}
	if got != "192.0.2.7" {
		t.Errorf("resolveInterfaceIPv4(%q) = %q, want the selected device's 192.0.2.7 (%q is the card's own)", card, got, address)
	}
}
