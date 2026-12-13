// Design: docs/architecture/testing/interop.md -- non-vacuous RFC 9252 wire proof.
// Related: helper_srv6_identity.go -- the SDK filter that fills these receipts.
package bgp

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	srv6IdentityA = "2001:db8:9252::9"
	srv6IdentityB = "2001:db8:9252::77"
	// Label-Index Reserved/Flags pass unchanged on IPv6 unicast: RFC 8669
	// Section 3.1 has the TLV ignored outside labeled unicast, and Ze clears
	// its fields only there (clearLabelIndexTLVs), so the dirty form is wanted.
	srv6IdentityLabel      = "01000700000000000064"
	srv6IdentityDirtyLabel = "010007a1b2c300000064"
	// L3 End.DT46 carries three nonzero Reserved fields, unknown sub-TLV
	// f0 and unknown sub-sub-TLV ee. L2 Service belongs on an EVPN carrier,
	// so generic type-6 stripping remains a code-regression assertion.
	srv6IdentityServices = "05002da50100235a20010db8000000000000000000000001000014c3010006281810000000ee00027788f00003990011"
	srv6IdentityOther    = "c80003aabbcc0300080000003e800003e8"
)

// srv6IdentityCall is a receipt from the real SDK callback, not an oracle verdict.
type srv6IdentityCall struct {
	Peer   string           `json:"peer"`
	Input  string           `json:"input"`
	Output string           `json:"output"`
	Action sdk.FilterAction `json:"action"`
}

// srv6IdentityPolicyReceipt is a snapshot of all callback attempts. Attempts
// saturates at five. The RIB exports three announcements. The helper can
// also record a fourth EOR when exercised directly. It retains the first failure.
type srv6IdentityPolicyReceipt struct {
	Attempts uint8                `json:"attempts"`
	Failure  string               `json:"failure"`
	Calls    []srv6IdentityCall   `json:"calls"`
	Rejected srv6IdentityRejected `json:"rejected"`
}

// srv6IdentityRejected retains the first failure's callback input, not a guessed
// interpretation. Input holds at most 4096 bytes encoded as hex; Octets records
// the original length. The empty value means no rejected callback.
type srv6IdentityRejected struct {
	Peer      string `json:"peer"`
	Direction string `json:"direction"`
	Filter    string `json:"filter"`
	Input     string `json:"input"`
	Octets    int    `json:"octets"`
}

// srv6IdentityAttributes parses this fixture's UPDATE boundary independently of
// the production Prefix-SID parser/rewriter. Values borrow the caller's bytes.
func srv6IdentityAttributes(body []byte) (map[byte][]byte, error) {
	if len(body) < 4 {
		return nil, errors.New("short UPDATE body")
	}
	if binary.BigEndian.Uint16(body[:2]) != 0 {
		return nil, errors.New("unexpected legacy withdrawals")
	}
	if int(binary.BigEndian.Uint16(body[2:4])) != len(body)-4 {
		return nil, errors.New("attribute length mismatch or unexpected legacy NLRI")
	}
	attributes := make(map[byte][]byte)
	for cursor := 4; cursor < len(body); {
		if len(body)-cursor < 3 {
			return nil, errors.New("short attribute header")
		}
		flags, code := body[cursor], body[cursor+1]
		length, header := int(body[cursor+2]), 3
		if flags&0x10 != 0 {
			if len(body)-cursor < 4 {
				return nil, errors.New("short extended attribute header")
			}
			length, header = int(binary.BigEndian.Uint16(body[cursor+2:cursor+4])), 4
		}
		if length > len(body)-cursor-header {
			return nil, errors.New("truncated attribute value")
		}
		if _, duplicate := attributes[code]; duplicate {
			return nil, fmt.Errorf("duplicate attribute %d", code)
		}
		attributes[code] = body[cursor+header : cursor+header+length]
		cursor += header + length
	}
	return attributes, nil
}

func srv6IdentityPrefix(reach []byte, nextHop string) (int, error) {
	if len(reach) != 30 {
		return 0, fmt.Errorf("MP_REACH length %d, want 30", len(reach))
	}
	if !bytes.Equal(reach[:4], []byte{0, 2, 1, 16}) {
		return 0, fmt.Errorf("wrong negotiated carrier %x", reach[:4])
	}
	hop := netip.MustParseAddr(nextHop).As16()
	if !bytes.Equal(reach[4:20], hop[:]) {
		return 0, fmt.Errorf("next hop %x, want %s", reach[4:20], nextHop)
	}
	if !bytes.Equal(reach[20:29], []byte{0, 64, 0x20, 1, 0x0d, 0xb8, 0x92, 0x52, 0}) {
		return 0, fmt.Errorf("wrong Reserved/NLRI %x", reach[20:])
	}
	if reach[29] < 1 {
		return 0, errors.New("unexpected prefix zero")
	}
	if reach[29] > 3 {
		return 0, errors.New("unexpected prefix above three")
	}
	return int(reach[29]), nil
}

// srv6IdentitySemanticError identifies a mismatch only after a complete capture
// passes every non-semantic fence. Its empty value is an empty diagnostic.
type srv6IdentitySemanticError string

func (err srv6IdentitySemanticError) Error() string { return string(err) }

// requireSRv6IdentityWire requires a real subject, a separate attribute-free
// control, and a later FIFO fence on the original session. Absence alone never
// passes. OPEN-only relays preserve every UPDATE exactly as Ze emitted it.
func requireSRv6IdentityWire(capture string, changed bool) error {
	hop := srv6IdentityA
	wantSID := srv6IdentityDirtyLabel + srv6IdentityServices + srv6IdentityOther
	if changed {
		hop = srv6IdentityB
		wantSID = srv6IdentityDirtyLabel + srv6IdentityOther
	}
	var seen [4]int
	initialEOR := false
	var semanticErr error
	opens, keepalives := 0, 0
	for line := range strings.SplitSeq(strings.TrimSpace(capture), "\n") {
		var row extendedRelayFrame
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return err
		}
		frame, err := hex.DecodeString(row.Original)
		if err != nil {
			return err
		}
		if len(frame) < 19 {
			return errors.New("short captured BGP frame")
		}
		if int(binary.BigEndian.Uint16(frame[16:18])) != len(frame) {
			return errors.New("captured BGP length mismatch")
		}
		for _, octet := range frame[:16] {
			if octet != 0xff {
				return errors.New("captured BGP marker mismatch")
			}
		}
		// The wire type is open input; reject all non-fixture message types.
		switch frame[18] {
		case 1:
			opens++
		case 4:
			keepalives++
		case 2:
			if row.Delivered != "" {
				return errors.New("relay altered an UPDATE")
			}
			attrs, err := srv6IdentityAttributes(frame[19:])
			if err != nil {
				return err
			}
			// Ze's own IPv6 EOR uses the extended MP_UNREACH length.
			// It precedes the readiness token that releases the injector.
			if !initialEOR {
				if opens != 1 {
					return errors.New("receiver EOR before OPEN")
				}
				if keepalives == 0 {
					return errors.New("receiver EOR before KEEPALIVE")
				}
				if !bytes.Equal(frame[19:], []byte{0, 0, 0, 7, 0x90, 15, 0, 3, 0, 2, 1}) {
					return fmt.Errorf("first receiver UPDATE %x, want the initial IPv6 EOR", frame)
				}
				initialEOR = true
				continue
			}
			prefix, err := srv6IdentityPrefix(attrs[14], hop)
			if err != nil {
				return err
			}
			if _, found := attrs[15]; found {
				return errors.New("unexpected MP_UNREACH alongside subject")
			}
			if !bytes.Equal(attrs[1], []byte{0}) {
				return errors.New("subject ORIGIN changed")
			}
			if !bytes.Equal(attrs[2], []byte{2, 2, 0, 0, 0xfd, 0xe9, 0, 0, 0xfd, 0xec}) {
				return fmt.Errorf("AS_PATH %x, want 65001 65004", attrs[2])
			}
			if prefix == 1 {
				if hex.EncodeToString(attrs[40]) != wantSID {
					// A mismatching subject alone proves nothing about the rest
					// of the stream. Structural/control failures take precedence.
					semanticErr = fmt.Errorf("RFC9252 selective semantics changed=%t: Prefix-SID=%x want=%s", changed, attrs[40], wantSID)
				}
			} else if _, found := attrs[40]; found {
				return fmt.Errorf("attribute-free control %d acquired Prefix-SID", prefix)
			}
			seen[prefix]++
			if prefix == 3 {
				if seen[1] != 1 {
					return errors.New("FIFO fence arrived without exactly one subject")
				}
				if seen[2] != 1 {
					return errors.New("FIFO fence arrived without exactly one distinct control")
				}
			}
		default:
			return fmt.Errorf("unexpected BGP message %d (including NOTIFICATION)", frame[18])
		}
	}
	if opens != 1 {
		return fmt.Errorf("captured %d OPENs, want original session only", opens)
	}
	if keepalives == 0 {
		return errors.New("capture has no session KEEPALIVE")
	}
	for prefix := 1; prefix <= 3; prefix++ {
		if seen[prefix] != 1 {
			return fmt.Errorf("prefix %d captured %d times, want one", prefix, seen[prefix])
		}
	}
	if semanticErr != nil {
		return srv6IdentitySemanticError(semanticErr.Error())
	}
	return nil
}

func requireSRv6IdentitySourceMarker(fixture string) error {
	const marker = "action=send:conn=1:seq=3:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001D0200000006800F03000201"
	sends := 0
	for line := range strings.SplitSeq(fixture, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "action=send:") {
			continue
		}
		sends++
		if sends == 4 {
			if !strings.EqualFold(line, marker) {
				return fmt.Errorf("fourth injector send %q, want the exact IPv6 EOR", line)
			}
		}
	}
	if sends != 4 {
		return fmt.Errorf("injector sends=%d, want three announcements and one IPv6 EOR", sends)
	}
	return nil
}

func requireSRv6IdentityIngress(output, source string, updates, markers uint64) error {
	var detail struct {
		Peers []struct {
			Address string  `json:"address"`
			Updates *uint64 `json:"updates-received"`
			Markers *uint64 `json:"eor-received"`
		} `json:"peers"`
	}
	if err := json.Unmarshal([]byte(output), &detail); err != nil {
		return err
	}
	for _, peer := range detail.Peers {
		if peer.Address != source {
			continue
		}
		if peer.Updates == nil {
			return errors.New("injector updates-received absent")
		}
		if peer.Markers == nil {
			return errors.New("injector eor-received absent")
		}
		if *peer.Updates != updates {
			return fmt.Errorf("injector updates-received=%d, want %d", *peer.Updates, updates)
		}
		if *peer.Markers != markers {
			return fmt.Errorf("injector eor-received=%d, want %d", *peer.Markers, markers)
		}
		return nil
	}
	return fmt.Errorf("injector %s absent", source)
}

func requireSRv6IdentityRIBPolicy(output, peer string) error {
	return requireSRv6IdentityCallbacks(output, peer, 3)
}

func requireSRv6IdentityCallbacks(output, peer string, attempts uint8) error {
	var receipt srv6IdentityPolicyReceipt
	if err := json.Unmarshal([]byte(output), &receipt); err != nil {
		return err
	}
	if receipt.Attempts != attempts {
		return fmt.Errorf("SDK callback attempts=%d (five means five or more), want %d", receipt.Attempts, attempts)
	}
	if receipt.Failure != "" {
		return fmt.Errorf("SDK callback failure retained: %s", receipt.Failure)
	}
	if receipt.Rejected != (srv6IdentityRejected{}) {
		return errors.New("SDK callback rejected-input evidence exists without failure text")
	}
	if len(receipt.Calls) != int(attempts) {
		return fmt.Errorf("SDK callback receipts=%d, want %d", len(receipt.Calls), attempts)
	}
	for index, call := range receipt.Calls {
		if call.Peer != peer {
			return fmt.Errorf("policy ran for %s, want only %s", call.Peer, peer)
		}
		before, err := hex.DecodeString(call.Input)
		if err != nil {
			return err
		}
		after, err := hex.DecodeString(call.Output)
		if err != nil {
			return err
		}
		if index == 3 {
			// Literal oracle independent of the helper's EOR discriminator:
			// zero legacy withdrawals, six attribute octets, MP_UNREACH v6/u.
			if call.Input != "00000006800f03000201" || !bytes.Equal(before, after) {
				return errors.New("fourth SDK callback is not the exact unchanged IPv6 EOR")
			}
			if call.Action != sdk.FilterAccept {
				return errors.New("SDK policy did not accept IPv6 EOR unchanged")
			}
			continue
		}
		if call.Action != sdk.FilterModify {
			return errors.New("SDK policy did not modify announcement next hop")
		}
		input, err := srv6IdentityAttributes(before)
		if err != nil {
			return err
		}
		result, err := srv6IdentityAttributes(after)
		if err != nil {
			return err
		}
		prefix, err := srv6IdentityPrefix(input[14], srv6IdentityA)
		if err != nil {
			return err
		}
		outPrefix, err := srv6IdentityPrefix(result[14], srv6IdentityB)
		if err != nil {
			return err
		}
		if prefix != outPrefix {
			return errors.New("SDK policy changed NLRI")
		}
		if prefix != index+1 {
			return errors.New("SDK policy announcement population is duplicated or out of order")
		}
		if len(input) != len(result) {
			return errors.New("SDK policy changed attribute inventory")
		}
		for code, value := range input {
			if code == 14 {
				continue
			}
			if !bytes.Equal(value, result[code]) {
				return fmt.Errorf("SDK policy modified non-next-hop attribute %d", code)
			}
		}
		if prefix == 1 {
			want := srv6IdentityDirtyLabel + srv6IdentityServices + srv6IdentityOther
			if hex.EncodeToString(input[40]) != want {
				return fmt.Errorf("public policy did not receive complete original Prefix-SID: %x", input[40])
			}
		} else if _, present := input[40]; present {
			return errors.New("SDK policy control unexpectedly carries Prefix-SID")
		}
	}
	return nil
}
