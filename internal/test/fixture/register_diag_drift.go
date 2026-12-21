// Design: docs/guide/command-reference.md -- show system, request support archive
// Related: diag_drift_fixture.go -- the body of this step

package fixture

// The step that reads dataplane drift, the packets a listener refused, the
// diagnostics resource over MCP, and a support archive on both of its routes.
func init() {
	Register("plugin/diag-drift", diagDrift)
}
