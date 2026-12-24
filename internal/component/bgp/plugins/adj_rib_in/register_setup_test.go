// Design: docs/architecture/plugin/plugin-system.md -- a refused registration is a build defect
// Related: register.go -- requireRegistered

package adj_rib_in

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: spec-doctor-coverage-7-bgp-plugins AC-75: a refused registration
// stops the program, naming the plugin and the refusal.
// PREVENTS: a build defect that leaves the plugin out while Ze runs.
func TestDoctorAdjRIBInRefusedRegistrationPanics(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	reg := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, reg, "precondition: init registered the plugin")
	err := registry.Register(*reg)
	require.Error(t, err, "precondition: a second registration is refused")

	assert.PanicsWithValue(t, "BUG: bgp-adj-rib-in: registration failed: "+err.Error(),
		func() { requireRegistered(registry.Register(*reg)) })
}
