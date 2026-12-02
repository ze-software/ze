// Design: docs/architecture/appliance/self-update.md -- registration for signed self-update and appliance statement fixtures.
// Related: selfupdate_signed.go, appliance_signed_statement.go -- driver implementations.

package fixture

func init() {
	Register("plugin/self-update-scenario", runSelfUpdateScenario)
	Register("ui/update-serve-daemon-signed", runUIUpdateServeDaemonSigned)
	Register("appliance/build-signed-statement", runApplianceBuildSignedStatement)
}
