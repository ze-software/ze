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
	// RefreshPostponedForPrefixes: the BoRR and the other routes left, and some
	// prefixes cannot be sent yet: an election owes them, a newer write overtook
	// them, or their source can no longer send them. The EoRR waits for them.
	RefreshPostponedForPrefixes
	// RefreshPostponedForOwnerExcluded: `clear bgp rib out-excluding-owner` has a
	// BoRR of its own open for the family.
	RefreshPostponedForOwnerExcluded
	// RefreshPostponedForUnansweredBoRR: another refresh of the family asked for a
	// BoRR and got no answer. That BoRR can have marked the routes sent before it.
	RefreshPostponedForUnansweredBoRR
	// RefreshPostponedForSentRoutes: the sent event of the End-of-RIB, or of the last
	// UPDATE before the BoRR, is not applied yet, so the Adj-RIB-Out can miss routes
	// that were sent before it.
	RefreshPostponedForSentRoutes
)

// Texts answers why the refresh is kept, and what ends the wait.
func (p RefreshPostponement) Texts() (reason, answeredWhen string) {
	switch p {
	case RefreshPostponedForEndOfRIB:
		return "Ze has not sent its End-of-RIB for this family on this session yet.",
			"The whole refresh follows the End-of-RIB at once, or within about 11 seconds when a raw packet carried it. A peer with manual-eor waits until the End-of-RIB is requested."
	case RefreshPostponedForPrefixes:
		return "Ze cannot send some prefixes of this family yet: a route election has not decided them, or a newer change replaced them.",
			"Ze sends the other routes at once, offers these prefixes again every second, and ends the refresh when none is left."
	case RefreshPostponedForOwnerExcluded:
		return "The command clear bgp rib out-excluding-owner is sending this family to the peer now.",
			"The whole refresh starts when that command ends."
	case RefreshPostponedForUnansweredBoRR:
		return "Another refresh of this family started, and Ze does not know whether its start marker (BoRR) reached the peer.",
			"Ze sends the whole refresh again within a few seconds."
	case RefreshPostponedForSentRoutes:
		return "Ze has not recorded all the routes that it sent on this session yet.",
			"The refresh goes on at once when they are recorded, and within about 20 seconds when they are not. On a session with graceful restart it never starts before Ze has sent its End-of-RIB."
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
