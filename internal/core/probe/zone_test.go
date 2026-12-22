// Design: docs/architecture/diagnostics/active-probes.md -- the IPv6 zone of a probe address
// Related: zone.go -- interfaceZone, ParseSource

package probe

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// fixedInterfaces stands a table in place of the interfaces of this host. The
// interface named "3" has index 7, so a zone of 3 is both a name and the index
// of eth1.
func fixedInterfaces(t *testing.T) {
	t.Helper()
	previous := listInterfaces
	listInterfaces = func() ([]net.Interface, error) {
		return []net.Interface{{Index: 2, Name: "eth0"}, {Index: 3, Name: "eth1"}, {Index: 7, Name: "3"}}, nil
	}
	t.Cleanup(func() { listInterfaces = previous })
}

// TestZoneIsAnsweredAsTheInterfaceName resolves a target and parses a source
// with each spelling of a zone.
//
// VALIDATES: an index becomes the interface name, a name is kept, and a name
// wins over an index.
// PREVENTS: `show ping fe80::1%2` comparing the zone "2" with a reply Go labels
// "eth0", and dropping every reply.
func TestZoneIsAnsweredAsTheInterfaceName(t *testing.T) {
	fixedInterfaces(t)
	for input, want := range map[string]string{
		"fe80::1%2":    "fe80::1%eth0",
		"fe80::1%eth0": "fe80::1%eth0",
		"fe80::1%3":    "fe80::1%3",
		"fe80::1%7":    "fe80::1%3",
		"fe80::1":      "fe80::1",
		"192.0.2.1":    "192.0.2.1",
	} {
		dest, err := ResolveTarget(input, FamilyAny)
		if err != nil {
			t.Errorf("ResolveTarget(%q): %v", input, err)
		} else if dest.String() != want {
			t.Errorf("ResolveTarget(%q) = %s, want %s", input, dest, want)
		}
		source, err := ParseSource(input)
		if err != nil {
			t.Errorf("ParseSource(%q): %v", input, err)
		} else if source.String() != want {
			t.Errorf("ParseSource(%q) = %s, want %s", input, source, want)
		}
	}
}

// TestZoneOfNoInterfaceIsRefused gives a zone that names no interface.
//
// VALIDATES: the refusal is an operator error that quotes the zone and names a
// command to run, for an unknown name, an unknown index and an index too large.
// PREVENTS: a probe sent with scope 0, which reads as a timeout.
func TestZoneOfNoInterfaceIsRefused(t *testing.T) {
	fixedInterfaces(t)
	for _, zone := range []string{"eth9", "9", "0", "99999999999"} {
		_, err := ResolveTarget("fe80::1%"+zone, FamilyAny)
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Errorf("zone %s: got %v, want an operator error", zone, err)
			continue
		}
		if !strings.Contains(refusal.Problem(), `"`+zone+`"`) {
			t.Errorf("zone %s: the problem does not quote it: %s", zone, refusal.Problem())
		}
		if refusal.Fix() != "show interface" {
			t.Errorf("zone %s: fix = %q, want show interface", zone, refusal.Fix())
		}
		if _, err := ParseSource("fe80::1%" + zone); err == nil {
			t.Errorf("zone %s: ParseSource accepted it", zone)
		}
	}
}

// TestZoneUncheckedWhenTheInterfacesCannotBeRead fails the interface read.
//
// VALIDATES: the read failure is reported as itself.
// PREVENTS: a zone passing unchecked when Ze cannot read the interfaces.
func TestZoneUncheckedWhenTheInterfacesCannotBeRead(t *testing.T) {
	failure := errors.New("netlink request refused")
	previous := listInterfaces
	listInterfaces = func() ([]net.Interface, error) { return nil, failure }
	t.Cleanup(func() { listInterfaces = previous })
	if _, err := ResolveTarget("fe80::1%eth0", FamilyAny); !errors.Is(err, failure) {
		t.Errorf("got %v, want the interface read failure", err)
	}
	if _, err := ResolveTarget("2001:db8::1", FamilyAny); err != nil {
		t.Errorf("an address with no zone needs no interface: %v", err)
	}
}
