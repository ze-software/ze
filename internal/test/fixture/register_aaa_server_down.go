// Design: docs/architecture/aaa-tacacs.md -- a server that does not answer is marked down and skipped
// Related: aaa_server_down_fixture.go -- the drivers this registers

package fixture

func init() {
	Register("plugin/aaa-radius-server-down", radiusServerDown)
	Register("plugin/tacacs-server-down", tacacsServerDown)
}
