// Design: docs/architecture/api/process-protocol.md -- which plugin a stop record belongs to
// Related: failure_policy.go -- retireEndedGeneration, which records why a plugin is down
// Related: startup_removal.go -- the removals that drop a plugin from the configured set

package server

import (
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
)

// recordStop records in pm that the plugin named name is down, and why. An
// empty name is refused, and the log says so.
func recordStop(pm *process.ProcessManager, name string, stop process.PluginStop) {
	logRefusedChange("record why the plugin is down", name, pm.RecordStop(name, stop))
}

// unconfigurePlugin drops the plugin named name from the configured set of pm.
// An empty name is refused, and the log says so. The dataplanes that the plugin
// declared go with it, so the drift monitor is told.
func unconfigurePlugin(pm *process.ProcessManager, name string) {
	logRefusedChange("drop the plugin from the configured set", name, pm.Unconfigure(name))
	drift.DeclarationsChanged()
}

// unconfigurePlugin drops name from pm's configured set and, when no live
// process holds the slot, clears per-plugin metric state on s.
func (s *Server) unconfigurePlugin(pm *process.ProcessManager, name string) {
	unconfigurePlugin(pm, name)
	if pm.Get(name) == nil {
		s.pluginMetrics.dropPlugin(name)
	}
}

// removalPendingOf reports whether a removal attempt still owns a process
// named name: a reload removed the plugin and the removal has not settled. The
// caller holds the transaction lock, so no removal attempt is being created
// (notifyPluginRemoval runs inside a reload); one that outlived its reload
// stays in s.removals until its recovery or a retry ends it.
func (s *Server) removalPendingOf(name string) bool {
	return s.removals.isPendingByName(name)
}

// logRefusedChange reports a change of a plugin record that the process manager
// refused. The manager refuses only an empty name, which a Ze defect alone can
// make, so the caller goes on and the log is the record.
func logRefusedChange(operation, name string, err error) {
	if err == nil {
		return
	}
	logger().Warn("ze did not change the record of a plugin", "operation", operation,
		"plugin", name, "error", err, "code", diagnostic.CodeDoctorInternalDefect)
}
