// Design: docs/architecture/fleet-interface.md -- ze_fleet_ui hub registration gating
//
// Links the fleet web interface into the hub, and the YANG module of its
// settings. The interface registers its routes from init(). The composition root
// generator finds the module, and leaves it to this file because no shipped
// build sets ze_fleet_ui. So these blank imports are the whole hub-side gate,
// and a default ze refuses the settings as unknown. ze_fleet_ui is outside
// feature-gates.txt: the fleet interface is off by default in ze, on by default
// in ./zem and ./zem-demo, and opt-in for any ze build via -tags. The
// constraint names ze_web as well: the fleet package nests under the web
// package and imports it, so a ze_fleet_ui build without ze_web must drop the
// fleet package rather than drag the web package back in.

//go:build ze_web && ze_fleet_ui

package hub

import (
	_ "github.com/ze-software/ze/internal/component/web/fleetui"
	_ "github.com/ze-software/ze/internal/component/web/fleetui/yang"
)
