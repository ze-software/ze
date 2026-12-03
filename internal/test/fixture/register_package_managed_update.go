// Design: docs/architecture/config/system-update.md -- registration for package-managed update refusal fixture.
// Related: ui_fixture_package_managed_update.go -- driver implementation.

package fixture

func init() {
	Register("ui/update-refused-package-managed", runUIUpdateRefusedPackageManaged)
}
