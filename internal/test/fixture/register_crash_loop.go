// Design: docs/architecture/api/process-protocol.md -- "A restart is bounded"
// Related: crash_loop_fixture.go -- the body of this plugin

package fixture

// The plugin whose process ends right after each start, so the daemon's bound
// on restarts is what stops it.
func init() {
	Register("plugin/crash-loop", crashLoopDriver)
}
