// Design: docs/architecture/wire/attributes.md -- multi-segment AS_PATH text parsing with AS_SET.
// Related: text.go -- ParseASPathText, ParseASPathTextWithSets, ParseASPathArgsWithSets, ContainsASSet.
// Related: aspath.go -- ASPath, ASPathSegment, WriteTo, ParseASPath.

package attribute

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

// TestParseASPathTextRefusesASSet proves that the default ParseASPathText
// parser keeps refusing parenthesized AS_SET forms so non-bridge callers
// preserve RFC 9774 Section 3 behavior.
//
// VALIDATES: ParseASPathText returns an error for "( 3 4 )", "65001 ( 65002 65003 )",
// bracketed set lists, and compact set tokens.
// PREVENTS: accidental opening of AS_SET origination to callers that do not
// hold the ExaBGP bridge grant.
func TestParseASPathTextRefusesASSet(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "bare_set", args: []string{"(", "3", "4", ")"}},
		{name: "compact_set", args: []string{"(3", "4)"}},
		{name: "seq_then_set_bracketed", args: []string{"[", "65001", "(", "65002", "65003", ")", "]"}},
		{name: "set_only_bracketed", args: []string{"[", "(", "3", "4", ")", "]"}},
		{name: "compact_seq_and_set_bracketed", args: []string{"[65001", "(65002", "65003)]"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := ParseASPathText(tc.args)
			if err == nil {
				t.Fatalf("ParseASPathText(%v) = %v, want error", tc.args, got)
			}
		})
	}
}

// TestParseASPathTextWithSets proves that ParseASPathTextWithSets parses flat
// sequences and parenthesized AS_SET segments in order and that WriteTo
// preserves segment type 1 (AS_SET) and type 2 (AS_SEQUENCE) on the wire.
//
// VALIDATES: "( 3 4 )", "(3 4)", "65001 ( 65002 65003 )",
// "65001 (65002 65003) 65004", bracketed equivalents, dotted ASNs, empty paths,
// and exact 4-byte wire bytes emitted by WriteTo and decoded by ParseASPath.
// PREVENTS: flattening AS_SET segments into AS_SEQUENCE or losing segment order.
func TestParseASPathTextWithSets(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		wantSegs  []ASPathSegment
		wantHasAS bool
		wantWire4 []byte
	}{
		{
			name:  "flat_sequence",
			input: "65001 65002",
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001, 65002}},
			},
			wantHasAS: false,
			wantWire4: []byte{
				0x02, 0x02,
				0x00, 0x00, 0xfd, 0xe9,
				0x00, 0x00, 0xfd, 0xea,
			},
		},
		{
			name:  "spaced_set_only",
			input: "( 3 4 )",
			wantSegs: []ASPathSegment{
				{Type: ASSet, ASNs: []uint32{3, 4}},
			},
			wantHasAS: true,
			wantWire4: []byte{
				0x01, 0x02,
				0x00, 0x00, 0x00, 0x03,
				0x00, 0x00, 0x00, 0x04,
			},
		},
		{
			name:  "compact_set_only",
			input: "(3 4)",
			wantSegs: []ASPathSegment{
				{Type: ASSet, ASNs: []uint32{3, 4}},
			},
			wantHasAS: true,
			wantWire4: []byte{
				0x01, 0x02,
				0x00, 0x00, 0x00, 0x03,
				0x00, 0x00, 0x00, 0x04,
			},
		},
		{
			name:  "sequence_then_set",
			input: "65001 ( 65002 65003 )",
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001}},
				{Type: ASSet, ASNs: []uint32{65002, 65003}},
			},
			wantHasAS: true,
			wantWire4: []byte{
				0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9,
				0x01, 0x02, 0x00, 0x00, 0xfd, 0xea, 0x00, 0x00, 0xfd, 0xeb,
			},
		},
		{
			name:  "sequence_set_sequence",
			input: "65001 (65002 65003) 65004",
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001}},
				{Type: ASSet, ASNs: []uint32{65002, 65003}},
				{Type: ASSequence, ASNs: []uint32{65004}},
			},
			wantHasAS: true,
			wantWire4: []byte{
				0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9,
				0x01, 0x02, 0x00, 0x00, 0xfd, 0xea, 0x00, 0x00, 0xfd, 0xeb,
				0x02, 0x01, 0x00, 0x00, 0xfd, 0xec,
			},
		},
		{
			name:  "bracketed_sequence_and_set",
			input: "[ 65001 ( 65002 65003 ) ]",
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001}},
				{Type: ASSet, ASNs: []uint32{65002, 65003}},
			},
			wantHasAS: true,
		},
		{
			name:  "bracketed_set_only",
			input: "[ ( 3 4 ) ]",
			wantSegs: []ASPathSegment{
				{Type: ASSet, ASNs: []uint32{3, 4}},
			},
			wantHasAS: true,
		},
		{
			name:  "two_consecutive_sets",
			input: "( 65001 65002 ) ( 65003 65004 )",
			wantSegs: []ASPathSegment{
				{Type: ASSet, ASNs: []uint32{65001, 65002}},
				{Type: ASSet, ASNs: []uint32{65003, 65004}},
			},
			wantHasAS: true,
		},
		{
			name:  "dotted_asns_in_sequence_and_set",
			input: "1.10 ( 0.65002 65003 )",
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65546}},
				{Type: ASSet, ASNs: []uint32{65002, 65003}},
			},
			wantHasAS: true,
		},
		{
			name:      "empty_string",
			input:     "",
			wantSegs:  nil,
			wantHasAS: false,
		},
		{
			name:      "empty_brackets",
			input:     "[ ]",
			wantSegs:  nil,
			wantHasAS: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseASPathTextWithSets(tc.input)
			if err != nil {
				t.Fatalf("ParseASPathTextWithSets(%q): unexpected error %v", tc.input, err)
			}
			assertEqualASPathSegments(t, tc.input, got.Segments, tc.wantSegs)
			if ContainsASSet(got) != tc.wantHasAS {
				t.Errorf("ContainsASSet(%q) = %v, want %v", tc.input, ContainsASSet(got), tc.wantHasAS)
			}

			buf := make([]byte, got.Len())
			written := got.WriteTo(buf, 0)
			if written != len(buf) {
				t.Fatalf("WriteTo(%q) wrote %d bytes, want %d", tc.input, written, len(buf))
			}
			if tc.wantWire4 != nil && !bytes.Equal(buf, tc.wantWire4) {
				t.Errorf("WriteTo(%q) = %x, want %x", tc.input, buf, tc.wantWire4)
			}

			decoded, err := ParseASPath(buf, true)
			if err != nil {
				t.Fatalf("ParseASPath round-trip(%q): %v", tc.input, err)
			}
			assertEqualASPathSegments(t, tc.input+" round-trip", decoded.Segments, tc.wantSegs)
		})
	}
}

// TestParseASPathTextWithSetsRejectsMalformed verifies that malformed set or
// bracket syntax and invalid ASNs are refused with specific errors.
//
// VALIDATES: empty sets, unclosed "(", unexpected ")", nested "(", unclosed "[",
// unexpected brackets, and invalid ASNs all return errors.
// PREVENTS: encoding malformed or empty RFC 4271 AS_SET segments onto the wire.
func TestParseASPathTextWithSetsRejectsMalformed(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "empty_set_compact", input: "()", wantErr: errEmptyASSet},
		{name: "empty_set_spaced", input: "( )", wantErr: errEmptyASSet},
		{name: "empty_set_after_seq", input: "65001 ( )", wantErr: errEmptyASSet},
		{name: "unclosed_set", input: "( 65001", wantErr: errUnclosedASSet},
		{name: "unclosed_set_after_seq", input: "65001 ( 65002 65003", wantErr: errUnclosedASSet},
		{name: "unexpected_close_paren", input: "65001 )", wantErr: errUnexpectedASSetClose},
		{name: "extra_close_paren", input: "( 65001 ) )", wantErr: errUnexpectedASSetClose},
		{name: "nested_set", input: "( 65001 ( 65002 ) )", wantErr: errNestedASSet},
		{name: "unclosed_bracket", input: "[ 65001", wantErr: errUnclosedASPathList},
		{name: "unexpected_close_bracket", input: "65001 ]"},
		{name: "nested_brackets", input: "[ [ 65001 ] ]"},
		{name: "brackets_inside_set", input: "( [ 65001 ] )"},
		{name: "non_numeric_asn_in_set", input: "( foo )"},
		{name: "overflow_asn_in_set", input: "65001 ( 4294967296 )"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseASPathTextWithSets(tc.input)
			if err == nil {
				t.Fatalf("ParseASPathTextWithSets(%q) = %+v, want error", tc.input, got)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseASPathTextWithSets(%q) error = %v, want %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

// TestParseASPathArgsWithSets verifies token consumption boundaries when
// parsing `as-path` arguments embedded in a longer `update text` command.
//
// VALIDATES: bracketed lists with sets, top-level parenthesized sets, single
// bare ASNs, and empty lists each consume only their own arguments without
// swallowing subsequent command keywords, and malformed boundaries fail.
// PREVENTS: update text losing the `nlri` section after an AS_SET value.
func TestParseASPathArgsWithSets(t *testing.T) {
	good := []struct {
		name         string
		args         []string
		wantConsumed int
		wantSegs     []ASPathSegment
	}{
		{
			name:         "bracketed_seq_and_set",
			args:         []string{"[", "65001", "(", "65002", "65003", ")", "]", "nlri", "add"},
			wantConsumed: 7,
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001}},
				{Type: ASSet, ASNs: []uint32{65002, 65003}},
			},
		},
		{
			name:         "compact_bracketed_seq_and_set",
			args:         []string{"[65001", "(65002", "65003)]", "nlri"},
			wantConsumed: 3,
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001}},
				{Type: ASSet, ASNs: []uint32{65002, 65003}},
			},
		},
		{
			name:         "top_level_set",
			args:         []string{"(", "3", "4", ")", "nlri"},
			wantConsumed: 4,
			wantSegs: []ASPathSegment{
				{Type: ASSet, ASNs: []uint32{3, 4}},
			},
		},
		{
			name:         "compact_top_level_set",
			args:         []string{"(3", "4)", "nlri"},
			wantConsumed: 2,
			wantSegs: []ASPathSegment{
				{Type: ASSet, ASNs: []uint32{3, 4}},
			},
		},
		{
			name:         "single_bare_asn",
			args:         []string{"65001", "nlri"},
			wantConsumed: 1,
			wantSegs: []ASPathSegment{
				{Type: ASSequence, ASNs: []uint32{65001}},
			},
		},
		{
			name:         "empty_brackets",
			args:         []string{"[]", "nlri"},
			wantConsumed: 1,
			wantSegs:     nil,
		},
	}

	for _, tc := range good {
		t.Run(tc.name, func(t *testing.T) {
			got, consumed, err := ParseASPathArgsWithSets(tc.args)
			if err != nil {
				t.Fatalf("ParseASPathArgsWithSets(%v): unexpected error %v", tc.args, err)
			}
			if consumed != tc.wantConsumed {
				t.Errorf("ParseASPathArgsWithSets(%v) consumed %d, want %d", tc.args, consumed, tc.wantConsumed)
			}
			assertEqualASPathSegments(t, tc.name, got.Segments, tc.wantSegs)
		})
	}

	bad := []struct {
		name    string
		args    []string
		wantErr error
	}{
		{name: "empty_args", args: nil, wantErr: errMissingAsPathValue},
		{name: "unclosed_bracket", args: []string{"[", "65001"}, wantErr: errUnclosedASPathList},
		{name: "unclosed_set", args: []string{"(", "3", "4"}, wantErr: errUnclosedASSet},
		{name: "trailing_after_close_bracket", args: []string{"[65001]extra"}, wantErr: errTrailingASPathToken},
		{name: "trailing_after_close_paren", args: []string{"(3", "4)extra"}, wantErr: errTrailingASPathToken},
	}

	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := ParseASPathArgsWithSets(tc.args)
			if err == nil {
				t.Fatalf("ParseASPathArgsWithSets(%v) = %+v, want error", tc.args, got)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseASPathArgsWithSets(%v) error = %v, want %v", tc.args, err, tc.wantErr)
			}
		})
	}
}

// TestContainsASSet verifies detection of AS_SET and AS_CONFED_SET segments
// across nil, empty, sequence-only, and set-bearing ASPath values.
//
// VALIDATES: ContainsASSet answers true for ASSet and ASConfedSet and false
// for nil, empty, ASSequence, and ASConfedSequence.
// PREVENTS: RFC 9774 guards missing AS_SET or AS_CONFED_SET or panicking on nil.
func TestContainsASSet(t *testing.T) {
	if ContainsASSet(nil) {
		t.Error("ContainsASSet(nil) = true, want false")
	}
	if ContainsASSet(&ASPath{}) {
		t.Error("ContainsASSet(empty) = true, want false")
	}
	seqOnly := &ASPath{Segments: []ASPathSegment{
		{Type: ASSequence, ASNs: []uint32{65001}},
		{Type: ASConfedSequence, ASNs: []uint32{65002}},
	}}
	if ContainsASSet(seqOnly) {
		t.Error("ContainsASSet(sequence-only) = true, want false")
	}
	withSet := &ASPath{Segments: []ASPathSegment{
		{Type: ASSequence, ASNs: []uint32{65001}},
		{Type: ASSet, ASNs: []uint32{65002}},
	}}
	if !ContainsASSet(withSet) {
		t.Error("ContainsASSet(ASSet) = false, want true")
	}
	withConfedSet := &ASPath{Segments: []ASPathSegment{
		{Type: ASConfedSet, ASNs: []uint32{65003}},
	}}
	if !ContainsASSet(withConfedSet) {
		t.Error("ContainsASSet(ASConfedSet) = false, want true")
	}
}

func assertEqualASPathSegments(t *testing.T, label string, got, want []ASPathSegment) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d segments (%+v), want %d (%+v)", label, len(got), got, len(want), want)
	}
	for i := range want {
		if got[i].Type != want[i].Type {
			t.Errorf("%s: segment[%d].Type = %d, want %d", label, i, got[i].Type, want[i].Type)
		}
		if !slices.Equal(got[i].ASNs, want[i].ASNs) {
			t.Errorf("%s: segment[%d].ASNs = %v, want %v", label, i, got[i].ASNs, want[i].ASNs)
		}
	}
}
