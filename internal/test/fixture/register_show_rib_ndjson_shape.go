// Design: docs/functional-tests.md -- the show rib checks, one ndjson shape at every answer size
// Related: show_rib_ndjson_shape_fixture.go -- the body of this check

package fixture

func init() {
	Register("plugin/show-rib-ndjson-shape", showRIBNDJSONShape)
}
