// Design: docs/architecture/api/process-protocol.md -- "Timeout", the bound on a startup stage with no progress
// Related: startup_withhold_fixture.go -- the body of this plugin

package fixture

// The external plugin that connects, starts its handshake and then withholds
// one startup message, so the daemon's own bound is what ends its startup.
func init() {
	Register("plugin/startup-withhold", startupWithholdDriver)
}
