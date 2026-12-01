// Design: docs/architecture/config/apply-ordering.md -- the remote endpoint a BGP peer owns
// Related: ../reactor/peer_settings.go -- the transport settings used to establish a session

package types

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/env"
)

// DefaultBGPPort is the RFC 4271 TCP port used when the peer sets none.
const DefaultBGPPort = 179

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
