// Design: docs/architecture/api/process-protocol.md — plugin process management

package plugin

import (
	"net"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CanonicalSubsystemName converts a plugin registry name (hyphen-separated,
// e.g. "bgp-gr", "bgp-filter-community", "iface-dhcp") to the canonical
// dot-separated slog subsystem name the engine uses everywhere else
// (e.g. "bgp.gr", "bgp.filter.community", "iface.dhcp").
//
// This keeps plugin registration names, env var keys, config file keys,
// and stderr output tags aligned so a user writing
// `environment.log { bgp.gr debug; }` in the config actually routes
// to the bgp.gr plugin logger. Without this transform the engine logger
// would be registered under the raw registry name "bgp-gr" and require
// the unintuitive `environment.log { bgp-gr debug; }` form.
//
// Idempotent for names that already contain no hyphens (e.g. "rib",
// "interface", "bgp.reactor").
func CanonicalSubsystemName(registryName string) string {
	return strings.ReplaceAll(registryName, "-", ".")
}

// InternalPluginRunner is a function that runs a plugin in-process using SDK RPC.
// conn is the single bidirectional connection for all RPCs.
type InternalPluginRunner func(conn net.Conn) int

// GetInternalPluginWantsConfig returns the config roots an internal plugin
// receives: the roots it owns and the roots it only reads.
// Returns nil if the plugin doesn't declare any config roots.
func GetInternalPluginWantsConfig(name string) []string {
	return registry.ConfigSectionRootsOf(name)
}

// GetInternalPluginYANG returns the compiled YANG declared by an internal
// plugin, or nil if the plugin does not provide one.
func GetInternalPluginYANG(name string) *model.Module {
	reg := registry.Lookup(name)
	if reg == nil {
		return nil
	}
	return reg.YANG
}

// GetAllInternalPluginYANG returns compiled modules by the file name
// the plugin schema display has historically used.
func GetAllInternalPluginYANG() map[string]*model.Module {
	schemas := registry.YANGSchemas()
	result := make(map[string]*model.Module, len(schemas))
	var tb textbuf.Buffer
	for name, yang := range schemas {
		moduleName := tb.Reset().Str("ze-").Str(name).Str(".yang").String()
		result[moduleName] = yang
	}
	return result
}

// GetInternalPluginRunner returns the runner function for an internal plugin.
// Returns nil if the plugin is not found.
// The returned runner configures the plugin's engine logger before running.
func GetInternalPluginRunner(name string) InternalPluginRunner {
	hooks, ok := registry.InternalRunnerHooks(name)
	// refuse-by-default: guards InternalPluginRunner -- nil is the documented not-found return callers check before spawning
	if !ok {
		return nil
	}
	return func(conn net.Conn) int {
		if hooks.ConfigureEngineLogger != nil {
			// Pass the canonical dot-separated subsystem name so the
			// plugin's engine logger matches the rest of the slogutil
			// hierarchy (bgp.gr, bgp.filter.community, etc.) and the
			// config file key `bgp.gr debug` routes here via
			// ApplyLogConfig -> ze.log.bgp.gr -> getLogEnv("bgp.gr").
			hooks.ConfigureEngineLogger(CanonicalSubsystemName(name))
		}
		if hooks.ConfigureMetrics != nil {
			// Deferred, not conditional: at spawn time the metrics registry does
			// not exist yet (runPluginPhase spawns every process before the tier
			// handshake, and the registry is built inside the bgp plugin's
			// stage-2 OnConfigure), so the old `if mr != nil` skipped the hook for
			// every internal plugin and their counters never appeared in
			// `show metrics values`. InjectPluginMetrics runs it now if a registry
			// is already there, otherwise as soon as one is set.
			registry.InjectPluginMetrics(name, hooks.ConfigureMetrics)
		}
		if hooks.ConfigureEventBus != nil {
			if eb := registry.GetEventBus(); eb != nil {
				hooks.ConfigureEventBus(eb)
			}
		}
		if hooks.ConfigurePluginServer != nil {
			if s := registry.GetPluginServer(); s != nil {
				hooks.ConfigurePluginServer(s)
			}
		}
		return hooks.RunEngine(conn)
	}
}

// GetPluginForFamily returns the internal plugin name that handles a family.
// Returns empty string if no plugin is known for the family.
func GetPluginForFamily(family string) string {
	return registry.PluginForFamily(family)
}

// getRequiredPlugins returns the list of internal plugins needed for the given families.
// Only returns plugins that handle known families.
// Deduplicates the result.
func getRequiredPlugins(families []string) []string {
	return registry.RequiredPlugins(families)
}
