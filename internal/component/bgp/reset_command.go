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
	writeInstance(command.Str("ze request "), instance)
	return command.Str("peer ").Str(peer).Str(" teardown 4").String()
}

// ResendCommand answers the command that sends peer of network instance instance its
// routes of fam again, alone on one line. The default instance is "" or "default", and
// an empty fam is every family.
func ResendCommand(instance, peer, fam string) string {
	var command textbuf.Buffer
	writeInstance(command.Str("ze clear "), instance)
	writeFamily(command.Str("bgp rib out ").Str(peer), fam)
	return command.String()
}

// ResendExcludingOwnerCommand is ResendCommand for every peer of the instance but the
// one that owner names.
func ResendExcludingOwnerCommand(instance string, owner uint64, fam string) string {
	var command textbuf.Buffer
	writeInstance(command.Str("ze clear "), instance)
	writeFamily(command.Str("bgp rib out-excluding-owner owner ").Uint(owner), fam)
	return command.String()
}

// writeInstance writes the words that follow the verb of a command for network instance
// instance: none for the default one. A name needs no quotes (networkinstance.ValidateName).
func writeInstance(command *textbuf.Buffer, instance string) {
	if instance == "" {
		return
	}
	if instance == networkinstance.DefaultName {
		return
	}
	command.Str("network instance ").Str(instance).Byte(' ')
}

func writeFamily(command *textbuf.Buffer, fam string) {
	if fam != "" {
		command.Str(" family ").Str(fam)
	}
}
