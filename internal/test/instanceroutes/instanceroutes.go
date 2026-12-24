// Design: docs/features/interfaces.md -- the routes and local addresses of a network instance
//
// Package instanceroutes gives a test of a reader an interface backend that has other
// routes and other addresses in each network instance, so that a reader which asks for
// the wrong instance gives a wrong answer.
package instanceroutes

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// Backend answers from its maps, whose key is the name of an instance
// (networkinstance.DefaultName for the default one). Every method that is not here
// panics.
type Backend struct {
	iface.Backend
	Routes map[string][]iface.KernelRoute
	Local  map[string][]netip.Addr
	// Fail holds the error of every read of an instance.
	Fail map[string]error
	// Asked is the name of the instance of each read, in order.
	Asked []string
	// Interfaces holds the configured interfaces of each named instance, for Load.
	Interfaces map[string][]string
	// Links holds the devices GetLink answers, by name.
	Links map[string]iface.InterfaceInfo
	// LinkReads counts the calls of GetLink.
	LinkReads int
}

// GetLink answers the device called name, or iface.ErrInterfaceNotFound.
func (b *Backend) GetLink(name string) (*iface.InterfaceInfo, error) {
	b.LinkReads++
	link, present := b.Links[name]
	if !present {
		return nil, iface.ErrInterfaceNotFound
	}
	link.Name, link.OsName = name, name
	return &link, nil
}

// Close does nothing.
func (b *Backend) Close() error { return nil }

func (b *Backend) read(instance networkinstance.Ref) error {
	b.Asked = append(b.Asked, instance.Name())
	return b.Fail[instance.Name()]
}

// ListKernelRoutes answers the routes of instance and does not read the filter.
func (b *Backend) ListKernelRoutes(instance networkinstance.Ref, _ string, limit int) ([]iface.KernelRoute, error) {
	if err := b.read(instance); err != nil {
		return nil, err
	}
	routes := b.Routes[instance.Name()]
	return slices.Clone(routes[:min(limit, len(routes))]), nil
}

// RouteLookup answers the first route of instance, and the table that holds it.
func (b *Backend) RouteLookup(instance networkinstance.Ref, dest netip.Addr) (map[string]any, error) {
	if err := b.read(instance); err != nil {
		return nil, err
	}
	answer := map[string]any{"destination": dest.String(), "table": instance.TableID()}
	if routes := b.Routes[instance.Name()]; len(routes) > 0 {
		answer["interface"] = routes[0].Device
	}
	return answer, nil
}

// AddressIsLocal reports whether instance has the address.
func (b *Backend) AddressIsLocal(instance networkinstance.Ref, dest netip.Addr) (bool, error) {
	if err := b.read(instance); err != nil {
		return false, err
	}
	return slices.Contains(b.Local[instance.Name()], dest), nil
}

// backendName is the name the backend is registered under. The process has one
// registration, which answers the backend of the last Load.
const backendName = "instance-routes-test"

var loaded *Backend

// Load makes b the interface backend and publishes these instances, whose tables are
// 1001 and up in the order given. Both end with the test, which MUST NOT be parallel:
// the backend and the instances belong to the process.
func Load(t *testing.T, b *Backend, names ...string) {
	t.Helper()
	if loaded == nil {
		if err := iface.RegisterBackend(backendName, func() (iface.Backend, error) { return loaded, nil }); err != nil {
			t.Fatal(err)
		}
	}
	loaded = b

	instances := make([]networkinstance.Instance, 0, len(names))
	table := uint32(1001)
	for _, name := range names {
		instances = append(instances, networkinstance.Instance{Name: name, TableID: table, Interfaces: b.Interfaces[name]})
		table++
	}
	registry, err := networkinstance.NewRegistry(instances)
	if err != nil {
		t.Fatal(err)
	}
	previousRegistry := networkinstance.GetRegistry()
	networkinstance.SetRegistry(registry)
	t.Cleanup(func() { networkinstance.SetRegistry(previousRegistry) })

	previous := iface.ActiveBackendName()
	if previous == backendName {
		previous = ""
	}
	if err := iface.LoadBackend(backendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if previous == "" {
			if err := iface.CloseBackend(); err != nil {
				t.Errorf("close the interface backend: %v", err)
			}
			return
		}
		if err := iface.LoadBackend(previous); err != nil {
			t.Errorf("load the interface backend %s again: %v", previous, err)
		}
	})
}

// Ref answers the instance with this name from the instances Load published.
func Ref(t *testing.T, name string) networkinstance.Ref {
	t.Helper()
	ref, err := networkinstance.GetRegistry().Ref(name)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
