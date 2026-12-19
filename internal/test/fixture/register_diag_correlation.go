// Design: docs/guide/command-reference.md -- show system reload, show system watchdog
// Related: diag_correlation_fixture.go -- the body of this step

package fixture

// The step that follows one applied and one refused reload through the reload
// history, the audit store and the log by operation ID.
func init() {
	Register("plugin/diag-correlation", diagCorrelation)
}
