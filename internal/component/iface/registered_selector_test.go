// VALIDATES: the data-plane selector this component registers answers the
// backend an operator wrote at `interface { backend }`, from the lowered config
// map and before any plugin handshake runs.
// PREVENTS: the engine resolving a route producer's FIB writer against a
// different backend from the one the iface component then loads.

package iface

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// registeredDataPlane reads tree through the selector the registration of this
// component declares, as startup and reload do.
func registeredDataPlane(t *testing.T, tree map[string]any) string {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load the YANG schema: %v", err)
	}
	plane, err := config.ResolvePrimaryDataPlaneFromMap(tree, schema)
	if err != nil {
		t.Fatalf("read the data plane of %v: %v", tree, err)
	}
	return plane
}

// TestRegisteredSelectorReadsTheConfiguredBackend proves an operator's
// `interface { backend vpp }` reaches the reader that decides which FIB plugin
// programs their routes.
func TestRegisteredSelectorReadsTheConfiguredBackend(t *testing.T) {
	tree := map[string]any{
		"interface": map[string]any{"backend": "vpp"},
	}
	if got := registeredDataPlane(t, tree); got != "vpp" {
		t.Fatalf("data plane = %q, want vpp", got)
	}
}

// TestRegisteredSelectorFallsBackToTheDefault proves a config that names no
// backend answers the kernel, the schema default, so a config with no
// `interface { }` block at all still resolves a data plane. Where the build has
// a default backend, it is the same one.
func TestRegisteredSelectorFallsBackToTheDefault(t *testing.T) {
	if name := DefaultBackendName(); name != "" {
		if name != kernelBackendName {
			t.Fatalf("build default backend = %q, want the schema default %q", name, kernelBackendName)
		}
	}
	cases := map[string]map[string]any{
		"no interface block":  {},
		"no backend leaf":     {"interface": map[string]any{"dhcp-auto": "true"}},
		"empty backend leaf":  {"interface": map[string]any{"backend": ""}},
		"interface not a map": {"interface": "kernel"},
	}
	for name, tree := range cases {
		t.Run(name, func(t *testing.T) {
			if got := registeredDataPlane(t, tree); got != kernelBackendName {
				t.Fatalf("data plane = %q, want the default %q", got, kernelBackendName)
			}
		})
	}
}
