// Detail: register_rib_value_kinds.go — the RIB value kinds of `| limit` keys

package plugin

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// TestExactPrefixKindAcceptsWhatTheRIBAccepted pins the exact-prefix kind to
// the values the RIB's `| limit exact` accepted and refused before the
// dispatcher judged them (parseExactPrefix, bgp/plugins/rib, before this
// change), so moving the judgment widened and narrowed nothing (AC-13).
//
// VALIDATES: a masked IPv4 or IPv6 prefix is accepted; a bare address, a
// zone, host bits, a mask past the address length and text are refused.
// PREVENTS: the kind masking `10.0.0.1/8` into a prefix the operator did not
// write, or accepting a bare address the RIB read as nothing.
func TestExactPrefixKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, ValueKindExactPrefix, []kindCase{
		{"10.0.0.0/8", "10.0.0.0/8", command.ValueAccepted},
		{"2001:db8::/32", "2001:db8::/32", command.ValueAccepted},
		{"2001:DB8::/32", "2001:db8::/32", command.ValueAccepted},
		{"192.0.0.0/2", "192.0.0.0/2", command.ValueAccepted},
		{"::/0", "::/0", command.ValueAccepted},
		{"10.1.2.3", "", command.ValueMalformed},
		{"2001:db8::1", "", command.ValueMalformed},
		{"not-a-prefix", "", command.ValueMalformed},
		{"10.0.0.0/33", "", command.ValueMalformed},
		{"2001:db8:::/32", "", command.ValueMalformed},
		{"fe80::%eth0/64", "", command.ValueMalformed},
		{"fe80::1%eth0", "", command.ValueMalformed},
		{"10.0.0.1/8", "", command.ValueMalformed},
		{"2001:db8::1/32", "", command.ValueMalformed},
		{"-1", "", command.ValueMalformed},
	})
}

// TestRIBPathPatternKindAcceptsWhatTheRIBAccepted pins rib-path-pattern to
// the grammar the RIB's `| limit path` read (aspathmatch.ParsePattern).
//
// VALIDATES: plain, asdot, anchored and spaced runs are accepted as typed; a
// word that is no AS number and a misplaced $ are refused.
// PREVENTS: the dispatcher accepting a pattern the RIB then matches with
// nothing, which reads as "no route has that path".
func TestRIBPathPatternKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, ValueKindRIBPathPattern, []kindCase{
		{"64501", "64501", command.ValueAccepted},
		{"64501,64502", "64501,64502", command.ValueAccepted},
		{"^64501,64502$", "^64501,64502$", command.ValueAccepted},
		{"1.11", "1.11", command.ValueAccepted},
		{" 64501 , 64502", " 64501 , 64502", command.ValueAccepted},
		{"abc", "", command.ValueMalformed},
		{"64501$,64502", "", command.ValueMalformed},
		{"64501 $", "", command.ValueMalformed},
		{"$", "", command.ValueMalformed},
		{"peer$", "", command.ValueMalformed},
	})
}

// TestASPathRegexpKindAcceptsWhatTheRIBAccepted pins as-path-regexp to the
// dialect the RIB's `| limit regexp` compiled, with its 512-byte bound.
//
// VALIDATES: RE2 with the underscore shorthand is accepted as typed, up to
// 512 bytes; bad syntax and a 513-byte value are refused.
// PREVENTS: an unbounded expression reaching the RIB's compiler.
func TestASPathRegexpKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, ValueKindASPathRegexp, []kindCase{
		{"_64501_", "_64501_", command.ValueAccepted},
		{"^64501 [0-9]+$", "^64501 [0-9]+$", command.ValueAccepted},
		{strings.Repeat("1", 512), strings.Repeat("1", 512), command.ValueAccepted},
		{strings.Repeat("1", 513), "", command.ValueMalformed},
		{"[", "", command.ValueMalformed},
		{"(", "", command.ValueMalformed},
	})
}

// TestRoutePrefixTextKindAcceptsWhatTheRIBAccepted pins route-prefix-text to
// the values the RIB's `| limit prefix` matched against before the dispatcher
// judged them: newPrefixFilter (bgp/plugins/rib) kept the routes whose prefix
// text began with the value, and judged no word (AC-13).
//
// VALIDATES: a whole prefix, a prefix with host bits, partial leading text and
// a word that begins no prefix are all accepted as typed, never masked; an
// empty value, a space, a control character and a value past 255 bytes are
// refused.
// PREVENTS: the kind narrowing the documented text filter to whole IP
// prefixes (`show bgp rib 10.0.` refused), or masking `10.0.0.1/8` into a
// prefix the operator did not write.
func TestRoutePrefixTextKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, ValueKindRoutePrefixText, []kindCase{
		{"10.0.0.0/8", "10.0.0.0/8", command.ValueAccepted},
		{"10.0.", "10.0.", command.ValueAccepted},
		{"10.0.0.1/8", "10.0.0.1/8", command.ValueAccepted},
		{"2001:db8:", "2001:db8:", command.ValueAccepted},
		{"foo", "foo", command.ValueAccepted},
		{strings.Repeat("1", 255), strings.Repeat("1", 255), command.ValueAccepted},
		{"", "", command.ValueMalformed},
		{strings.Repeat("1", 256), "", command.ValueMalformed},
		{"10.0. 10.1.", "", command.ValueMalformed},
		{"10.0.\x01", "", command.ValueMalformed},
	})
}

// TestCommunityKindAcceptsWhatTheRIBAccepted pins community to the text the
// RIB's `| limit community` read (attribute.ParseCommunity).
//
// VALIDATES: ASN:value, a 32-bit integer, hex and a well-known name are
// accepted as typed; a half past 65535 and text are refused.
// PREVENTS: the kind refusing a spelling the RIB matched, or the reverse.
func TestCommunityKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, ValueKindCommunity, []kindCase{
		{"65000:100", "65000:100", command.ValueAccepted},
		{"4259840100", "4259840100", command.ValueAccepted},
		{"0x0000ff01", "0x0000ff01", command.ValueAccepted},
		{"no-export", "no-export", command.ValueAccepted},
		{"65536:7", "", command.ValueMalformed},
		{"1:2:3", "", command.ValueMalformed},
		{"not-a-community", "", command.ValueMalformed},
		{"0xzz", "", command.ValueMalformed},
	})
}
