// Design: docs/functional-tests.md -- the BMP feeder, a monitored router whose routes stay installed
// Related: bmp_feeder_fixture.go -- the body of this client

package fixture

func init() {
	Register("client/bmp-feeder", bmpFeeder)
}
