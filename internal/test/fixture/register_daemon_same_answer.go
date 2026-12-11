// Design: docs/functional-tests.md — comparing two spellings of one command over SSH

package fixture

// The comparison a .ci makes between a command's shorthand and its pipe form
// over SSH. Its body is daemon_same_answer_fixture.go.
func init() {
	Register("daemon/same-answer", daemonSameAnswer)
}
