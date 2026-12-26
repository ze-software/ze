// Design: docs/architecture/fib/fib-depth-4-srv6.md -- VPP SRv6 service-policy functional fixture registration.
// Related: vpp_srv6_service_policy_fixture.go -- driver proving deterministic BSID allocation and fail-closed unset-locator doctor reporting.

package fixture

func init() {
	Register(vppSRv6ServicePolicyDriverName, vppSRv6ServicePolicyDriver)
}
