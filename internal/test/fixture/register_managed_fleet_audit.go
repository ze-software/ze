// Design: docs/architecture/fleet-config.md -- centralized hub-side fleet audit log functional fixture registration
// Related: misc_fixture_managed_fleet_audit.go -- managedFleetAuditLogDriver
// Related: misc_fixture_managed_fleet_audit_pages.go -- managedFleetAuditPagesDriver

package fixture

func init() {
	Register("managed/fleet-audit-log", managedFleetAuditLogDriver)
	Register("managed/fleet-audit-pages", managedFleetAuditPagesDriver)
}
