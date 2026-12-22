// Design: docs/architecture/testing/interop.md -- compiled BGP interop personalities.
// Related: exabgp_server.go -- the personality itself, behind the same gate
//
// The exabgp-server personality reads an UPDATE with the BGP engine's own
// message types, through the ExaBGP bridge. feature-gates.txt keeps the bridge
// behind ze_exabgp, which requires ze_bgp. A build without either tag has no
// renderer to run, so the personality says so rather than
// disappearing from the dispatch and leaving "unknown interop-bgp personality"
// as the only clue.

//go:build !ze_bgp || !ze_exabgp

package bgp

import (
	"errors"
	"io"
)

// errExaBGPServerNeedsBGP is what the personality answers without the two gates.
var errExaBGPServerNeedsBGP = errors.New("interop-bgp exabgp-server: this binary carries no ExaBGP message renderer, because it is built without ze_bgp or without ze_exabgp; build le with both tags")

func runExaBGPServer([]string, io.Writer) error {
	return errExaBGPServerNeedsBGP
}
