//go:build ze_telemetry

// Design: docs/architecture/config/yang-config-design.md -- Service source access lists

package exporter

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterServiceBlock("telemetry/prometheus", "prometheus"); err != nil {
		panic("BUG: exporter: service block registration: " + err.Error())
	}
}
