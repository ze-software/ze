// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: dns_client_subnet_fixture.go -- the body of this client

package fixture

func init() {
	Register("client/dns-client-subnet", dnsClientSubnet)
}
