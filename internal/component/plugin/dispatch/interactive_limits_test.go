// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive.go -- SessionManager idle and absolute limits

package dispatch

import (
	"context"
	"sync"
	"testing"
	"time"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/clock"
)

type fakeInteractiveTimer struct {
	clk      *fakeInteractiveClock
	deadline time.Time
	fn       func()
	ch       chan time.Time
	stopped  bool
}

func (t *fakeInteractiveTimer) Stop() bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	wasActive := !t.stopped
	t.stopped = true
	return wasActive
}

func (t *fakeInteractiveTimer) Reset(d time.Duration) bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	wasActive := !t.stopped
	t.stopped = false
	t.deadline = t.clk.now.Add(d)
	return wasActive
}

func (t *fakeInteractiveTimer) C() <-chan time.Time { return t.ch }

type fakeInteractiveClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeInteractiveTimer
}

func newFakeInteractiveClock(start time.Time) *fakeInteractiveClock {
	return &fakeInteractiveClock{now: start}
}

func (c *fakeInteractiveClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeInteractiveClock) Sleep(d time.Duration) { c.Advance(d) }

func (c *fakeInteractiveClock) After(d time.Duration) <-chan time.Time {
	return c.NewTimer(d).C()
}

func (c *fakeInteractiveClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeInteractiveTimer{
		clk:      c,
		deadline: c.now.Add(d),
		fn:       f,
	}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeInteractiveClock) NewTimer(d time.Duration) clock.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeInteractiveTimer{
		clk:      c,
		deadline: c.now.Add(d),
		ch:       make(chan time.Time, 1),
	}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeInteractiveClock) NewTicker(time.Duration) clock.Ticker {
	panic("not used in interactive limit tests")
}

func (c *fakeInteractiveClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now.Add(d)
	c.mu.Unlock()

	for {
		c.mu.Lock()
		var next *fakeInteractiveTimer
		nextIdx := -1
		for i, t := range c.timers {
			if t.stopped {
				continue
			}
			if t.deadline.After(target) {
				continue
			}
			if next == nil || t.deadline.Before(next.deadline) {
				next = t
				nextIdx = i
			}
		}
		if next == nil {
			c.now = target
			c.mu.Unlock()
			return
		}
		c.now = next.deadline
		next.stopped = true
		c.timers = append(c.timers[:nextIdx], c.timers[nextIdx+1:]...)
		fn := next.fn
		ch := next.ch
		now := c.now
		c.mu.Unlock()

		if fn != nil {
			fn()
		} else if ch != nil {
			select {
			case ch <- now:
			default:
			}
		}
	}
}

// TestSessionIdleAndAbsoluteLimits proves both input and output reset the idle
// clock, the absolute limit never resets, and numeric boundaries on limits and
// terminal dimensions are enforced.
//
// VALIDATES: spec-container-5-shell AC-10 and boundary checks for idle/absolute
// timeouts and terminal dimensions.
// PREVENTS: idle sessions leaking forever, active output sessions dropping
// prematurely, or absolute limits resetting on activity.
func TestSessionIdleAndAbsoluteLimits(t *testing.T) {
	const prefix = "request test interactive limits"
	limits := InteractiveLimits{
		IdleTimeout:     30 * time.Second,
		AbsoluteTimeout: 60 * time.Second,
	}

	var handle *fakeInteractiveHandle
	err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, func(_ context.Context, _ Runtime, _ InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
		h := newFakeInteractiveHandle(limits, ioSink)
		handle = h
		return h, nil
	})
	if err != nil {
		t.Fatalf("RegisterInteractiveHandler: %v", err)
	}
	t.Cleanup(func() { UnregisterInteractiveHandler(prefix) })

	openWithClock := func(t *testing.T) (*fakeInteractiveClock, *InteractiveSession) {
		t.Helper()
		clk := newFakeInteractiveClock(time.Unix(1700000000, 0).UTC())
		d := NewDispatcher()
		d.sessions.clk = clk
		ctx := &CommandContext{Sender: plugin.OperatorSender()}
		sess, openErr := d.sessions.openWithDispatcher(ctx, nil, d, InteractiveOpenOptions{CommandLine: prefix})
		if openErr != nil {
			t.Fatalf("Open: %v", openErr)
		}
		return clk, sess
	}

	t.Run("idle expires without activity", func(t *testing.T) {
		clk, sess := openWithClock(t)
		clk.Advance(29 * time.Second)
		select {
		case <-sess.Done():
			t.Fatal("session closed at 29s, before 30s idle limit")
		default:
		}
		clk.Advance(1 * time.Second)
		exit := sess.Wait()
		if exit.Reason != InteractiveEndIdleTimeout {
			t.Fatalf("exit reason = %s, want %s", exit.Reason, InteractiveEndIdleTimeout)
		}
	})

	t.Run("input resets idle clock", func(t *testing.T) {
		clk, sess := openWithClock(t)
		clk.Advance(20 * time.Second)
		if err := sess.WriteInput([]byte("x")); err != nil {
			t.Fatalf("WriteInput: %v", err)
		}
		clk.Advance(20 * time.Second)
		select {
		case <-sess.Done():
			t.Fatal("session closed at 40s despite input at 20s")
		default:
		}
		clk.Advance(10 * time.Second)
		exit := sess.Wait()
		if exit.Reason != InteractiveEndIdleTimeout {
			t.Fatalf("exit reason = %s, want %s", exit.Reason, InteractiveEndIdleTimeout)
		}
	})

	t.Run("output resets idle clock", func(t *testing.T) {
		clk, sess := openWithClock(t)
		clk.Advance(20 * time.Second)
		if err := handle.ioSink.WriteOutput(InteractiveStreamStdout, []byte("y")); err != nil {
			t.Fatalf("WriteOutput: %v", err)
		}
		clk.Advance(20 * time.Second)
		select {
		case <-sess.Done():
			t.Fatal("session closed at 40s despite output at 20s")
		default:
		}
		clk.Advance(10 * time.Second)
		exit := sess.Wait()
		if exit.Reason != InteractiveEndIdleTimeout {
			t.Fatalf("exit reason = %s, want %s", exit.Reason, InteractiveEndIdleTimeout)
		}
	})

	t.Run("absolute limit never resets", func(t *testing.T) {
		clk, sess := openWithClock(t)
		for i := range 3 {
			clk.Advance(15 * time.Second)
			if i%2 == 0 {
				if err := sess.WriteInput([]byte("k")); err != nil {
					t.Fatalf("WriteInput: %v", err)
				}
			} else {
				if err := handle.ioSink.WriteOutput(InteractiveStreamStdout, []byte("o")); err != nil {
					t.Fatalf("WriteOutput: %v", err)
				}
			}
		}
		clk.Advance(15 * time.Second)
		exit := sess.Wait()
		if exit.Reason != InteractiveEndAbsoluteTimeout {
			t.Fatalf("exit reason = %s, want %s", exit.Reason, InteractiveEndAbsoluteTimeout)
		}
	})

	t.Run("limit boundaries", func(t *testing.T) {
		cases := []struct {
			name   string
			limits InteractiveLimits
			wantOK bool
		}{
			{"idle 29s", InteractiveLimits{IdleTimeout: 29 * time.Second, AbsoluteTimeout: 60 * time.Second}, false},
			{"idle 30s", InteractiveLimits{IdleTimeout: 30 * time.Second, AbsoluteTimeout: 60 * time.Second}, true},
			{"idle 86400s", InteractiveLimits{IdleTimeout: 86400 * time.Second, AbsoluteTimeout: 86400 * time.Second}, true},
			{"idle 86401s", InteractiveLimits{IdleTimeout: 86401 * time.Second, AbsoluteTimeout: 86400 * time.Second}, false},
			{"abs 59s", InteractiveLimits{IdleTimeout: 30 * time.Second, AbsoluteTimeout: 59 * time.Second}, false},
			{"abs 60s", InteractiveLimits{IdleTimeout: 30 * time.Second, AbsoluteTimeout: 60 * time.Second}, true},
			{"abs 86401s", InteractiveLimits{IdleTimeout: 30 * time.Second, AbsoluteTimeout: 86401 * time.Second}, false},
		}
		for _, tc := range cases {
			err := tc.limits.Validate()
			if tc.wantOK && err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			}
			if !tc.wantOK && err == nil {
				t.Errorf("%s: expected error, got nil", tc.name)
			}
		}
	})

	t.Run("terminal dimension boundaries", func(t *testing.T) {
		cases := []struct {
			name   string
			term   InteractiveTerminal
			wantOK bool
		}{
			{"cols 0", InteractiveTerminal{Cols: 0, Rows: 24}, false},
			{"cols 1", InteractiveTerminal{Cols: 1, Rows: 24}, true},
			{"cols 1000", InteractiveTerminal{Cols: 1000, Rows: 24}, true},
			{"cols 1001", InteractiveTerminal{Cols: 1001, Rows: 24}, false},
			{"rows 0", InteractiveTerminal{Cols: 80, Rows: 0}, false},
			{"rows 1", InteractiveTerminal{Cols: 80, Rows: 1}, true},
			{"rows 1000", InteractiveTerminal{Cols: 80, Rows: 1000}, true},
			{"rows 1001", InteractiveTerminal{Cols: 80, Rows: 1001}, false},
		}
		for _, tc := range cases {
			err := tc.term.Validate()
			if tc.wantOK && err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			}
			if !tc.wantOK && err == nil {
				t.Errorf("%s: expected error, got nil", tc.name)
			}
		}
	})
}
