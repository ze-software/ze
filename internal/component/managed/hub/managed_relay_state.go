// Design: docs/architecture/fleet-config.md -- what the hub knows of the command relay of a device
// Related: managed_serve.go -- config-fetch and ping carry what the device states
// Related: managed_registry.go -- ManagedDeviceRecord keeps the last state
// Related: managed_alarms.go -- OnRelayState feeds the alarm relay-not-granted

package hub

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ManagedRelayGrant says what a device last stated of the command relay.
type ManagedRelayGrant uint8

const (
	// ManagedRelayUnknown is a device that has not fetched since the hub keeps
	// this state.
	ManagedRelayUnknown ManagedRelayGrant = iota
	// ManagedRelayUnsupported is a device that states nothing of the relay, so
	// it runs no command for its hub.
	ManagedRelayUnsupported
	// ManagedRelayNotGranted is a device that can relay and lets its hub run
	// nothing.
	ManagedRelayNotGranted
	// ManagedRelayGranted is a device that names a profile for its hub.
	ManagedRelayGranted
)

var relayStateWords = [...]string{"", "unsupported", "not-granted", "granted"}

// String returns the stored spelling, empty before the first fetch.
func (g ManagedRelayGrant) String() string { return relayStateWords[g] }

// MarshalText encodes the stored spelling of a recorded grant.
func (g ManagedRelayGrant) MarshalText() ([]byte, error) { return []byte(g.String()), nil }

// UnmarshalText refuses a grant the hub cannot interpret.
func (g *ManagedRelayGrant) UnmarshalText(text []byte) error {
	index := slices.Index(relayStateWords[1:], string(text))
	if index < 0 {
		return fmt.Errorf("unknown managed relay grant %q", text)
	}
	*g = ManagedRelayGrant(index + 1)
	return nil
}

// ManagedRelayState is the last state of the command relay a device gave. It
// outlives the connection and a restart of the hub. It informs an operator and
// authorizes nothing: the device judges each command by its own grant.
type ManagedRelayState struct {
	Grant ManagedRelayGrant `json:"grant"`
	// Version is the version of the relay the device speaks, and zero for a
	// device that stated none.
	Version uint32 `json:"version,omitempty"`
	// Profile is set only with ManagedRelayGranted.
	Profile string `json:"profile,omitempty"`
}

// relayStateOf reads what a device stated. No advertisement is a device that
// cannot relay. An advertisement this hub cannot read is one too, because the
// hub could send that device nothing, and the error says what is wrong with it.
func relayStateOf(stated *fleet.RelayAdvertisement) (ManagedRelayState, error) {
	// refuse-by-default: guards recordRelayState -- a device that states nothing cannot relay
	if stated == nil {
		return ManagedRelayState{Grant: ManagedRelayUnsupported}, nil
	}
	if err := stated.Validate(); err != nil {
		return ManagedRelayState{Grant: ManagedRelayUnsupported}, err
	}
	if stated.Grant == fleet.RelayGrantGranted {
		return ManagedRelayState{Grant: ManagedRelayGranted, Version: stated.Version, Profile: stated.Profile}, nil
	}
	return ManagedRelayState{Grant: ManagedRelayNotGranted, Version: stated.Version}, nil
}

// validate refuses a stored state that recordRelayState cannot have written.
func (r ManagedRelayState) validate() error {
	switch r.Grant {
	case ManagedRelayUnknown, ManagedRelayUnsupported:
		if r != (ManagedRelayState{Grant: r.Grant}) {
			return errors.New("a relay that was never stated has no version and no profile")
		}
		return nil
	case ManagedRelayNotGranted:
		return fleet.RelayAdvertisement{Version: r.Version, Grant: fleet.RelayGrantNone, Profile: r.Profile}.Validate()
	case ManagedRelayGranted:
		return fleet.RelayAdvertisement{Version: r.Version, Grant: fleet.RelayGrantGranted, Profile: r.Profile}.Validate()
	}
	return fmt.Errorf("unknown managed relay grant %d", r.Grant)
}

// recordRelayState keeps what name stated on mc, which must be its current
// session, and tells the alarms. op names the request in the error. A state that
// did not change writes no record.
func (s *ManagedServer) recordRelayState(name string, mc *rpc.MuxConn, op string, stated *fleet.RelayAdvertisement) error {
	state, unreadable := relayStateOf(stated)
	s.mu.Lock()
	device, err := s.activeSessionLocked(name, mc, op)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if device.Relay != state {
		device.Relay = state
		s.dirtyDeviceLocked(name)
		if unreadable != nil {
			managedLogger().Info("this hub cannot read what a device states of the command relay, and sends it no command",
				"name", name, "error", unreadable)
		}
	}
	s.mu.Unlock()
	if s.alarms != nil {
		s.alarms.OnRelayState(name, state)
	}
	return nil
}
