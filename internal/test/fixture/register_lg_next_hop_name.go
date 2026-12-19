// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: lg_next_hop_name_fixture.go -- the body of this client

package fixture

func init() {
	Register("client/lg-next-hop-name", lgNextHopName)
}
