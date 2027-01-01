// Design: docs/architecture/config/transaction-protocol.md -- who owns the route of the committing session
//
// Package sessionroute gives a test of a management-path risk check the session route
// that the daemon really resolves: the data plane names the FIB writer and not the
// protocol, and the Loc-RIB names the protocol.
package sessionroute

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Remote is the address of the committing session. The route to it is Prefix.
const Remote = "198.51.100.9"

// Prefix is the route that covers Remote.
const Prefix = "198.51.100.0/24"

// Route is the route to Remote in the data plane.
type Route struct {
	// Source is the protocol that owns the route in the Loc-RIB. The zero value puts
	// no route there, so nobody can tell the owner.
	Source  redistevents.ProtocolID
	Device  string
	NextHop string
	// Devices holds the device of each interface whose configured name is another one.
	Devices map[string]string
}

// backend answers as the kernel backend does for a route fib-kernel installed. Every
// method that is not here panics.
type backend struct {
	iface.Backend
	route Route
}

func (b *backend) Close() error { return nil }

func (b *backend) RouteLookup(_ networkinstance.Ref, dest netip.Addr) (map[string]any, error) {
	mark, _ := rtproto.Name(rtproto.FIBKernel)
	return map[string]any{
		"destination": dest.String(),
		"prefix":      Prefix,
		"next-hop":    b.route.NextHop,
		"interface":   b.route.Device,
		"protocol":    mark,
		"table":       int(networkinstance.DefaultTableID),
	}, nil
}

func (b *backend) GetLink(name string) (*iface.InterfaceInfo, error) {
	device, renamed := b.route.Devices[name]
	if !renamed {
		device = name
	}
	return &iface.InterfaceInfo{Name: device, OsName: device}, nil
}

// backendName is the name the backend is registered under. The process has one
// registration, which answers the backend of the last Origin.
const backendName = "session-route-test"

var (
	loaded     *backend
	registered bool
)

// Origin answers the origin of a commit by a remote session that route carries, as the
// hub resolves it. The interface backend and the Loc-RIB it sets belong to the process
// and end with the test, which MUST NOT be parallel.
func Origin(t *testing.T, route Route) *rpc.VerifyOrigin {
	t.Helper()
	loaded = &backend{route: route}
	if !registered {
		if err := iface.RegisterBackend(backendName, func() (iface.Backend, error) { return loaded, nil }); err != nil {
			t.Fatal(err)
		}
		registered = true
	}
	previous := iface.ActiveBackendName()
	if previous == backendName {
		previous = ""
	}
	if err := iface.LoadBackend(backendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Errorf("close the interface backend: %v", err)
		}
		if previous == "" {
			return
		}
		if err := iface.LoadBackend(previous); err != nil {
			t.Errorf("load the interface backend %s again: %v", previous, err)
		}
	})

	if route.Source != redistevents.ProtocolUnspecified {
		rib, prefix := locrib.Default(), netip.MustParsePrefix(Prefix)
		rib.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: route.Source, NextHop: netip.MustParseAddr(route.NextHop)})
		t.Cleanup(func() { rib.Remove(family.IPv4Unicast, prefix, route.Source, 0) })
	}

	resolved := iface.ResolveSessionRoute("", netip.MustParseAddr(Remote))
	return &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: Remote, SessionRoute: &resolved}
}
