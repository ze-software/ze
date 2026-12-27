// Design: docs/architecture/aaa-tacacs.md
// Related: client.go -- validates replies before retaining a connection.
// Related: authen.go, author.go, acct.go -- decode validated bodies.
// RFC 8907 Sections 4.5, 5.2, 6.2 and 7.2 -- see standards/rfc/short/rfc8907.md.
package tacacs

import (
	"encoding/binary"
	"fmt"
)

// replyTextError reports that a reply's component lengths consumed the entire
// decrypted body (so the shared secret matched and status is known), while a
// display-text field contains a byte outside printable US-ASCII (RFC 8907
// Section 3.7). cause names only the field and byte offset, never the bytes.
type replyTextError struct {
	kind    uint8
	status  uint8
	bodyLen int
	cause   error
}

func (e replyTextError) Error() string { return e.cause.Error() }

func (e replyTextError) Unwrap() error { return e.cause }

// isRefusalStatus reports whether status is a terminal refusal for kind:
// FAIL, RESTART or FOLLOW for authentication; FAIL or FOLLOW for authorization.
func isRefusalStatus(kind, status uint8) bool {
	switch kind {
	case typeAuthentication:
		switch status {
		case AuthenStatusFail, AuthenStatusRestart, AuthenStatusFollow:
			return true
		}
	case typeAuthorization:
		switch status {
		case AuthorStatusFail, AuthorStatusFollow:
			return true
		}
	}
	return false
}

// validateReplyBody checks lengths before any field is interpreted. Body layouts
// (byte offsets) are:
//
// Authentication: [0 status][1 flags][2:4 msg len][4:6 data len][6: msg, data]
// Authorization:  [0 status][1 argc ][2:4 msg len][4:6 data len][6: arg lengths]
//
//	[6+argc: msg, data, args]
//
// Accounting:     [0:2 msg len][2:4 data len][4 status][5: msg, data]
//
// When lengths do not add up, validateReplyBody returns (0, ErrBadSecret) per
// RFC 8907 Section 4.5. When lengths add up and only display text is invalid,
// it returns (status, replyTextError) so the client can judge status before
// discarding invalid text, while body decoders still reject the body.
//
// The header's uint32 length bounds body. No wire-controlled allocation is made.
func validateReplyBody(kind uint8, body []byte) (uint8, error) {
	fixed := 6
	if kind == typeAccounting {
		fixed = 5
	}
	if len(body) < fixed {
		return 0, ErrBadSecret
	}
	status := body[0]
	messageLen, dataLen := 0, 0
	if kind == typeAccounting {
		status = body[4]
		messageLen = int(binary.BigEndian.Uint16(body[0:2]))
		dataLen = int(binary.BigEndian.Uint16(body[2:4]))
	}
	argCount := 0
	if kind == typeAuthorization {
		argCount = int(body[1])
	}
	if kind != typeAccounting {
		messageLen = int(binary.BigEndian.Uint16(body[2:4]))
		dataLen = int(binary.BigEndian.Uint16(body[4:6]))
	}
	if len(body) < fixed+argCount {
		return 0, ErrBadSecret
	}
	total := fixed + argCount + messageLen + dataLen
	for _, length := range body[fixed : fixed+argCount] {
		total += int(length)
	}
	// RFC 8907 Section 4.5: "If the sum is not identical to the cleartext
	// datalength value from the header, the packet MUST be discarded and an
	// ERROR signaled."
	if total != len(body) {
		return 0, ErrBadSecret
	}
	messageOff := fixed + argCount
	if err := validateText(string(body[messageOff : messageOff+messageLen])); err != nil {
		return status, replyTextError{
			kind:    kind,
			status:  status,
			bodyLen: len(body),
			cause:   fmt.Errorf("reply server message: %w", err),
		}
	}
	// Authentication data is expressly binary (Section 5.2). Authorization
	// and accounting data are display strings (Sections 6.2 and 7.2).
	if kind != typeAuthentication {
		if err := validateText(string(body[messageOff+messageLen:])); err != nil {
			return status, replyTextError{
				kind:    kind,
				status:  status,
				bodyLen: len(body),
				cause:   fmt.Errorf("reply data or arguments: %w", err),
			}
		}
	}
	return status, nil
}
