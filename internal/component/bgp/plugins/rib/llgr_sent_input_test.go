// Design: docs/architecture/plugin/rib-storage-design.md -- the export input an Adj-RIB-Out entry retains
// Related: rib_sent_lifecycle.go -- attachSentCommunity, which decorates both views of a sent copy
// Related: rib_sent_input.go -- the stored input a replay hands the engine

package rib

import (
	"bytes"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// nativeAttrsWithCommunities answers block, which starts with nativeSentAttrs, with a
// COMMUNITIES attribute of value in its place by type code: behind AS_PATH (2) and
// before the attribute 250.
func nativeAttrsWithCommunities(block, value []byte) []byte {
	const behindASPath = 13 // ORIGIN is 4 octets, AS_PATH 9.
	return slices.Concat(block[:behindASPath], appendAttr(nil, byte(attribute.AttrCommunity), 0xc0, value), block[behindASPath:])
}

// TestAttachSentCommunityDecoratesExportInput checks both views of one sent
// copy after the RIB attaches LLGR_STALE to it. Method: build an entry of each
// input kind straight from pool handles, attach, and read the input the replay
// rails read (prePolicyAttributes).
//
// VALIDATES: a replay that judges export policy over the entry's export input
// (a resend toward a destination whose export list has no readvertise member,
// or a whole-chain pass) restates the route with LLGR_STALE.
// PREVENTS: the community living on the sent view alone, so that replay sends
// the route as it was before retention and the neighbor never learns it is
// long-lived stale (RFC 9494 Section 4.3).
func TestAttachSentCommunityDecoratesExportInput(t *testing.T) {
	community := byte(attribute.AttrCommunity)
	llgrStale := []byte{0xff, 0xff, 0x00, 0x06}
	noExport := []byte{0xff, 0xff, 0xff, 0x01}
	received := nativeSentAttrs()
	// ORIGINATOR_ID, as a reflected copy carries it: the sent view then differs
	// from the input export policy read.
	reflected := appendAttr(bytes.Clone(received), 9, 0x80, []byte{192, 0, 2, 1})

	tests := []struct {
		name      string
		sent      []byte
		kind      ribOutInputKind
		input     []byte // the block a distinct input interns
		wantKind  ribOutInputKind
		wantInput []byte
	}{
		{
			name: "distinct input", sent: reflected,
			kind: ribOutInputDistinct, input: received,
			wantKind:  ribOutInputDistinct,
			wantInput: nativeAttrsWithCommunities(received, llgrStale),
		},
		{
			name: "distinct input that holds communities", sent: reflected,
			kind: ribOutInputDistinct, input: appendAttr(bytes.Clone(received), community, 0xc0, noExport),
			wantKind:  ribOutInputDistinct,
			wantInput: appendAttr(bytes.Clone(received), community, 0xc0, append(bytes.Clone(noExport), llgrStale...)),
		},
		{
			name: "input shares the sent view", sent: received,
			kind:      ribOutInputSharesSent,
			wantKind:  ribOutInputSharesSent,
			wantInput: nativeAttrsWithCommunities(received, llgrStale),
		},
		{
			name: "empty input", sent: reflected,
			kind:      ribOutInputEmpty,
			wantKind:  ribOutInputDistinct,
			wantInput: appendAttr(nil, community, 0xc0, llgrStale),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sentHandle, err := pool.RibOut.Intern(tc.sent)
			require.NoError(t, err)
			entry := ribOutEntry{AttrHandle: sentHandle, InputKind: tc.kind, InputHandle: attrpool.InvalidHandle}
			if tc.kind == ribOutInputDistinct {
				entry.InputHandle, err = pool.RibOut.Intern(tc.input)
				require.NoError(t, err)
			}
			t.Cleanup(func() { entry.release() })

			require.True(t, attachSentCommunity(&entry, llgrStale))

			sent, err := pool.RibOut.Get(entry.AttrHandle)
			require.NoError(t, err)
			require.Equal(t, nativeAttrsWithCommunities(tc.sent, llgrStale), sent,
				"the sent view carries LLGR_STALE")
			require.Equal(t, tc.wantKind, entry.InputKind)
			input, readable := entry.prePolicyAttributes()
			require.True(t, readable, "the export input is still readable")
			require.Equal(t, tc.wantInput, input, "the export input carries LLGR_STALE")

			// A second attachment finds the community in both views and moves neither.
			decorated := entry
			require.True(t, attachSentCommunity(&entry, llgrStale))
			require.Equal(t, decorated, entry)
		})
	}
}

// TestAttachSentCommunityInventsNoExportInput checks the guard beside the
// decoration. Method: attach to an entry that recorded no export input.
//
// VALIDATES: the sent view is decorated and the entry still records no input.
// PREVENTS: an attachment giving the entry an input it never recorded, which a
// replay would then judge in place of refusing the route.
func TestAttachSentCommunityInventsNoExportInput(t *testing.T) {
	llgrStale := []byte{0xff, 0xff, 0x00, 0x06}
	sentHandle, err := pool.RibOut.Intern(nativeSentAttrs())
	require.NoError(t, err)
	entry := ribOutEntry{AttrHandle: sentHandle, InputKind: ribOutInputUnrecorded, InputHandle: attrpool.InvalidHandle}
	t.Cleanup(func() { entry.release() })

	require.True(t, attachSentCommunity(&entry, llgrStale))

	sent, err := pool.RibOut.Get(entry.AttrHandle)
	require.NoError(t, err)
	require.Equal(t, nativeAttrsWithCommunities(nativeSentAttrs(), llgrStale), sent)
	require.Equal(t, ribOutInputUnrecorded, entry.InputKind)
	_, readable := entry.prePolicyAttributes()
	require.False(t, readable, "an unrecorded input stays unrecorded")
}
