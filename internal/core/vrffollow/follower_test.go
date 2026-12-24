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

// vrfCreated is the "created" event of a VRF device.
const vrfCreated = `{"name":"red","unit":0,"type":"vrf","index":9,"mtu":65575}`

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

// createdBus is an event bus that hands the test the handler of the one subscription
// the worker makes.
type createdBus struct {
	topic   string
	handler func(any)
	ended   bool
}

func (b *createdBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *createdBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	b.topic = namespace + "/" + eventType
	b.handler = handler
	return func() { b.ended = true }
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
// the onCreatedLink subscription of Start (bus: no second look), the min of run (the
// wait passes a minute), or the call of open for an absent name in look (bus: the user is
// not told that its device is gone).
func TestFollowerOpensOnReturnedDevice(t *testing.T) {
	t.Run("with a bus", func(t *testing.T) {
		bus := &createdBus{}
		f := newFollowed(bus)
		f.indexes = map[string]int{"red": 7}
		stop := f.follower.Start()
		if got := receive(t, f.opened, "the first device"); got != 7 {
			t.Fatalf("opened on index %d, want 7", got)
		}
		_ = receive(t, f.looks, "the end of the look at the start")

		// The device is gone: a look finds nothing to open.
		f.indexes = map[string]int{}
		bus.handler(vrfCreated)
		_ = receive(t, f.looks, "the look with no device")
		if f.absent != 1 {
			t.Errorf("the user was told %d times that its device is gone, want 1", f.absent)
		}

		f.indexes = map[string]int{"red": 9}
		bus.handler(vrfCreated)
		if got := receive(t, f.opened, "the device made again"); got != 9 {
			t.Errorf("opened on index %d, want 9", got)
		}
		_ = receive(t, f.looks, "the end of the last look")
		stop()

		if want := ifaceevents.Namespace + "/" + ifaceevents.EventCreated; bus.topic != want {
			t.Errorf("subscribed to %q, want %q", bus.topic, want)
		}
		if !bus.ended {
			t.Error("the subscription outlives the worker")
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
	f := newFollowed(&createdBus{})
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
// MUTATION: drop the signal call of Register, the DeleteFunc of its answer, or the return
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

// VALIDATES: only the "created" event of a VRF device, or one that cannot be read, starts a
// look, and the second is told to Unread.
// PREVENTS: a read of every link of the host each time any link is made.
// MUTATION: drop the kind comparison of onCreatedLink, or its Unread call.
func TestOnlyAVRFDeviceStartsALook(t *testing.T) {
	for payload, want := range map[string]struct{ looks, unread int }{
		vrfCreated: {looks: 1},
		`{"name":"dum0","unit":0,"type":"dummy","index":8,"mtu":1500}`: {},
		`not json`: {looks: 1, unread: 1},
	} {
		unread := 0
		f := NewFollower(FollowerInputs{Unread: func(error) { unread++ }})
		f.onCreatedLink(payload)
		if got := len(f.wake); got != want.looks {
			t.Errorf("%s: %d looks due, want %d", payload, got, want.looks)
		}
		if unread != want.unread {
			t.Errorf("%s: %d unread events, want %d", payload, unread, want.unread)
		}
	}
}
