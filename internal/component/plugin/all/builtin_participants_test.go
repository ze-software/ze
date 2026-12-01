// Design: docs/architecture/config/yang-config-design.md -- bus participant schema grafts.

package all

import (
	"testing"

	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// VALIDATES: The checked build targets match the daemon registrations for the selected features.
// PREVENTS: A built-in participant bypassing YANG generation's graft validation.
func TestBuiltinBusParticipantTargetsMatchRegisteredSchema(t *testing.T) {
	targets := yangglue.BuiltinBusParticipantTargetsForTest(func(name string) bool {
		_, registered := configyang.ModuleRegistrar(name)
		return registered
	})
	require.Equal(t, configyang.BusParticipantTargets(), targets)
}
