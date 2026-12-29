// Design: docs/guide/graceful-restart.md -- the end of a peer's retention.
// Related: cleanup.go -- the removal scope a retaining plugin sends for one connection.
// Related: scope.go -- the settings whose removal ends a retention for some families.
package retention

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// EndedEventType names the event that says the retained paths of one peer
// owner at one address are to go now. The engine emits it and waits until every
// subscriber applied it. It names no connection: a plugin that retains paths
// knows which connections its own cycle holds.
//
// An event that names a setting (Setting.Name) ends only what that setting
// permitted, for the families it lists. A plugin that did not register the setting
// ignores it.
const EndedEventType = "retention-ended"

var _ = events.Register[*endedWire](Namespace, EndedEventType)

var (
	errEndedNoOwner = errors.New("bgp-gr/retention-ended names no original peer-owner")
	errEndedScope   = errors.New("bgp-gr/retention-ended names a setting with no family, or families with no setting")
)

type endedWire struct {
	PeerOwner   uint64   `json:"peer-owner,string"`
	PeerAddress string   `json:"peer-address"`
	Setting     string   `json:"setting,omitempty"`
	Families    []string `json:"families,omitempty"`
}

// Ended is a validated original peer whose retention is over. Its zero value is
// invalid: EncodeEnded and DecodeEnded refuse owner zero.
type Ended struct {
	owner    uint64
	address  netip.Addr
	setting  string
	families []family.Family
}

// Owner answers the original peer owner whose paths were retained.
func (e Ended) Owner() uint64 { return e.owner }

// Address answers the address of that peer.
func (e Ended) Address() netip.Addr { return e.address }

// Setting answers the name of the setting the peer no longer has, or "" when the
// whole retention of the peer is over.
func (e Ended) Setting() string { return e.setting }

// Families answers the families whose retention under Setting is over. It is nil
// when the whole retention is over.
func (e Ended) Families() []family.Family { return slices.Clone(e.families) }

// EncodeEnded renders the event that ends the whole retention of the original
// owner at address. It refuses what DecodeEnded refuses.
func EncodeEnded(owner uint64, address string) (string, error) {
	return encodeEnded(endedWire{PeerOwner: owner, PeerAddress: address})
}

// EncodeWithdrawn renders the event that ends what scope permitted for the
// original owner at address. It refuses what DecodeEnded refuses, and a scope that
// names nothing, which would read as the end of the whole retention.
func EncodeWithdrawn(owner uint64, address string, scope Scope) (string, error) {
	if scope.Setting == "" {
		return "", errEndedScope
	}
	value := endedWire{PeerOwner: owner, PeerAddress: address, Setting: scope.Setting}
	for _, fam := range scope.Families {
		value.Families = append(value.Families, fam.String())
	}
	return encodeEnded(value)
}

func encodeEnded(value endedWire) (string, error) {
	ended, err := newEnded(value)
	if err != nil {
		return "", err
	}
	value.PeerAddress = ended.address.String()
	body, err := json.Marshal(value)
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
	return newEnded(value)
}

func newEnded(value endedWire) (Ended, error) {
	if value.PeerOwner == 0 {
		return Ended{}, errEndedNoOwner
	}
	parsed, err := netip.ParseAddr(value.PeerAddress)
	if err != nil {
		return Ended{}, err
	}
	if (value.Setting == "") != (len(value.Families) == 0) {
		return Ended{}, errEndedScope
	}
	ended := Ended{owner: value.PeerOwner, address: parsed, setting: value.Setting}
	for _, name := range value.Families {
		fam, known := family.LookupFamily(name)
		if !known {
			return Ended{}, fmt.Errorf("bgp-gr/retention-ended names an unknown family %q", name)
		}
		ended.families = append(ended.families, fam)
	}
	return ended, nil
}
