// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP binary API operations seam
// Related: driver.go -- reconciler consuming vrrpOps
// Related: register_startup.go -- declares the 11 binapi/vrrp messages used here

package vrrpvpp

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
)

const vppEventQueueDepth = 64

var errVPPConnectorUnavailable = errors.New("VPP connector is not available")

// eventStream delivers typed VPP VRRP state-change notifications from one
// dedicated binary API subscription. Callers MUST call Close when finished.
type eventStream interface {
	Events() <-chan *vrrpbinapi.VrrpVrEvent
	Close()
}

// vrrpOps is the minimal GoVPP binary-API seam for VPP vrrp_plugin.so.
// Production wires goVPPvrrpOps; unit tests inject a scripted fake.
// Every binapi/vrrp message sent or received here MUST remain in
// register_startup.go's StartupRuntime.Messages list. The interface messages of
// HasInterface come from VPP's core and need no plugin.
type vrrpOps interface {
	ProcessIncarnation() (incarnation.Source, error)
	AddDelVR(req *vrrpbinapi.VrrpVrAddDel) error
	StartStopVR(req *vrrpbinapi.VrrpVrStartStop) error
	TrackIfAddDel(req *vrrpbinapi.VrrpVrTrackIfAddDel) error
	DumpVRs(swIfIndex interface_types.InterfaceIndex) ([]*vrrpbinapi.VrrpVrDetails, error)
	// HasInterface reports whether VPP has an interface with this index.
	HasInterface(swIfIndex interface_types.InterfaceIndex) (bool, error)
	SubscribeEvents() (eventStream, error)
}

// goVPPvrrpOps implements vrrpOps over the live VPP component connector.
// Safe for concurrent use: each RPC opens and closes its own api.Channel.
type goVPPvrrpOps struct {
	connector func() *vppcomp.Connector
}

func newGoVPPvrrpOps(connector func() *vppcomp.Connector) *goVPPvrrpOps {
	if connector == nil {
		connector = vppcomp.GetActiveConnector
	}
	return &goVPPvrrpOps{connector: connector}
}

func (g *goVPPvrrpOps) openChannel() (api.Channel, error) {
	conn := g.connector()
	if conn == nil {
		return nil, errVPPConnectorUnavailable
	}
	ch, err := conn.NewChannel()
	if err != nil {
		return nil, fmt.Errorf("open GoVPP channel: %w", err)
	}
	return ch, nil
}

func (g *goVPPvrrpOps) ProcessIncarnation() (incarnation.Source, error) {
	conn := g.connector()
	if conn == nil {
		return nil, errVPPConnectorUnavailable
	}
	return conn, nil
}

func (g *goVPPvrrpOps) AddDelVR(req *vrrpbinapi.VrrpVrAddDel) error {
	ch, err := g.openChannel()
	if err != nil {
		return err
	}
	defer ch.Close()

	reply := &vrrpbinapi.VrrpVrAddDelReply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("VrrpVrAddDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("VrrpVrAddDel: %w", apiErr)
	}
	return nil
}

func (g *goVPPvrrpOps) StartStopVR(req *vrrpbinapi.VrrpVrStartStop) error {
	ch, err := g.openChannel()
	if err != nil {
		return err
	}
	defer ch.Close()

	reply := &vrrpbinapi.VrrpVrStartStopReply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("VrrpVrStartStop: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("VrrpVrStartStop: %w", apiErr)
	}
	return nil
}

func (g *goVPPvrrpOps) TrackIfAddDel(req *vrrpbinapi.VrrpVrTrackIfAddDel) error {
	ch, err := g.openChannel()
	if err != nil {
		return err
	}
	defer ch.Close()

	reply := &vrrpbinapi.VrrpVrTrackIfAddDelReply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("VrrpVrTrackIfAddDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("VrrpVrTrackIfAddDel: %w", apiErr)
	}
	return nil
}

func (g *goVPPvrrpOps) DumpVRs(swIfIndex interface_types.InterfaceIndex) ([]*vrrpbinapi.VrrpVrDetails, error) {
	ch, err := g.openChannel()
	if err != nil {
		return nil, err
	}
	defer ch.Close()

	rctx := ch.SendMultiRequest(&vrrpbinapi.VrrpVrDump{SwIfIndex: swIfIndex})
	var out []*vrrpbinapi.VrrpVrDetails
	for {
		details := &vrrpbinapi.VrrpVrDetails{}
		last, err := rctx.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("VrrpVrDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, details)
	}
	return out, nil
}

// HasInterface lists every interface and compares the index itself, so the answer does
// not depend on what VPP answers for an index that it does not have.
func (g *goVPPvrrpOps) HasInterface(swIfIndex interface_types.InterfaceIndex) (bool, error) {
	ch, err := g.openChannel()
	if err != nil {
		return false, err
	}
	defer ch.Close()

	found := false
	rctx := ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: invalidSwIfIndex})
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(details)
		if err != nil {
			return false, fmt.Errorf("SwInterfaceDump: %w", err)
		}
		if last {
			return found, nil
		}
		if details.SwIfIndex == swIfIndex {
			found = true
		}
	}
}

func (g *goVPPvrrpOps) SubscribeEvents() (eventStream, error) {
	ch, err := g.openChannel()
	if err != nil {
		return nil, err
	}

	notifCh := make(chan api.Message, vppEventQueueDepth)
	sub, err := ch.SubscribeNotification(notifCh, &vrrpbinapi.VrrpVrEvent{})
	if err != nil {
		ch.Close()
		return nil, fmt.Errorf("SubscribeNotification(VrrpVrEvent): %w", err)
	}

	pid := currentPID()
	reply := &vrrpbinapi.WantVrrpVrEventsReply{}
	if err := ch.SendRequest(&vrrpbinapi.WantVrrpVrEvents{
		EnableDisable: true,
		PID:           pid,
	}).ReceiveReply(reply); err != nil {
		_ = sub.Unsubscribe() //nolint:errcheck // failed startup releases its notification subscription
		ch.Close()
		return nil, fmt.Errorf("WantVrrpVrEvents(enable): %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		_ = sub.Unsubscribe() //nolint:errcheck // failed startup releases its notification subscription
		ch.Close()
		return nil, fmt.Errorf("WantVrrpVrEvents(enable): %w", apiErr)
	}

	stream := &goVPPvrrpEventStream{
		ch:    ch,
		sub:   sub,
		pid:   pid,
		notif: notifCh,
		out:   make(chan *vrrpbinapi.VrrpVrEvent, vppEventQueueDepth),
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
	go stream.run()
	return stream, nil
}

// goVPPvrrpEventStream owns one dedicated GoVPP api.Channel, one notification
// subscription, and one long-lived bridge goroutine that forwards typed
// *vrrpbinapi.VrrpVrEvent messages onto out. Close is idempotent, unsubscribes
// from VPP, closes the channel, and joins the bridge goroutine. Safe for
// concurrent use.
type goVPPvrrpEventStream struct {
	ch    api.Channel
	sub   api.SubscriptionCtx
	pid   uint32
	notif chan api.Message
	out   chan *vrrpbinapi.VrrpVrEvent
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

func (s *goVPPvrrpEventStream) Events() <-chan *vrrpbinapi.VrrpVrEvent {
	return s.out
}

func (s *goVPPvrrpEventStream) run() {
	defer close(s.done)
	defer close(s.out)
	for {
		select {
		case <-s.stop:
			return
		case msg, ok := <-s.notif:
			if !ok {
				return
			}
			ev, ok := msg.(*vrrpbinapi.VrrpVrEvent)
			if !ok {
				continue
			}
			select {
			case s.out <- ev:
			case <-s.stop:
				return
			}
		}
	}
}

func (s *goVPPvrrpEventStream) Close() {
	s.once.Do(func() {
		close(s.stop)
		reply := &vrrpbinapi.WantVrrpVrEventsReply{}
		_ = s.ch.SendRequest(&vrrpbinapi.WantVrrpVrEvents{
			EnableDisable: false,
			PID:           s.pid,
		}).ReceiveReply(reply) //nolint:errcheck // best-effort unsubscribe during stream shutdown
		_ = s.sub.Unsubscribe() //nolint:errcheck // best-effort unsubscribe during stream shutdown
		s.ch.Close()
		<-s.done
	})
}

func currentPID() uint32 {
	pid := os.Getpid()
	if pid < 0 {
		return 0
	}
	return uint32(pid)
}
