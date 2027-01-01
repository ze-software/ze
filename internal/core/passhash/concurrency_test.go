// Design: docs/guide/authentication.md -- password verification
// Related: passhash.go -- Verify, which bounds the verifications that run

package passhash

import (
	"testing"
	"time"
)

// VALIDATES: a verification waits while the allowed number of them runs, and goes on
// when one ends.
// PREVENTS: many logins at once taking every processor.
func TestVerificationsWaitForAPlace(t *testing.T) {
	for range cap(verifying) {
		verifying <- struct{}{}
	}
	done := make(chan bool, 1)
	go func() { done <- Verify("not a hash", "password") }() //nolint:goroutine // ends with the test
	select {
	case <-done:
		t.Error("a verification ran past the bound")
	case <-time.After(50 * time.Millisecond):
	}
	for range cap(verifying) {
		<-verifying
	}
	if matched := <-done; matched {
		t.Error("a value that is no hash matched")
	}
	if left := len(verifying); left != 0 {
		t.Errorf("%d places are still held", left)
	}
}
