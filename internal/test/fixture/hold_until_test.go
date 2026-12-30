package fixture

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestHoldUntilNamesTheLastRead covers how a hold ends.
//
// VALIDATES: a hold that reaches its limit returns what its reads got, also when the last
// read was never answered, and a hold whose condition came true returns nil.
// PREVENTS: a red test that says only that its moment did not come, while Ze refused each
// command of the fixture.
func TestHoldUntilNamesTheLastRead(t *testing.T) {
	t.Parallel()
	refused := errors.New("cannot send: its registration does not declare it")

	reads := 0
	if err := holdUntil(t.Context(), time.Minute, func(context.Context) error {
		reads++
		if reads < 2 {
			return refused
		}
		return nil
	}); err != nil {
		t.Errorf("a condition that came true: %v, want nil", err)
	}

	if err := holdUntil(t.Context(), 2*holdDelay, func(context.Context) error {
		return refused
	}); !errors.Is(err, refused) {
		t.Errorf("a refused read: %v, want %v", err, refused)
	}

	reads = 0
	err := holdUntil(t.Context(), 4*holdDelay, func(ctx context.Context) error {
		reads++
		if reads == 1 {
			return refused
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a read without an answer: %v, want %v", err, context.DeadlineExceeded)
	}
	if !errors.Is(err, refused) {
		t.Errorf("a read without an answer: %v, want the read before it too: %v", err, refused)
	}
}
