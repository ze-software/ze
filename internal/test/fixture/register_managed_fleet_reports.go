// Design: docs/architecture/fleet-config.md -- managed inventory and health reporting
// Related: misc_fixture_managed_fleet_reports.go -- inventory and health checks through the hub CLI
// Related: misc_fixture_managed_fleet_reports_all.go -- report check over every device

package fixture

func init() {
	Register("managed/fleet-inventory-report", managedFleetInventoryReportDriver)
	Register("managed/fleet-health-report", managedFleetHealthReportDriver)
	Register("managed/fleet-device-reports-all", managedFleetDeviceReportsAllDriver)
}
