// Design: docs/architecture/mpls/mpls-kernel.md -- the one label validation every label writer applies
package mplsfib

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func stackOf(depth int) []uint32 {
	labels := make([]uint32, depth)
	for i := range labels {
		labels[i] = uint32(i + 100)
	}
	return labels
}

// TestValidateOutLabels pins the outgoing-stack rule every label writer
// shares. The cases are the ones fib-kernel's own copy carried
// (TestMPLSLabelValidation, TestMPLSLabelValidationBoundary), moved here
// with that copy.
//
// VALIDATES: AC-23 -- one validator: an empty stack, a stack deeper than
// MaxLabelStack and a label above 2^20-1 are refused; 0, MaxLabel and a
// stack of exactly MaxLabelStack pass.
func TestValidateOutLabels(t *testing.T) {
	cases := []struct {
		name    string
		labels  []uint32
		wantErr string
		wantIs  error
	}{
		{name: "valid single label", labels: []uint32{100}},
		{name: "valid label stack", labels: []uint32{100, 200, 300}},
		{name: "label 0 valid", labels: []uint32{0}},
		{name: "label max valid", labels: []uint32{MaxLabel}},
		{name: "stack depth 16 valid", labels: stackOf(16)},
		{name: "empty stack", labels: []uint32{}, wantIs: ErrEmptyLabelStack},
		{name: "nil stack", labels: nil, wantIs: ErrEmptyLabelStack},
		{name: "label max+1", labels: []uint32{MaxLabel + 1}, wantErr: "exceeds 20-bit maximum"},
		{name: "label 1048576", labels: []uint32{1048576}, wantErr: "exceeds 20-bit maximum"},
		{name: "large label in middle", labels: []uint32{100, MaxLabel + 1, 200}, wantErr: "exceeds 20-bit maximum"},
		{name: "stack depth 17", labels: stackOf(17), wantErr: "exceeds limit"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateOutLabels(c.labels)
			if c.wantErr == "" && c.wantIs == nil {
				if err != nil {
					t.Fatalf("ValidateOutLabels(%v) = %v, want nil", c.labels, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateOutLabels(%v) accepted", c.labels)
			}
			if c.wantIs != nil && !errors.Is(err, c.wantIs) {
				t.Fatalf("ValidateOutLabels(%v) = %v, want %v", c.labels, err, c.wantIs)
			}
			if c.wantErr != "" && !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("ValidateOutLabels(%v) = %v, want it to say %q", c.labels, err, c.wantErr)
			}
		})
	}
}

// TestValidateOutLabelsRefusesImplicitNull judges stacks that hold a label with
// a meaning of its own.
//
// VALIDATES: a stack that holds Implicit NULL (3) is refused with its own
// reason at any depth, while Explicit NULL (0 for IPv4, 2 for IPv6) and the
// values beside 3 pass.
// PREVENTS: a producer that forgot to drop label 3 reaching the data plane,
// where the only trace is the kernel's own "invalid argument".
func TestValidateOutLabelsRefusesImplicitNull(t *testing.T) {
	for _, labels := range [][]uint32{{3}, {100, 3}, {3, 100}} {
		if err := ValidateOutLabels(labels); !errors.Is(err, errImplicitNullImposed) {
			t.Errorf("ValidateOutLabels(%v) = %v, want %v", labels, err, errImplicitNullImposed)
		}
	}
	for _, labels := range [][]uint32{{0}, {2}, {4}, {100, 2}} {
		if err := ValidateOutLabels(labels); err != nil {
			t.Errorf("ValidateOutLabels(%v) = %v, want nil", labels, err)
		}
	}
}

// TestMaxLabelIsTwentyBits pins the bound to the RFC 3032 field width.
func TestMaxLabelIsTwentyBits(t *testing.T) {
	if MaxLabel != 1048575 {
		t.Fatalf("MaxLabel = %d, want 1048575", MaxLabel)
	}
	if MaxLabelStack != 16 {
		t.Fatalf("MaxLabelStack = %d, want 16", MaxLabelStack)
	}
}

// TestValidateEntry pins the entry rules both writers apply before they
// program anything: a swap or pop carries no table and a 20-bit in-label, a
// swap a valid stack, a pop none, a push an empty (Implicit NULL) or valid
// stack, a remove only its key.
//
// VALIDATES: AC-23 -- the refusals fib-kernel applied, from one function.
func TestValidateEntry(t *testing.T) {
	cases := []struct {
		name  string
		entry Entry
		ok    bool
	}{
		{"swap", Entry{Action: ActionAdd, Op: OpSwap, InLabel: 100, OutLabels: []uint32{200}}, true},
		{"swap backup stack", Entry{Action: ActionAdd, Op: OpSwap, InLabel: 100, OutLabels: []uint32{300, 200}}, true},
		{"swap in-label max", Entry{Action: ActionAdd, Op: OpSwap, InLabel: MaxLabel, OutLabels: []uint32{200}}, true},
		{"swap in-label max+1", Entry{Action: ActionAdd, Op: OpSwap, InLabel: MaxLabel + 1, OutLabels: []uint32{200}}, false},
		{"swap empty stack", Entry{Action: ActionAdd, Op: OpSwap, InLabel: 100}, false},
		{"swap stack too deep", Entry{Action: ActionAdd, Op: OpSwap, InLabel: 100, OutLabels: stackOf(17)}, false},
		{"swap private table", Entry{Action: ActionAdd, Op: OpSwap, InLabel: 100, OutLabels: []uint32{200}, TableID: 7}, false},
		{"pop", Entry{Action: ActionAdd, Op: OpPop, InLabel: 100}, true},
		{"pop with out-label", Entry{Action: ActionAdd, Op: OpPop, InLabel: 100, OutLabels: []uint32{200}}, false},
		{"pop private table", Entry{Action: ActionAdd, Op: OpPop, InLabel: 100, TableID: 7}, false},
		{"push implicit null", Entry{Action: ActionAdd, Op: OpPush, TableID: 7}, true},
		{"push stack", Entry{Action: ActionAdd, Op: OpPush, OutLabels: []uint32{200}, TableID: 7}, true},
		{"push label max+1", Entry{Action: ActionAdd, Op: OpPush, OutLabels: []uint32{MaxLabel + 1}, TableID: 7}, false},
		{"push table zero", Entry{Action: ActionAdd, Op: OpPush, OutLabels: []uint32{200}}, false},
		{"remove swap", Entry{Action: ActionRemove, Op: OpSwap, InLabel: 100}, true},
		{"remove pop private table", Entry{Action: ActionRemove, Op: OpPop, InLabel: 100, TableID: 7}, false},
		{"remove in-label max+1", Entry{Action: ActionRemove, Op: OpSwap, InLabel: MaxLabel + 1}, false},
		{"remove push", Entry{Action: ActionRemove, Op: OpPush, TableID: 7}, true},
		{"remove push table zero", Entry{Action: ActionRemove, Op: OpPush}, false},
		{"remove label source", Entry{Action: ActionRemoveLabelSource, Source: 2}, true},
		{"unspecified action", Entry{Op: OpSwap, InLabel: 100, OutLabels: []uint32{200}}, false},
		{"unknown action", Entry{Action: 9, Op: OpSwap, InLabel: 100, OutLabels: []uint32{200}}, false},
		{"unspecified op", Entry{Action: ActionAdd}, false},
		{"unknown op", Entry{Action: ActionAdd, Op: 9}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateEntry(&c.entry)
			if c.ok && err != nil {
				t.Fatalf("ValidateEntry(%+v) = %v, want nil", c.entry, err)
			}
			if !c.ok && err == nil {
				t.Fatalf("ValidateEntry(%+v) accepted", c.entry)
			}
		})
	}
}

// TestValidateEntryRefusesTableZeroPush verifies that ValidateEntry refuses
// OpPush with TableID == 0 while accepting private-table OpPush, OpSwap, and
// OpPop entries.
//
// VALIDATES: AC-10 -- table-0 OpPush (add or remove, labeled or empty stack) is
// refused with an error naming sysrib; nonzero-table OpPush, OpSwap, and OpPop
// stay accepted.
// PREVENTS: any producer bypassing sysrib best-path arbitration by writing a
// table-0 IP push through (mpls-fib, entry).
func TestValidateEntryRefusesTableZeroPush(t *testing.T) {
	refused := []struct {
		name  string
		entry Entry
	}{
		{
			name:  "add table-0 push with label stack",
			entry: Entry{Action: ActionAdd, Op: OpPush, TableID: 0, OutLabels: []uint32{200}},
		},
		{
			name:  "add table-0 push empty stack",
			entry: Entry{Action: ActionAdd, Op: OpPush, TableID: 0},
		},
		{
			name:  "remove table-0 push",
			entry: Entry{Action: ActionRemove, Op: OpPush, TableID: 0},
		},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateEntry(&tc.entry)
			if err == nil {
				t.Fatalf("ValidateEntry(%+v) accepted table-0 push, want refusal", tc.entry)
			}
			if !strings.Contains(err.Error(), "sysrib") {
				t.Fatalf("ValidateEntry(%+v) = %v, want error naming sysrib", tc.entry, err)
			}
		})
	}

	accepted := []struct {
		name  string
		entry Entry
	}{
		{
			name:  "add private-table push with label stack",
			entry: Entry{Action: ActionAdd, Op: OpPush, TableID: 0x5a000001, OutLabels: []uint32{200}},
		},
		{
			name:  "add private-table push empty stack",
			entry: Entry{Action: ActionAdd, Op: OpPush, TableID: 0x5a000001},
		},
		{
			name:  "remove private-table push",
			entry: Entry{Action: ActionRemove, Op: OpPush, TableID: 0x5a000001},
		},
		{
			name:  "add swap at table 0",
			entry: Entry{Action: ActionAdd, Op: OpSwap, InLabel: 100, OutLabels: []uint32{200}},
		},
		{
			name:  "remove swap at table 0",
			entry: Entry{Action: ActionRemove, Op: OpSwap, InLabel: 100},
		},
		{
			name:  "add pop at table 0",
			entry: Entry{Action: ActionAdd, Op: OpPop, InLabel: 100},
		},
		{
			name:  "remove pop at table 0",
			entry: Entry{Action: ActionRemove, Op: OpPop, InLabel: 100},
		},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateEntry(&tc.entry); err != nil {
				t.Fatalf("ValidateEntry(%+v) = %v, want nil", tc.entry, err)
			}
		})
	}
}

// VALIDATES: spec-vrf-8a AC-4 -- OpPop accepts ActionAdd and ActionRemove for
// TableID {0, 254, 1000, 1999} when NextHop is invalid (and TableID 0 with a
// valid PHP NextHop), while refusing OpPop with TableID != 0 + valid NextHop,
// invalid TableIDs {7, 999, 2000, 0x5a000001}, in-labels > MaxLabel, out-labels
// on add, and OpSwap with any nonzero TableID.
// PREVENTS: VRF egress OpPop entries being rejected by mplsfib or leaking into
// invalid tables or next-hop-addressed pops.
func TestValidateEntryKeyVRFPop(t *testing.T) {
	v4NH := netip.MustParseAddr("192.0.2.1")
	v6NH := netip.MustParseAddr("2001:db8::1")

	for _, action := range []Action{ActionAdd, ActionRemove} {
		for _, tableID := range []uint32{0, 254, 1000, 1999} {
			entry := Entry{Action: action, Op: OpPop, InLabel: 80000, TableID: tableID}
			if err := ValidateEntry(&entry); err != nil {
				t.Errorf("ValidateEntry(action=%d, OpPop, TableID=%d) = %v, want nil", action, tableID, err)
			}
		}

		// PHP OpPop with TableID == 0 and a valid NextHop remains accepted.
		phpEntry := Entry{Action: action, Op: OpPop, InLabel: 80000, TableID: 0, NextHop: v4NH}
		if err := ValidateEntry(&phpEntry); err != nil {
			t.Errorf("ValidateEntry(action=%d, OpPop, TableID=0, NextHop=%s) = %v, want nil", action, v4NH, err)
		}

		// Nonzero TableID with a valid NextHop is refused.
		for _, nh := range []netip.Addr{v4NH, v6NH} {
			for _, tableID := range []uint32{254, 1000} {
				entry := Entry{Action: action, Op: OpPop, InLabel: 80000, TableID: tableID, NextHop: nh}
				err := ValidateEntry(&entry)
				if err == nil {
					t.Errorf("ValidateEntry(action=%d, OpPop, TableID=%d, NextHop=%s) accepted, want refusal", action, tableID, nh)
					continue
				}
				if !strings.Contains(err.Error(), "no next-hop") {
					t.Errorf("ValidateEntry(action=%d, OpPop, TableID=%d, NextHop=%s) = %v, want error naming no next-hop", action, tableID, nh, err)
				}
			}
		}

		// Invalid route tables for OpPop are refused.
		for _, badTable := range []uint32{7, 999, 2000, 0x5a000001} {
			entry := Entry{Action: action, Op: OpPop, InLabel: 80000, TableID: badTable}
			if err := ValidateEntry(&entry); err == nil {
				t.Errorf("ValidateEntry(action=%d, OpPop, TableID=%d) accepted, want refusal", action, badTable)
			}
		}

		// InLabel > MaxLabel is refused even for valid VRF TableID.
		badLabel := Entry{Action: action, Op: OpPop, InLabel: MaxLabel + 1, TableID: 1000}
		if err := ValidateEntry(&badLabel); err == nil {
			t.Errorf("ValidateEntry(action=%d, OpPop, InLabel=MaxLabel+1, TableID=1000) accepted, want refusal", action)
		}

		// OpSwap still refuses every nonzero TableID.
		for _, tableID := range []uint32{7, 254, 1000, 1999, 0x5a000001} {
			swapEntry := Entry{
				Action:    action,
				Op:        OpSwap,
				InLabel:   80000,
				TableID:   tableID,
				OutLabels: []uint32{90000},
				NextHop:   v4NH,
			}
			err := ValidateEntry(&swapEntry)
			if err == nil {
				t.Errorf("ValidateEntry(action=%d, OpSwap, TableID=%d) accepted, want refusal", action, tableID)
				continue
			}
			if !strings.Contains(err.Error(), "swap requires table zero") {
				t.Errorf("ValidateEntry(action=%d, OpSwap, TableID=%d) = %v, want swap requires table zero", action, tableID, err)
			}
		}
	}

	// OpPop add with VRF TableID and non-empty OutLabels is still refused.
	withOut := Entry{Action: ActionAdd, Op: OpPop, InLabel: 80000, TableID: 1000, OutLabels: []uint32{200}}
	if err := ValidateEntry(&withOut); err == nil {
		t.Errorf("ValidateEntry(OpPop, TableID=1000, OutLabels=[200]) accepted, want refusal")
	}
}
