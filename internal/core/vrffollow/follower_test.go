// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: follower.go -- Follower

package vrffollow

import (
	"errors"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/ze"
)

// redLink is the event of the VRF device red, made or deleted.
const redLink = `{"name":"red","unit":0,"type":"vrf","index":9,"mtu":65575}`

// errRefusedOpen is what a registration of these tests answers while it cannot open.
var errRefusedOpen = errors.New("no such device")

// clockWait is one wait a worker asked stepClock for.
type clockWait struct {
	delay time.Duration
	fire  chan time.Time
}

// stepClock is a clock whose waits end only when the test ends them.
type stepClock struct {
	clock.RealClock
	waits chan clockWait
}

func newStepClock() stepClock { return stepClock{waits: make(chan clockWait, 64)} }

func (c stepClock) After(delay time.Duration) <-chan time.Time {
	fire := make(chan time.Time, 1)
	c.waits <- clockWait{delay: delay, fire: fire}
	return fire
}

// linkBus is an event bus that hands the test the handler of each subscription the
// worker makes, by event type of the interface namespace.
type linkBus struct {
	handlers map[string]func(any)
	ended    int
}

func newLinkBus() *linkBus { return &linkBus{handlers: map[string]func(any){}} }

func (b *linkBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *linkBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if namespace == ifaceevents.Namespace {
		b.handlers[eventType] = handler
	}
	return func() { b.ended++ }
}

// publish gives payload to the subscriber of eventType, which MUST exist.
func (b *linkBus) publish(t *testing.T, eventType, payload string) {
	t.Helper()
	handler, subscribed := b.handlers[eventType]
	if !subscribed {
		t.Fatalf("nothing is subscribed to the interface event %q", eventType)
	}
	handler(payload)
}

// receive answers the next value of ch.
func receive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// followed is a Follower with one user of the instance red. The test changes indexes
// and refuse only between two looks, while the worker waits.
type followed struct {
	follower *Follower
	clock    stepClock
	indexes  map[string]int
	reads    int
	absent   int // looks that told the user its device does not exist
	refuse   error
	opened   chan int
	looks    chan error
	withdraw func()
}

// newFollowed answers a Follower that is not started. Its user has no socket yet.
func newFollowed(bus ze.EventBus) *followed {
	f := &followed{
		clock:   newStepClock(),
		indexes: map[string]int{},
		opened:  make(chan int, 64),
		looks:   make(chan error, 64),
	}
	f.follower = NewFollower(FollowerInputs{
		Bus:   bus,
		Clock: f.clock,
		Links: func() (map[string]int, error) {
			f.reads++
			return f.indexes, nil
		},
		Looked: func(err error) { f.looks <- err },
		Unread: func(error) {},
	})
	at := 0
	f.withdraw = f.follower.Register("red", func(index int) error {
		if index == 0 {
			f.absent++
		}
		if index == 0 || index == at {
			return nil
		}
		if f.refuse != nil {
			return f.refuse
		}
		at = index
		f.opened <- index
		return nil
	})
	return f
}

// VALIDATES: AC-103: the device of red is made again with another index while its user
// waits, and the user opens on it. With an event bus the event of the device starts the
// look, and the clock starts none. With no bus the clock starts each look, and two looks
// are never more than FollowRetryMax apart.
// PREVENTS: a socket that stays on a device that is gone, in a process with no event bus.
// MUTATION: drop the `f.inputs.Bus == nil` branch of run (no bus: no wait is asked for),
// the EventCreated subscription of Start (bus: no second look), the min of run (the
// wait passes a minute), or the call of open for an absent name in look (bus: the user is
// not told that its device is gone).
func TestFollowerOpensOnReturnedDevice(t *testing.T) {
	t.Run("with a bus", func(t *testing.T) {
		bus := newLinkBus()
		f := newFollowed(bus)
		f.indexes = map[string]int{"red": 7}
		stop := f.follower.Start()
		if got := receive(t, f.opened, "the first device"); got != 7 {
			t.Fatalf("opened on index %d, want 7", got)
		}
		_ = receive(t, f.looks, "the end of the look at the start")

		// The device is gone: a look finds nothing to open.
		f.indexes = map[string]int{}
		bus.publish(t, ifaceevents.EventCreated, redLink)
		_ = receive(t, f.looks, "the look with no device")
		if f.absent != 1 {
			t.Errorf("the user was told %d times that its device is gone, want 1", f.absent)
		}

		f.indexes = map[string]int{"red": 9}
		bus.publish(t, ifaceevents.EventCreated, redLink)
		if got := receive(t, f.opened, "the device made again"); got != 9 {
			t.Errorf("opened on index %d, want 9", got)
		}
		_ = receive(t, f.looks, "the end of the last look")
		stop()

		if bus.ended != len(bus.handlers) {
			t.Errorf("%d of %d subscriptions ended with the worker", bus.ended, len(bus.handlers))
		}
		if waits := len(f.clock.waits); waits != 0 {
			t.Errorf("%d waits on the clock, want none: the bus tells of each device", waits)
		}
	})

	t.Run("with no bus", func(t *testing.T) {
		f := newFollowed(nil)
		f.indexes = map[string]int{"red": 7}
		stop := f.follower.Start()
		defer stop()
		if got := receive(t, f.opened, "the first device"); got != 7 {
			t.Fatalf("opened on index %d, want 7", got)
		}

		wait := receive(t, f.clock.waits, "the first wait")
		if wait.delay != time.Second {
			t.Errorf("first wait = %s, want 1s", wait.delay)
		}
		f.indexes = map[string]int{}
		wait.fire <- time.Time{}

		wait = receive(t, f.clock.waits, "the wait after a look with no device")
		if len(f.opened) != 0 {
			t.Fatal("opened with no device")
		}
		f.indexes = map[string]int{"red": 9}
		wait.fire <- time.Time{}
		if got := receive(t, f.opened, "the device made again"); got != 9 {
			t.Errorf("opened on index %d, want 9", got)
		}

		// The waits grow to FollowRetryMax and stay there, and the last one still opens.
		for range 8 {
			wait = receive(t, f.clock.waits, "a later wait")
			if wait.delay > FollowRetryMax {
				t.Fatalf("a wait of %s, want at most %s", wait.delay, FollowRetryMax)
			}
			wait.fire <- time.Time{}
		}
		wait = receive(t, f.clock.waits, "the longest wait")
		if wait.delay != FollowRetryMax {
			t.Errorf("wait after many looks = %s, want %s", wait.delay, FollowRetryMax)
		}
		f.indexes = map[string]int{"red": 11}
		wait.fire <- time.Time{}
		if got := receive(t, f.opened, "the device made again later"); got != 11 {
			t.Errorf("opened on index %d, want 11", got)
		}
	})
}

// VALIDATES: a user that cannot open is called again after one second, then after twice as
// long, with a bus too, and its error reaches Looked. After it opened, the clock starts no
// look.
// PREVENTS: a socket lost for good by one failed bind.
// MUTATION: make `again` false when the look failed, or give Looked nil.
func TestFollowerTriesAgainAfterAnError(t *testing.T) {
	f := newFollowed(newLinkBus())
	f.indexes = map[string]int{"red": 9}
	f.refuse = errRefusedOpen
	stop := f.follower.Start()

	for _, want := range []time.Duration{time.Second, 2 * time.Second} {
		if err := receive(t, f.looks, "a look that fails"); !errors.Is(err, errRefusedOpen) {
			t.Fatalf("Looked got %v, want %v", err, errRefusedOpen)
		}
		wait := receive(t, f.clock.waits, "the wait after a failure")
		if wait.delay != want {
			t.Errorf("wait = %s, want %s", wait.delay, want)
		}
		if want > time.Second {
			f.refuse = nil
		}
		wait.fire <- time.Time{}
	}
	if err := receive(t, f.looks, "the look that opens"); err != nil {
		t.Errorf("Looked got %v, want nil", err)
	}
	if got := receive(t, f.opened, "the device"); got != 9 {
		t.Errorf("opened on index %d, want 9", got)
	}
	stop()
	if waits := len(f.clock.waits); waits != 0 {
		t.Errorf("%d waits after the look that opened, want none", waits)
	}
}

// VALIDATES: with no bus, the first failure after looks that succeeded is tried again after
// one second.
// PREVENTS: a wait of a minute because the looks before it had nothing to do.
// MUTATION: drop the `failed && !failing` reset of run.
func TestFirstFailureIsTriedAgainSoon(t *testing.T) {
	f := newFollowed(nil)
	stop := f.follower.Start()
	defer stop()
	for range 4 {
		receive(t, f.clock.waits, "a wait with no device").fire <- time.Time{}
	}
	wait := receive(t, f.clock.waits, "the fifth wait")
	f.indexes = map[string]int{"red": 9}
	f.refuse = errRefusedOpen
	wait.fire <- time.Time{}
	if wait = receive(t, f.clock.waits, "the wait after the failure"); wait.delay != time.Second {
		t.Errorf("wait after the first failure = %s, want 1s", wait.delay)
	}
}

// VALIDATES: a user that registers while the worker runs gets a look. A user that withdrew
// gets none, and with no user left the links are not read and the clock is not asked.
// PREVENTS: a device that nobody opens on, because it was made just before the registration,
// and a worker that reads every link of a router with no instance each minute.
// MUTATION: drop the Look call of Register, the DeleteFunc of its answer, or the return
// of look for no registration.
func TestRegistrationStartsALook(t *testing.T) {
	f := newFollowed(nil)
	f.withdraw()
	f.indexes = map[string]int{"red": 9, "blue": 4}
	stop := f.follower.Start()
	_ = receive(t, f.looks, "the look with no user")

	opened := make(chan int, 1)
	f.follower.Register("blue", func(index int) error {
		opened <- index
		return nil
	})
	if got := receive(t, opened, "the look of the new user"); got != 4 {
		t.Errorf("blue opened on index %d, want 4", got)
	}
	receive(t, f.clock.waits, "the wait after the look of the new user")
	stop()

	if f.reads != 1 {
		t.Errorf("the links were read %d times, want 1: only for the user", f.reads)
	}
	if len(f.opened) != 0 {
		t.Error("the user that withdrew was called")
	}
	if waits := len(f.clock.waits); waits != 0 {
		t.Errorf("%d waits left, want none", waits)
	}
}

// VALIDATES: spec-vrf-4d AC-7 and A-7: the device of red is deleted, and its user is told index
// 0. With an event bus the "down" event of the link starts that look, and the clock starts none.
// With no bus a look on the clock does it.
// PREVENTS: sockets that stay on a deleted device, and a session that is down with no warning
// that names the device.
// MUTATION: drop EventDown from the list in Start (with a bus: nothing is subscribed), or make
// look skip a registration whose name is absent (both: the user is never told).
func TestFollowerLearnsOfADeletedDevice(t *testing.T) {
	t.Run("with a bus", func(t *testing.T) {
		bus := newLinkBus()
		f := newFollowed(bus)
		f.indexes = map[string]int{"red": 7}
		stop := f.follower.Start()
		_ = receive(t, f.looks, "the look at the start")

		f.indexes = map[string]int{}
		bus.publish(t, ifaceevents.EventDown, redLink)
		_ = receive(t, f.looks, "the look after the deletion")
		stop()
		if f.absent != 1 {
			t.Errorf("the user was told %d times that its device is gone, want 1", f.absent)
		}
		if waits := len(f.clock.waits); waits != 0 {
			t.Errorf("%d waits on the clock, want none: the bus tells of the deletion", waits)
		}
	})

	t.Run("with no bus", func(t *testing.T) {
		f := newFollowed(nil)
		f.indexes = map[string]int{"red": 7}
		stop := f.follower.Start()
		wait := receive(t, f.clock.waits, "the wait after the look at the start")
		f.indexes = map[string]int{}
		wait.fire <- time.Time{}
		_ = receive(t, f.clock.waits, "the wait after the look on the clock")
		stop()
		if f.absent != 1 {
			t.Errorf("the user was told %d times that its device is gone, want 1", f.absent)
		}
	})
}

// VALIDATES: spec-vrf-4d R-7: only an event of a link that has the name of a registration, or an
// event that cannot be read, starts a look, and the second is told to Unread. The type of the
// link does not count. Many events before the worker looks give one look.
// PREVENTS: a read of every link of the host each time any link is made or changes its state.
// MUTATION: make follows answer true ("another VRF device" and "a dummy" look), or drop the
// Unread call or the Look call after it in onLinkEvent ("not JSON").
func TestOnlyARegisteredLinkStartsALook(t *testing.T) {
	for name, tc := range map[string]struct {
		payload       string
		looks, unread int
	}{
		"the registered device": {payload: redLink, looks: 1},
		"no type in the event":  {payload: `{"name":"red","unit":0,"index":8}`, looks: 1},
		"another VRF device":    {payload: `{"name":"blue","unit":0,"type":"vrf","index":8,"mtu":65575}`},
		"a dummy":               {payload: `{"name":"dum0","unit":0,"type":"dummy","index":8,"mtu":1500}`},
		"not JSON":              {payload: `not json`, looks: 1, unread: 1},
		"no name":               {payload: `{"index":8}`, looks: 1, unread: 1},
	} {
		t.Run(name, func(t *testing.T) {
			unread := 0
			f := NewFollower(FollowerInputs{Unread: func(error) { unread++ }})
			f.Register("red", func(int) error { return nil })
			<-f.wake // The look that a registration starts.
			for range 2 {
				f.onLinkEvent(tc.payload)
			}
			if got := len(f.wake); got != tc.looks {
				t.Errorf("%d looks due, want %d", got, tc.looks)
			}
			if unread != 2*tc.unread {
				t.Errorf("%d unread events, want %d", unread, 2*tc.unread)
			}
		})
	}
}
