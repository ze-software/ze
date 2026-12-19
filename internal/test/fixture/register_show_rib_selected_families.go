// Design: docs/functional-tests.md -- the show rib checks, the winner of every family
// Related: show_rib_selected_families_fixture.go -- the body of this check

package fixture

func init() {
	Register("plugin/show-rib-selected-families", showRIBSelectedEveryFamily)
}
