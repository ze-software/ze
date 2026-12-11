// Design: docs/guide/authorization.md -- the built-in admin and read-only profiles
// Related: authz_builtin_fixture.go -- authzBuiltinProfiles, the scenario registered here
// Related: authz_radius_filter_id_fixture.go -- authzRadiusFilterID, the scenario registered here

package fixture

func init() {
	Register("plugin/authz-builtin-profiles", authzBuiltinProfiles)
	Register("plugin/authz-radius-filter-id", authzRadiusFilterID)
}
