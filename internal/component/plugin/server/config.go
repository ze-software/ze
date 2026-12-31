// Design: docs/architecture/api/process-protocol.md — plugin server configuration
// Related: startup_autoload.go — consumes ConfiguredPaths, ConfiguredFamilies, DataPlane, and ConfigNeedHolds

package server

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ServerConfig holds API server configuration.
type ServerConfig struct {
	ConfigPath string                // Path to config file (for peer save)
	Plugins    []plugin.PluginConfig // External plugins to spawn
	// CandidateSelection is the candidate plugin selection the boot config
	// loader judged (config.LoadConfigResult.CandidateSelection): declared bus
	// endpoints merged with the process-recorded and caller --plugin lists,
	// with no dependencies expanded. HasCandidateSelection distinguishes an
	// explicitly empty selection from a ServerConfig constructed without one.
	CandidateSelection    []plugin.PluginConfig
	HasCandidateSelection bool
	ConfiguredFamilies    []string // Families configured on participants (for deferred auto-load)
	ConfiguredPaths       []string // Top-level config sections present (for config-driven auto-load)
	// DataPlane is the backend `interface { backend }` selects ("kernel",
	// "vpp"), read from the startup config tree. It answers which FIB plugin
	// writes for a route producer that declares Registration.NeedsDataPlane.
	// ConfigDataPlane reads it, with the schema default when the tree names
	// none. It is empty only when DataPlaneRefusal says why it was not read.
	DataPlane string
	// DataPlaneRefusal is the refusal ConfigDataPlane answered, or nil. Boot
	// reports it when a route producer needs the data plane.
	DataPlaneRefusal *opererr.Error
	// ConfigNeedHolds answers, for the startup config tree, whether a
	// registry.ConfigNeed holds (config.ConfigNeedHolds over that tree). Boot
	// auto-load resolves with it, so an optional provider a need names starts
	// only when the config holds the need. Nil is no config at all: every boot
	// resolution then refuses with registry.ErrConfigNeedsUnanswered rather
	// than resolving as though no need held. A reload resolves with its own
	// new tree, never with this one.
	ConfigNeedHolds registry.NeedHolds
	// RefusedConfigEndsStart makes each refusal of the configuration by a plugin
	// end the start, whatever the registration of the plugin asks for. The start
	// of a pushed file sets it: beside that text there is a configuration that
	// works, and a commit of the text would be refused.
	RefusedConfigEndsStart bool
	Hub                    *plugin.HubConfig // TLS transport config (nil = no TLS listener)
	MetricsRegistry        metrics.Registry  // Prometheus metrics registry (nil = metrics disabled)
}
