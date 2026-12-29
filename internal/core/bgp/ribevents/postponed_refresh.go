// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh asked for before the End-of-RIB.
package ribevents

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// PostponedRefreshesKey is the key of the postponed families in the answer of
// `clear bgp rib out`, a list of PostponedRefresh.
const PostponedRefreshesKey = "postponed"

// RefreshPostponement is why an outbound refresh is kept instead of answered.
type RefreshPostponement uint8

const (
	RefreshPostponementUnspecified RefreshPostponement = iota
	// RefreshPostponedForEndOfRIB: the End-of-RIB of the family is not sent on
	// this session yet, so no BoRR may leave.
	RefreshPostponedForEndOfRIB
)

// Texts answers why the refresh is kept, and what ends the wait.
func (p RefreshPostponement) Texts() (reason, answeredWhen string) {
	switch p {
	case RefreshPostponedForEndOfRIB:
		return "Ze has not sent its End-of-RIB for this family on this session yet.",
			"The whole refresh follows the End-of-RIB at once, or within about 11 seconds when a raw packet carried it. A peer with manual-eor waits until the End-of-RIB is requested."
	case RefreshPostponementUnspecified:
		return "BUG: the refresh is kept for no recorded reason.", "BUG: nothing recorded ends this wait."
	}
	return "BUG: the refresh is kept for an unknown reason.", "BUG: nothing known ends this wait."
}

// PostponedRefresh is one family of one neighbor whose outbound refresh is kept,
// as a command reports it.
type PostponedRefresh struct {
	Address      string `json:"address"`
	Family       string `json:"family"`
	Reason       string `json:"reason"`
	AnsweredWhen string `json:"answered-when"`
}

// NewPostponedRefresh describes the refresh of fam that is kept for peer.
func NewPostponedRefresh(peer netip.Addr, fam family.Family, why RefreshPostponement) PostponedRefresh {
	reason, answeredWhen := why.Texts()
	return PostponedRefresh{Address: peer.String(), Family: fam.String(), Reason: reason, AnsweredWhen: answeredWhen}
}

// PostponedRefreshError says that a refresh of several families kept some of
// them. Those families are neither sent nor failed: each is answered whole later.
type PostponedRefreshError struct {
	// Postponed holds at least one row.
	Postponed []PostponedRefresh
	// Failure is what failed for the other families, nil when nothing did.
	Failure error
}

func (e *PostponedRefreshError) Error() string {
	var tb textbuf.Buffer
	for i := range e.Postponed {
		row := &e.Postponed[i]
		if i > 0 {
			tb.Str("; ")
		}
		tb.Str("the refresh of ").Str(row.Address).Byte(' ').Str(row.Family).Str(" is postponed: ").
			Str(row.Reason).Byte(' ').Str(row.AnsweredWhen)
	}
	if e.Failure != nil {
		tb.Str("; ").Err(e.Failure)
	}
	return tb.String()
}

func (e *PostponedRefreshError) Unwrap() error { return e.Failure }
