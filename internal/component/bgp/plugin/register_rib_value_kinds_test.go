// Detail: register_rib_value_kinds.go — the RIB value kinds of `| limit` keys

package plugin

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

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
