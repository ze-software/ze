// Design: docs/architecture/api/process-protocol.md -- which plugin a stop record belongs to
// Related: failure_policy.go -- retireEndedGeneration, which records why a plugin is down
// Related: startup_removal.go -- the removals that drop a plugin from the configured set

package server

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// commandKey is the key of the plugin that a command or a report names by its
// name alone. It names the default network instance until the commands take the
// instance (spec-vrf-4e-1, Phase 9).
func commandKey(name string) instancekey.Key { return plugin.DefaultKey(name) }

// recordStop records in pm that the plugin of key is down, and why. A key that
// states no instance is refused, and the log says so.
func recordStop(pm *process.ProcessManager, key instancekey.Key, stop process.PluginStop) {
	logRefusedChange("record why the plugin is down", key, pm.RecordStop(key, stop))
}

// unconfigurePlugin drops the plugin of key from the configured set of pm. A key
// that states no instance is refused, and the log says so.
func unconfigurePlugin(pm *process.ProcessManager, key instancekey.Key) {
	logRefusedChange("drop the plugin from the configured set", key, pm.Unconfigure(key))
}

// removalPendingOf reports whether a removal attempt still owns a process of
// key: a reload removed the plugin and the removal has not settled. The removal
// of another copy of the plugin does not count. The caller holds the
// transaction lock, so no removal attempt is being created (notifyPluginRemoval
// runs inside a reload); one that outlived its reload stays in s.removals until
// its recovery or a retry ends it.
func (s *Server) removalPendingOf(key instancekey.Key) bool {
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	for proc := range s.removals {
		if proc.Key() == key {
			return true
		}
	}
	return false
}

// logRefusedChange reports a change of a plugin record that the process manager
// refused. The manager refuses only a key that states no instance, which a Ze
// defect alone can make, so the caller goes on and the log is the record.
func logRefusedChange(operation string, key instancekey.Key, err error) {
	if err == nil {
		return
	}
	logger().Warn("ze did not change the record of a plugin", "operation", operation,
		"plugin", key.Name(), "error", err, "code", diagnostic.CodeDoctorInternalDefect)
}
