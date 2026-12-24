package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSendHoldTimeWarningNamesZesOwnMinimum reads the warning
// addSemanticWarnings gives a send-hold-time below 480 seconds.
//
// VALIDATES: the warning names the peer, the value, Ze as the source of the
// minimum, and the values an operator can set.
// PREVENTS: the minimum being credited to RFC 9687, which states none.
func TestSendHoldTimeWarningNamesZesOwnMinimum(t *testing.T) {
	result := &validationResult{Valid: true}
	addSemanticWarnings(result, map[string]any{
		"peer": map[string]any{
			"edge": map[string]any{"timer": map[string]any{"send-hold-time": "479"}},
		},
	})

	var got []string
	for _, d := range result.Diagnostics {
		if strings.Contains(d.Message, "send-hold-time") {
			got = append(got, d.Message)
		}
	}
	require.Equal(t, []string{
		"peer edge: send-hold-time 479 is below Ze's minimum of 480 seconds, so Ze refuses this peer; " +
			"set timer send-hold-time to 0 (automatic) or 480..65535",
	}, got)
}
