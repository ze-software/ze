// VPP backend LCP host TAPs: the dump that finds them, and the MPLS input Ze
// leaves to VPP on them.
package ifacevpp

import (
	"context"
	"errors"
	"slices"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/mpls"
)

// openLCPDump replaces the LCP stream with one that answers messages.
func openLCPDump(t *testing.T, messages ...api.Message) *lcpQueryStream {
	t.Helper()
	stream := &lcpQueryStream{messages: messages}
	previous := newLCPQueryStream
	newLCPQueryStream = func(ctx context.Context) (api.Stream, error) {
		stream.ctx = ctx
		return stream, nil
	}
	t.Cleanup(func() { newLCPQueryStream = previous })
	return stream
}

// TestVPPReplaceMPLSInputLeavesLCPTAPs proves an apply turns MPLS input off on
// an interface the set no longer names and not on the TAP of a pair.
// VALIDATES: linux-cp alone decides a TAP's MPLS input.
// PREVENTS: the commit after `mpls { enabled }` stopping labeled frames from
// Linux, because VPP lists the TAP as enabled and no set ever names it.
// Method: VPP reports xe0 (1), xe1 (2) and xe0's TAP (9) enabled; the set names
// xe0 alone.
func TestVPPReplaceMPLSInputLeavesLCPTAPs(t *testing.T) {
	openLCPDump(t, &lcp.LcpItfPairDetails{PhySwIfIndex: 1, HostSwIfIndex: 9}, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
	ch := &mplsChannel{enabled: []interface_types.InterfaceIndex{1, 2, 9}}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	b.names.Add("xe0", 1, "xe0")

	if err := b.ReplaceMPLSInput([]string{"xe0"}); err != nil {
		t.Fatalf("ReplaceMPLSInput: %v", err)
	}
	var disabled []interface_types.InterfaceIndex
	for _, request := range ch.requests {
		if set, ok := request.(*mpls.SwInterfaceSetMplsEnable); ok {
			if set.Enable {
				t.Errorf("index %d enabled a second time", set.SwIfIndex)
				continue
			}
			disabled = append(disabled, set.SwIfIndex)
		}
	}
	if !slices.Equal(disabled, []interface_types.InterfaceIndex{2}) {
		t.Fatalf("disabled = %v, want index 2 alone", disabled)
	}
}

// TestVPPReplaceMPLSInputRefusesUnreadLCPPairs proves an apply that cannot read
// the pairs turns nothing off.
// VALIDATES: a failed dump is an error, never "no TAPs".
// PREVENTS: a TAP disabled because the read that would have named it failed.
func TestVPPReplaceMPLSInputRefusesUnreadLCPPairs(t *testing.T) {
	openLCPDump(t, &lcp.LcpItfPairGetReply{Retval: int32(api.INVALID_VALUE)})
	ch := &mplsChannel{enabled: []interface_types.InterfaceIndex{9}}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})

	if err := b.ReplaceMPLSInput(nil); !errors.Is(err, api.INVALID_VALUE) {
		t.Fatalf("ReplaceMPLSInput = %v, want the dump's error", err)
	}
	for _, request := range ch.requests {
		if _, ok := request.(*mpls.SwInterfaceSetMplsEnable); ok {
			t.Fatalf("requests = %v, want no MPLS input change", ch.requests)
		}
	}
}

// TestVPPReplaceMPLSInputWithoutLinuxCP proves an apply turns MPLS input off on
// a VPP that does not load linux-cp, and refuses when it cannot tell.
// VALIDATES: a VPP that knows no pair message holds no TAP, whatever Ze's
// `vpp { lcp }` says; any other answer is an error.
// PREVENTS: removing `mpls { enabled }` failing every commit on an external VPP
// without the plugin.
func TestVPPReplaceMPLSInputWithoutLinuxCP(t *testing.T) {
	for name, tc := range map[string]struct {
		answer error
		want   int
	}{
		"plugin not loaded": {&api.CompatibilityError{IncompatibleMessages: []string{"lcp_itf_pair_get_v2"}}, 1},
		"VPP did not say":   {errors.New("not connected"), 0},
	} {
		t.Run(name, func(t *testing.T) {
			ch := &mplsChannel{enabled: []interface_types.InterfaceIndex{2}, compatErr: tc.answer}
			b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
			b.populate.Do(func() {})

			err := b.ReplaceMPLSInput(nil)
			if refused := err != nil; refused != (tc.want == 0) {
				t.Fatalf("ReplaceMPLSInput: %v", err)
			}
			disables := 0
			for _, request := range ch.requests {
				if _, ok := request.(*mpls.SwInterfaceSetMplsEnable); ok {
					disables++
				}
			}
			if disables != tc.want {
				t.Fatalf("disables = %d, want %d", disables, tc.want)
			}
		})
	}
}

// TestLCPHostTAPsResumesAPausedDump proves the dump reads every pair when VPP
// pauses it.
// VALIDATES: EAGAIN resumes from the cursor VPP gave.
// PREVENTS: a router with many pairs reading only the first ones.
func TestLCPHostTAPsResumesAPausedDump(t *testing.T) {
	stream := openLCPDump(t,
		&lcp.LcpItfPairDetails{PhySwIfIndex: 1, HostSwIfIndex: 9},
		&lcp.LcpItfPairGetReply{Retval: int32(api.EAGAIN), Cursor: 7},
		&lcp.LcpItfPairDetails{PhySwIfIndex: 2, HostSwIfIndex: 10},
		&lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})

	taps, err := (&vppBackendImpl{ch: &mplsChannel{}, backendState: &backendState{}}).lcpHostTAPs()
	if err != nil {
		t.Fatalf("lcpHostTAPs: %v", err)
	}
	if !slices.Equal(taps, []interface_types.InterfaceIndex{9, 10}) {
		t.Fatalf("TAPs = %v, want 9 and 10", taps)
	}
	resumed, ok := stream.request.(*lcp.LcpItfPairGetV2)
	if !ok || resumed.Cursor != 7 {
		t.Fatalf("last request = %#v, want one resumed at cursor 7", stream.request)
	}
	if stream.closed != 1 {
		t.Fatalf("stream closes = %d, want 1", stream.closed)
	}
}
