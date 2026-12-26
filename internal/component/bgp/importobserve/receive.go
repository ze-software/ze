// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package importobserve

import (
	"errors"
	"net/netip"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// Session identifies the exact source at the observation boundary.
// NetworkInstance is empty for the default network instance and holds the
// non-default VRF name otherwise. AS is the remote AS the session negotiated,
// unknown while none is published, which `show rib bgp | limit asn | pre-policy`
// selects by. A Closed message carries only Owner and Connection.
type Session struct {
	NetworkInstance string
	Address         netip.Addr
	Name            string
	Owner           uint64
	Connection      uint64
	AS              rpc.RemoteAS
}

type Kind uint8

const (
	Update Kind = iota
	Opened
	RefreshBegin
	RefreshEnd
	Closed
)

// Message borrows Update only during the synchronous receiver call. It carries
// no policy or replay authority. Family is set for refresh markers.
type Message struct {
	Session Session
	Kind    Kind
	Family  family.Family
	Update  *wireu.WireUpdate
}

type subscription struct {
	bus     ze.EventBus
	receive func(Message)
}

var active atomic.Pointer[subscription]

var (
	errObserverInUse   = errors.New("the BGP pre-import observation already has an in-process owner")
	errObserverMissing = errors.New("pre-import observation requires an engine event bus and a receiver")
)

// Subscribe installs the in-process owner while its feature is configured.
// Stop callers must also fence their own retained data from calls already in flight.
func Subscribe(bus ze.EventBus, receive func(Message)) (func(), error) {
	if bus == nil {
		return nil, errObserverMissing
	}
	if receive == nil {
		return nil, errObserverMissing
	}
	next := &subscription{bus: bus, receive: receive}
	if !active.CompareAndSwap(nil, next) {
		return nil, errObserverInUse
	}
	return func() { active.CompareAndSwap(next, nil) }, nil
}

// Receiver returns nil on the ordinary unconfigured path, before any payload
// or peer snapshot is assembled.
func Receiver(bus ze.EventBus) func(Message) {
	current := active.Load()
	if current == nil {
		return nil
	}
	if current.bus != bus {
		return nil
	}
	return current.receive
}
