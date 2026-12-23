// Design: docs/architecture/policyroute/policy-routing.md -- the packet marks Ze reserves
// Related: wireguard_mark.go -- checkWireguardMark

package iface

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: spec-vrf-3-linux-instances AC-14: a WireGuard fwmark in the range of policy
// routing or of the MPLS bypass is refused with the range, its owner and a command, and
// every mark next to a range is accepted.
// PREVENTS: the encapsulated packets of a tunnel following a policy or a bypass.
// METHOD: the parser of the wireguard entry at both ends of each range, then the mark
// the refusal proposes.
func TestWireguardMarkRefused(t *testing.T) {
	parse := func(mark uint32) error {
		_, err := parseWireguardEntry("wg0", map[string]any{
			"private-key": testPrivKeyB64,
			"fwmark":      strconv.FormatUint(uint64(mark), 10),
		}, policygroup.Lookup{})
		return err
	}
	for _, tc := range []struct {
		mark    uint32
		problem string
	}{
		{0x50000, "interface wireguard wg0: fwmark 327680 (0x50000) is in the range 0x50000 to 0x5ffff of policy routing"},
		{0x5FFFF, "interface wireguard wg0: fwmark 393215 (0x5ffff) is in the range 0x50000 to 0x5ffff of policy routing"},
		{0x5a000000, "interface wireguard wg0: fwmark 1509949440 (0x5a000000) is in the range 0x5a000000 to 0x5a00ffff of the MPLS bypass"},
		{0x5a00ffff, "interface wireguard wg0: fwmark 1510014975 (0x5a00ffff) is in the range 0x5a000000 to 0x5a00ffff of the MPLS bypass"},
	} {
		err := parse(tc.mark)
		require.Error(t, err, "mark %#x", tc.mark)
		assert.Contains(t, err.Error(), tc.problem)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Equal(t, "set interface wireguard wg0 fwmark 16", refusal.Fix())
	}
	for _, mark := range []uint32{0, exampleWireguardMark, 0x4FFFF, 0x60000, 0x59ffffff, 0x5a010000, 0xffffffff} {
		assert.NoError(t, parse(mark), "mark %#x", mark)
	}
}
