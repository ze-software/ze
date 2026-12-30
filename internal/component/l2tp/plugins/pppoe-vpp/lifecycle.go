// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP lifecycle subscription
// Related: register.go -- VPP backend registration; ../../pppoe/dataplane/lifecycle.go

package pppoevpp

import (
	"errors"
	"slices"
	"sync"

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
	bindings := []struct {
		event   string
		handler func(any)
	}{
		{event: vppevents.EventLost, handler: func(any) { signals.Hold() }},
		{event: vppevents.EventAdopted, handler: func(any) { signals.Resumed() }},
		{event: vppevents.EventDisconnected, handler: func(any) { signals.Lost() }},
		{event: vppevents.EventWithdrawn, handler: func(any) { signals.Lost() }},
		{event: vppevents.EventConnected, handler: func(any) { signals.Ready() }},
		{event: vppevents.EventReconnected, handler: func(any) { signals.Ready() }},
		{event: vppevents.EventRecovered, handler: func(any) { signals.Ready() }},
	}
	unsubs := make([]func(), 0, len(bindings))
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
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
	return unsubscribe, nil
}
