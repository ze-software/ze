// Design: docs/architecture/api/commands.md -- the dispatcher judges the words after a command
// Related: register.go -- the default selector and the typed `| limit peer` of show capture

package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"

	// The capture command model: the dispatcher reads the protocol and
	// tunnel-id leaves of show capture from it.
	_ "github.com/ze-software/ze/internal/plugins/diag/yang"
)

// captureLeftoverWhy is the why the dispatcher gives every word show capture
// leaves after its protocol and tunnel-id leaves and does not take
// (leftoverRefusal in internal/component/command/tail_judgment.go).
const captureLeftoverWhy = "show capture declares no argument, view or retired spelling that takes them"

// captureSelectorFix is the fix the dispatcher gives a leftover word after
// `show capture l2tp 5`: the command with the protocol and tunnel-id leaves
// its grammar took, in pipe form with the example of the ip-address kind the
// default key declares, so the fix runs when pasted and keeps the capture the
// operator narrowed (leftoverRefusal, writeLimitUsage).
const captureSelectorFix = "show capture l2tp 5 | limit peer 192.0.2.1"

// assertFixRuns asserts the fix of refusal is a line the dispatcher runs as
// typed: judged with no refusal and no rewrite.
func assertFixRuns(t *testing.T, refusal *opererr.Error) {
	t.Helper()
	canonical, err := command.CanonicalLine(refusal.Fix())
	require.NoError(t, err, "the fix %q must run as typed", refusal.Fix())
	assert.Equal(t, refusal.Fix(), canonical)
}

// recordCapturePath records show capture as the dispatcher does when it
// registers the command, so command.CanonicalLine knows it.
func recordCapturePath(t *testing.T) {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(cmdShowCapture))
}

// captureRefusal runs line through the dispatcher's judgment and answers the
// operator error it refused the line with.
func captureRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	canonical, err := command.CanonicalLine(line)
	require.Error(t, err, "%q answered %q, want a refusal", line, canonical)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "%q refused with %T, want *opererr.Error", line, err)
	return refusal
}

// TestCaptureTailIsJudgedByTheDispatcher proves the words typed after show
// capture are judged from the declarations register.go makes and the model's
// leaves: the protocol and tunnel-id leaves take the first two words, one word
// left after them is the peer address and becomes `| limit peer` (AC-9), the
// ip-address kind of that key refuses a word that is no address, on the
// default-selector route and on the typed pipe route (AC-13), and two leftover
// words are refused.
//
// VALIDATES: the default peer selector of show capture, the kind its `| limit
// peer` key declares, and that the command's own leaves are filled before the
// default selector runs.
// PREVENTS: a peer name being accepted as a capture filter and answering
// every peer's messages, because the capture rings drop a filter that does
// not parse as an address.
func TestCaptureTailIsJudgedByTheDispatcher(t *testing.T) {
	recordCapturePath(t)

	ipAddress, registered := command.LookupValueKind(command.ValueKindIPAddress)
	require.True(t, registered, "the ip-address kind is registered by the command package")

	t.Run("one address after the leaves is the peer", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{"show capture l2tp 5 192.0.2.1", "show capture l2tp 5 | limit peer 192.0.2.1"},
			{"show capture protocol l2tp tunnel-id 5 192.0.2.1", "show capture protocol l2tp tunnel-id 5 | limit peer 192.0.2.1"},
			{"show capture bgp 5 2001:DB8::1", "show capture bgp 5 | limit peer 2001:db8::1"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})

	t.Run("the leaves alone stay arguments", func(t *testing.T) {
		for _, line := range []string{
			"show capture l2tp 5",
			"show capture protocol bgp",
			"show capture | limit peer 192.0.2.1",
		} {
			canonical, err := command.CanonicalLine(line)
			require.NoError(t, err, "%q", line)
			assert.Equal(t, line, canonical, "%q: nothing may be rewritten", line)
		}
	})

	t.Run("a word that is no address is refused by the kind", func(t *testing.T) {
		refusal := captureRefusal(t, "show capture l2tp 5 edge1")
		assert.Equal(t, `"show capture l2tp 5 edge1" holds the word edge1, which show capture does not take`, refusal.Problem(),
			"the problem quotes the line as typed, the words the leaves took included")
		assert.Equal(t, captureLeftoverWhy+"; "+command.KindWhy(ipAddress), refusal.Why(),
			"the why names what the peer key's kind expected")
		assert.Equal(t, captureSelectorFix, refusal.Fix())
		assertFixRuns(t, refusal)
	})

	t.Run("a typed peer that is no address is refused with a pasteable fix", func(t *testing.T) {
		refusal := captureRefusal(t, "show capture | limit peer edge1")
		assert.Equal(t, "invalid IP address in | limit peer", refusal.Problem())
		assert.Equal(t, command.KindWhy(ipAddress), refusal.Why())
		assert.Equal(t, "show capture | limit peer 192.0.2.1", refusal.Fix())
		assertFixRuns(t, refusal)
	})

	t.Run("two words after the leaves are refused", func(t *testing.T) {
		refusal := captureRefusal(t, "show capture l2tp 5 192.0.2.1 192.0.2.2")
		assert.Equal(t, `"show capture l2tp 5 192.0.2.1 192.0.2.2" holds the words 192.0.2.1 192.0.2.2, which show capture does not take`, refusal.Problem(),
			"the problem quotes the line as typed, the words the leaves took included")
		assert.Equal(t, captureLeftoverWhy+"; one word after it is the value of its default selector, never two or more",
			refusal.Why())
		assert.Equal(t, captureSelectorFix, refusal.Fix())
		assertFixRuns(t, refusal)
	})
}
