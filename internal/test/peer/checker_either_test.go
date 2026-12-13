// Design: docs/architecture/testing/ci-format.md — BGP Wire Expectations
// Related: checker.go — peer expectations and sequence boundaries

package peer

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The VPN inventory fixture loses its source with two distinct routes left.
const (
	eitherMarker = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF"
	eitherHeader = eitherMarker + "00370200000020800F1D000180"
	eitherFirst  = "608000000000FDE8000000010B"
	eitherSecond = "608000000000FDE8000000020A"
	eitherAB     = eitherHeader + eitherFirst + eitherSecond
	eitherBA     = eitherHeader + eitherSecond + eitherFirst
	eitherPrefix = "expect=bgp:conn=1:seq=1:either-hex="
	eitherRule   = eitherPrefix + eitherAB + "," + eitherBA
)

// VALIDATES: the peer consumes one slot for either complete frame from stdin.
// PREVENTS: accepting a second withdrawal or leaving the other order pending.
func TestEitherHexPeerBlock(t *testing.T) {
	for _, frame := range []string{eitherAB, eitherBA} {
		rules, _, err := ParseExpect(strings.NewReader(strings.ToLower(eitherRule)))
		require.NoError(t, err)
		c, err := newChecker(rules)
		require.NoError(t, err)
		require.True(t, c.Init())
		require.True(t, c.Expected(mkFrame(t, frame)))
		require.True(t, c.Completed())
		require.False(t, c.Expected(mkFrame(t, frame)))
	}
}

// VALIDATES: a peer stdin line holds two full extended UPDATEs in hex.
// PREVENTS: the scanner refusing a legal pair before the checker sees it.
func TestEitherHexExtendedFrames(t *testing.T) {
	const header = eitherMarker + "FFFF02FFE8"
	// Each /24 withdrawal takes four bytes. Leave the first one distinct.
	tail := strings.Repeat("180A0001", 0xffe8/4-1) + "0000"
	first := header + "180A0002" + tail
	second := header + "180A0003" + tail
	rules, _, err := ParseExpect(strings.NewReader(eitherPrefix + first + "," + second + "\n"))
	require.NoError(t, err)
	c, err := newChecker(rules)
	require.NoError(t, err)
	require.True(t, c.Init())
	require.True(t, c.Expected(mkFrame(t, second)))
}

// VALIDATES: the entire UPDATE must match, including its header and attributes.
// PREVENTS: accepting the two route bytes in a different or longer message.
func TestEitherHexRequiresExactFrame(t *testing.T) {
	for name, frame := range map[string]string{
		"marker":    "00" + eitherBA[2:],
		"flags":     strings.Replace(eitherAB, "800F1D", "C00F1D", 1),
		"family":    strings.Replace(eitherBA, "1D0001", "1D0002", 1),
		"missing":   eitherMarker + "002A0200000013800F10000180" + eitherFirst,
		"duplicate": eitherHeader + eitherSecond + eitherSecond,
		"extra":     eitherMarker + "0044020000002D800F2A000180" + eitherFirst + eitherSecond + eitherFirst,
	} {
		t.Run(name, func(t *testing.T) {
			c, err := newChecker([]string{eitherRule})
			require.NoError(t, err)
			require.True(t, c.Init())
			require.False(t, c.Expected(mkFrame(t, frame)))
			require.False(t, c.Completed())
		})
	}
}

// VALIDATES: a mismatch identifies both choices and the actual frame.
// PREVENTS: decoding a comma-separated pair as one invalid message.
func TestEitherHexMismatch(t *testing.T) {
	c, err := newChecker([]string{eitherRule})
	require.NoError(t, err)
	require.True(t, c.Init())
	require.False(t, c.Expected(mkFrame(t, orderWithdrawHex)))
	want, got := c.lastMismatch()
	report := mismatchDiff(want, got)
	for _, frame := range []string{eitherAB, eitherBA, orderWithdrawHex} {
		require.Contains(t, report, frame)
	}
}

// VALIDATES: lookahead notices an early marker but leaves its slot pending.
// PREVENTS: consuming a later sequence or advancing to the next connection early.
func TestEitherHexSequence(t *testing.T) {
	c, err := newChecker([]string{
		"expect=bgp:conn=1:seq=1:hex=" + orderAnnounceHex,
		"expect=bgp:conn=1:seq=2:either-hex=" + orderWithdrawHex + "," + orderEORHex,
		"expect=bgp:conn=2:seq=1:hex=" + orderWithdrawHex,
	})
	require.NoError(t, err)
	require.True(t, c.Init())
	eor := mkFrame(t, orderEORHex)
	matched, silent := c.expectedOrKeepalive(eor)
	require.False(t, matched)
	require.True(t, silent)
	require.Contains(t, c.takeMisorderNote(), orderEORHex)
	require.True(t, c.Expected(mkFrame(t, orderAnnounceHex)))
	require.False(t, c.sequenceEnded())
	require.True(t, c.Expected(eor))
	require.True(t, c.sequenceEnded())
	require.False(t, c.Completed())
	require.True(t, c.Expected(mkFrame(t, orderWithdrawHex)))
	require.True(t, c.Completed())
}

// VALIDATES: each alternative is a complete frame and the rule has one matcher.
// PREVENTS: ignoring malformed input when the other alternative is valid.
func TestEitherHexRefusesInvalidRules(t *testing.T) {
	for _, line := range []string{
		eitherPrefix,
		eitherPrefix + eitherAB,
		eitherPrefix + eitherAB + ",",
		eitherPrefix + "," + eitherAB,
		eitherRule + "," + orderWithdrawHex,
		eitherPrefix + eitherAB + "," + strings.ToLower(eitherAB),
		eitherRule + "0",
		eitherPrefix + "GG" + eitherAB[2:] + "," + eitherBA,
		eitherPrefix + eitherAB + "," + eitherBA[32:],
		eitherPrefix + "00" + eitherAB[2:] + "," + eitherBA,
		eitherPrefix + eitherMarker + "," + eitherBA,
		eitherRule + "00",
		eitherRule + ":",
		strings.Replace(eitherRule, ":either-hex=", "::either-hex=", 1),
		eitherRule + ":either-hex=" + eitherAB + "," + eitherBA,
		eitherRule + ":conn=2",
		eitherRule + ":seq=2",
		eitherRule + ":withdrawn=" + eitherFirst,
		"expect=bgp:either-hex=" + eitherAB + "," + eitherBA + ":conn=1:seq=1",
		strings.Replace(eitherRule, ":conn=", "::conn=", 1),
		strings.Replace(eitherRule, ":conn=", ":conn=1:conn=", 1),
		strings.Replace(eitherRule, ":seq=", ":seq=1:seq=", 1),
		strings.Replace(eitherRule, ":seq=", ":prefix=FF:seq=", 1),
		strings.Replace(eitherRule, ":seq=", ":hex="+eitherAB+":seq=", 1),
	} {
		_, err := newChecker([]string{line})
		require.ErrorContains(t, err, "either-hex", line)
	}
}
