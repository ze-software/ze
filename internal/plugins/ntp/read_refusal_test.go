// Design: docs/architecture/api/commands.md -- show system ntp is forwarded to the NTP plugin
// Related: register.go -- ntpCommandReadRefusal

package ntp

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestNTPReadRefusalKeepsTheCausesFix builds the refusal of show system ntp
// over the three forms a cause takes: the operator error the forward returned,
// the same error as the text an answer carried, and a plain error.
//
// VALIDATES: the refusal prints one fix, the cause's own when it has one, and
// a native cause stays reachable with errors.Is.
// PREVENTS: the fix that starts the NTP plugin printed in the middle of the
// text, and the failing command itself named as the fix on the last line.
func TestNTPReadRefusalKeepsTheCausesFix(t *testing.T) {
	stopped := errors.New("plugin process not running")
	forward := opererr.Wrap(stopped, `the command "show system ntp" was not run`, "only the running plugin answers it",
		"ze request plugin restart ntp")
	for _, tc := range []struct {
		name     string
		cause    error
		fix      string
		sentinel bool
	}{
		{"native operator error", forward, "ze request plugin restart ntp", true},
		{"operator error as text", fmt.Errorf("worker status %q: %s", "error", forward.Error()), "ze request plugin restart ntp", false},
		{"plain error", errors.New("the NTP worker returned no response"), "ze show system ntp", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal := ntpCommandReadRefusal(commandNTPStatus, tc.cause)
			require.Equal(t, commandNTPStatus+" cannot read NTP state", refusal.Problem())
			require.Equal(t, tc.fix, refusal.Fix())
			text := refusal.Error()
			require.Equal(t, 1, strings.Count(text, "fix: "), "one fix in:\n%s", text)
			require.Contains(t, text, "ze show system ntp", "the reader learns how to read the state again")
			if tc.sentinel {
				require.ErrorIs(t, refusal, stopped)
			}
		})
	}
	// The command to run after the fix is the one that was refused.
	require.Contains(t, ntpCommandReadRefusal(commandNTPPeers, forward).Why(), "then run ze show system ntp peers again")
	require.Contains(t, ntpReadRefusal(forward).Why(), "then run ze show system date again")
}
