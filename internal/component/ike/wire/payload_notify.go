// Design: docs/architecture/wire/buffer-writer.md — buffer-first encoding
// RFC: standards/rfc/short/rfc7296.md — Notify payload (Section 3.10)
package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// ErrSetWindowSizeLength reports SET_WINDOW_SIZE notification data whose length is not
// exactly 4 octets. RFC 7296 Section 3.10.1 gives the notification a fixed body, so a
// body of another length is refused rather than truncated or zero-extended.
var ErrSetWindowSizeLength = errors.New("set-window-size notification data length")

// ParseSetWindowSize reads the window a peer promises to keep from the Notification
// Data of a SET_WINDOW_SIZE notify.
//
// RFC 7296 Section 2.3 MUST: "The data associated with a SET_WINDOW_SIZE notification
// MUST be 4 octets long and contain the big endian representation of the number of
// messages the sender promises to keep". The length is exact, so 3 octets and 5 octets
// are both refused, and the four octets are read big-endian.
func ParseSetWindowSize(data []byte) (uint32, error) {
	if len(data) != 4 {
		return 0, fmt.Errorf("%w: %d octets, want 4", ErrSetWindowSizeLength, len(data))
	}
	return binary.BigEndian.Uint32(data), nil
}

// Notify message types (RFC 7296 Section 3.10.1).
const (
	NotifyUnsupportedCriticalPayload uint16 = 1
	NotifyInvalidIKESPI              uint16 = 4
	NotifyInvalidMajorVersion        uint16 = 5
	NotifyInvalidSyntax              uint16 = 7
	NotifyInvalidMessageID           uint16 = 9
	NotifyInvalidSPI                 uint16 = 11
	NotifyNoProposalChosen           uint16 = 14
	NotifyInvalidKEPayload           uint16 = 17
	NotifyAuthenticationFailed       uint16 = 24
	NotifySinglePairRequired         uint16 = 34
	NotifyNoAdditionalSAs            uint16 = 35
	NotifyInternalAddressFailure     uint16 = 36
	NotifyFailedCPRequired           uint16 = 37
	NotifyTSUnacceptable             uint16 = 38
	NotifyInvalidSelectors           uint16 = 39
	NotifyUnacceptableAddresses      uint16 = 40
	NotifyUnexpectedNATDetected      uint16 = 41
	NotifyTemporaryFailure           uint16 = 43
	NotifyChildSANotFound            uint16 = 44

	NotifyInitialContact            uint16 = 16384
	NotifySetWindowSize             uint16 = 16385
	NotifyAdditionalTSPossible      uint16 = 16386
	NotifyIPCompSupported           uint16 = 16387
	NotifyNATDetectionSourceIP      uint16 = 16388
	NotifyNATDetectionDestIP        uint16 = 16389
	NotifyCookie                    uint16 = 16390
	NotifyUseTransportMode          uint16 = 16391
	NotifyHTTPCertLookupSupported   uint16 = 16392
	NotifyRekeySA                   uint16 = 16393
	NotifyESPTFCPaddingNotSupported uint16 = 16394
	NotifyNonFirstFragmentsAlso     uint16 = 16395
	// RFC 4555 Section 4: Protocol ID and SPI Size are zero for these notifies.
	NotifyMobikeSupported       uint16 = 16396
	NotifyAdditionalIP4Address  uint16 = 16397
	NotifyAdditionalIP6Address  uint16 = 16398
	NotifyNoAdditionalAddresses uint16 = 16399
	NotifyUpdateSAAddresses     uint16 = 16400
	NotifyCookie2               uint16 = 16401
	NotifyNoNATsAllowed         uint16 = 16402
	// NotifyMultipleAuthSupported announces that the sender supports multiple
	// authentication exchanges. It is a status notify with no data.
	//
	// RFC 4739 Section 3.1: "The MULTIPLE_AUTH_SUPPORTED notification is included in
	// the IKE_SA_INIT response or the first IKE_AUTH request to indicate that the peer
	// supports this specification."
	//
	// RFC 4739 Section 3.1: "The Protocol ID and SPI Size fields MUST be set to zero,
	// and there is no data associated with this Notify type."
	NotifyMultipleAuthSupported uint16 = 16404
	// NotifyAnotherAuthFollows announces that the sender starts another
	// authentication exchange in its next IKE_AUTH message.
	//
	// RFC 4739 Section 3.2: "The ANOTHER_AUTH_FOLLOWS notification payload is included
	// in an IKE_AUTH message containing an AUTH payload to indicate that the peer wants
	// to continue with another authentication exchange."
	//
	// RFC 4739 Section 3.2: "The Protocol ID and SPI Size fields MUST be set to zero,
	// and there is no data associated with this Notify type."
	NotifyAnotherAuthFollows      uint16 = 16405
	NotifyFragmentationSupported  uint16 = 16430
	NotifySignatureHashAlgorithms uint16 = 16431

	// NotifyZePathProbePadding is the status notify Ze's padded path probe carries: one
	// per INFORMATIONAL request, its Notification Data sized so the datagram reaches
	// the wire size the MTU diagnostic asked for (engine/probe.go). It is a status
	// type in the private-use range (40960-65535, IANA "IKEv2 Notify Message Status
	// Types"), so a peer that does not know it ignores it and still answers.
	//
	// RFC 7296 Section 3.10.1: "Notify payloads with status types MAY be added to any
	// message and MUST be ignored if not recognized."
	//
	// The value sits at the top of the range rather than at its floor: strongSwan
	// spends 40960 and its neighbors on its own mediation and RADIUS notifies, and a
	// peer that recognizes a private value acts on it.
	NotifyZePathProbePadding uint16 = 65280
)

// NotifyStatusFloor is the first notify message type that reports status.
//
// RFC 7296 Section 3.10.1: "Types in the range 0 - 16383 are intended for reporting
// errors." Every type at or above this floor is a status type.
const NotifyStatusFloor uint16 = 16384

// notifyTypeNames is the registry of every notify message type this implementation
// understands. It is the single source for recognition and for log text, so a new
// constant is registered here beside its declaration and nowhere else
// (ai/rules/evidence.md).
var notifyTypeNames = map[uint16]string{
	NotifyUnsupportedCriticalPayload: "UNSUPPORTED_CRITICAL_PAYLOAD",
	NotifyInvalidIKESPI:              "INVALID_IKE_SPI",
	NotifyInvalidMajorVersion:        "INVALID_MAJOR_VERSION",
	NotifyInvalidSyntax:              "INVALID_SYNTAX",
	NotifyInvalidMessageID:           "INVALID_MESSAGE_ID",
	NotifyInvalidSPI:                 "INVALID_SPI",
	NotifyNoProposalChosen:           "NO_PROPOSAL_CHOSEN",
	NotifyInvalidKEPayload:           "INVALID_KE_PAYLOAD",
	NotifyAuthenticationFailed:       "AUTHENTICATION_FAILED",
	NotifySinglePairRequired:         "SINGLE_PAIR_REQUIRED",
	NotifyNoAdditionalSAs:            "NO_ADDITIONAL_SAS",
	NotifyInternalAddressFailure:     "INTERNAL_ADDRESS_FAILURE",
	NotifyFailedCPRequired:           "FAILED_CP_REQUIRED",
	NotifyTSUnacceptable:             "TS_UNACCEPTABLE",
	NotifyInvalidSelectors:           "INVALID_SELECTORS",
	NotifyUnacceptableAddresses:      "UNACCEPTABLE_ADDRESSES",
	NotifyUnexpectedNATDetected:      "UNEXPECTED_NAT_DETECTED",
	NotifyTemporaryFailure:           "TEMPORARY_FAILURE",
	NotifyChildSANotFound:            "CHILD_SA_NOT_FOUND",

	NotifyInitialContact:            "INITIAL_CONTACT",
	NotifySetWindowSize:             "SET_WINDOW_SIZE",
	NotifyAdditionalTSPossible:      "ADDITIONAL_TS_POSSIBLE",
	NotifyIPCompSupported:           "IPCOMP_SUPPORTED",
	NotifyNATDetectionSourceIP:      "NAT_DETECTION_SOURCE_IP",
	NotifyNATDetectionDestIP:        "NAT_DETECTION_DESTINATION_IP",
	NotifyCookie:                    "COOKIE",
	NotifyUseTransportMode:          "USE_TRANSPORT_MODE",
	NotifyHTTPCertLookupSupported:   "HTTP_CERT_LOOKUP_SUPPORTED",
	NotifyRekeySA:                   "REKEY_SA",
	NotifyESPTFCPaddingNotSupported: "ESP_TFC_PADDING_NOT_SUPPORTED",
	NotifyNonFirstFragmentsAlso:     "NON_FIRST_FRAGMENTS_ALSO",
	NotifyMobikeSupported:           "MOBIKE_SUPPORTED",
	NotifyAdditionalIP4Address:      "ADDITIONAL_IP4_ADDRESS",
	NotifyAdditionalIP6Address:      "ADDITIONAL_IP6_ADDRESS",
	NotifyNoAdditionalAddresses:     "NO_ADDITIONAL_ADDRESSES",
	NotifyUpdateSAAddresses:         "UPDATE_SA_ADDRESSES",
	NotifyCookie2:                   "COOKIE2",
	NotifyNoNATsAllowed:             "NO_NATS_ALLOWED",
	NotifyMultipleAuthSupported:     "MULTIPLE_AUTH_SUPPORTED",
	NotifyAnotherAuthFollows:        "ANOTHER_AUTH_FOLLOWS",
	NotifyFragmentationSupported:    "IKEV2_FRAGMENTATION_SUPPORTED",
	NotifySignatureHashAlgorithms:   "SIGNATURE_HASH_ALGORITHMS",
	NotifyZePathProbePadding:        "ZE_PATH_PROBE_PADDING",
}

// NotifyIsError reports whether a notify message type reports an error.
//
// RFC 7296 Section 3.10.1 splits the number space at 16384. The two halves get
// opposite treatment on receipt, so the split is a named test rather than a literal
// repeated at each reader.
func NotifyIsError(t uint16) bool { return t < NotifyStatusFloor }

// NotifyTypeRecognized reports whether this implementation understands a notify
// message type.
//
// It fails closed. A type absent from the registry reads false, so an unknown value
// can never pass as understood (ai/rules/evidence.md).
//
// It answers about the NAME and never about the standard. Use NotifyRFCDefined for
// the second question: the registry holds every type ze can spell, which since the
// path probe landed is a wider set than the types RFC 7296 defines.
func NotifyTypeRecognized(t uint16) bool {
	_, ok := notifyTypeNames[t]
	return ok
}

// notifyTypePrivate names the registry members RFC 7296 does NOT define. They are
// registered so a log line can spell them, and for no other reason.
//
// The set exists because one map cannot answer two questions. Until the path probe
// there was no difference between "ze can name this type" and "RFC 7296 defines
// this type", so NotifyTypeRecognized answered both and a test read it as the
// second. Adding a private-use member made the two sets differ, silently: the test
// kept passing while its conclusion stopped following (ai/rules/principles.md, one
// fact declared once).
var notifyTypePrivate = map[uint16]struct{}{
	NotifyZePathProbePadding: {},
}

// notifyRFCDefined reports whether RFC 7296 defines this notify message type, as
// distinct from ze merely being able to name it.
//
// The distinction is an obligation, not bookkeeping. RFC 7296 Section 2.21.2:
// "Extension documents may define new error notifications with these semantics, but
// MUST NOT use them unless the peer has been shown to understand them, such as by
// using the Vendor ID payload." Section 3.10.1 puts errors in "the range 0 - 16383"
// and has an unrecognized STATUS type ignored instead. So a private ERROR type ze
// transmits violates 2.21.2, while a private STATUS type does not, and only a reader
// that can tell RFC-defined from merely-named can enforce it.
func notifyRFCDefined(t uint16) bool {
	if _, private := notifyTypePrivate[t]; private {
		return false
	}
	return NotifyTypeRecognized(t)
}

// notifyPrivateTypes answers the private-use members in a fixed order, so the
// guard below can hold the WHOLE set to the status-type rule rather than only the
// members some source happens to reference today.
func notifyPrivateTypes() []uint16 {
	types := make([]uint16, 0, len(notifyTypePrivate))
	for t := range notifyTypePrivate {
		types = append(types, t)
	}
	slices.Sort(types)
	return types
}

// notifyTypeUnrecognized is the name NotifyTypeName returns for a type the
// registry does not hold. It is named because the tests that pin the
// fail-closed behavior compare against it.
const notifyTypeUnrecognized = "UNRECOGNIZED"

// NotifyTypeName returns the RFC name of a notify message type for log text, or
// notifyTypeUnrecognized when the registry holds no entry.
func NotifyTypeName(t uint16) string {
	if name, ok := notifyTypeNames[t]; ok {
		return name
	}
	return notifyTypeUnrecognized
}

// PayloadNotify is the Notify payload (type 41).
type PayloadNotify struct {
	ProtocolID       uint8
	SPISize          uint8
	NotifyMsgType    uint16
	SPI              []byte
	NotificationData []byte
}

func (p *PayloadNotify) Type() uint8 { return PayloadTypeNotify }

// spiLen reports how many SPI octets WriteTo writes. The SPI field is filled only
// when SPISize is set and the SPI slice holds at least that many octets. Every other
// case leaves the field empty, which drives the Protocol ID rule in WriteTo.
func (p *PayloadNotify) spiLen() int {
	if p.SPISize > 0 && len(p.SPI) >= int(p.SPISize) {
		return int(p.SPISize)
	}
	return 0
}

func (p *PayloadNotify) WriteTo(buf []byte, off int) int {
	spiLen := p.spiLen()
	// RFC 7296 Section 3.10 MUST: "If the SPI field is empty, this field MUST be sent
	// as zero". The Protocol ID and the SPI Size octets both follow the SPI octets that
	// are written, so a stale Protocol ID never reaches a peer beside an empty SPI.
	if spiLen == 0 {
		buf[off] = 0
		buf[off+1] = 0
	} else {
		buf[off] = p.ProtocolID
		buf[off+1] = p.SPISize
	}
	binary.BigEndian.PutUint16(buf[off+2:], p.NotifyMsgType)
	n := 4
	if spiLen > 0 {
		copy(buf[off+n:], p.SPI[:spiLen])
		n += spiLen
	}
	copy(buf[off+n:], p.NotificationData)
	n += len(p.NotificationData)
	return n
}

func (p *PayloadNotify) Len() int {
	return 4 + p.spiLen() + len(p.NotificationData)
}

func (p *PayloadNotify) ReadFrom(data []byte) error {
	if len(data) < 4 {
		return ErrTruncated
	}
	p.ProtocolID = data[0]
	p.SPISize = data[1]
	p.NotifyMsgType = binary.BigEndian.Uint16(data[2:4])
	off := 4
	if int(p.SPISize) > len(data)-off {
		return ErrTruncated
	}
	if p.SPISize > 0 {
		// RFC 7296 Section 3.10 MUST: "For notifications concerning Child SAs, this
		// field MUST contain either (2) to indicate AH or (3) to indicate ESP". A
		// notification about the IKE SA carries an empty SPI field, so an SPI here
		// always names a Child SA. No other Protocol ID value is valid.
		if p.ProtocolID != ProtocolAH && p.ProtocolID != ProtocolESP {
			return ErrNotifyProtocolID
		}
		p.SPI = make([]byte, p.SPISize)
		copy(p.SPI, data[off:off+int(p.SPISize)])
		off += int(p.SPISize)
	} else {
		// RFC 7296 Section 3.10 MUST: beside an empty SPI field the Protocol ID "MUST
		// be ignored on receipt". The octet is discarded here, so no later reader can
		// act on a value that the RFC declares dead.
		p.ProtocolID = 0
		p.SPI = nil
	}
	if off < len(data) {
		p.NotificationData = make([]byte, len(data)-off)
		copy(p.NotificationData, data[off:])
	}
	return nil
}
