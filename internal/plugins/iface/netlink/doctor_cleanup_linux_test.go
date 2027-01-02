package ifacenetlink

import (
	"errors"
	"fmt"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

// VALIDATES: the cleanup of a doctor probe waits for a change of an interface that is in
// progress, and gives up at its bound. Any other answer ends it at once.
// PREVENTS: zedoc-mvl-p and zedoc-mvl-m left on a router after `ze doctor`, found by the 80
// runs of vrrp-card-replaced.ci.
func TestProbeCleanupTriesAgainWhileAChangeIsPending(t *testing.T) {
	refused := errors.New("the kernel refuses it")
	pending := fmt.Errorf("delete the probe: %w", iface.ErrNativeAccessPending)
	for _, tc := range []struct {
		name    string
		answers []error // The last one stays.
		calls   int
		want    error
	}{
		{"free at once", []error{nil}, 1, nil},
		{"free at the third try", []error{pending, pending, nil}, 3, nil},
		{"another error", []error{pending, refused}, 2, refused},
		{"never free", []error{pending}, 5, iface.ErrNativeAccessPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := tryWhilePending(func() error {
				answer := tc.answers[min(calls, len(tc.answers)-1)]
				calls++
				return answer
			}, 0, 5)
			if !errors.Is(err, tc.want) {
				t.Errorf("answer = %v, want %v", err, tc.want)
			}
			if calls != tc.calls {
				t.Errorf("tries = %d, want %d", calls, tc.calls)
			}
		})
	}
}
