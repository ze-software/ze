// Design: docs/architecture/api/process-protocol.md -- "Runtime inspection"
// Related: runtime_inspect_check_fixture.go -- the body of this step

package fixture

// The step that reads `| limit plugin <name>` for a plugin inside the daemon,
// one in its own process, and one that knows no runtime-inspect.
func init() {
	Register("plugin/runtime-inspect-check", runtimeInspectCheck)
}
