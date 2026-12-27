//go:build ze_telemetry

// Design: docs/architecture/config/yang-config-design.md -- Service source access lists

package exporter

import "github.com/ze-software/ze/internal/component/config"

func init() {
	config.RegisterListenerInstances("prometheus")
	if err := config.RegisterServiceBlock("telemetry/prometheus", "prometheus"); err != nil {
		panic("BUG: exporter: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("telemetry/prometheus/server[*]", "prometheus listener"); err != nil {
		panic("BUG: exporter: listener block registration: " + err.Error())
	}
}
