// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: resolv_decoy.go -- the decoy UDP DNS server and fixture driver

package fixture

func init() {
	Register(resolvDecoyFixtureName, resolvDecoyDriver)
}
