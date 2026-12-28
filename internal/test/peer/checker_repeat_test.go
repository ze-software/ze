// Design: docs/architecture/testing/ci-format.md -- option=repeats
// Related: checker_repeat.go -- what counts as a repeat

package peer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	repeatAnnounce  = "0000" + "0004" + "40010100" + "180A0100"
	repeatChanged   = "0000" + "0004" + "40010101" + "180A0100"
	repeatWithdraw  = "0004" + "180A0100" + "0000"
	repeatTwoRoutes = "0008" + "180A0100" + "180A0200" + "0000"
)

// TestRepeatsAcceptsOnlyAnUnchangedRoute checks which message a peer with
// option=repeats takes beyond its expectations.
//
// VALIDATES: an UPDATE identical to the last one matched for its route is a
// repeat, once or several times.
// PREVENTS: the option hiding a route that changed, a withdrawn route that came
// back, or anything at all in a fixture that did not ask for it.
func TestRepeatsAcceptsOnlyAnUnchangedRoute(t *testing.T) {
	for _, tc := range []struct {
		name    string
		option  bool
		matched []string
		next    string
		want    bool
	}{
		{"identical announcement", true, []string{repeatAnnounce}, repeatAnnounce, true},
		{"identical withdrawal", true, []string{repeatAnnounce, repeatWithdraw}, repeatWithdraw, true},
		{"without the option", false, []string{repeatAnnounce}, repeatAnnounce, false},
		{"other attributes", true, []string{repeatAnnounce}, repeatChanged, false},
		{"withdrawn, then back", true, []string{repeatAnnounce, repeatWithdraw}, repeatAnnounce, false},
		{"never matched", true, []string{repeatAnnounce}, "0004" + "180A0200" + "0000", false},
		{"after an UPDATE of several routes", true, []string{repeatAnnounce, repeatTwoRoutes}, repeatAnnounce, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Checker{repeats: tc.option}
			for _, body := range tc.matched {
				c.mu.Lock()
				c.holdLocked(mkTestUpdate(t, body))
				c.mu.Unlock()
			}
			next := mkTestUpdate(t, tc.next)
			require.Equal(t, tc.want, c.repeatsHeld(next))
			require.Equal(t, tc.want, c.repeatsHeld(next), "a repeat consumes nothing")
		})
	}
}

// TestRepeatsHoldsWhatTheExpectationsMatched drives the same path as the peer:
// a matched message is held, and an unmatched one is not.
//
// VALIDATES: expectedOrKeepalive records the messages it matches.
// PREVENTS: a peer whose option is read and changes nothing.
func TestRepeatsHoldsWhatTheExpectationsMatched(t *testing.T) {
	c, err := newChecker([]string{
		"expect=bgp:conn=1:seq=1:announced=180A0100",
		"expect=bgp:conn=1:seq=2:withdrawn=180A0100",
	})
	require.NoError(t, err)
	c.repeats = true
	require.True(t, c.Init())
	announce := mkTestUpdate(t, repeatAnnounce)
	matched, _ := c.expectedOrKeepalive(announce)
	require.True(t, matched)
	matched, silent := c.expectedOrKeepalive(announce)
	require.False(t, matched)
	require.False(t, silent)
	require.True(t, c.repeatsHeld(announce))
	matched, _ = c.expectedOrKeepalive(mkTestUpdate(t, repeatChanged))
	require.False(t, matched)
	require.False(t, c.repeatsHeld(mkTestUpdate(t, repeatChanged)))
}

// TestRepeatsOptionReachesTheChecker checks the option from its line to the
// checker, and the one combination the peer cannot serve.
//
// PREVENTS: a mistyped value read as absent, and routes of one connection judged
// against those of another.
func TestRepeatsOptionReachesTheChecker(t *testing.T) {
	config := &Config{Mode: ModeCheck}
	require.Error(t, parsePeerOptionRepeats(config, map[string]string{keyValue: "yes"}))
	require.False(t, config.Repeats)
	require.NoError(t, parsePeerOptionRepeats(config, map[string]string{keyValue: optTrue}))
	p, err := New(config)
	require.NoError(t, err)
	require.True(t, p.checker.repeats)
	config.ConnMap = "router-id"
	_, err = New(config)
	require.ErrorContains(t, err, "option=repeats cannot be combined with conn_map")
}
