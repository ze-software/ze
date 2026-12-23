// Design: docs/architecture/policyroute/policy-routing.md -- the l3mdev and local rules
// Related: list_linux.go -- the listing that reads the rule
// Related: instance_linux.go -- DeleteFits, which finds a rule that stands in the way

package iprule

import (
	"encoding/binary"
	"net"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DeleteCommand answers the command with which an operator deletes this rule and no other,
// with each selector the rule has. It answers false for a rule that a command cannot name
// exactly: one with an attribute the listing does not know, with a route realm, with
// another action than a lookup, or with an interface name that a shell would read as more
// than a word.
func (r *Installed) DeleteCommand() (string, bool) {
	if r.Unread {
		return "", false
	}
	if r.Flow >= 0 {
		return "", false
	}
	if r.Type != unix.FR_ACT_TO_TBL {
		return "", false
	}
	if !isShellWord(r.IifName) {
		return "", false
	}
	if !isShellWord(r.OifName) {
		return "", false
	}
	var out textbuf.Buffer
	out.Str("ip ")
	if r.Family == unix.AF_INET6 {
		out.Str("-6 ")
	}
	out.Str("rule del priority ").Int(int64(r.Priority))
	if r.Invert {
		out.Str(" not")
	}
	r.appendSelectors(&out)
	if r.Protocol != unix.RTPROT_UNSPEC {
		out.Str(" protocol ").Uint8(r.Protocol)
	}
	if r.L3mdev {
		return out.Str(" l3mdev").String(), true
	}
	return out.Str(" lookup ").Int(int64(r.Table)).String(), true
}

func (r *Installed) appendSelectors(out *textbuf.Buffer) {
	appendNetwork(out, " from ", r.Src)
	appendNetwork(out, " to ", r.Dst)
	if r.Tos != 0 {
		out.Str(" tos 0x").Hex([]byte{uint8(r.Tos)}) //nolint:gosec // decoded from the 8-bit field of the header
	}
	if r.Mark != 0 || r.Mask != nil {
		appendHex32(out, " fwmark 0x", r.Mark)
		if r.Mask != nil {
			appendHex32(out, "/0x", *r.Mask)
		}
	}
	if r.IifName != "" {
		out.Str(" iif ").Str(r.IifName)
	}
	if r.OifName != "" {
		out.Str(" oif ").Str(r.OifName)
	}
	if r.TunID != 0 {
		out.Str(" tun_id ").Uint(uint64(r.TunID))
	}
	if r.UIDRange != nil {
		appendRange(out, " uidrange ", r.UIDRange.Start, r.UIDRange.End)
	}
	if r.IPProto != 0 {
		out.Str(" ipproto ").Int(int64(r.IPProto))
	}
	if r.Sport != nil {
		appendRange(out, " sport ", uint32(r.Sport.Start), uint32(r.Sport.End))
	}
	if r.Dport != nil {
		appendRange(out, " dport ", uint32(r.Dport.Start), uint32(r.Dport.End))
	}
	if r.SuppressPrefixlen >= 0 {
		out.Str(" suppress_prefixlength ").Int(int64(r.SuppressPrefixlen))
	}
	if r.SuppressIfgroup >= 0 {
		out.Str(" suppress_ifgroup ").Int(int64(r.SuppressIfgroup))
	}
}

func appendNetwork(out *textbuf.Buffer, word string, network *net.IPNet) {
	if network == nil {
		return
	}
	out.Str(word).Str(network.String())
}

func appendRange(out *textbuf.Buffer, word string, start, end uint32) {
	out.Str(word).Uint32(start).Byte('-').Uint32(end)
}

func appendHex32(out *textbuf.Buffer, word string, value uint32) {
	var octets [4]byte
	binary.BigEndian.PutUint32(octets[:], value)
	out.Str(word).Hex(octets[:])
}

// isShellWord reports whether a shell reads name as one plain word. The kernel allows
// characters in an interface name that a shell does not. An empty name is no word to read.
func isShellWord(name string) bool {
	return !strings.ContainsFunc(name, func(c rune) bool {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			return false
		default:
			return !strings.ContainsRune("-_.@:", c)
		}
	})
}
