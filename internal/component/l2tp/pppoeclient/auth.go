// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- client-mode PPP authentication
// Related: session.go -- credentialsTooLong, which refuses credentials before they are encoded here

package pppoeclient

import (
	"crypto/md5" //nolint:gosec // CHAP-MD5 per RFC 1994 Section 4; protocol requirement

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// papValueMax is the longest username or password a PAP packet can carry, in
// octets, because the length of each is one octet on the wire.
const papValueMax = 255

// The credential leaves of "interface pppoe-client <name> authentication", as
// an error names them.
const (
	usernameLeaf = "username"
	passwordLeaf = "password"
)

// chapMD5Response computes the CHAP-MD5 response per RFC 1994 Section 4.1:
// Response = MD5(ID || secret || challenge-value).
func chapMD5Response(id byte, secret string, challenge []byte) [md5.Size]byte {
	h := md5.New() //nolint:gosec // CHAP-MD5 per RFC 1994; protocol mandates MD5
	h.Write([]byte{id})
	h.Write([]byte(secret))
	h.Write(challenge)
	var digest [md5.Size]byte
	copy(digest[:], h.Sum(nil))
	return digest
}

// buildPAPAuthRequest builds a PAP Authenticate-Request packet per
// RFC 1334 Section 2.2.1. The caller MUST have checked the credentials with
// credentialsTooLong: a length above papValueMax does not fit its octet.
func buildPAPAuthRequest(id byte, username, password string) []byte {
	peerIDLen := len(username)
	passwdLen := len(password)
	dataLen := 1 + peerIDLen + 1 + passwdLen
	pktLen := 4 + dataLen
	buf := make([]byte, pktLen)
	buf[0] = 1 // Authenticate-Request
	buf[1] = id
	buf[2] = byte(pktLen >> 8)   //nolint:gosec // pktLen < 65536
	buf[3] = byte(pktLen & 0xff) //nolint:gosec // low byte
	buf[4] = byte(peerIDLen)     //nolint:gosec // credentialsTooLong refused a longer username
	copy(buf[5:5+peerIDLen], username)
	buf[5+peerIDLen] = byte(passwdLen) //nolint:gosec // credentialsTooLong refused a longer password
	copy(buf[6+peerIDLen:], password)
	return buf
}

// papValueTooLong refuses the credential that leaf names when its size does
// not fit its PAP length octet. The config schema counts characters, so a
// value with characters outside ASCII passes it and can still be too long. nil
// means the value fits.
//
// RFC 1334 Section 2.2.1: "The Peer-ID-Length field is one octet and indicates
// the length of the Peer-ID field."
// RFC 1334 Section 2.2.1: "The Passwd-Length field is one octet and indicates
// the length of the Password field."
func papValueTooLong(client, leaf, value string) error {
	if len(value) <= papValueMax {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("pppoe-client ").Quoted(client).Str(" cannot authenticate: its ").Str(leaf).
		Str(" is ").Int(int64(len(value))).Str(" octets and PAP carries at most ").Int(papValueMax)
	return opererr.New(problem.String(),
		"a character outside ASCII takes two to four octets, so a value within the limit of 255 characters can be too long for PAP; use a shorter one, and change it on the access concentrator too",
		shortenCredential(client, leaf))
}

// shortenCredential is the command that replaces the credential leaf names.
// Only the operator can choose the value, so it is left in angle brackets.
func shortenCredential(client, leaf string) string {
	var fix textbuf.Buffer
	fix.Str("set interface pppoe-client ").Str(client).Str(" authentication ").Str(leaf).
		Str(" <shorter-").Str(leaf).Byte('>')
	return fix.String()
}

// aboveServerMRU says why a packet of size octets cannot reach the access
// concentrator, and how to change that. values names the credentials the packet
// carries.
func aboveServerMRU(client, values string, size int) string {
	var why textbuf.Buffer
	why.Str("the limit is the MRU of the access concentrator, and the packet cannot be cut; shorten interface pppoe-client ").
		Str(client).Str(" authentication ").Str(values).
		Str(", here and on the access concentrator, or raise its MRU to ").Int(int64(size))
	return why.String()
}
