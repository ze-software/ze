// Design: docs/architecture/fleet-interface.md -- the settings of the fleet interface

// Package yang holds the YANG module of the fleet interface, ze-fleet-ui-conf,
// and registers it with the config module registry.
//
// Only cmd/ze/hub/register_fleet_ui.go links this package, by a blank import
// under the ze_fleet_ui tag. The composition root generator then leaves it out
// of every shipped ze, so a default build has none of these settings.
package yang
