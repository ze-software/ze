// Design: docs/architecture/api/commands.md -- the BGP peer commands on a daemon that runs no BGP
// Related: session_facts.go -- selectPeerEntries, which every `show bgp` answer reads its peers through
// Related: update_delay.go -- handleBgpUpdateDelay

package peer

// What a peer command cannot do on a daemon that runs no BGP: the clause that
// completes the refusal plugin.BGPNotRunning builds.
const (
	noBGPToShow     = "there are no peers or sessions to show"
	noBGPToChange   = "there is no peer or session to act on"
	noBGPToCreateOn = "there is no BGP speaker to add a peer to"
	noBGPToSave     = "there are no running peers to save"
	noBGPToLimit    = "there are no peers whose prefix limits can be updated"
	noBGPToClear    = "there are no advertised routes to clear"
)
