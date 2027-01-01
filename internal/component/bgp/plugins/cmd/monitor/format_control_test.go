package monitor

import (
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFormatMonitorLineControlCharacters sends escaped control characters in the text fields.
//
// VALIDATES: a rendered monitor line has no control character, whichever field carried it.
// PREVENTS: a device whose monitor the hub relays driving the terminal of the operator.
func TestFormatMonitorLineControlCharacters(t *testing.T) {
	const esc = `\u001b[2J\u009b\u0007`
	tests := []struct {
		name string
		json string
	}{
		{"state_reason", `{"bgp":{"message":{"type":"state"},"peer":{"remote":{"address":"192.0.2.1","as":65001}},"state":"down","reason":"` + esc + `"}}`},
		{"peer_address", `{"bgp":{"message":{"type":"keepalive"},"peer":{"remote":{"address":"` + esc + `","as":65001}}}}`},
		{"eor_family", `{"bgp":{"message":{"type":"eor"},"peer":{"remote":{"address":"192.0.2.1","as":65001}},"eor":{"family":"` + esc + `"}}}`},
		{"open_router_id", `{"bgp":{"message":{"type":"open"},"peer":{"remote":{"address":"192.0.2.1","as":65001}},"open":{"router-id":"` + esc + `"}}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatMonitorLine(tt.json)
			require.NotEqual(t, tt.json, got, "the event was not rendered")
			for _, r := range got {
				assert.False(t, unicode.IsControl(r), "control character %U in %q", r, got)
			}
		})
	}
}
