// Design: docs/guide/vpp.md -- VPP interface event ownership
// Related: monitor.go -- stop releases the subscription and joins dispatch
// Related: vendor/go.fd.io/govpp/core/channel.go -- Unsubscribe closes notifications

package ifacevpp

import (
	"errors"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"
)

type closingMonitorChannel struct {
	monitorChannel
	unsubscribeErr error
	unsubscribes   int
}

func (c *closingMonitorChannel) SubscribeNotification(notif chan api.Message, event api.Message) (api.SubscriptionCtx, error) {
	if _, isDAD := event.(*ip6_dad.IP6DadEvent); isDAD {
		c.mu.Lock()
		c.dadNotif = notif
		c.mu.Unlock()
		return &closingDADSubscription{notif: notif}, nil
	}
	c.notif = notif
	// Queue deletions before StartMonitor launches dispatch, so stop must preserve both.
	notif <- &interfaces.SwInterfaceEvent{SwIfIndex: 7, Deleted: true}
	notif <- &interfaces.SwInterfaceEvent{SwIfIndex: 8, Deleted: true}
	return &closingMonitorSubscription{channel: c, notif: notif}, nil
}

type closingDADSubscription struct {
	notif chan api.Message
}

func (s *closingDADSubscription) Unsubscribe() error {
	close(s.notif)
	return nil
}

type closingMonitorSubscription struct {
	channel *closingMonitorChannel
	notif   chan api.Message
}

func (s *closingMonitorSubscription) Unsubscribe() error {
	s.channel.unsubscribes++
	if s.channel.unsubscribeErr != nil {
		return s.channel.unsubscribeErr
	}
	close(s.notif)
	return nil
}

// TestMonitorStopRespectsSubscriptionChannelOwnership validates GoVPP's
// producer-owned close and termination after an unsuccessful unsubscribe.
// It prevents double-close panics, lost queued events and a stuck shutdown.
func TestMonitorStopRespectsSubscriptionChannelOwnership(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "producer-closes"
		ch := &closingMonitorChannel{}
		if fail {
			name = "unsubscribe-fails-with-open-channel"
			ch.unsubscribeErr = errors.New("subscription disappeared")
		}
		t.Run(name, func(t *testing.T) {
			b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
			b.names.Add("xe0", 7, "xe0")
			b.names.Add("xe1", 8, "xe1")
			bus := &recordingBus{}
			if err := b.StartMonitor(bus); err != nil {
				t.Fatal(err)
			}
			m := b.mon
			stopped := make(chan struct{})
			go func() {
				b.StopMonitor()
				b.StopMonitor()
				close(stopped)
			}()
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("StopMonitor did not join dispatch")
			}
			select {
			case <-m.done:
			default:
				t.Fatal("StopMonitor returned before dispatch joined")
			}
			if ch.unsubscribes != 1 || len(ch.wantOffs) != 2 || ch.wantOffs[1] {
				t.Fatalf("unsubscribe count=%d, enable history=%v", ch.unsubscribes, ch.wantOffs)
			}
			if bus.len() != 2 {
				t.Fatalf("queued events delivered=%d, want 2", bus.len())
			}
		})
	}
}
