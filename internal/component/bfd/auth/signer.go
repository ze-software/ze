// Design: standards/rfc/short/rfc5880.md -- BFD authentication (Section 6.7)
//
// Signer and Verifier interfaces for the BFD authentication section.
// A Signer attaches the auth payload to an outgoing packet; a Verifier
// checks the payload on an incoming packet. Both are keyed to a
// specific (key-id, secret) tuple plus an Auth Type.
//
// The split between Signer and Verifier (rather than a single
// "Authenticator" interface) lets test code drop in a pure-function
// signer or verifier without implementing the other half.
package auth

import (
	"errors"

	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// Errors surfaced by the auth package. Wrapping is done at the call
// site; the sentinel names match the RFC 5880 terminology where
// possible.
var (
	// ErrUnsupportedType is returned when an operator configures an
	// Auth Type the package does not implement. Ze implements the
	// five types RFC 5880 defines, so this covers the reserved type
	// 0 and any value IANA has not assigned; adding a future type
	// means adding a new constructor and a switch arm.
	ErrUnsupportedType = errors.New("bfd auth: unsupported auth type")

	// ErrKeyLengthInvalid is returned when the provided secret is
	// outside the range the selected Auth Type accepts: 1 to 16 bytes
	// for Simple Password (RFC 5880 Section 6.7.2), up to 16 bytes for
	// the MD5 types (Section 6.7.3) and up to 20 for the SHA1 types
	// (Section 6.7.4). A longer keyed secret has no slot to go in, and
	// truncating it would authenticate with a key the operator never
	// configured.
	ErrKeyLengthInvalid = errors.New("bfd auth: invalid key length")

	// ErrDigestMismatch is returned by Verifier.Verify when the
	// computed digest differs from the one in the packet, or when
	// the received Key ID does not match the configured one.
	ErrDigestMismatch = errors.New("bfd auth: digest mismatch")

	// ErrSequenceOutsideWindow is returned when a received packet
	// carries a sequence number outside the replay window that RFC 5880
	// Sections 6.7.3 and 6.7.4 open above bfd.RcvAuthSeq: behind it,
	// equal to it for the Meticulous types, or more than 3 * Detect Mult
	// ahead of it.
	ErrSequenceOutsideWindow = errors.New("bfd auth: sequence number outside the replay window")

	// ErrShortAuthBody is returned when the auth section body is
	// shorter than the layout expected for the configured Auth Type.
	ErrShortAuthBody = errors.New("bfd auth: short auth body")

	// ErrPasswordMismatch is returned by the Simple Password verifier
	// for every discard RFC 5880 Section 6.7.2 requires on reception:
	// a wrong Auth Type, a wrong Auth Key ID, an Auth Len that is not
	// the password length plus three, and a password that does not
	// match. Simple Password computes no digest, so ErrDigestMismatch
	// would name a check that never runs.
	ErrPasswordMismatch = errors.New("bfd auth: password mismatch")
)

// Settings is the operator-facing authentication configuration for one
// BFD session. Type + KeyID + Secret come from the YANG `auth` block;
// Meticulous is computed from the type enum string at parse time.
type Settings struct {
	Type       uint8
	KeyID      uint8
	Secret     []byte //nolint:gosec // Field is a BFD auth key; Settings is never serialized
	Meticulous bool
}

// Signer produces the authentication payload for an outgoing Control
// packet. Implementations are stateful across calls only through a
// monotonic sequence number (tracked by the caller and passed into
// Sign).
type Signer interface {
	// AuthType returns the RFC 5880 Auth Type this signer emits.
	AuthType() uint8

	// BodyLen returns the length of the authentication section
	// payload (including the Auth Type + Auth Len header). It is
	// fixed for the life of the signer: the keyed digests fix it by
	// algorithm, and Simple Password fixes it from the configured
	// password. The caller uses this to size the outbound buffer
	// and set packet.Control.Length.
	BodyLen() int

	// Sign writes the Type/Len/KeyID/Seq/Digest block into buf at
	// offset off. The caller MUST have written the mandatory BFD
	// Control section into buf[0:packet.MandatoryLen] first so the
	// digest can cover it. seq is the outgoing sequence number;
	// the signer does not advance it (the caller owns the state).
	// Returns the number of bytes written (equal to BodyLen).
	Sign(buf []byte, off int, seq uint32) int
}

// Verifier checks the authentication payload on an incoming Control
// packet. Verify is called after packet.ParseControl has extracted the
// auth header; it receives the full packet bytes so the digest
// computation can run over the whole message with the digest field
// zeroed.
type Verifier interface {
	// AuthType returns the expected RFC 5880 Auth Type.
	AuthType() uint8

	// Verify checks that data[:c.Length] carries a valid auth
	// payload for the configured key. data MUST be at least
	// c.Length bytes long. The seqState argument tracks the
	// receiver-side replay floor (bfd.RcvAuthSeq) and, on success,
	// is advanced according to the Meticulous rules.
	//
	// Returns nil on success, ErrDigestMismatch on bad digest or
	// wrong key-id, ErrSequenceOutsideWindow on replay, and
	// ErrShortAuthBody on a truncated section.
	Verify(data []byte, c packet.Control, seqState *SeqState) error
}

// NewSigner returns a Signer for the given configuration or
// ErrUnsupportedType when the Auth Type is not implemented.
func NewSigner(cfg Settings) (Signer, error) {
	switch cfg.Type {
	case packet.AuthTypeKeyedSHA1, packet.AuthTypeMeticulousKeyedSHA1:
		// RFC 5880 Section 6.7.4.
		if len(cfg.Secret) > packet.KeyedSHA1KeyLenMax {
			return nil, ErrKeyLengthInvalid
		}
		return newSHA1Signer(cfg), nil
	case packet.AuthTypeKeyedMD5, packet.AuthTypeMeticulousKeyedMD5:
		// RFC 5880 Section 6.7.3.
		if len(cfg.Secret) > packet.KeyedMD5KeyLenMax {
			return nil, ErrKeyLengthInvalid
		}
		return newMD5Signer(cfg), nil
	case packet.AuthTypeSimplePassword:
		if !simplePasswordLenValid(len(cfg.Secret)) {
			return nil, ErrKeyLengthInvalid
		}
		return newSimpleSigner(cfg), nil
	}
	return nil, ErrUnsupportedType
}

// NewVerifier returns a Verifier for the given configuration or
// ErrUnsupportedType when the Auth Type is not implemented.
func NewVerifier(cfg Settings) (Verifier, error) {
	switch cfg.Type {
	case packet.AuthTypeKeyedSHA1, packet.AuthTypeMeticulousKeyedSHA1:
		// RFC 5880 Section 6.7.4.
		if len(cfg.Secret) > packet.KeyedSHA1KeyLenMax {
			return nil, ErrKeyLengthInvalid
		}
		return newSHA1Verifier(cfg), nil
	case packet.AuthTypeKeyedMD5, packet.AuthTypeMeticulousKeyedMD5:
		// RFC 5880 Section 6.7.3.
		if len(cfg.Secret) > packet.KeyedMD5KeyLenMax {
			return nil, ErrKeyLengthInvalid
		}
		return newMD5Verifier(cfg), nil
	case packet.AuthTypeSimplePassword:
		if !simplePasswordLenValid(len(cfg.Secret)) {
			return nil, ErrKeyLengthInvalid
		}
		return newSimpleVerifier(cfg), nil
	}
	return nil, ErrUnsupportedType
}
