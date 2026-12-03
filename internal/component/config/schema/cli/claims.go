// Design: docs/architecture/config/yang-config-design.md — hub handler claim surface
// Related: main.go -- buildSchemaRegistry, the producer this reads

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
)

// ConfigHandlerPaths returns the hub's schema handler and direct daemon claim
// paths, sorted.
//
// Hub.RouteCommand resolves a config path to a subsystem with
// SchemaRegistry.FindHandler (internal/component/plugin/server/hub.go,
// schema.go), so a path under one of these reaches a handler even when no
// plugin declares it as a config root. That makes this the second claim surface
// a config-completeness check has to union in.
//
// Handler paths come from buildSchemaRegistry, the producer behind `ze schema
// handlers`. Components that reserve a subtree for daemon-only consumption
// claim it through RegisterDaemonConfigSubtree.
func ConfigHandlerPaths() ([]string, error) {
	registry, err := buildSchemaRegistry(nil)
	if err != nil {
		return nil, err
	}
	handlers := registry.ListHandlers()
	paths := config.DaemonConfigSubtreePaths()
	for path := range handlers {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}
