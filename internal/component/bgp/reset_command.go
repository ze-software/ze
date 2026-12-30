// Design: docs/architecture/bgp/README.md -- one BGP engine and its plugins serve every network instance

package bgp

import (
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// PeerInInstance answers how a message names peer of network instance instance: the
// address alone in the default instance, which is "" or "default".
func PeerInInstance(instance, peer string) string {
	if instance == "" {
		return peer
	}
	if instance == networkinstance.DefaultName {
		return peer
	}
	var name textbuf.Buffer
	return name.Str(peer).Str(" of network instance ").Str(instance).String()
}

// ResetPeerCommand answers the command that resets the BGP session of peer in
// network instance instance, alone on one line. The default instance is "" or
// "default". Only a new session starts another replay and another report, and
// subcode 4 is the Cease subcode Administrative Reset (RFC 4486).
func ResetPeerCommand(instance, peer string) string {
	var command textbuf.Buffer
	command.Str("ze request ")
	if instance != "" && instance != networkinstance.DefaultName {
		command.Str("network instance ").Str(instance).Byte(' ')
	}
	return command.Str("peer ").Str(peer).Str(" teardown 4").String()
}
