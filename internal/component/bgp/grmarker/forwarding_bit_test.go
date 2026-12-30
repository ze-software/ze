// Design: docs/guide/graceful-restart.md -- the two bits Ze sets at connection time
// Related: grmarker.go -- SetFBit
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the F bit

package grmarker

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
)

// Goal: the bit of code 71 is set for a family that was kept, and no other octet of
// the capability moves.
// Method: give SetFBit whole code 71 values and compare the whole result.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16. RFC 9494 Section 3.1: "When
// set (value 1), the bit indicates that the state has been preserved."
// PREVENTS: a walk with the tuple length of code 64, which writes the bit into the
// Long-Lived Stale Time of the family before it.
func TestSetFBitInLongLivedCapability(t *testing.T) {
	keepsIPv4 := func(fam family.Family) bool { return fam == family.IPv4Unicast }
	for _, tc := range []struct {
		name, value, want string
		kept              func(family.Family) bool
	}{
		{"one family", "00010100000e10", "00010180000e10", everyFamily},
		{"every family", "00010100000e10" + "00020100ffffff", "00010180000e10" + "00020180ffffff", everyFamily},
		{"one family of two", "00010100000e10" + "00020100000e10", "00010180000e10" + "00020100000e10", keepsIPv4},
		{"the reserved bits stay", "00010125000e10", "000101a5000e10", everyFamily},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := hex.DecodeString(tc.value)
			require.NoError(t, err)
			result := SetFBit([]plugin.InjectedCapability{{Code: llgrCapCode, Value: value}}, tc.kept)
			assert.Equal(t, tc.want, hex.EncodeToString(result[0].Value))
			assert.Equal(t, tc.value, hex.EncodeToString(value), "the value of the caller does not change")
		})
	}
}
