// Design: docs/architecture/diagnostics/crash-capture.md -- non-Unix stub for directory ownership check

//go:build !unix

package crashlog

func dirOwnedByOtherUser(string) (bool, error) {
	return false, nil
}
