// Design: docs/architecture/iface/logical-name-resolution.md -- each ListenDevice refusal names its own cause and fix

package iface

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// longDevice is a VLAN device name of 18 bytes. Linux would cut it to
	// longestDevice, which is another VLAN of the same card.
	longDevice    = "enp129s0f0np0.1000"
	longestDevice = "enp129s0f0np0.1"
	listenService = "tftp-server"
)

// kernelNameBackend refuses a name no device can have before it looks the name
// up, as the netlink backend does.
type kernelNameBackend struct {
	*resolveStubBackend
}

func (b *kernelNameBackend) GetLink(name string) (*InterfaceInfo, error) {
	if err := ValidateIfaceName(name); err != nil {
		return nil, err
	}
	return b.resolveStubBackend.GetLink(name)
}

func (b *kernelNameBackend) GetInterface(name string) (*InterfaceInfo, error) {
	if err := ValidateIfaceName(name); err != nil {
		return nil, err
	}
	return b.resolveStubBackend.GetInterface(name)
}

var errListenListing = errors.New("netlink receive: no buffer space available")

// unlistableBackend is a host whose interface listing fails.
type unlistableBackend struct {
	*resolveStubBackend
}

func (b *unlistableBackend) ListInterfaces() ([]InterfaceInfo, error) {
	return nil, errListenListing
}

// useListenSelectors publishes the os-name and mac match selectors of one test.
func useListenSelectors(t *testing.T, osNames, macs map[string]string) {
	t.Helper()
	globalResolver.setMapping(osNames, macs, nil)
	t.Cleanup(func() { globalResolver.setMapping(nil, nil, nil) })
}

// listenRefusal answers the refusal ListenDevice gives name.
func listenRefusal(t *testing.T, name string) *opererr.Error {
	t.Helper()
	device, err := ListenDevice(listenService, name)
	if err == nil {
		t.Fatalf("ListenDevice(%q) = %q, want a refusal", name, device)
	}
	if device != "" {
		t.Errorf("ListenDevice(%q) answered %q beside its refusal", name, device)
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("ListenDevice(%q) error is %T, want *opererr.Error", name, err)
	}
	return refusal
}

// TestListenDeviceRefusesALongDeviceName gives ListenDevice a device name Linux
// would cut, as the name itself and as the device an os-name selects.
//
// VALIDATES: both are refused with the length as the reason and a fix that
// names another interface, and a name of exactly 15 bytes is answered.
// PREVENTS: listen-interface enp129s0f0np0.1000 binding enp129s0f0np0.1, a VLAN
// the operator did not name.
// MUTATION: return nil at the top of LongListenDevice.
func TestListenDeviceRefusesALongDeviceName(t *testing.T) {
	withResolveBackend(t, &kernelNameBackend{macStub(
		&InterfaceInfo{Name: longestDevice, OsName: longestDevice, Index: 4, State: "up"},
	)})
	useListenSelectors(t, map[string]string{"lan.1000": longDevice}, nil)

	for _, name := range []string{longDevice, "lan.1000"} {
		refusal := listenRefusal(t, name)
		for _, want := range []string{`"` + longDevice + `" has 18 bytes`, "Linux allows 15"} {
			if !strings.Contains(refusal.Error(), want) {
				t.Errorf("refusal of %q does not say %q: %v", name, want, refusal)
			}
		}
		if want := "delete service tftp-server listen-interface " + name; !strings.Contains(refusal.Fix(), want) {
			t.Errorf("fix %q does not say %q", refusal.Fix(), want)
		}
		if strings.Contains(refusal.Fix(), "mac match") {
			t.Errorf("fix %q sends the operator to the selector, which cannot shorten the name", refusal.Fix())
		}
	}

	device, err := ListenDevice(listenService, longestDevice)
	if err != nil {
		t.Fatalf("a name of 15 bytes is refused: %v", err)
	}
	if device != longestDevice {
		t.Errorf("ListenDevice(%q) = %q", longestDevice, device)
	}
}

// TestListenDeviceBlamesTheLookup fails the lookup of a selector that can be
// correct.
//
// VALIDATES: a failed interface listing and an absent backend each get their
// own reason and fix.
// PREVENTS: an operator told to change a correct mac match while the host is
// what failed.
// MUTATION: return true at the top of SelectorNamesNoSingleDevice.
func TestListenDeviceBlamesTheLookup(t *testing.T) {
	for _, tc := range []struct {
		name    string
		backend Backend
		why     string
		cause   string
		fix     string
	}{
		{"listing failed", &unlistableBackend{macStub()}, "could not read the interfaces", errListenListing.Error(), "ze show interface"},
		{"no backend", nil, "no interface backend loaded", errNoListenBackend.Error(), "ze doctor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withResolveBackend(t, tc.backend)
			useListenSelectors(t, nil, map[string]string{"lan": "02:00:5e:00:53:01"})
			refusal := listenRefusal(t, "lan")
			if !strings.Contains(refusal.Why(), tc.why) {
				t.Errorf("why %q does not say %q", refusal.Why(), tc.why)
			}
			if !strings.Contains(refusal.Error(), tc.cause) {
				t.Errorf("refusal does not carry its cause %q: %v", tc.cause, refusal)
			}
			if !strings.HasPrefix(refusal.Fix(), tc.fix) {
				t.Errorf("fix %q does not start with %q", refusal.Fix(), tc.fix)
			}
			if strings.Contains(refusal.Fix(), "mac match") {
				t.Errorf("fix %q blames the selector", refusal.Fix())
			}
		})
	}
}

// TestListenDeviceBlamesTheSelector reads the host and finds no single device.
//
// VALIDATES: a MAC address no device carries, or two do, is still answered with
// the commands that correct the selector.
// PREVENTS: the lookup reason swallowing the refusal it was split from.
// MUTATION: drop errIfaceSelectorAmbiguous or ErrInterfaceNotFound from
// SelectorNamesNoSingleDevice.
func TestListenDeviceBlamesTheSelector(t *testing.T) {
	const mac = "02:00:5e:00:53:01"
	for _, tc := range []struct {
		name    string
		backend Backend
	}{
		{"no device", macStub()},
		{"two devices", macStub(
			&InterfaceInfo{Name: "eth0", OsName: "eth0", Index: 9, State: "up", PermanentMAC: mac},
			&InterfaceInfo{Name: "eth1", OsName: "eth1", Index: 10, State: "up", PermanentMAC: mac},
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withResolveBackend(t, tc.backend)
			useListenSelectors(t, nil, map[string]string{"lan": mac})
			if refusal := listenRefusal(t, "lan"); !strings.HasPrefix(refusal.Fix(), "set interface ethernet lan mac match") {
				t.Errorf("fix %q does not correct the selector", refusal.Fix())
			}
		})
	}
}
