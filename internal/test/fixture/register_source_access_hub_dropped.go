// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: source_access_hub_dropped_fixture.go -- the body of this check

package fixture

// The running config a daemon holds after it dropped the server of its plugin
// hub, and kept the client entries beside it.
func init() {
	Register("plugin/source-access-hub-dropped", sourceAccessHubDropped)
}
