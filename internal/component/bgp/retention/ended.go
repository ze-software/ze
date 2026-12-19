// Design: docs/guide/graceful-restart.md -- the end of a peer's retention.
// Related: cleanup.go -- the removal scope a retaining plugin sends for one connection.
package retention

import (
	"encoding/json"
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// EndedEventType names the event that says the retained paths of one peer
// owner at one address are to go now. The engine emits it and waits until every
// subscriber applied it. It names no connection: a plugin that retains paths
// knows which connections its own cycle holds.
const EndedEventType = "retention-ended"

var _ = events.Register[*endedWire](Namespace, EndedEventType)

var errEndedNoOwner = errors.New("bgp-gr/retention-ended names no original peer-owner")

type endedWire struct {
	PeerOwner   uint64 `json:"peer-owner,string"`
	PeerAddress string `json:"peer-address"`
}

// Ended is a validated original peer whose retention is over. Its zero value is
// invalid: EncodeEnded and DecodeEnded refuse owner zero.
type Ended struct {
	owner   uint64
	address netip.Addr
}

// Owner answers the original peer owner whose paths were retained.
func (e Ended) Owner() uint64 { return e.owner }

// Address answers the address of that peer.
func (e Ended) Address() netip.Addr { return e.address }

// EncodeEnded renders the event of the original owner at address. It refuses
// what DecodeEnded refuses.
func EncodeEnded(owner uint64, address string) (string, error) {
	ended, err := newEnded(owner, address)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(endedWire{PeerOwner: ended.owner, PeerAddress: ended.address.String()})
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// AcceptsEnded reports whether the delivered text is an enveloped
// bgp-gr/retention-ended event, and answers its envelope. The subscriber MUST
// opt into enveloped delivery (sdk.Plugin.SetEnvelope).
func AcceptsEnded(delivered string) (rpc.EventEnvelope, bool) {
	envelope, err := rpc.ParseEventEnvelope(delivered)
	if err != nil {
		return rpc.EventEnvelope{}, false
	}
	if envelope.Namespace != Namespace {
		return rpc.EventEnvelope{}, false
	}
	if envelope.Event != EndedEventType {
		return rpc.EventEnvelope{}, false
	}
	return envelope, true
}

// DecodeEnded validates the whole event before its subscriber ends anything.
func DecodeEnded(envelope rpc.EventEnvelope) (Ended, error) {
	var value endedWire
	if err := json.Unmarshal(envelope.Payload, &value); err != nil {
		return Ended{}, err
	}
	return newEnded(value.PeerOwner, value.PeerAddress)
}

func newEnded(owner uint64, address string) (Ended, error) {
	if owner == 0 {
		return Ended{}, errEndedNoOwner
	}
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return Ended{}, err
	}
	return Ended{owner: owner, address: parsed}, nil
}
