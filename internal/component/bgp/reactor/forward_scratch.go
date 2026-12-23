// Design: docs/architecture/bgp/structural-forwarding.md -- pooled per-UPDATE forward section scratch
// Related: forward_rs.go -- reactorForwardRSSectionResult (RS fast path)
// Related: reactor_api_forward.go -- forwardUpdateSection (general cached rail)

package reactor

import (
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// fwdSectionPendingInline is the inline staging capacity for pending destination
// dispatches inside a pooled fwdSectionScratch. Fan-outs larger than this spill
// naturally to a heap slice while the inline slots are still zeroed on return.
const fwdSectionPendingInline = 16

// pendingFwd holds one staged destination dispatch item for a forward section.
// Shared by reactorForwardRSSectionResult and forwardUpdateSection so both rails
// reuse the same pooled staging array.
type pendingFwd struct {
	item fwdItem
	key  fwdKey
	// edits are counted at dispatch, past the fence check that can still
	// hand the destination back (recordRSCommunityEdits).
	edits    rsCommunityEdits
	withdraw bool
	// cleanup marks an item that does not claim delivery of the announced routes:
	// accepted removals alone, or the withdrawals an UPDATE carries beside routes
	// its export policy could not judge.
	cleanup bool
}

// fwdSectionScratch holds per-UPDATE scratch storage pooled across forward
// section calls on both the RS fast path and the general cached rail.
//
// Pooling eliminates heap escapes for local buffers whose addresses are passed
// into buildForwardPayload, ASPathEdit.Record, applyNextHopFamilyRedirect, and
// tryDirectWriteNoFlush.
//
// Lifetime: acquired via getFwdSectionScratch and returned via deferred
// putFwdSectionScratch before the enclosing section function returns. Nothing
// may retain a pointer into scratch after putFwdSectionScratch runs:
//   - mods, aspathEdit, origBuf, prependBuf, redirect, and cp are consumed
//     before each peer iteration completes (buildForwardPayload writes into the
//     destination's outgoing buffer).
//   - pendingBuf entries are either written synchronously (tryDirectWriteNoFlush
//     clears session.sentForward in its defer before returning) or copied by
//     value into forward-pool channels, overflow queues, or staged slices.
//
// NOT safe for concurrent use.
type fwdSectionScratch struct {
	mods        filterapi.ModAccumulator
	aspathEdit  wireu.ASPathEdit
	origBuf     [4]byte
	prependBuf  [3]uint32
	redirect    redirectNextHop
	cp          wireu.CommunityPolicy
	pendingBuf  [fwdSectionPendingInline]pendingFwd
	pendingUsed int
}

// notePendingLen records the high-water count of inline pendingBuf slots used
// during this section so putFwdSectionScratch zeroes every slot that may hold a
// pointer to a peer, session, buffer, or closure.
func (s *fwdSectionScratch) notePendingLen(n int) {
	if n > len(s.pendingBuf) {
		n = len(s.pendingBuf)
	}
	if n > s.pendingUsed {
		s.pendingUsed = n
	}
}

var fwdSectionScratchPool = sync.Pool{ //nolint:gochecknoglobals // Reusable per-UPDATE forward scratch avoids heap escapes on both forward rails.
	New: func() any {
		return new(fwdSectionScratch)
	},
}

// getFwdSectionScratch returns a clean fwdSectionScratch from the pool.
// Callers MUST pair it with defer putFwdSectionScratch before returning.
func getFwdSectionScratch() *fwdSectionScratch {
	if s, ok := fwdSectionScratchPool.Get().(*fwdSectionScratch); ok {
		if s != nil {
			return s
		}
	}
	return new(fwdSectionScratch)
}

// putFwdSectionScratch zeroes all pointer-bearing fields and returns s to the
// pool so pooled instances never retain peers, sessions, payloads, or closures.
func putFwdSectionScratch(s *fwdSectionScratch) {
	if s == nil {
		return
	}
	s.mods.Reset()
	s.aspathEdit = wireu.ASPathEdit{}
	s.origBuf = [4]byte{}
	s.prependBuf = [3]uint32{}
	s.redirect = redirectNextHop{}
	s.cp = wireu.CommunityPolicy{}
	if s.pendingUsed > 0 {
		clear(s.pendingBuf[:s.pendingUsed])
		s.pendingUsed = 0
	}
	fwdSectionScratchPool.Put(s)
}
