// Design: docs/functional-tests.md -- the show rib checks, a receive store that stops answering
// Related: show_rib_silent_store_fixture.go -- the body of this check

package fixture

func init() {
	Register("plugin/show-rib-silent-store", showRIBSilentStore)
}
