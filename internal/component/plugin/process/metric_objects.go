// Design: docs/plugin-development/metrics.md -- the objects of a plugin that died or was removed
// Related: manager.go -- RecordCrash, restart and Unconfigure, which call these steps
// Related: stopped.go -- recordStoppedLocked, HeldDownOf and RestoreStopped, which call these steps
// Related: ../../../core/metrics/subject_owner.go -- the shared code that keeps the objects

package process

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/metrics"
)

// metricObjects says which objects of the metrics belong to one plugin of the
// configuration. In the daemon they are those of its registration, because
// nobody can tell which of two blocks wrote one. In a process of its own they
// are those that the process sent. The shared code calls nothing of this
// package, so every step can run with ProcessManager.mu held.
type metricObjects struct {
	block        string
	registration string
	forked       bool
}

func metricObjectsOf(config *plugin.PluginConfig) metricObjects {
	return metricObjects{block: config.Name, registration: config.CompiledIdentity(), forked: !config.Internal}
}

// metricObjectsLocked answers the objects of plugin name. The caller MUST hold
// pm.mu. A process without a configuration is one that a test added.
func (pm *ProcessManager) metricObjectsLocked(name string) metricObjects {
	if index := pm.configIndexLocked(name); index >= 0 {
		return metricObjectsOf(&pm.configs[index])
	}
	if proc := pm.processes[name]; proc != nil {
		config := proc.Config()
		return metricObjectsOf(&config)
	}
	return metricObjects{block: name, forked: true} // Nothing else knows it.
}

// markUnreadable says that nobody can tell the states now. The numbers stay.
func (o metricObjects) markUnreadable() {
	if o.forked {
		metrics.MarkSentObjectsUnreadable(o.block)
		return
	}
	metrics.MarkSubjectsUnreadable(o.registration)
}

func (o metricObjects) remove() {
	if o.forked {
		metrics.RemoveSentObjects(o.block)
		return
	}
	metrics.RemoveSubjectObjects(o.registration)
}

func (o metricObjects) hold() metrics.HeldObjects {
	if o.forked {
		return metrics.HoldSentObjects(o.block)
	}
	return metrics.HoldSubjectObjects(o.registration)
}

// sharedWith reports whether another block of the daemon has the same objects.
func (o metricObjects) sharedWith(config *plugin.PluginConfig) bool {
	if o.forked {
		return false
	}
	other := metricObjectsOf(config)
	if other.forked {
		return false
	}
	if other.block == o.block {
		return false
	}
	return other.registration == o.registration
}

// configuredElsewhereLocked reports whether another block of the configuration
// has the same objects. The caller MUST hold pm.mu.
func (pm *ProcessManager) configuredElsewhereLocked(o metricObjects) bool {
	for i := range pm.configs {
		if o.sharedWith(&pm.configs[i]) {
			return true
		}
	}
	return false
}

// runsElsewhereLocked reports whether a process of another block has the same
// objects. The caller MUST hold pm.mu.
func (pm *ProcessManager) runsElsewhereLocked(o metricObjects) bool {
	for _, proc := range pm.processes {
		config := proc.Config()
		if o.sharedWith(&config) {
			return true
		}
	}
	return false
}
