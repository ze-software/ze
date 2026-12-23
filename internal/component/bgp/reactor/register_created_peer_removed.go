// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Related: created_peer_in_range.go -- reportYieldedPeers, which raises the code registered here

package reactor

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// codeCreatedPeerRemoved is a peer `create bgp peer` added that Ze removed
// because an earlier configuration came back with a range over its address.
const codeCreatedPeerRemoved = "doctor-bgp-created-peer-removed"

// The event code lets the recent-events doctor check report the removal in
// `show doctor` after the log line is gone.
func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeCreatedPeerRemoved,
		Title: "BGP peer removed when an earlier configuration came back",
		Description: "A confirmed commit was reverted or aborted, or a reload was rejected, so Ze put the earlier configuration back. The range of a dynamic group in it contains the address of a peer that `create bgp peer` added meanwhile. An address belongs to the peer or to the group, never to both, and the earlier configuration always comes back, so Ze closed the session of the peer and removed it. The group now accepts the neighbor, with the settings of the group. The message names the peer, the group and the range. " +
			"The peer stays removed, also when the return of the earlier configuration fails and is undone. To run the peer again, write the range so that it leaves the address out, commit, and create the peer again, with the options it was created with.",
		Examples: []string{`ze cli -c "create bgp peer <address> asn <asn>"`, "ze show diagnostic " + codeCreatedPeerRemoved},
	}); err != nil {
		panic("BUG: bgp reactor: created peer removal diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeCreatedPeerRemoved}); err != nil {
		panic("BUG: bgp reactor: created peer removal event registration failed: " + err.Error())
	}
}
