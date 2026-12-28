// VALIDATES: interop/vrf-ping fixture registration and input validation refusals.
// PREVENTS: silent acceptance of malformed VRF ping arguments or missing driver registration.

package fixture

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestL3VPNVRFPingDriverRegisteredAndValidatesArgs(t *testing.T) {
	require.NotNil(t, drivers[l3vpnVRFPingDriverName], "interop/vrf-ping driver must be registered")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "missing args",
			args: []string{"red", "10.201.1.1"},
			want: l3vpnVRFPingUsage,
		},
		{
			name: "extra args",
			args: []string{"red", "10.201.1.1", "10.201.2.1", "1", "1s", "extra"},
			want: l3vpnVRFPingUsage,
		},
		{
			name: "empty vrf",
			args: []string{"", "10.201.1.1", "10.201.2.1", "1", "1s"},
			want: "vrf must not be empty",
		},
		{
			name: "invalid src",
			args: []string{"red", "not-an-ip", "10.201.2.1", "1", "1s"},
			want: "parse source",
		},
		{
			name: "invalid dst",
			args: []string{"red", "10.201.1.1", "not-an-ip", "1", "1s"},
			want: "parse destination",
		},
		{
			name: "family mismatch",
			args: []string{"red", "10.201.1.1", "fd00:201:2::1", "1", "1s"},
			want: "must share an IP family",
		},
		{
			name: "zero count",
			args: []string{"red", "10.201.1.1", "10.201.2.1", "0", "1s"},
			want: "count 0 must be between 1 and",
		},
		{
			name: "non-numeric count",
			args: []string{"red", "10.201.1.1", "10.201.2.1", "abc", "1s"},
			want: "parse count",
		},
		{
			name: "invalid timeout",
			args: []string{"red", "10.201.1.1", "10.201.2.1", "1", "not-a-duration"},
			want: "parse timeout",
		},
		{
			name: "non-positive timeout",
			args: []string{"red", "10.201.1.1", "10.201.2.1", "1", "0s"},
			want: "must be positive",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := l3vpnVRFPingDriver(t.Context(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
