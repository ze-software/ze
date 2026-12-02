// Design: docs/architecture/core-design.md -- Ingress Filter Pipeline, a denial withdraws the replaced route
// RFC: standards/rfc/short/rfc4271.md -- Section 9
package fixture

func init() {
	Register("plugin/denied-replacement-withdraws", deniedReplacementWithdraws, StopsDaemon)
}
