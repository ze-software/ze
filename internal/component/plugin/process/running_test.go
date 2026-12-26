// Design: docs/architecture/plugin/plugin-system.md -- the processes of the plugins
// Related: manager.go -- ProcessManager

package process

// isRunning reports whether plugin name has a process that runs.
func (pm *ProcessManager) isRunning(name string) bool {
	proc := pm.Get(name)
	return proc != nil && proc.Running()
}
