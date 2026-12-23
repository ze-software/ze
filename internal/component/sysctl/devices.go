// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: waiting.go -- what the store does for a device that comes or goes
// Related: register.go -- the plugin that starts and stops the worker

package sysctl

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/ze"
)

// deviceNews holds the devices that the interface component spoke of since the worker last
// looked. A name is there once, so its size is bounded by the number of device names.
// Safe for concurrent use.
type deviceNews struct {
	mu      sync.Mutex
	devices map[string]bool // name -> whether the device was created
	// wake has one slot: a wake that waits is for a look that has not started, and that look
	// takes every name noted before it.
	wake chan struct{}
}

func (n *deviceNews) note(device string, created bool) {
	n.mu.Lock()
	n.devices[device] = n.devices[device] || created
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *deviceNews) take() map[string]bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	taken := n.devices
	n.devices = map[string]bool{}
	return taken
}

// watchDevices starts the worker that writes the held values of a device when it comes, and
// that finds the settings of one that went. emit tells the subscribers about each written
// value. The caller MUST call stop once, before the store gives the originals back; it returns
// when the worker has ended. With no event bus there is no worker.
func watchDevices(bus ze.EventBus, s *store, emit func(applied []string)) (stop func()) {
	if bus == nil {
		return func() {}
	}
	news := &deviceNews{devices: map[string]bool{}, wake: make(chan struct{}, 1)}
	subscribe := func(eventType string, created bool) func() {
		return bus.Subscribe(ifaceevents.Namespace, eventType, events.AsString(func(payload string) {
			var link struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal([]byte(payload), &link); err != nil {
				s.log.Warn("sysctl: cannot read an interface event, so a setting of that interface can stay unwritten",
					"event", eventType, "err", err, "fix", showDoctorCommand, "code", codeDoctorSysctlNotApplied)
				return
			}
			news.note(link.Name, created)
		}))
	}
	unsubscribers := []func(){
		subscribe(ifaceevents.EventCreated, true),
		subscribe(ifaceevents.EventUp, false),
		subscribe(ifaceevents.EventDown, false),
	}
	done := make(chan struct{})
	var worker sync.WaitGroup
	worker.Go(func() { news.follow(s, emit, done) })
	return func() {
		for _, unsubscribe := range unsubscribers {
			unsubscribe()
		}
		close(done)
		worker.Wait()
	}
}

// follow is the worker. It ends when done closes.
func (n *deviceNews) follow(s *store, emit func([]string), done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-n.wake:
		}
		var applied []string
		for device, created := range n.take() {
			if created {
				applied = slices.Concat(applied, s.deviceCreated(device))
			} else {
				applied = slices.Concat(applied, s.deviceChanged(device))
			}
		}
		emit(applied)
	}
}
