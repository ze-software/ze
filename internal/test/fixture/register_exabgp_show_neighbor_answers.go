// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_show_neighbor_answers_fixture.go -- the body of this program

package fixture

// The check of every answer three scripts got to show neighbor, peer show and
// daemon status.
func init() {
	Register("exabgp/show-neighbor-answers", showNeighborAnswersDriver)
}
