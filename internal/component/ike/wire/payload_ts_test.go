package wire

import (
	"bytes"
	"errors"
	"testing"
)

func TestPayloadTSRoundtrip(t *testing.T) {
	p := PayloadTS{
		TSPayloadType: PayloadTypeTSi,
		TrafficSelectors: []TrafficSelector{
			{
				TSType:       TSTypeIPv4AddrRange,
				IPProtocol:   0,
				StartPort:    0,
				EndPort:      65535,
				StartAddress: []byte{10, 0, 0, 0},
				EndAddress:   []byte{10, 0, 0, 255},
			},
			{
				TSType:       TSTypeIPv6AddrRange,
				IPProtocol:   6,
				StartPort:    80,
				EndPort:      443,
				StartAddress: make([]byte, 16),
				EndAddress:   []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
			},
		},
	}

	buf := make([]byte, 512)
	n := p.WriteTo(buf, 0)

	got := PayloadTS{TSPayloadType: PayloadTypeTSi}
	if err := got.ReadFrom(buf[:n]); err != nil {
		t.Fatalf("ReadFrom: %v", err)
	}
	if len(got.TrafficSelectors) != 2 {
		t.Fatalf("got %d selectors, want 2", len(got.TrafficSelectors))
	}

	ts0 := got.TrafficSelectors[0]
	if ts0.TSType != TSTypeIPv4AddrRange {
		t.Errorf("ts[0].TSType = %d, want %d", ts0.TSType, TSTypeIPv4AddrRange)
	}
	if ts0.StartPort != 0 || ts0.EndPort != 65535 {
		t.Errorf("ts[0] ports = %d-%d, want 0-65535", ts0.StartPort, ts0.EndPort)
	}
	if !bytes.Equal(ts0.StartAddress, []byte{10, 0, 0, 0}) {
		t.Errorf("ts[0].StartAddress = %v, want 10.0.0.0", ts0.StartAddress)
	}
	if !bytes.Equal(ts0.EndAddress, []byte{10, 0, 0, 255}) {
		t.Errorf("ts[0].EndAddress = %v, want 10.0.0.255", ts0.EndAddress)
	}

	ts1 := got.TrafficSelectors[1]
	if ts1.TSType != TSTypeIPv6AddrRange {
		t.Errorf("ts[1].TSType = %d, want %d", ts1.TSType, TSTypeIPv6AddrRange)
	}
	if ts1.IPProtocol != 6 {
		t.Errorf("ts[1].IPProtocol = %d, want 6", ts1.IPProtocol)
	}
	if ts1.StartPort != 80 || ts1.EndPort != 443 {
		t.Errorf("ts[1] ports = %d-%d, want 80-443", ts1.StartPort, ts1.EndPort)
	}
}

func makeIPv4Selectors(count int) []TrafficSelector {
	out := make([]TrafficSelector, count)
	for i := range count {
		hi := byte(i >> 8)
		lo := byte(i & 0xff)
		out[i] = TrafficSelector{
			TSType:       TSTypeIPv4AddrRange,
			IPProtocol:   0,
			StartPort:    0,
			EndPort:      65535,
			StartAddress: []byte{10, hi, lo, 0},
			EndAddress:   []byte{10, hi, lo, 255},
		}
	}
	return out
}

func sentinelFilled(size int, fill byte) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = fill
	}
	return b
}

func assertAllByte(t *testing.T, label string, data []byte, want byte) {
	t.Helper()
	for i, b := range data {
		if b != want {
			t.Fatalf("%s: byte[%d] = 0x%02x, want untouched sentinel 0x%02x", label, i, b, want)
		}
	}
}

// TestPayloadTSCount validates AC-17 on direct PayloadTS writers at counts 0, 1,
// 255, and 256 for both TSi and TSr, with sentinel bytes flanking the output.
//
// VALIDATES: counts 1 and 255 round-trip unchanged with flanking sentinels
// intact; counts 0 and 256 fail without wrapping or mutating a single byte.
// PREVENTS: byte(len(TrafficSelectors)) wrapping 256 to 0 or emitting a
// zero-selector TS payload on the wire.
func TestPayloadTSCount(t *testing.T) {
	const sentinel byte = 0xa5
	const guard = 16

	for _, payloadType := range []uint8{PayloadTypeTSi, PayloadTypeTSr} {
		for _, tc := range []struct {
			name    string
			count   int
			wantErr error
		}{
			{"zero", 0, ErrNoTrafficSelector},
			{"one", 1, nil},
			{"max-255", 255, nil},
			{"overflow-256", 256, ErrTooManyTrafficSelectors},
		} {
			t.Run(tc.name, func(t *testing.T) {
				p := &PayloadTS{
					TSPayloadType:    payloadType,
					TrafficSelectors: makeIPv4Selectors(tc.count),
				}
				bufSize := guard + p.Len() + guard

				// Unchecked WriteTo.
				rawBuf := sentinelFilled(bufSize, sentinel)
				rawN := p.WriteTo(rawBuf, guard)

				// CheckedWriteTo.
				chkBuf := sentinelFilled(bufSize, sentinel)
				chkN, err := p.CheckedWriteTo(chkBuf, guard)

				if tc.wantErr != nil {
					if rawN != 0 {
						t.Fatalf("WriteTo(count=%d) = %d, want 0", tc.count, rawN)
					}
					assertAllByte(t, "WriteTo invalid count", rawBuf, sentinel)
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("CheckedWriteTo(count=%d) err = %v, want %v", tc.count, err, tc.wantErr)
					}
					if chkN != 0 {
						t.Fatalf("CheckedWriteTo(count=%d) n = %d, want 0", tc.count, chkN)
					}
					assertAllByte(t, "CheckedWriteTo invalid count", chkBuf, sentinel)
					return
				}

				if err != nil {
					t.Fatalf("CheckedWriteTo(count=%d): %v", tc.count, err)
				}
				wantLen := p.Len()
				if rawN != wantLen || chkN != wantLen {
					t.Fatalf("written lengths raw=%d checked=%d, want %d", rawN, chkN, wantLen)
				}
				assertAllByte(t, "WriteTo leading guard", rawBuf[:guard], sentinel)
				assertAllByte(t, "WriteTo trailing guard", rawBuf[guard+rawN:], sentinel)
				assertAllByte(t, "CheckedWriteTo leading guard", chkBuf[:guard], sentinel)
				assertAllByte(t, "CheckedWriteTo trailing guard", chkBuf[guard+chkN:], sentinel)
				if !bytes.Equal(rawBuf[guard:guard+rawN], chkBuf[guard:guard+chkN]) {
					t.Fatalf("WriteTo and CheckedWriteTo bytes differ for count=%d", tc.count)
				}

				var decoded PayloadTS
				decoded.TSPayloadType = payloadType
				if err := decoded.ReadFrom(chkBuf[guard : guard+chkN]); err != nil {
					t.Fatalf("ReadFrom(count=%d): %v", tc.count, err)
				}
				if len(decoded.TrafficSelectors) != tc.count {
					t.Fatalf("decoded %d selectors, want %d", len(decoded.TrafficSelectors), tc.count)
				}
				first := decoded.TrafficSelectors[0]
				last := decoded.TrafficSelectors[tc.count-1]
				if !bytes.Equal(first.StartAddress, p.TrafficSelectors[0].StartAddress) {
					t.Errorf("first selector StartAddress = %v, want %v", first.StartAddress, p.TrafficSelectors[0].StartAddress)
				}
				if !bytes.Equal(last.EndAddress, p.TrafficSelectors[tc.count-1].EndAddress) {
					t.Errorf("last selector EndAddress = %v, want %v", last.EndAddress, p.TrafficSelectors[tc.count-1].EndAddress)
				}
			})
		}
	}
}

// TestCheckedTSMessage validates AC-17 at the Message and payload-chain boundary:
// valid counts 1 and 255 round-trip unchanged at exact capacity N and N+1, while
// counts 0, 256, 16-bit payload overflow, and remaining capacity N-1 fail without
// mutating a single byte of the output buffer.
//
// VALIDATES: Message.CheckedWriteTo, Message.WriteTo, and checkedWritePayloadChain
// preflight TS selector counts, 16-bit payload lengths, and remaining capacity.
// PREVENTS: partial header writes, selector-count wraparound, or slice-bounds panics.
func TestCheckedTSMessage(t *testing.T) {
	const sentinel byte = 0x5a
	const lead = 12

	makeTSMsg := func(iCount, rCount int) *Message {
		return &Message{
			Header: Header{
				InitiatorSPI: [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
				ResponderSPI: [8]byte{8, 7, 6, 5, 4, 3, 2, 1},
				MajorVersion: 2,
				ExchangeType: ExchangeCreateChildSA,
				Flags:        FlagInitiator,
				MessageID:    3,
			},
			Payloads: []PayloadEntry{
				{Payload: &PayloadTS{TSPayloadType: PayloadTypeTSi, TrafficSelectors: makeIPv4Selectors(iCount)}},
				{Payload: &PayloadTS{TSPayloadType: PayloadTypeTSr, TrafficSelectors: makeIPv4Selectors(rCount)}},
			},
		}
	}

	// Valid counts 1 and 255: test N-1 (fail, untouched), N (exact), N+1 (extra byte untouched).
	for _, count := range []int{1, 255} {
		msg := makeTSMsg(count, count)
		need := msg.Len()

		// Remaining capacity N-1 fails with zero mutation.
		shortBuf := sentinelFilled(lead+need-1, sentinel)
		if n, err := msg.CheckedWriteTo(shortBuf, lead); err == nil || n != 0 {
			t.Fatalf("CheckedWriteTo(count=%d, cap=N-1) = (%d, %v), want (0, err)", count, n, err)
		}
		assertAllByte(t, "Message.CheckedWriteTo N-1", shortBuf, sentinel)
		if n := msg.WriteTo(shortBuf, lead); n != 0 {
			t.Fatalf("Message.WriteTo(count=%d, cap=N-1) = %d, want 0", count, n)
		}
		assertAllByte(t, "Message.WriteTo N-1", shortBuf, sentinel)

		// Remaining capacity N and N+1 succeed and round-trip unchanged.
		for _, extra := range []int{0, 1} {
			buf := sentinelFilled(lead+need+extra, sentinel)
			n, err := msg.CheckedWriteTo(buf, lead)
			if err != nil {
				t.Fatalf("CheckedWriteTo(count=%d, extra=%d): %v", count, extra, err)
			}
			if n != need {
				t.Fatalf("CheckedWriteTo(count=%d, extra=%d) wrote %d, want %d", count, extra, n, need)
			}
			assertAllByte(t, "leading guard", buf[:lead], sentinel)
			assertAllByte(t, "trailing guard", buf[lead+n:], sentinel)

			var got Message
			if err := got.ReadFrom(buf[lead : lead+n]); err != nil {
				t.Fatalf("Message.ReadFrom(count=%d): %v", count, err)
			}
			if len(got.Payloads) != 2 {
				t.Fatalf("decoded %d payloads, want 2", len(got.Payloads))
			}
			gotTSi, ok := got.Payloads[0].Payload.(*PayloadTS)
			if !ok || len(gotTSi.TrafficSelectors) != count {
				t.Fatalf("decoded TSi count mismatch: ok=%v", ok)
			}
			gotTSr, ok := got.Payloads[1].Payload.(*PayloadTS)
			if !ok || len(gotTSr.TrafficSelectors) != count {
				t.Fatalf("decoded TSr count mismatch: ok=%v", ok)
			}
		}

		// Payload chain helper boundaries: N-1, N, N+1.
		chainNeed, err := ValidatePayloadChain(msg.Payloads)
		if err != nil {
			t.Fatalf("ValidatePayloadChain(count=%d): %v", count, err)
		}
		chainShort := sentinelFilled(lead+chainNeed-1, sentinel)
		if n, err := checkedWritePayloadChain(chainShort, lead, msg.Payloads); err == nil || n != 0 {
			t.Fatalf("checkedWritePayloadChain(count=%d, cap=N-1) = (%d, %v), want (0, err)", count, n, err)
		}
		assertAllByte(t, "checkedWritePayloadChain N-1", chainShort, sentinel)
		for _, extra := range []int{0, 1} {
			chainBuf := sentinelFilled(lead+chainNeed+extra, sentinel)
			n, err := checkedWritePayloadChain(chainBuf, lead, msg.Payloads)
			if err != nil || n != chainNeed {
				t.Fatalf("checkedWritePayloadChain(count=%d, extra=%d) = (%d, %v), want (%d, nil)", count, extra, n, err, chainNeed)
			}
			assertAllByte(t, "chain leading guard", chainBuf[:lead], sentinel)
			assertAllByte(t, "chain trailing guard", chainBuf[lead+n:], sentinel)
		}
	}

	// Invalid selector counts 0 and 256 on either TSi or TSr must fail with zero mutation.
	for _, tc := range []struct {
		name    string
		iCount  int
		rCount  int
		wantErr error
	}{
		{"tsi-zero", 0, 1, ErrNoTrafficSelector},
		{"tsr-zero", 1, 0, ErrNoTrafficSelector},
		{"tsi-256", 256, 1, ErrTooManyTrafficSelectors},
		{"tsr-256", 1, 256, ErrTooManyTrafficSelectors},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := makeTSMsg(tc.iCount, tc.rCount)
			buf := sentinelFilled(lead+msg.Len()+lead, sentinel)

			n, err := msg.CheckedWriteTo(buf, lead)
			if !errors.Is(err, tc.wantErr) || n != 0 {
				t.Fatalf("CheckedWriteTo = (%d, %v), want (0, %v)", n, err, tc.wantErr)
			}
			assertAllByte(t, "CheckedWriteTo invalid TS", buf, sentinel)

			if wn := msg.WriteTo(buf, lead); wn != 0 {
				t.Fatalf("WriteTo = %d, want 0", wn)
			}
			assertAllByte(t, "WriteTo invalid TS", buf, sentinel)

			if cn, cerr := checkedWritePayloadChain(buf, lead, msg.Payloads); !errors.Is(cerr, tc.wantErr) || cn != 0 {
				t.Fatalf("checkedWritePayloadChain = (%d, %v), want (0, %v)", cn, cerr, tc.wantErr)
			}
			assertAllByte(t, "checkedWritePayloadChain invalid TS", buf, sentinel)
		})
	}

	// 16-bit generic payload length overflow must fail before any write.
	t.Run("payload-16bit-overflow", func(t *testing.T) {
		msg := &Message{
			Header: Header{MajorVersion: 2, ExchangeType: ExchangeInformational, Flags: FlagInitiator},
			Payloads: []PayloadEntry{
				{Payload: &PayloadNotify{NotifyMsgType: NotifyNoProposalChosen, NotificationData: make([]byte, MaxPayloadLen)}},
			},
		}
		buf := sentinelFilled(lead+msg.Len()+lead, sentinel)
		if n, err := msg.CheckedWriteTo(buf, lead); !errors.Is(err, ErrPayloadTooLarge) || n != 0 {
			t.Fatalf("CheckedWriteTo overflow = (%d, %v), want (0, ErrPayloadTooLarge)", n, err)
		}
		assertAllByte(t, "CheckedWriteTo 16-bit overflow", buf, sentinel)
		if wn := msg.WriteTo(buf, lead); wn != 0 {
			t.Fatalf("WriteTo overflow = %d, want 0", wn)
		}
		assertAllByte(t, "WriteTo 16-bit overflow", buf, sentinel)
	})
}
