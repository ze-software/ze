// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP lifecycle subscription
// Related: register.go -- VPP backend registration; ../../pppoe/dataplane/lifecycle.go

package pppoevpp

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

func subscribeVPPLifecycle(bus ze.EventBus, signals dataplane.LifecycleSignals) (func(), error) {
	if signals == nil {
		return nil, errors.New("pppoe-vpp: lifecycle subscription requires signals")
	}
	if bus == nil {
		return nil, errors.New("pppoe-vpp: lifecycle subscription requires an event bus")
	}
	var held atomic.Bool
	bindings := []struct {
		event   string
		handler func(any)
	}{
		{event: vppevents.EventLost, handler: func(any) { held.Store(true); signals.Hold() }},
		{event: vppevents.EventAdopted, handler: func(any) { held.Store(false); signals.Resumed() }},
		{event: vppevents.EventDisconnected, handler: func(any) { held.Store(false); signals.Lost() }},
		{event: vppevents.EventWithdrawn, handler: func(any) { held.Store(false); signals.Lost() }},
		{event: vppevents.EventRecovered, handler: func(any) { held.Store(false); signals.Ready() }},
	}
	unsubs := make([]func(), 0, len(bindings))
	var follower *iface.RestoreFollower
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			if follower != nil {
				follower.Stop()
				follower.Wait()
			}
			for _, unsub := range slices.Backward(unsubs) {
				if unsub != nil {
					unsub()
				}
			}
		})
	}
	for _, binding := range bindings {
		unsub := bus.Subscribe(vppevents.Namespace, binding.event, binding.handler)
		if unsub == nil {
			return unsubscribe, errors.New("pppoe-vpp: event bus returned nil unsubscribe for vpp/" + binding.event)
		}
		unsubs = append(unsubs, unsub)
	}
	follower = iface.FollowDataplaneRestored(bus, func() {
		if held.Load() {
			return
		}
		signals.Ready()
	})
	return unsubscribe, nil
}
