// Design: docs/architecture/config/apply-ordering.md -- the remote endpoint a BGP peer owns
// Related: ../reactor/peer_settings.go -- the transport settings used to establish a session

package types

import (
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/env"
)

// DefaultBGPPort is the RFC 4271 TCP port used when the peer sets none.
const DefaultBGPPort = 179

// NeighborAddress is the remote address of a peer with the interface it is on. A
// link-local remote address can be written without its interface: the socket is then on
// the interface of the local address, and so is the neighbor. Any other address comes
// back as it is written, and so does a link-local one when neither address names an
// interface. The configuration checks, the operation planner and the reactor MUST all
// read a peer through it, so they agree on which two peers are one neighbor.
func NeighborAddress(remote, local netip.Addr) netip.Addr {
	if !remote.IsLinkLocalUnicast() {
		return remote
	}
	if remote.Zone() != "" {
		return remote
	}
	return remote.WithZone(local.Zone())
}

// envKeyTestPort names the BGP port every peer of this daemon dials, for the
// test infrastructure alone. It is not a YANG leaf and no operator sets it.
const envKeyTestPort = "ze.test.bgp.port"

var _ = env.MustRegister(env.EnvEntry{
	Key:         envKeyTestPort,
	Type:        "int",
	Default:     "",
	Description: "BGP listen port (test infrastructure)",
	Private:     true,
})

// PortOverrideFromEnv returns the BGP dial port selected by the test harness.
// The loader, operation planner and runtime-created peers share this override.
func PortOverrideFromEnv() (uint16, bool) {
	value := env.Get(envKeyTestPort)
	if value == "" {
		return 0, false
	}
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, false
	}
	return uint16(port), true //nolint:gosec // ParseUint bounded the value to 16 bits above.
}
