// Design: docs/architecture/web-interface.md -- Service block registration
//
// Package serviceblock registers the environment/web startup service block in
// its own leaf package so the composition root (internal/component/plugin/all)
// can register it without importing internal/component/web, whose internal
// tests import internal/component/plugin/all.
package serviceblock

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterServiceBlock("environment/web", "web server"); err != nil {
		panic("BUG: web: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("environment/web/server[*]", "web server listener"); err != nil {
		panic("BUG: web: listener block registration: " + err.Error())
	}
}
