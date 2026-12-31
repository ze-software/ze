// Design: docs/architecture/ldp/mpls-ldp.md -- a label that is not 20 bits ends the session
//
// These tests hand processMessages the labels of a peer at and past the edge of
// the 20-bit field, in both messages that carry one.
package ldp

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// labelMessageID is the Message ID of every message encodeLabelMessage builds.
const labelMessageID uint32 = 21

// encodeLabelMessage builds one message of msgType, as the body of a PDU, holding
// a FEC TLV for prefix and a Generic Label TLV whose value is written as given.
func encodeLabelMessage(msgType uint16, prefix netip.Prefix, labelValue []byte) []byte {
	var buf [256]byte
	off := encodeMessageHeader(buf[:], MessageHeader{Type: msgType, MessageID: labelMessageID})
	off += encodeFECTLV(buf[:], off, prefix)
	off += EncodeTLV(buf[off:], TLV{
		Type:   TLVTypeGenericLabel,
		Length: uint16(len(labelValue)),
		Value:  labelValue,
	})
	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))
	return buf[:off]
}

// labelOctets is the four-octet Label field holding label.
func labelOctets(label uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, label)
}

// TestSessionAcceptsLargestLabel gives an operational session a Label Mapping and
// a Label Withdraw that carry the largest label 20 bits hold.
//
// VALIDATES: each message reaches its callback with label 1048575, and ze writes
// nothing.
// PREVENTS: the range check refusing the last valid label, which would end a
// session with a conforming peer.
func TestSessionAcceptsLargestLabel(t *testing.T) {
	prefix := netip.MustParsePrefix("10.1.0.0/16")
	for _, tc := range []struct {
		name    string
		msgType uint16
	}{
		{"label mapping", MsgTypeLabelMapping},
		{"label withdraw", MsgTypeLabelWithdraw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local, remote := net.Pipe()
			defer func() { _ = local.Close() }()
			defer func() { _ = remote.Close() }()
			rx := operationalSession(local, DefaultHopCountMax)

			type received struct {
				msgType uint16
				fec     netip.Prefix
				label   uint32
			}
			var got []received
			err := rx.processMessages(encodeLabelMessage(tc.msgType, prefix, labelOctets(MaxLabel)),
				[4]byte{10, 0, 0, 2}, 0,
				func(lm labelMappingMessage, _ [4]byte) {
					got = append(got, received{MsgTypeLabelMapping, lm.FEC.Prefix, lm.Label})
				},
				func(lw labelWithdrawMessage, _ [4]byte) {
					got = append(got, received{MsgTypeLabelWithdraw, lw.FEC.Prefix, lw.Label})
				}, nil)
			if err != nil {
				t.Fatalf("processMessages: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("callbacks fired %d times, want 1", len(got))
			}
			if want := (received{tc.msgType, prefix, MaxLabel}); got[0] != want {
				t.Errorf("received %+v, want %+v", got[0], want)
			}
			expectNoWrite(t, remote)
		})
	}
}

// TestSessionRefusesMalformedLabel gives an operational session a Label Mapping
// and a Label Withdraw whose Generic Label TLV holds no 20-bit label.
//
// VALIDATES: neither callback fires, ze answers the fatal Malformed TLV Value
// Notification (0x80000008) that names the message, and processMessages returns
// an error, which ends the session.
// PREVENTS: one peer's label above 1048575 stored in the LIB, where sysrib
// refuses the replay batch that holds it together with every other peer's
// bindings, and a truncated label read as 0, which is Explicit NULL.
func TestSessionRefusesMalformedLabel(t *testing.T) {
	prefix := netip.MustParsePrefix("10.1.0.0/16")
	for _, msg := range []struct {
		name    string
		msgType uint16
	}{
		{"label mapping", MsgTypeLabelMapping},
		{"label withdraw", MsgTypeLabelWithdraw},
	} {
		for _, value := range []struct {
			name   string
			octets []byte
		}{
			{"one above the maximum", labelOctets(MaxLabel + 1)},
			{"every bit set", labelOctets(0xFFFFFFFF)},
			{"three octets", []byte{0, 0, 100}},
		} {
			t.Run(msg.name+" "+value.name, func(t *testing.T) {
				local, remote := net.Pipe()
				defer func() { _ = local.Close() }()
				defer func() { _ = remote.Close() }()
				rx := operationalSession(local, DefaultHopCountMax)

				fired := 0
				done := make(chan error, 1)
				go func() {
					done <- rx.processMessages(encodeLabelMessage(msg.msgType, prefix, value.octets),
						[4]byte{10, 0, 0, 2}, 0,
						func(labelMappingMessage, [4]byte) { fired++ },
						func(labelWithdrawMessage, [4]byte) { fired++ }, nil)
				}()

				status, referID, referType := readNotificationStatus(t, remote)
				const malformedTLVValue uint32 = 0x80000008 // RFC 5036 Section 3.9: E = 1, Status Data 0x00000008
				if status != malformedTLVValue {
					t.Errorf("status code = %#08x, want %#08x (Malformed TLV Value, E bit set)", status, malformedTLVValue)
				}
				if referID != labelMessageID {
					t.Errorf("status refers to message %d, want %d", referID, labelMessageID)
				}
				if referType != msg.msgType {
					t.Errorf("status refers to message type %#x, want %#x", referType, msg.msgType)
				}
				if err := <-done; !errors.Is(err, errMalformedTLVValue) {
					t.Errorf("processMessages error = %v, want errMalformedTLVValue", err)
				}
				if fired != 0 {
					t.Errorf("callbacks fired %d times, want 0: the malformed label was applied", fired)
				}
			})
		}
	}
}

// TestSessionIgnoresMappingWithoutMandatoryParameter gives an operational session
// a Label Mapping without its label, and one without its FEC.
//
// VALIDATES: the callback does not fire, ze answers the advisory Missing Message
// Parameters Notification (0x00000016) that names the message, the session goes
// on, and the report's code is one the recent-events doctor check declares.
// PREVENTS: an absent label stored and published as 0, which is Explicit NULL.
//
// MUTATION: drop the hasLabel refusal of decodeLabelMapping, and the first case
// is red.
func TestSessionIgnoresMappingWithoutMandatoryParameter(t *testing.T) {
	if !slices.Contains(diagnostic.EventCodes(), codeLDPMessageIgnored) {
		t.Errorf("%s is no event code", codeLDPMessageIgnored)
	}
	whole := encodeLabelMessage(MsgTypeLabelMapping, netip.MustParsePrefix("10.1.0.0/16"), labelOctets(100))
	labelStart := len(whole) - ldpTLVHdrLen - 4
	for _, tc := range []struct {
		name string
		tlv  []byte
	}{
		{"no label", whole[ldpMsgHdrLen:labelStart]},
		{"no FEC", whole[labelStart:]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local, remote := net.Pipe()
			defer func() { _ = local.Close() }()
			defer func() { _ = remote.Close() }()
			rx := operationalSession(local, DefaultHopCountMax)

			body := append([]byte(nil), whole[:ldpMsgHdrLen]...)
			body = append(body, tc.tlv...)
			binary.BigEndian.PutUint16(body[2:4], uint16(len(body)-ldpTLVHdrLen))

			fired := 0
			done := make(chan error, 1)
			go func() {
				done <- rx.processMessages(body, [4]byte{10, 0, 0, 2}, 0,
					func(labelMappingMessage, [4]byte) { fired++ }, nil, nil)
			}()

			status, referID, referType := readNotificationStatus(t, remote)
			const missingParameters uint32 = 0x00000016 // RFC 5036 Section 3.9: E = 0, Status Data 0x00000016
			if status != missingParameters {
				t.Errorf("status code = %#08x, want %#08x (Missing Message Parameters)", status, missingParameters)
			}
			if referID != labelMessageID {
				t.Errorf("status refers to message %d, want %d", referID, labelMessageID)
			}
			if referType != MsgTypeLabelMapping {
				t.Errorf("status refers to message type %#x, want %#x", referType, MsgTypeLabelMapping)
			}
			if err := <-done; err != nil {
				t.Errorf("processMessages = %v, want nil: the error is not fatal", err)
			}
			if fired != 0 {
				t.Errorf("callback fired %d times, want 0", fired)
			}
		})
	}
}
