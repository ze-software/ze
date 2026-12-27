// Design: standards/rfc/short/rfc5882.md -- Section 4.4 shared BFD session per VRF
// Related: peer_bfd.go -- bfdRequestFor, Peer.startBFDClient

package reactor

import "github.com/ze-software/ze/internal/component/bfd/api"

// applyBFDRequestVRF sets req.VRF to the peer's canonical network instance so
// BGP BFD clients in a named VRF join that VRF's shared BFD session rather
// than landing in the default instance.
func applyBFDRequestVRF(req *api.SessionRequest, s *PeerSettings) {
	if s == nil {
		return
	}
	req.VRF = canonicalInstance(s.NetworkInstance)
}
