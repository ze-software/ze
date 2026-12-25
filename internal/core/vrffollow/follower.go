// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Detail: listener.go -- the listener that follows the device of its instance
// Related: ../vrfnet/vrfnet.go -- what a named network instance is, and how a socket goes into one

// Package vrffollow calls the users of a device when it is deleted or made again: the VRF device
// of a named network instance, or an interface that a socket is bound to. Its Listener is such a
// user, for a server that listens in a named instance. The package is not part of
// package vrfnet, because it needs the event bus, which needs the logger. The logger opens its
// own sockets through vrfnet, so vrfnet imports no package that logs.
package vrffollow

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/ze"
)

// The wait before the next look that no event starts. It doubles from the first
// to the second.
const (
	followRetryMin = time.Second
	// FollowRetryMax is the longest time between two tries of a Follower whose last
	// look failed, and between any two looks of one that has no event bus.
	FollowRetryMax = time.Minute
)

// FollowerInputs is what a Follower works with. Every field but Bus MUST be set.
type FollowerInputs struct {
	// Bus tells of each link that is made or deleted. It is nil in a process that has
	// no event bus, where the Follower looks on Clock alone.
	Bus ze.EventBus
	// Clock times the looks that no event starts.
	Clock clock.Clock
	// Links reads the interface index of every link of this host, by name. LinkIndexes
	// is the reader of a running router. The worker calls it, and so does each goroutine
	// that makes a Listener, so it MUST be safe for concurrent use when there is one.
	Links func() (map[string]int, error)
	// Looked gets the outcome of each look: every error joined, nil when there is none.
	// One cause gives one text while the registrations stay the same. It holds the error of
	// a Listener that cannot open its socket, at each look, and ListenerInputs.Waiting gets
	// that error once. A device that does not exist is no error of a look.
	Looked func(err error)
	// Unread gets the error of a link event that could not be read. A look follows, so
	// nothing is lost. The interface component writes the event: this is a defect of Ze.
	Unread func(err error)
}

// Follower tells the users of a device, by its name, which index it has now.
//
// Linux binds a socket to the index of a device. A device that is deleted and made
// again keeps its name and has a new index, so the old socket receives nothing and
// sends nothing until it is opened again. A look that finds no device tells the user
// so.
//
// One worker does each look: it reads the links once, and calls the function of each
// registration with the index of its device. Create it with NewFollower, register,
// call Start, and end it with the function Start answers. Register and Look are safe
// for concurrent use.
type Follower struct {
	inputs FollowerInputs
	// wake has one slot. A wake that waits is for a look that has not started, and
	// that look sees every device and every registration made before it.
	wake chan struct{}

	mu         sync.Mutex
	registered []*registration
}

// registration is one user of the link with the name device.
type registration struct {
	device string
	open   func(index int) error
}

// NewFollower answers a Follower that does nothing until Start.
func NewFollower(inputs FollowerInputs) *Follower {
	return &Follower{inputs: inputs, wake: make(chan struct{}, 1)}
}

// Register makes each look call open with the index of device, 0 when it does not
// exist. The VRF device of a network instance has the name of the instance. Register also
// starts a look, for a device that was made just before. The looks call the registrations
// in the order they were made.
//
// open MUST do nothing when its sockets are on that index already, and MUST open them
// again when they are not. After an error it is called again, after one second at first
// and then at least every FollowRetryMax. It runs on the worker with no lock of the
// Follower held, so it can call Register and withdraw.
//
// withdraw ends the registration. A look that has started can still call open once.
func (f *Follower) Register(device string, open func(index int) error) (withdraw func()) {
	added := &registration{device: device, open: open}
	f.mu.Lock()
	f.registered = append(f.registered, added)
	f.mu.Unlock()
	f.Look()
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.registered = slices.DeleteFunc(f.registered, func(r *registration) bool { return r == added })
	}
}

// Start starts the worker, which looks at once. The caller MUST call it once. stop
// ends the worker and waits for it, so the caller MUST NOT hold a lock that a function
// of the inputs or of a registration takes.
func (f *Follower) Start() (stop func()) {
	var unsubscribe []func()
	if f.inputs.Bus != nil {
		// The interface monitor publishes a deleted link as "down". No event says "deleted".
		for _, event := range []string{ifaceevents.EventCreated, ifaceevents.EventDown} {
			unsubscribe = append(unsubscribe, f.inputs.Bus.Subscribe(ifaceevents.Namespace, event, events.AsString(f.onLinkEvent)))
		}
	}
	// A device that changed before the subscription sent its event to nobody.
	f.Look()

	done := make(chan struct{})
	var worker sync.WaitGroup
	worker.Go(func() { f.run(done) })
	return func() {
		for _, end := range unsubscribe {
			end()
		}
		close(done)
		worker.Wait()
	}
}

// Look asks the worker for a look, or does nothing when one is due already. It never
// waits, so the caller can hold a lock that a registration takes.
func (f *Follower) Look() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// onLinkEvent is the handler of the interface events "created" and "down". Only a link
// that has the name of a registration starts a look.
func (f *Follower) onLinkEvent(payload string) {
	name, err := linkEventName(payload)
	if err != nil {
		// A registration compares indexes, so one look too many changes nothing.
		f.inputs.Unread(err)
		f.Look()
		return
	}
	if f.follows(name) {
		f.Look()
	}
}

// follows reports whether a registration is for the device name.
func (f *Follower) follows(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.registered, func(r *registration) bool { return r.device == name })
}

// errLinkEventNoName says that an interface event does not name its link.
var errLinkEventNoName = errors.New("the event names no interface")

// linkEventName reads the name of the link an interface event is about.
func linkEventName(payload string) (string, error) {
	var link struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(payload), &link); err != nil {
		return "", fmt.Errorf("read an interface event: %w", err)
	}
	if link.Name == "" {
		return "", fmt.Errorf("read an interface event: %w", errLinkEventNoName)
	}
	return link.Name, nil
}

// run is the worker. It ends when done closes.
func (f *Follower) run(done <-chan struct{}) {
	delay := followRetryMin
	failing := false
	var retry <-chan time.Time
	for {
		select {
		case <-done:
			return
		case <-f.wake:
			delay = followRetryMin
		case <-retry:
		}
		followed, err := f.look()
		f.inputs.Looked(err)

		failed := err != nil
		if failed && !failing {
			delay = followRetryMin
		}
		failing = failed

		// With a bus, the event of the device starts the next look. Without one
		// only the clock does, while there is a device to follow.
		again := failed
		if f.inputs.Bus == nil && followed {
			again = true
		}
		retry = nil
		if again {
			retry = f.inputs.Clock.After(delay)
			delay = min(2*delay, FollowRetryMax)
		}
	}
}

// look calls each registration with the index its device has now. followed is false
// when there is no registration, and then the links are not read.
func (f *Follower) look() (followed bool, err error) {
	f.mu.Lock()
	registered := slices.Clone(f.registered)
	f.mu.Unlock()
	if len(registered) == 0 {
		return false, nil
	}
	indexes, err := f.inputs.Links()
	if err != nil {
		return true, err
	}
	var errs []error
	for _, r := range registered {
		// An absent name gives 0, which is the index of no link.
		errs = append(errs, r.open(indexes[r.device]))
	}
	return true, errors.Join(errs...)
}

// LinkIndexes reads the interface index of every link of this host, by name.
func LinkIndexes() (map[string]int, error) {
	links, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("read the interfaces of this host: %w", err)
	}
	indexes := make(map[string]int, len(links))
	for i := range links {
		indexes[links[i].Name] = links[i].Index
	}
	return indexes, nil
}
