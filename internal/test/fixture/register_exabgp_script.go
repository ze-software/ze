// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_script_fixture.go -- the body of this program

package fixture

// The program a migrated ExaBGP `process` runs: it speaks ExaBGP's process API
// on its standard streams, as an operator's own script does.
func init() {
	Register("exabgp/script", exabgpScriptDriver)
}
