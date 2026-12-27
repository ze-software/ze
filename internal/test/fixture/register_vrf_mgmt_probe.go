// Design: docs/functional-tests.md -- registration of management-listener VRF probes
// Related: vrf_mgmt_probe_fixture.go -- probe implementations

package fixture

func init() {
	Register("client/vrf-gen-cert", vrfProbeGenCert)
	Register("client/vrf-https-get", vrfProbeHTTPSGet)
	Register("client/vrf-https-cert-ips", vrfProbeHTTPSCertIPs)
	Register("client/vrf-mcp-list", vrfProbeMCPList)
	Register("client/vrf-grpc-exec", vrfProbeGRPCExec)
	Register("client/vrf-tls-denied", vrfProbeTLSDenied)
	Register("client/vrf-http-get", vrfProbeHTTPGet)
	Register("client/vrf-gnmi-cap", vrfProbeGNMICap)
}
