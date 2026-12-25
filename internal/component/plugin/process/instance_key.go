// Design: docs/architecture/api/process-protocol.md -- which process a lookup means
// Related: manager.go -- ProcessManager, which holds its records by these keys

package process

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// configKey is the key of the plugin that config starts, and the one place of
// this package that names the default network instance for a configuration.
//
// A plugin.PluginConfig holds no instance yet: every process serves the default
// one. The field comes with the phase that starts the first copy of a plugin in
// a named instance (plan/post-release/features/
// spec-vrf-4e-1-plugin-by-instance.md, Phase 9), and this function then reads
// it. A config with no name answers the zero Key, which each change of a record
// refuses.
func configKey(config *plugin.PluginConfig) instancekey.Key {
	return plugin.DefaultKey(config.Name)
}

// Key is the pair that finds this process: the network instance it serves and
// its name. It never changes, and it is the zero Key only for a process whose
// configuration has no name. Safe for concurrent use.
func (p *Process) Key() instancekey.Key {
	return configKey(&p.config)
}
