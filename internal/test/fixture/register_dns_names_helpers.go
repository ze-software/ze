// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: dns_names_helpers.go -- implementations of these five compiled fixtures

package fixture

func init() {
	Register(fixtureDNSStub, runDNSStubDriver)
	Register(fixtureDNSTCPSink, runDNSTCPSinkDriver)
	Register(fixtureDNSUDPSink, runDNSUDPSinkDriver)
	Register(fixtureDNSCheckFile, runDNSCheckFileDriver)
	Register(fixtureApplianceBuildNoDNSWarn, runApplianceBuildNoDNSWarning)
}
