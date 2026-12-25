// Design: docs/architecture/plugin/plugin-system.md -- the processes of the plugins
// Related: manager.go -- ProcessManager

package process

import "github.com/ze-software/ze/internal/core/instancekey"

// isRunning reports whether the plugin of key has a process that runs.
func (pm *ProcessManager) isRunning(key instancekey.Key) bool {
	proc := pm.Get(key)
	return proc != nil && proc.Running()
}
