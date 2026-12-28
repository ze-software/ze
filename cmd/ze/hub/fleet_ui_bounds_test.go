// Design: docs/architecture/fleet-interface.md -- the bound of the estate against the bound of the hub
//
//go:build ze_web && ze_fleet_ui

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"

	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// TestFleetDevicesMaxAgreesWithManagedClientsMax compares the two bounds, which
// two packages declare because neither imports the other.
//
// VALIDATES: AC-10. A hub at its maximum of declared devices still has fleet
// pages.
// PREVENTS: one bound raised without the other, so that a configuration the hub
// accepts makes every fleet page fail.
func TestFleetDevicesMaxAgreesWithManagedClientsMax(t *testing.T) {
	assert.Equal(t, zePlugin.ManagedClientsMax, fleetui.DevicesMax)
}
