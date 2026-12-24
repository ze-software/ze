//go:build linux

package support

import (
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

// VALIDATES: the archive typed on the router loads the interface backend by itself, as the
// offline interface commands do. Only Linux has a default backend.
// PREVENTS: a routes module that says `no backend loaded` on every router.
//
// MUTATION: return nil in openHostBackend, or take its call out of collectRoutes.
func TestTypedArchiveLoadsTheBackend(t *testing.T) {
	registerOfflineHost(t, iface.DefaultBackendName(), newOfflineHost())
	result, module := typedRoutesModule(t)
	if !result.Collected {
		t.Fatalf("the module was not collected: %s", result.Error)
	}
	if module[keyCount] != float64(1) {
		t.Errorf("the default block = %v, want one route", module)
	}
	if blocks, _ := module["instances"].([]any); len(blocks) != 1 {
		t.Errorf("instances = %v, want red", module["instances"])
	}
}

// VALIDATES: the modules of the interfaces and of the neighbors load the backend too.
// PREVENTS: the fault of the routes module, left in the two modules beside it.
//
// MUTATION: take the call of openHostBackend out of collectInterfaces or collectNeighbors.
func TestOfflineModulesLoadTheBackend(t *testing.T) {
	for name, collect := range map[string]moduleCollector{
		"interfaces": collectInterfaces,
		"neighbors":  collectNeighbors,
	} {
		t.Run(name, func(t *testing.T) {
			registerOfflineHost(t, iface.DefaultBackendName(), newOfflineHost())
			if _, err := collect(&collectOptions{Offline: true}); err != nil {
				t.Errorf("typed on the router: %v", err)
			}
			if err := iface.CloseBackend(); err != nil {
				t.Fatal(err)
			}
			if _, err := collect(&collectOptions{}); err == nil {
				t.Error("the daemon loaded a backend that its config does not name")
			}
		})
	}
}
